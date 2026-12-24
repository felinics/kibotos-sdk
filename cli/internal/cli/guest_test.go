package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
)

// guest plays the workspace itself in a wave3Harness: the calls that do not go
// to the API. A test lists them among its expected requests, as
//
//   - the method GET or PUT and the URI of the file API,
//   - "RPC" and the name of a method, with both messages in JSON; a response
//     "!not_found" is an error. A Stat that is not listed finds a file with
//     mode 0644, or a directory for a path that ends like one,
//   - "EXEC" and "" for a process, with argv, working_dir, env, user,
//     timeout_seconds and stdin in the request, and exit_code, signal,
//     termination_reason, stdout and stderr in the response,
//   - "DIAL" and the path of a socket, with a response "!not_found". One that
//     is not listed is refused for another reason.
type guest struct {
	t    *testing.T
	next func(method, uri string) (expectedRequest, bool)
	peek func() expectedRequest

	mu      sync.Mutex
	process *guestProcess
}

type guestProcess struct {
	stdin bytes.Buffer
	eof   chan struct{}
}

const guestURL = "https://guest.invalid"

// guestMethods are the RPCs by name. They are loaded before any test changes
// the working directory.
var guestMethods = loadGuestMethods("../../../contracts/dataplane/descriptor.binpb")

func loadGuestMethods(file string) map[string]protoreflect.MethodDescriptor {
	raw, err := os.ReadFile(file)
	if err != nil {
		panic(err)
	}
	var set descriptorpb.FileDescriptorSet
	if err := proto.Unmarshal(raw, &set); err != nil {
		panic(err)
	}
	files, err := protodesc.NewFiles(&set)
	if err != nil {
		panic(err)
	}
	methods := map[string]protoreflect.MethodDescriptor{}
	files.RangeFiles(func(file protoreflect.FileDescriptor) bool {
		for i := range file.Services().Len() {
			service := file.Services().Get(i)
			for j := range service.Methods().Len() {
				methods[string(service.Methods().Get(j).Name())] = service.Methods().Get(j)
			}
		}
		return true
	})
	return methods
}

func guestResponse(status int, contentType string, body io.Reader) *http.Response {
	return &http.Response{
		StatusCode: status, Status: http.StatusText(status), Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
		Header: http.Header{"Content-Type": {contentType}}, Body: io.NopCloser(body), ContentLength: -1,
	}
}

// refused is an answer that the SDK does not try again.
func refused() *http.Response {
	return guestResponse(http.StatusBadRequest, "application/json", strings.NewReader(`{"code":"invalid_argument","message":"the test does not expect this"}`))
}

// session answers the request for access to the workspace.
func (g *guest) session() *http.Response {
	body, _ := json.Marshal(map[string]any{
		"id": "wss_1", "workspace_id": "wks_test", "credential": "guest", "endpoint": guestURL, "generation": 1,
		"expires_at": time.Now().Add(time.Hour), "max_request_body_bytes": 1 << 20,
	})
	return guestResponse(http.StatusCreated, "application/json", bytes.NewReader(body))
}

func (g *guest) serve(r *http.Request) (*http.Response, error) {
	if got := r.Header.Get("Authorization"); got != "Bearer guest" {
		g.t.Errorf("workspace credential = %q", got)
	}
	var body []byte
	if r.Body != nil {
		defer r.Body.Close()
		var err error
		if body, err = io.ReadAll(r.Body); err != nil {
			return nil, err
		}
	}
	if r.URL.Path == "/v1/files" {
		return g.file(r, body)
	}
	if r.URL.Path == "/v1/service" {
		if g.peek().method != "DIAL" {
			return refused(), nil
		}
		want, _ := g.next("DIAL", r.URL.Query().Get("unix_path"))
		return guestResponse(http.StatusNotFound, "application/json", strings.NewReader(`{"code":"`+strings.TrimPrefix(want.response, "!")+`","message":"no such socket"}`)), nil
	}
	name := path.Base(r.URL.Path)
	method := guestMethods[name]
	if method == nil {
		g.t.Errorf("unexpected call of the workspace: %s", r.URL.Path)
		return refused(), nil
	}
	if method.IsStreamingServer() {
		body = body[5:]
	}
	message := dynamicpb.NewMessage(method.Input())
	if err := proto.Unmarshal(body, message); err != nil {
		return nil, err
	}
	raw, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(message)
	if err != nil {
		return nil, err
	}
	switch name {
	case "Start":
		return g.start(method, raw)
	case "SendInput", "CloseStdin":
		return g.input(name, raw)
	}
	if name == "Stat" && g.peek().uri != "Stat" {
		return guestResponse(http.StatusOK, "application/proto", bytes.NewReader(g.encode(method, g.stat(raw)))), nil
	}
	want, ok := g.next("RPC", name)
	if !ok {
		g.t.Logf("%s was called with %s", name, raw)
		return refused(), nil
	}
	g.compare(name, raw, want.request)
	if code, failed := strings.CutPrefix(want.response, "!"); failed {
		status := map[string]int{"not_found": 404, "already_exists": 409}[code]
		return guestResponse(status, "application/json", strings.NewReader(`{"code":"`+code+`","message":"it failed"}`)), nil
	}
	return guestResponse(http.StatusOK, "application/proto", bytes.NewReader(g.encode(method, want.response))), nil
}

func (g *guest) stat(request []byte) string {
	var params struct{ Path string }
	if err := json.Unmarshal(request, &params); err != nil {
		g.t.Error(err)
	}
	kind := "FILE"
	if base := path.Base(params.Path); base == "." || base == ".." || base == "/" || strings.HasSuffix(params.Path, "/") {
		kind = "DIRECTORY"
	}
	full := params.Path
	if !path.IsAbs(full) {
		full = path.Join("/home/user", full)
	}
	entry, _ := json.Marshal(map[string]any{"entry": map[string]any{"path": full, "name": path.Base(full), "type": "ENTRY_TYPE_" + kind, "mode": 0o644}})
	return string(entry)
}

func (g *guest) compare(name string, got []byte, want string) {
	var gotJSON, wantJSON any
	if err := json.Unmarshal(got, &gotJSON); err != nil {
		g.t.Errorf("%s: %v", name, err)
	}
	if err := json.Unmarshal([]byte(want), &wantJSON); err != nil {
		g.t.Errorf("%s: %v", name, err)
	}
	if !reflect.DeepEqual(gotJSON, wantJSON) {
		g.t.Errorf("%s = %s, want %s", name, got, want)
	}
}

func (g *guest) encode(method protoreflect.MethodDescriptor, response string) []byte {
	message := dynamicpb.NewMessage(method.Output())
	if response == "" {
		response = "{}"
	}
	if err := protojson.Unmarshal([]byte(response), message); err != nil {
		g.t.Errorf("response of %s: %v", method.Name(), err)
	}
	raw, err := proto.Marshal(message)
	if err != nil {
		g.t.Error(err)
	}
	return raw
}

func (g *guest) file(r *http.Request, body []byte) (*http.Response, error) {
	uri := r.URL.RequestURI()
	want, ok := g.next(r.Method, uri)
	if !ok {
		return refused(), nil
	}
	if r.Method == http.MethodPut {
		if string(body) != want.request {
			g.t.Errorf("upload = %q, want %q", body, want.request)
		}
		sum := sha256.Sum256(body)
		result, _ := json.Marshal(map[string]any{"path": r.URL.Query().Get("path"), "size_bytes": len(body), "sha256": hex.EncodeToString(sum[:])})
		return guestResponse(http.StatusOK, "application/json", bytes.NewReader(result)), nil
	}
	content, status, contentRange := want.response, http.StatusOK, ""
	if raw := r.Header.Get("Range"); raw != "" {
		first, last, _ := strings.Cut(strings.TrimPrefix(raw, "bytes="), "-")
		start, _ := strconv.Atoi(first)
		end := len(content) - 1
		if last != "" {
			n, _ := strconv.Atoi(last)
			end = min(end, n)
		}
		contentRange = fmt.Sprintf("bytes %d-%d/%d", start, end, len(content))
		content, status = content[start:end+1], http.StatusPartialContent
	}
	response := guestResponse(status, "application/octet-stream", strings.NewReader(content))
	response.ContentLength = int64(len(content))
	response.Header.Set("ETag", `"tag"`)
	if contentRange != "" {
		response.Header.Set("Content-Range", contentRange)
	}
	return response, nil
}

// input takes what is written to the process.
func (g *guest) input(name string, raw []byte) (*http.Response, error) {
	g.mu.Lock()
	process := g.process
	g.mu.Unlock()
	if process == nil {
		return nil, fmt.Errorf("%s without a process", name)
	}
	response := ""
	if name == "SendInput" {
		var request struct {
			Data []byte `json:"data"`
		}
		if err := json.Unmarshal(raw, &request); err != nil {
			return nil, err
		}
		process.stdin.Write(request.Data)
		response = fmt.Sprintf(`{"accepted_bytes":%d,"input_offset":%d}`, len(request.Data), process.stdin.Len())
	} else {
		close(process.eof)
	}
	return guestResponse(http.StatusOK, "application/proto", bytes.NewReader(g.encode(guestMethods[name], response))), nil
}

func (g *guest) start(method protoreflect.MethodDescriptor, raw []byte) (*http.Response, error) {
	var request struct {
		Argv    []string          `json:"argv"`
		Dir     string            `json:"working_directory"`
		Env     map[string]string `json:"environment"`
		User    string            `json:"user"`
		Timeout string            `json:"timeout_millis"`
		Pipe    *struct {
			Stdin bool `json:"stdin"`
		} `json:"pipe"`
	}
	if err := json.Unmarshal(raw, &request); err != nil {
		return nil, err
	}
	want, ok := g.next("EXEC", "")
	if !ok {
		g.t.Logf("the process was %s", raw)
		return refused(), nil
	}
	var result struct {
		ExitCode int    `json:"exit_code"`
		Signal   int    `json:"signal"`
		Reason   string `json:"termination_reason"`
		Out      string `json:"stdout"`
		Err      string `json:"stderr"`
	}
	if err := json.Unmarshal([]byte(want.response), &result); err != nil {
		return nil, err
	}
	process := &guestProcess{eof: make(chan struct{})}
	g.mu.Lock()
	g.process = process
	g.mu.Unlock()
	reader, writer := io.Pipe()
	go func() {
		defer writer.Close()
		send := func(flags byte, payload []byte) {
			header := make([]byte, 5)
			header[0] = flags
			binary.BigEndian.PutUint32(header[1:], uint32(len(payload)))
			_, _ = writer.Write(append(header, payload...))
		}
		event := func(format string, args ...any) { send(0, g.encode(method, fmt.Sprintf(format, args...))) }
		event(`{"attached":{"pid":42,"exec_id":"exec_1","input_offset":0,"channels":[{"channel":"OUTPUT_STREAM_STDOUT"},{"channel":"OUTPUT_STREAM_STDERR"}]}}`)
		got := map[string]any{"argv": request.Argv}
		for name, value := range map[string]any{"working_dir": request.Dir, "user": request.User} {
			if value != "" {
				got[name] = value
			}
		}
		if len(request.Env) > 0 {
			got["env"] = request.Env
		}
		if millis, _ := strconv.Atoi(request.Timeout); millis > 0 {
			got["timeout_seconds"] = millis / 1000
		}
		if request.Pipe != nil && request.Pipe.Stdin {
			<-process.eof
			got["stdin"] = process.stdin.String()
		}
		seen, _ := json.Marshal(got)
		g.compare("process", seen, want.request)
		finals := make([]string, 0, 2)
		for _, output := range [][2]string{{"STDOUT", result.Out}, {"STDERR", result.Err}} {
			if output[1] != "" {
				data, _ := json.Marshal([]byte(output[1]))
				event(`{"output":{"channel":"OUTPUT_STREAM_%s","data":%s}}`, output[0], data)
			}
			finals = append(finals, fmt.Sprintf(`{"channel":"OUTPUT_STREAM_%s","final_offset":%d}`, output[0], len(output[1])))
		}
		if result.Reason == "" {
			result.Reason = "exited"
		}
		event(`{"exited":{"exit_code":%d,"signal":%d,"termination_reason":"PROCESS_TERMINATION_REASON_%s","channels":[%s]}}`,
			result.ExitCode, result.Signal, strings.ToUpper(result.Reason), strings.Join(finals, ","))
		send(2, []byte("{}"))
	}()
	return guestResponse(http.StatusOK, "application/connect+proto", reader), nil
}
