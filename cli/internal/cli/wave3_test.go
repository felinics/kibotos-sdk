package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type cliRoundTripFunc func(*http.Request) (*http.Response, error)

func (f cliRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type expectedRequest struct {
	method, uri, request, response string
}

// apiDefaults are fields that mean the same to the API when they are left out.
var apiDefaults = map[string]any{"udp_enabled": false, "icmp_enabled": false, "drain_seconds": 0.0, "tls": nil, "allow": []any{}, "deny": []any{}}

func withoutDefaults(body any) any {
	object, ok := body.(map[string]any)
	if !ok {
		return body
	}
	out := map[string]any{}
	for key, value := range object {
		if def, known := apiDefaults[key]; !known || !reflect.DeepEqual(value, def) {
			out[key] = withoutDefaults(value)
		}
	}
	return out
}

// sortQuery makes the order of the query parameters irrelevant.
func sortQuery(uri string) string {
	path, query, ok := strings.Cut(uri, "?")
	if !ok {
		return uri
	}
	parts := strings.Split(query, "&")
	slices.Sort(parts)
	return path + "?" + strings.Join(parts, "&")
}

var waitSeconds = regexp.MustCompile(`/wait\?.*\btimeout=(\d+)`)

// sameURI ignores the order of the query, and that the SDK asks to wait for
// the full seconds that are left, one less than the limit.
func sameURI(got, want string) bool {
	got, want = sortQuery(got), sortQuery(want)
	if g, w := waitSeconds.FindStringSubmatchIndex(got), waitSeconds.FindStringSubmatchIndex(want); g != nil && w != nil {
		seconds, _ := strconv.Atoi(got[g[2]:g[3]])
		limit, _ := strconv.Atoi(want[w[2]:w[3]])
		if seconds == limit-1 {
			got = got[:g[2]] + want[w[2]:w[3]] + got[g[3]:]
		}
	}
	return got == want
}

func wave3Harness(t *testing.T, requests ...expectedRequest) *testHarness {
	t.Helper()
	var mu sync.Mutex
	pos := 0
	next := func(method, uri string) (expectedRequest, bool) {
		mu.Lock()
		defer mu.Unlock()
		if pos >= len(requests) {
			t.Errorf("unexpected request %s %s", method, uri)
			return expectedRequest{}, false
		}
		want := requests[pos]
		pos++
		if method != want.method || !sameURI(uri, want.uri) {
			t.Errorf("request = %s %s, want %s %s", method, uri, want.method, want.uri)
			return expectedRequest{}, false
		}
		return want, true
	}
	peek := func() expectedRequest {
		mu.Lock()
		defer mu.Unlock()
		if pos >= len(requests) {
			return expectedRequest{}
		}
		return requests[pos]
	}
	guest := &guest{t: t, next: next, peek: peek}
	h := newTestHarness(t, &http.Client{Transport: cliRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		if strings.HasPrefix(r.URL.String(), guestURL) {
			return guest.serve(r)
		}
		if r.Header.Get("Authorization") != "Bearer kb_wave3_cli" {
			t.Errorf("missing auth: %v", r.Header)
		}
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/sessions") {
			return guest.session(), nil
		}
		want, ok := next(r.Method, r.URL.RequestURI())
		if !ok {
			return nil, context.Canceled // keeps the SDK from trying again
		}
		if want.request != "" {
			if r.Body == nil {
				t.Fatal("request body missing")
			}
			defer r.Body.Close()
			var got, expected any
			if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(want.request), &expected); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(withoutDefaults(got), withoutDefaults(expected)) {
				t.Errorf("request JSON = %#v, want %#v", got, expected)
			}
		}
		w := httptest.NewRecorder()
		if want.response == "" {
			w.WriteHeader(http.StatusNoContent)
		} else {
			_, _ = io.WriteString(w, want.response)
		}
		return w.Result(), nil
	})})
	h.env["KIBOTOS_API_KEY"] = "kb_wave3_cli"
	t.Cleanup(func() {
		if pos != len(requests) {
			t.Errorf("handled %d of %d expected requests", pos, len(requests))
		}
	})
	return h
}

func expectSuccess(t *testing.T, h *testHarness, args ...string) string {
	t.Helper()
	code, stdout, stderr := h.run(args...)
	if code != 0 {
		t.Fatalf("%v returned %d, stdout = %q, stderr = %q", args, code, stdout, stderr)
	}
	return stdout
}

func TestWave3CLIExecAndExitStatus(t *testing.T) {
	h := wave3Harness(t,
		expectedRequest{"EXEC", "",
			`{"argv":["cat","--number"],"working_dir":"/code","env":{"A":"v,1","B":"x=y"},"timeout_seconds":60,"user":"root","stdin":"input"}`,
			`{"stdout":"answer","stderr":"trace","exit_code":7,"termination_reason":"exited"}`},
		expectedRequest{"EXEC", "",
			`{"argv":["cat"]}`,
			`{"stdout":"live","signal":15,"termination_reason":"signaled"}`},
		expectedRequest{"EXEC", "",
			`{"argv":["sleep","10"]}`, `{"exit_code":0,"termination_reason":"timed_out"}`},
	)
	code, stdout, stderr := h.run("exec", "wks_test", "--workdir", "/code", "--env", "A=v,1", "--env", "B=x=y", "--timeout", "60", "--user", "root", "--stdin", "input", "--", "cat", "--number")
	if code != 7 || stdout != "answer" || stderr != "trace" {
		t.Fatalf("exec = %d, %q, %q", code, stdout, stderr)
	}
	code, stdout, stderr = h.run("exec", "wks_test", "--stream", "--json", "--", "cat")
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if code != 143 || stderr != "" || len(lines) != 3 || lines[0] != `{"type":"started","data":{"pid":42}}` ||
		lines[1] != `{"type":"stdout","data":{"data":"live"}}` || !strings.Contains(lines[2], `"type":"exited"`) || !strings.Contains(lines[2], `"signal":15`) {
		t.Fatalf("stream = %d, %q, %q", code, stdout, stderr)
	}
	code, stdout, stderr = h.run("exec", "wks_test", "--json", "--", "sleep", "10")
	if code != 124 || !json.Valid([]byte(stdout)) || stderr != "" {
		t.Fatalf("timeout = %d, %q, %q", code, stdout, stderr)
	}
}

func TestWave3CLIFiles(t *testing.T) {
	const file = `{"entry":{"path":"/data/file","name":"file","mode":416,"type":"ENTRY_TYPE_FILE","size_bytes":3}}`
	h := wave3Harness(t,
		expectedRequest{"RPC", "ListDir", `{"path":"/data","depth":2,"user":"root"}`, strings.Replace(strings.Replace(file, `"entry":`, `"entries":[`, 1), "}}", "}]}", 1)},
		expectedRequest{"RPC", "Stat", `{"path":"/data/file"}`, file},
		expectedRequest{"GET", "/v1/files?path=%2Fdata%2Ffile", "", "raw"},
		expectedRequest{"GET", "/v1/files?path=%2Fdata%2Ffile", "", "1raw5"},
		expectedRequest{"PUT", "/v1/files?create_only=true&mode=640&path=%2Fdata%2Ffile&user=root", "upload", ""},
		expectedRequest{"PUT", "/v1/files?path=%2Fdata%2Ffile", "upload-stdin", ""},
		expectedRequest{"RPC", "MakeDir", `{"path":"/data/dir","mode":488}`, ""},
		expectedRequest{"RPC", "Stat", `{"path":"/data/dir"}`, `{"entry":{"path":"/data/dir","type":"ENTRY_TYPE_DIRECTORY"}}`},
		expectedRequest{"RPC", "Move", `{"source":"/data/file","destination":"/data/renamed"}`, ""},
		expectedRequest{"RPC", "Stat", `{"path":"/data/renamed"}`, `{"entry":{"path":"/data/renamed","type":"ENTRY_TYPE_FILE"}}`},
		expectedRequest{"RPC", "Remove", `{"path":"/data/renamed"}`, ""},
	)
	list := expectSuccess(t, h, "files", "ls", "wks_test", "/data", "--depth", "2", "--user", "root", "--json")
	requireText(t, list, `"path": "/data"`, `"path": "/data/file"`, `"name": "file"`, `"type": "file"`, `"mode": "0640"`, `"size_bytes": 3`, `"modified_at": null`)
	expectSuccess(t, h, "files", "stat", "wks_test", "/data/file")
	if got := expectSuccess(t, h, "files", "get", "wks_test", "/data/file"); got != "raw" {
		t.Fatalf("download stdout = %q", got)
	}
	dest := filepath.Join(t.TempDir(), "download")
	got := expectSuccess(t, h, "files", "get", "wks_test", "/data/file", dest, "--range", "bytes=1-3", "--json")
	content, err := os.ReadFile(dest)
	if err != nil || string(content) != "raw" || !strings.Contains(got, `"content_range": "bytes 1-3/5"`) {
		t.Fatalf("download = %q, JSON = %q, error = %v", content, got, err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(dest)
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != 0644 {
			t.Errorf("download mode = %04o, want 0644", mode)
		}
	}
	src := filepath.Join(t.TempDir(), "upload")
	if err := os.WriteFile(src, []byte("upload"), 0600); err != nil {
		t.Fatal(err)
	}
	expectSuccess(t, h, "files", "put", "wks_test", src, "/data/file", "--user", "root", "--create-only", "--mode", "0640", "--json")
	var stdout, stderr bytes.Buffer
	code := Execute(context.Background(), []string{"files", "put", "wks_test", "-", "/data/file", "--json"}, Options{
		Stdin: strings.NewReader("upload-stdin"), Stdout: &stdout, Stderr: &stderr, Store: h.store, HTTPClient: h.httpClient,
		EnvLookup: func(key string) string { return h.env[key] },
	})
	if code != 0 || !strings.Contains(stdout.String(), `"size_bytes": 12`) || !strings.Contains(stdout.String(), `"sha256": "`) {
		t.Fatalf("stdin upload = %d, %s, %s", code, &stdout, &stderr)
	}
	expectSuccess(t, h, "files", "mkdir", "wks_test", "/data/dir", "--mode", "0750", "--json")
	expectSuccess(t, h, "files", "mv", "wks_test", "/data/file", "/data/renamed", "--json")
	expectSuccess(t, h, "files", "rm", "wks_test", "/data/renamed", "--json")
}

func TestWave3CLIWorkspaceConfiguration(t *testing.T) {
	const root = "/v1/workspaces/wks_test"
	const workspace = `{"id":"wks_test","status":"stopped","network":{"applied":null}}`
	const first = `{"id":"vol_1","mount_path":"/data","delete_with_workspace":true}`
	const second = `{"id":"vol_2","mount_path":"/cache","delete_with_workspace":true}`
	h := wave3Harness(t,
		expectedRequest{"POST", "/v1/workspaces", `{"template":{"id":"base"},"volumes":[{"id":"vol_1","mount_path":"/data"},{"id":"vol_2","mount_path":"/cache"}],"packs":[{"id":"desk"},{"id":"node"}]}`, workspace},
		expectedRequest{"GET", root, "", `{"id":"wks_test","zone":"global-1","volumes":[` + first + `]}`},
		expectedRequest{"GET", "/v1/volumes/vol_2", "", `{"id":"vol_2","zone":"global-1","status":"available"}`},
		expectedRequest{"GET", root, "", `{"id":"wks_test","zone":"global-1","volumes":[` + first + `]}`},
		expectedRequest{"PUT", root + "/volumes", `{"volumes":[` + first + `,` + second + `]}`, workspace},
		expectedRequest{"GET", root, "", `{"id":"wks_test","volumes":[` + first + `,` + second + `]}`},
		expectedRequest{"GET", root, "", `{"id":"wks_test","volumes":[` + first + `,` + second + `]}`},
		expectedRequest{"PUT", root + "/volumes", `{"volumes":[` + second + `]}`, workspace},
		expectedRequest{"PUT", root + "/volumes", `{"volumes":[]}`, workspace},
		expectedRequest{"PUT", root + "/packs", `{"packs":[{"id":"desk"},{"id":"node"}]}`, workspace},
		expectedRequest{"PUT", root + "/packs", `{"packs":[]}`, workspace},
		expectedRequest{"GET", root, "", `{"id":"wks_test","status":"stopped","resources":{"vcpus":2,"memory_mib":2048,"disk_mib":10240}}`},
		expectedRequest{"PATCH", root, `{"resources":{"vcpus":4,"memory_mib":4096,"disk_mib":20480}}`, workspace},
		expectedRequest{"GET", root + "/metrics?end=2026-11-16T11%3A00%3A00Z&start=2026-11-16T10%3A00%3A00Z", "", `{"step_seconds":30,"host":[],"guest":[],"earliest_time":null}`},
		expectedRequest{"PUT", root + "/network", `{"mode":"public_internet","allow":["203.0.113.10"],"deny":["203.0.113.0/24"],"egresses":[{"egress_id":"egr_1","destinations":["10.0.0.0/8","192.0.2.1"]}],"resolvers":[{"resolver_id":"rsv_1","path":{"type":"egress","egress_id":"egr_1"}}],"drain_seconds":0}`, workspace},
	)
	expectSuccess(t, h, "ws", "create", "-t", "base", "--volume", "vol_1:/data", "--volume", "vol_2:/cache", "--pack", "desk", "--pack", "node", "--no-wait", "--json")
	expectSuccess(t, h, "ws", "volume", "attach", "wks_test", "vol_2", "--mount", "/cache", "--delete-with-workspace", "--json")
	expectSuccess(t, h, "ws", "volume", "detach", "wks_test", "vol_1", "--json")
	expectSuccess(t, h, "ws", "volumes", "set", "wks_test", "--clear", "--json")
	expectSuccess(t, h, "ws", "packs", "set", "wks_test", "desk", "node", "--json")
	expectSuccess(t, h, "ws", "packs", "set", "wks_test", "--clear", "--json")
	expectSuccess(t, h, "ws", "resize", "wks_test", "--vcpus", "4", "--memory", "4Gi", "--disk", "20Gi", "--json")
	expectSuccess(t, h, "ws", "metrics", "wks_test", "--start", "2026-11-16T10:00:00Z", "--end", "2026-11-16T11:00:00Z", "--json")
	expectSuccess(t, h, "ws", "network", "wks_test", "--mode", "public_internet", "--allow", "203.0.113.10", "--deny", "203.0.113.0/24", "--egress", "egr_1=10.0.0.0/8,192.0.2.1", "--resolver", "rsv_1=egr_1", "--drain-seconds", "0", "--json")
}

func TestVolumeAttach(t *testing.T) {
	const root = "/v1/workspaces/wks_test"
	const empty = `{"id":"wks_test","status":"stopped","zone":"global-1","volumes":[]}`
	const first = `{"id":"vol_1","mount_path":"/data","delete_with_workspace":true}`
	const second = `{"id":"vol_2","mount_path":"/cache"}`
	const attached = `{"id":"wks_test","status":"stopped","zone":"global-1","volumes":[` + first + `]}`
	const both = `{"id":"wks_test","status":"stopped","volumes":[` + first + `,` + second + `]}`
	const vol2 = `{"id":"vol_2","zone":"global-1","status":"available"}`

	t.Run("other volumes are kept", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", root, "", attached},
			expectedRequest{"GET", "/v1/volumes/vol_2", "", vol2},
			expectedRequest{"GET", root, "", attached},
			expectedRequest{"PUT", root + "/volumes", `{"volumes":[` + first + `,` + second + `]}`, both},
		)
		expectSuccess(t, h, "ws", "volume", "attach", "wks_test", "vol_2", "--mount", "/cache")
	})
	t.Run("a volume attached in the meantime is kept", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", root, "", empty},
			expectedRequest{"GET", "/v1/volumes/vol_2", "", vol2},
			expectedRequest{"GET", root, "", attached},
			expectedRequest{"PUT", root + "/volumes", `{"volumes":[` + first + `,` + second + `]}`, both},
		)
		expectSuccess(t, h, "ws", "volume", "attach", "wks_test", "vol_2", "--mount", "/cache")
	})
	t.Run("mount required with an existing volume", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", root, "", attached})
		code, _, stderr := h.run("ws", "volume", "attach", "wks_test", "vol_2")
		if code != ExitUsage || !strings.Contains(stderr, "--mount") {
			t.Fatalf("attach without mount = %d, %q", code, stderr)
		}
	})
	t.Run("first volume uses the API default path", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", root, "", empty},
			expectedRequest{"GET", "/v1/volumes/vol_1", "", `{"id":"vol_1","zone":"global-1","status":"available"}`},
			expectedRequest{"GET", root, "", empty},
			expectedRequest{"PUT", root + "/volumes", `{"volumes":[{"id":"vol_1"}]}`, attached},
		)
		expectSuccess(t, h, "ws", "volume", "attach", "wks_test", "vol_1")
	})
}

func TestWave3CLICatalog(t *testing.T) {
	const egress = `{"id":"egr_test","protocol":"socks5","socks5":{"address":"proxy:1080"}}`
	const resolver = `{"id":"rsv_test","protocol":"udp","udp":{"address":"10.0.0.53"}}`
	h := wave3Harness(t,
		expectedRequest{"GET", "/v1/packs?zone=global-1", "", `{"data":[{"id":"desk"}],"next_page_token":"next"}`},
		expectedRequest{"GET", "/v1/packs?page_token=next&zone=global-1", "", `{"data":[{"id":"node"}]}`},
		expectedRequest{"GET", "/v1/packs/desk", "", `{"id":"desk"}`},
		expectedRequest{"GET", "/v1/packs/desk/revisions/r1", "", `{"id":"r1","pack_id":"desk"}`},
		expectedRequest{"GET", "/v1/egresses?label.team=dev&limit=10", "", `{"data":[` + egress + `]}`},
		expectedRequest{"GET", "/v1/egresses/egr_test", "", egress},
		expectedRequest{"POST", "/v1/egresses", `{"name":"proxy","protocol":"socks5","udp_enabled":true,"socks5":{"address":"proxy:1080","password":"fixture","tls":{}}}`, egress},
		expectedRequest{"PATCH", "/v1/egresses/egr_test", `{"name":null,"labels":{"tier":"test"}}`, egress},
		expectedRequest{"GET", "/v1/egresses/egr_test", "", egress},
		expectedRequest{"PUT", "/v1/egresses/egr_test", `{"protocol":"socks5","udp_enabled":false,"socks5":{"address":"other:1080"},"drain_seconds":0}`, egress},
		expectedRequest{"DELETE", "/v1/egresses/egr_test", "", ""},
		expectedRequest{"GET", "/v1/resolvers", "", `{"data":[` + resolver + `]}`},
		expectedRequest{"GET", "/v1/resolvers/rsv_test", "", resolver},
		expectedRequest{"POST", "/v1/resolvers", `{"protocol":"udp","udp":{"address":"10.0.0.53"}}`, resolver},
		expectedRequest{"PATCH", "/v1/resolvers/rsv_test", `{"labels":{"old":null}}`, resolver},
		expectedRequest{"PUT", "/v1/resolvers/rsv_test", `{"protocol":"https","https":{"url":"https://dns.example/dns-query"}}`, resolver},
		expectedRequest{"DELETE", "/v1/resolvers/rsv_test", "", ""},
	)
	h.env["EGRESS_PASSWORD"] = "fixture"
	got := expectSuccess(t, h, "pack", "list", "-z", "global-1", "--json")
	if !strings.Contains(got, `"desk"`) || !strings.Contains(got, `"node"`) {
		t.Fatalf("pack list = %s", got)
	}
	expectSuccess(t, h, "pack", "get", "desk", "--json")
	expectSuccess(t, h, "pack", "revision", "get", "desk", "r1", "--json")
	expectSuccess(t, h, "egress", "list", "--label", "team=dev", "--limit", "10", "--json")
	expectSuccess(t, h, "egress", "get", "egr_test", "--json")
	got = expectSuccess(t, h, "egress", "create", "--name", "proxy", "--address", "proxy:1080", "--tls", "--udp-enabled", "--password-env", "EGRESS_PASSWORD", "--json")
	if strings.Contains(got, "fixture") {
		t.Fatalf("egress printed the password: %s", got)
	}
	expectSuccess(t, h, "egress", "update", "egr_test", "--clear-name", "--label", "tier=test", "--json")
	expectSuccess(t, h, "egress", "update", "egr_test", "--address", "other:1080", "--drain-seconds", "0", "--json")
	expectSuccess(t, h, "egress", "delete", "egr_test", "--json")
	expectSuccess(t, h, "resolver", "list", "--json")
	expectSuccess(t, h, "resolver", "get", "rsv_test", "--json")
	expectSuccess(t, h, "resolver", "create", "--protocol", "udp", "--upstream", "10.0.0.53", "--json")
	expectSuccess(t, h, "resolver", "update", "rsv_test", "--unset-label", "old", "--json")
	expectSuccess(t, h, "resolver", "update", "rsv_test", "--protocol", "https", "--upstream", "https://dns.example/dns-query", "--json")
	expectSuccess(t, h, "resolver", "delete", "rsv_test", "--json")
}

func TestWave3CLIUsageErrors(t *testing.T) {
	h := wave3Harness(t)
	for _, args := range [][]string{
		{"exec", "wks_test", "pwd"},
		{"exec", "wks_test", "--timeout", "0", "--", "pwd"},
		{"exec", "wks_test", "-it", "--stream", "--", "sh"},
		{"exec", "wks_test", "--env", "invalid", "--", "pwd"},
		{"files", "get", "wks_test", "/app/file"},
		{"files", "ls", "wks_test", "--depth", "0"},
		{"files", "get", "wks_test", "/app/file", "out", "--range", "bytes=0-1,4-5"},
		{"ws", "volumes", "set", "wks_test", "vol_1:/data", "vol_2:/data"},
		{"ws", "packs", "set", "wks_test", "pack", "pack"},
		{"ws", "resize", "wks_test"},
		{"ws", "metrics", "wks_test", "--start", "invalid"},
		{"ws", "network", "wks_test", "--mode", "public_internet", "--resolver", "rsv_1=other"},
		{"egress", "update", "egr_1", "--name", "name", "--address", "proxy:1080"},
		{"resolver", "create", "--protocol", "https", "--upstream", "http://dns.example"},
		{"tunnel", "wks_test", "8080", "--unix-path", "/run/app.sock"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			code, stdout, stderr := h.run(append([]string{"--json"}, args...)...)
			if code != ExitUsage || stdout != "" || !json.Valid([]byte(stderr)) {
				t.Fatalf("usage result = %d, %q, %q", code, stdout, stderr)
			}
		})
	}
}

// pipeConn is one end of a connection that can be closed for writing only.
type pipeConn struct {
	net.Conn
	closed chan struct{}
}

func (c *pipeConn) CloseWrite() error {
	close(c.closed)
	return nil
}

func TestWave3TunnelBridge(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			accepted <- conn
		}
	}()
	local, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer local.Close()
	_ = local.SetDeadline(time.Now().Add(3 * time.Second))
	remote, service := net.Pipe()
	bridged := &pipeConn{remote, make(chan struct{})}
	done := make(chan error, 1)
	go func() { done <- bridgeTunnel(ctx, <-accepted, bridged) }()

	if _, err := io.WriteString(local, "local"); err != nil {
		t.Fatal(err)
	}
	request := make([]byte, 5)
	if _, err := io.ReadFull(service, request); err != nil || string(request) != "local" {
		t.Fatalf("service got %q, error = %v", request, err)
	}
	// The end of the input reaches the service, and it can still answer.
	if err := local.(*net.TCPConn).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-bridged.closed:
	case <-ctx.Done():
		t.Fatal("the service did not see the end of the input")
	}
	go func() {
		_, _ = io.WriteString(service, "guest")
		_ = service.Close()
	}()
	response, err := io.ReadAll(local)
	if err != nil || string(response) != "guest" {
		t.Fatalf("local got %q, error = %v", response, err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
