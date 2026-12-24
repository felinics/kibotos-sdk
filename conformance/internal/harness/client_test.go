package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	"github.com/felinics/kibotos-sdk/conformance/internal/contract"
	"github.com/felinics/kibotos-sdk/conformance/internal/gen/rpc/kibotos/ctrl/v1/ctrlv1connect"
	v1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/v1"
)

// client is a plain client of a server that belongs to one test.
type client struct {
	*Harness
	t *testing.T
	// violates is set by tests that break a contract on purpose.
	violates bool
}

func start(t *testing.T) *client {
	t.Helper()
	contracts, err := contract.Find()
	if err != nil {
		t.Fatal(err)
	}
	h, err := Start(contracts)
	if err != nil {
		t.Fatal(err)
	}
	c := &client{Harness: h, t: t}
	t.Cleanup(func() {
		if !c.violates {
			for _, violation := range h.report().Violations {
				t.Errorf("violation: %+v", violation)
			}
		}
		h.Close()
	})
	return c
}

// answer is a response that was read to its end.
type answer struct {
	*http.Response
	body []byte
}

func (c *client) do(method, url, token string, header http.Header, body io.Reader) (*answer, error) {
	c.t.Helper()
	request, err := http.NewRequest(method, url, body)
	if err != nil {
		c.t.Fatal(err)
	}
	if header != nil {
		request.Header = header.Clone()
	}
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	data, err := io.ReadAll(response.Body)
	return &answer{response, data}, err
}

// send is do for a request that has to get an answer with this status.
func (c *client) send(status int, method, url, token string, header http.Header, body io.Reader) *answer {
	c.t.Helper()
	got, err := c.do(method, url, token, header, body)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, url, err)
	}
	if got.StatusCode != status {
		c.t.Fatalf("%s %s: status %d, want %d: %s", method, url, got.StatusCode, status, got.body)
	}
	return got
}

// call calls an operation of v1 and decodes the answer.
func call[T any](c *client, status int, method, path string, body any, header ...string) T {
	c.t.Helper()
	fields := http.Header{}
	for i := 0; i+1 < len(header); i += 2 {
		fields.Set(header[i], header[i+1])
	}
	var content io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			c.t.Fatal(err)
		}
		content = bytes.NewReader(data)
		fields.Set("Content-Type", "application/json")
	}
	got := c.send(status, method, c.APIURL+path, c.APIKey, fields, content)
	var value T
	if len(got.body) > 0 {
		if err := json.Unmarshal(got.body, &value); err != nil {
			c.t.Fatalf("%s %s: %v: %s", method, path, err, got.body)
		}
	}
	return value
}

// refused calls an operation that has to fail with this status and code.
func (c *client) refused(status int, code, method, path string, body any, header ...string) v1.APIError {
	c.t.Helper()
	got := call[v1.ErrorResponse](c, status, method, path, body, header...)
	if got.Error.Code != code {
		c.t.Fatalf("%s %s: code %q, want %q: %s", method, path, got.Error.Code, code, got.Error.Message)
	}
	return got.Error
}

// steer calls the control API.
func (c *client) steer(method, path string, body any) []byte {
	c.t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		c.t.Fatal(err)
	}
	return c.send(http.StatusOK, method, c.ControlURL+path, "", nil, bytes.NewReader(data)).body
}

type object = map[string]any

// workspace creates a workspace and waits until it is available.
func (c *client) workspace(body object) v1.Workspace {
	c.t.Helper()
	if body["template"] == nil {
		body["template"] = object{"id": "kibotos-coding"}
	}
	created := call[v1.Workspace](c, http.StatusAccepted, "POST", "/workspaces", body)
	return call[v1.Workspace](c, http.StatusOK, "GET", "/workspaces/"+created.ID+"/wait?status=available", nil)
}

func (c *client) session(workspaceID string, targets ...object) v1.WorkspaceSession {
	c.t.Helper()
	body := object{}
	if len(targets) > 0 {
		body["service_targets"] = targets
	}
	return call[v1.WorkspaceSession](c, http.StatusCreated, "POST", "/workspaces/"+workspaceID+"/sessions", body)
}

// services are the Connect clients of a session.
type services struct {
	ctrlv1connect.ProcessServiceClient
	ctrlv1connect.FilesystemServiceClient
	ctrlv1connect.DesktopServiceClient
}

func connectTo(session v1.WorkspaceSession, options ...connecthttp.Option) services {
	transport := connecthttp.NewTransport(http.DefaultClient, session.Endpoint, options...)
	authorize := func(next connect.ClientFunc) connect.ClientFunc {
		return func(ctx context.Context, spec connect.Spec) (connect.ClientStream, error) {
			if info, ok := connect.CallInfoForClientContext(ctx); ok {
				info.RequestHeader().Set("Authorization", "Bearer "+session.Credential)
			}
			return next(ctx, spec)
		}
	}
	client := connect.NewClient(transport, authorize)
	return services{ctrlv1connect.NewProcessServiceClient(client), ctrlv1connect.NewFilesystemServiceClient(client), ctrlv1connect.NewDesktopServiceClient(client)}
}

func context10(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// eventually waits for something that happens a moment later.
func eventually(t *testing.T, what string, holds func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if holds() {
			return
		}
	}
	t.Fatalf("%s did not happen", what)
}

// violations returns what the report holds and that the test caused it.
func (c *client) violations(containing string) int {
	c.violates = true
	count := 0
	for _, violation := range c.report().Violations {
		if strings.Contains(violation.Message, containing) && violation.Side == "client" {
			count++
		}
	}
	return count
}

func encode(body any) io.Reader {
	if body == nil {
		return nil
	}
	data, _ := json.Marshal(body)
	return bytes.NewReader(data)
}

// raw sends a request over a connection of its own and returns everything that
// comes back.
func (c *client) raw(method, address, token, body string, headers ...string) string {
	c.t.Helper()
	target, err := url.Parse(address)
	if err != nil {
		c.t.Fatal(err)
	}
	connection, err := net.Dial("tcp", target.Host)
	if err != nil {
		c.t.Fatal(err)
	}
	defer func() { _ = connection.Close() }()
	_ = connection.SetDeadline(time.Now().Add(10 * time.Second))
	headers = append([]string{method + " " + target.RequestURI() + " HTTP/1.1", "Host: " + target.Host, "Authorization: Bearer " + token, "Content-Length: " + strconv.Itoa(len(body))}, headers...)
	if _, err := io.WriteString(connection, strings.Join(headers, "\r\n")+"\r\n\r\n"+body); err != nil {
		c.t.Fatal(err)
	}
	received, err := io.ReadAll(connection)
	if errors.Is(err, os.ErrDeadlineExceeded) {
		c.t.Fatal("the connection stays open")
	}
	return string(received)
}
