package kibotos

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestNormalizeBaseURL(t *testing.T) {
	for raw, want := range map[string]string{
		"": DefaultBaseURL, "https://x.dev": "https://x.dev/v1", "https://x.dev/": "https://x.dev/v1", "https://x.dev/v1/": "https://x.dev/v1",
		"http://localhost:8080/api?x=1#y": "http://localhost:8080/api/v1", "x.dev": "", "ftp://x.dev": "", "https://": "", "://": "",
	} {
		if got, err := NormalizeBaseURL(raw); got != want || (err != nil) != (want == "") {
			t.Errorf("NormalizeBaseURL(%q) = %q, %v", raw, got, err)
		}
	}
}

func TestNewClientFromEnv(t *testing.T) {
	t.Setenv("KIBOTOS_API_KEY", " ")
	if _, err := NewClientFromEnv(); err == nil {
		t.Error("an empty key was accepted")
	}
	t.Setenv("KIBOTOS_API_KEY", "key")
	t.Setenv("KIBOTOS_API_URL", "https://env.dev")
	client, err := NewClientFromEnv()
	if err != nil || client.BaseURL() != "https://env.dev/v1" {
		t.Errorf("client %+v, %v", client, err)
	}
	if client, err = NewClientFromEnv(WithBaseURL("https://option.dev")); err != nil || client.BaseURL() != "https://option.dev/v1" {
		t.Errorf("client %+v, %v", client, err)
	}
}

// recorder answers requests in order; the last answer repeats.
type recorder struct {
	mu       sync.Mutex
	requests []*http.Request
	bodies   []string
	answers  []func(http.ResponseWriter)
}

func answer(status int, body string, header ...string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		for i := 0; i < len(header); i += 2 {
			w.Header().Set(header[i], header[i+1])
		}
		w.WriteHeader(status)
		io.WriteString(w, body)
	}
}

func newRecorder(t *testing.T, answers []func(http.ResponseWriter), opts ...ClientOption) (*recorder, *Client) {
	r := &recorder{answers: answers}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		reply := r.answers[min(len(r.requests), len(r.answers)-1)]
		r.requests, r.bodies = append(r.requests, req), append(r.bodies, string(body))
		r.mu.Unlock()
		reply(w)
	}))
	t.Cleanup(server.Close)
	client, err := NewClient("key", append([]ClientOption{WithBaseURL(server.URL), WithRetryBackoff(time.Millisecond, 2*time.Millisecond)}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return r, client
}

func TestRetries(t *testing.T) {
	volume := `{"id":"vol_1","status":"available"}`
	broken := func(http.ResponseWriter) { panic(http.ErrAbortHandler) }
	for name, tt := range map[string]struct {
		answers  []func(http.ResponseWriter)
		requests int
		ok       bool
	}{
		"success":                 {[]func(http.ResponseWriter){answer(201, volume)}, 1, true},
		"broken connections":      {[]func(http.ResponseWriter){broken, broken, answer(201, volume)}, 3, true},
		"unavailable":             {[]func(http.ResponseWriter){answer(503, ""), answer(201, volume)}, 2, true},
		"a proxy":                 {[]func(http.ResponseWriter){answer(502, "<html>"), answer(201, volume)}, 2, true},
		"for ever":                {[]func(http.ResponseWriter){answer(500, "")}, 4, false},
		"not implemented":         {[]func(http.ResponseWriter){answer(501, "")}, 1, false},
		"disk full":               {[]func(http.ResponseWriter){answer(507, "")}, 1, false},
		"invalid":                 {[]func(http.ResponseWriter){answer(400, `{"error":{"code":"invalid_argument","message":"no"}}`)}, 1, false},
		"the server says no":      {[]func(http.ResponseWriter){answer(503, `{"error":{"code":"unavailable","message":"no","retryable":false}}`)}, 1, false},
		"the server says yes":     {[]func(http.ResponseWriter){answer(409, `{"error":{"code":"conflict","message":"no","retryable":true}}`), answer(201, volume)}, 2, true},
		"an image does not exist": {[]func(http.ResponseWriter){answer(409, `{"error":{"code":"template_unavailable","message":"no","retryable":true}}`)}, 1, false},
	} {
		t.Run(name, func(t *testing.T) {
			r, client := newRecorder(t, tt.answers)
			_, err := client.Volumes.Create(t.Context(), CreateVolumeRequest{SizeGib: 1})
			if (err == nil) != tt.ok || len(r.requests) != tt.requests {
				t.Errorf("%d requests, %v", len(r.requests), err)
			}
			for i, req := range r.requests {
				if key := req.Header.Get("Idempotency-Key"); key == "" || key != r.requests[0].Header.Get("Idempotency-Key") || r.bodies[i] != `{"size_gib":1}` {
					t.Errorf("request %d has the key %q and the body %s", i, key, r.bodies[i])
				}
			}
		})
	}
}

func TestRetryAfter(t *testing.T) {
	now := time.Now()
	for header, want := range map[string]time.Duration{
		"2": 2 * time.Second, "0.5": 500 * time.Millisecond, "-1": 0, "": -1, "soon": -1,
		now.Add(time.Hour).UTC().Format(http.TimeFormat): time.Hour, now.Add(-time.Hour).UTC().Format(http.TimeFormat): 0,
	} {
		if got := parseRetryAfter(header, now); got < want-time.Second || got > want+time.Second || (got < 0) != (want < 0) {
			t.Errorf("parseRetryAfter(%q) = %v, want %v", header, got, want)
		}
	}
	for _, status := range []int{429, 503} {
		r, client := newRecorder(t, []func(http.ResponseWriter){answer(status, "", "Retry-After", "0.2"), answer(200, `{}`)})
		started := time.Now()
		if _, err := client.Volumes.Get(t.Context(), "vol_1"); err != nil || len(r.requests) != 2 || time.Since(started) < 200*time.Millisecond {
			t.Errorf("%d: %d requests after %v, %v", status, len(r.requests), time.Since(started), err)
		}
	}
}

// busyOnce answers the first request for a path instead of the workspace.
type busyOnce struct {
	next http.RoundTripper
	path string
	done atomic.Bool
}

func (b *busyOnce) RoundTrip(req *http.Request) (*http.Response, error) {
	if !strings.HasSuffix(req.URL.Path, b.path) || b.done.Swap(true) {
		return b.next.RoundTrip(req)
	}
	header := http.Header{"Retry-After": {"0.2"}}
	return &http.Response{StatusCode: 503, Header: header, Body: io.NopCloser(strings.NewReader("busy")), Request: req}, nil
}

func TestRetryAfterOfAWorkspace(t *testing.T) {
	f := newFake(t)
	files := newFakeFiles(f)
	files.files["/a"] = []byte("a")
	close(files.events)
	f.add("exec-1", newFakeProcess().exit(0))
	for path, call := range map[string]func(*Workspace) error{
		"/Stat":     func(ws *Workspace) error { _, err := ws.Files.Stat(t.Context(), "/dir"); return err },
		"/v1/files": func(ws *Workspace) error { _, err := ws.Files.ReadFile(t.Context(), "/a"); return err },
		"/WatchDir": func(ws *Workspace) error {
			for range ws.Files.Watch(t.Context(), "/dir") {
			}
			return nil
		},
		"/Attach": func(ws *Workspace) error { _, err := ws.Attach(t.Context(), "exec-1", nil); return err },
	} {
		transport := &busyOnce{next: f.server.Client().Transport, path: path}
		client, err := NewClient("key", WithBaseURL(f.server.URL), WithHTTPClient(&http.Client{Transport: transport}), WithRetryBackoff(time.Millisecond, 2*time.Millisecond))
		if err != nil {
			t.Fatal(err)
		}
		started := time.Now()
		if err := call(client.Workspaces.Ref("ws_1")); err != nil || !transport.done.Load() || time.Since(started) < 200*time.Millisecond {
			t.Errorf("%s: %v after %v", path, err, time.Since(started))
		}
	}
}

func TestHeaders(t *testing.T) {
	r, client := newRecorder(t, []func(http.ResponseWriter){answer(200, `{}`)},
		WithOrganization("org_1"), WithDefaultHeader("X-A", "default"), WithDefaultHeader("X-B", "default"), WithUserAgent("app/1"))
	if _, err := client.Volumes.Get(t.Context(), "vol 1/2", WithHeader("X-B", "call")); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Volumes.Delete(t.Context(), "vol_1", WithIdempotencyKey("mine")); err != nil {
		t.Fatal(err)
	}
	get, remove := r.requests[0], r.requests[1]
	for key, want := range map[string]string{
		"Authorization": "Bearer key", "X-Kibotos-Organization": "org_1", "X-A": "default", "X-B": "call", "Idempotency-Key": "",
	} {
		if got := get.Header.Get(key); got != want {
			t.Errorf("%s: %q, want %q", key, got, want)
		}
	}
	if !strings.Contains(get.UserAgent(), "app/1") || get.URL.EscapedPath() != "/v1/volumes/vol%201%2F2" {
		t.Errorf("%s from %s", get.URL.EscapedPath(), get.UserAgent())
	}
	if remove.Header.Get("Idempotency-Key") != "mine" {
		t.Error("the key of the caller was not used")
	}
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	r, client := newRecorder(t, []func(http.ResponseWriter){answer(307, "", "Location", "/elsewhere")})
	if _, err := client.Volumes.Get(t.Context(), "vol_1"); err == nil || len(r.requests) != 1 {
		t.Errorf("%d requests, %v", len(r.requests), err)
	}
}

func TestAPIError(t *testing.T) {
	_, client := newRecorder(t, []func(http.ResponseWriter){answer(404,
		`{"error":{"code":"volume_not_found","message":"no such volume","status":404,"request_id":"req_1","retryable":false,"details":{"x":1}}}`)})
	_, err := client.Volumes.Get(t.Context(), "vol_1")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "volume_not_found" || apiErr.RequestID != "req_1" || apiErr.Details["x"] != 1.0 {
		t.Fatalf("error %+v", err)
	}
	if !IsNotFound(err) || !errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrExist) || IsRetryable(err) || IsConnectionError(err) {
		t.Errorf("%v is not recognized", err)
	}
	if text := err.Error(); !strings.Contains(text, "volume_not_found") || !strings.Contains(text, "no such volume") || !strings.Contains(text, "req_1") {
		t.Errorf("the text is %s", text)
	}
	if _, err := client.Volumes.Get(t.Context(), ""); err == nil || errors.As(err, &apiErr) && apiErr.Status == 404 {
		t.Errorf("an empty ID: %v", err)
	}
}

// A zero timeout is easily a forgotten value, so it is refused, and turning the
// expiration off is written explicitly.
func TestTimeouts(t *testing.T) {
	r, client := newRecorder(t, []func(http.ResponseWriter){answer(200, `{"id":"ws_1","status":"available"}`)})
	ws := client.Workspaces.Ref("ws_1")
	for _, invalid := range []Timeout{{}, {Action: TimeoutActionStop}, {Seconds: -5}} {
		if err := ws.SetTimeout(t.Context(), invalid); err == nil {
			t.Errorf("SetTimeout(%+v) was accepted", invalid)
		}
	}
	if _, err := client.Workspaces.Create(t.Context(), CreateWorkspaceRequest{Timeout: Timeout{Action: TimeoutActionStop}}); err == nil {
		t.Error("Create accepted a timeout without seconds")
	}
	if len(r.requests) != 0 {
		t.Fatalf("%d requests with invalid timeouts", len(r.requests))
	}
	for _, call := range []func() error{
		func() error { return ws.SetTimeout(t.Context(), Timeout{Seconds: NoTimeout}) },
		func() error {
			return ws.Start(t.Context(), WithoutWait(), WithStartTimeout(Timeout{Seconds: NoTimeout}))
		},
		func() error {
			_, err := client.Workspaces.Create(t.Context(), CreateWorkspaceRequest{Timeout: Timeout{Seconds: NoTimeout}}, WithoutWait())
			return err
		},
	} {
		if err := call(); err != nil {
			t.Error(err)
		}
	}
	for i, body := range r.bodies {
		var sent struct {
			Seconds *int
			Timeout struct{ Seconds *int }
		}
		if err := json.Unmarshal([]byte(body), &sent); err != nil {
			t.Fatal(err)
		}
		if i > 0 {
			sent.Seconds = sent.Timeout.Seconds
		}
		if sent.Seconds == nil || *sent.Seconds != 0 {
			t.Errorf("request %d turns the expiration off with %s", i, body)
		}
	}
}

func TestNullable(t *testing.T) {
	for want, req := range map[string]UpdateWorkspaceRequest{
		`{}`:                               {},
		`{"name":null}`:                    {Name: Null[string]()},
		`{"name":""}`:                      {Name: Some("")},
		`{"name":"x","labels":{"a":null}}`: {Name: Some("x"), Labels: map[string]*string{"a": nil}},
	} {
		if got, err := json.Marshal(req); err != nil || string(got) != want {
			t.Errorf("%+v is %s, %v; want %s", req, got, err, want)
		}
	}
}

func TestLabelFilter(t *testing.T) {
	r, client := newRecorder(t, []func(http.ResponseWriter){answer(200, `{"data":[],"next_page_token":null}`)})
	_, err := client.Workspaces.List(t.Context(), ListWorkspacesRequest{Labels: map[string]string{"a b": "c&d"}, Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	if query := r.requests[0].URL.Query(); query.Get("label.a b") != "c&d" || query.Get("limit") != "5" || !slices.Equal([]string{}, query["status"]) && query["status"] != nil {
		t.Errorf("query %v", query)
	}
}

func TestClientDo(t *testing.T) {
	reply := func(status int, body any) func(http.ResponseWriter) {
		return func(w http.ResponseWriter) { writeJSON(w, status, body) }
	}
	r, client := newRecorder(t, []func(http.ResponseWriter){
		func(w http.ResponseWriter) { w.WriteHeader(503) },
		reply(200, map[string]string{"id": "vol_1", "future": "yes"}),
		func(w http.ResponseWriter) { w.WriteHeader(204) },
		func(w http.ResponseWriter) { writeError(w, 404, "volume_not_found", "no such volume") },
	})
	var answer struct{ ID, Future string }
	err := client.Do(t.Context(), "POST", "/v1/volumes?future=1", map[string]any{"size_gib": 1}, &answer, WithIdempotencyKey("mine"))
	if err != nil || answer.ID != "vol_1" || answer.Future != "yes" {
		t.Errorf("answer %+v, %v", answer, err)
	}
	for i, req := range r.requests {
		if req.Method != "POST" || req.URL.String() != "/v1/volumes?future=1" || r.bodies[i] != `{"size_gib":1}` ||
			req.Header.Get("Content-Type") != "application/json" || req.Header.Get("Authorization") != "Bearer key" || req.Header.Get("Idempotency-Key") != "mine" {
			t.Errorf("request %d: %s %s %q %v", i, req.Method, req.URL, r.bodies[i], req.Header)
		}
	}
	if err := client.Do(t.Context(), "DELETE", "/v1/volumes/vol_1", nil, &answer); err != nil || r.bodies[2] != "" || r.requests[2].Header.Get("Content-Type") != "" {
		t.Errorf("Do without a body: %v", err)
	}
	if err := client.Do(t.Context(), "GET", "/v1/volumes/vol_1", nil, &answer); !IsNotFound(err) || !HasCode(err, "volume_not_found") {
		t.Errorf("error is %v", err)
	}
	for _, path := range []string{"volumes", "/volumes", "https://example.com/v1/volumes", "//example.com/v1/", ""} {
		if err := client.Do(t.Context(), "GET", path, nil, nil); err == nil || !strings.Contains(err.Error(), "must begin with /v1/") {
			t.Errorf("%q: %v", path, err)
		}
	}
	if err := client.Do(t.Context(), "POST", "/v1/x", func() {}, nil); err == nil {
		t.Error("a body that is not JSON is no error")
	}
	if len(r.requests) != 4 {
		t.Errorf("%d requests, want 4", len(r.requests))
	}
}
