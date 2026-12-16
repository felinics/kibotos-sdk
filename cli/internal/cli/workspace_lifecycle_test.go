package cli

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"

	"github.com/felinics/kibotos-sdk/cli/internal/testhttp"
)

func failedTestWorkspace(retryable bool) map[string]any {
	return map[string]any{
		"workspace": map[string]any{
			"id": "wks_test", "zone": "global-1", "status": "failed",
			"template":  map[string]any{"id": "kibotos-minimal", "revision": "r1"},
			"resources": map[string]any{"vcpus": 2, "memory_mib": 2048, "disk_mib": 0},
			"failure":   map[string]any{"code": "resource_exhausted", "message": "No capacity left in zone global-1", "retryable": retryable},
		},
	}
}

func TestWorkspaceCreateFailureGuidance(t *testing.T) {
	t.Parallel()
	for _, retryable := range []bool{true, false} {
		srv := testhttp.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodPost && r.URL.Path == "/v1/workspaces":
				writeJSON(w, http.StatusAccepted, kibotos.Workspace{ID: "wks_test", Zone: "global-1", Status: kibotos.WorkspaceStatusCreating})
			case r.Method == http.MethodGet && r.URL.Path == "/v1/workspaces/wks_test/wait":
				writeAPIErrorDetails(w, http.StatusConflict, "unexpected_status", "workspace entered failed", false, failedTestWorkspace(retryable))
			default:
				http.NotFound(w, r)
			}
		}))
		h := newTestHarness(t, srv.Client())
		h.env["KIBOTOS_API_KEY"] = "kb_test_create_guidance_1"
		h.env["KIBOTOS_API_URL"] = srv.URL

		code, stdout, stderr := h.run("ws", "create", "--template", "kibotos-minimal", "--zone", "global-1", "--no-input")
		if code != ExitError || stdout != "" {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		hint := errLines(stderr)["Hint:"]
		if !strings.Contains(stderr, "Workspace wks_test failed:") || !strings.Contains(hint, "kibo ws delete wks_test") {
			t.Fatalf("retryable=%v stderr=%q", retryable, stderr)
		}
		if got := strings.Contains(hint, "kibo ws start wks_test"); got != retryable {
			t.Fatalf("retryable=%v hint=%q", retryable, hint)
		}
		if !retryable {
			srv.Close()
			continue
		}

		code, stdout, stderr = h.run("ws", "create", "--template", "kibotos-minimal", "--zone", "global-1", "--json")
		var env struct {
			Error struct {
				Resource struct {
					ID string `json:"id"`
				} `json:"resource"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(jsonPart(stderr)), &env); err != nil || code != ExitError || env.Error.Resource.ID != "wks_test" {
			t.Fatalf("json code=%d err=%v stderr=%q", code, err, stderr)
		}

		code, stdout, stderr = h.run("ws", "create", "--template", "kibotos-minimal", "--zone", "global-1", "-q")
		if code != ExitError || stdout != "wks_test\n" {
			t.Fatalf("quiet code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		srv.Close()
	}
}

func TestWorkspaceWaitDefaults(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var queries []string
	srv := testhttp.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/v1/workspaces/wks_test/wait" {
			mu.Lock()
			queries = append(queries, r.URL.RawQuery)
			mu.Unlock()
			writeJSON(w, http.StatusOK, kibotos.Workspace{ID: "wks_test", Zone: "global-1", Status: kibotos.WorkspaceStatusAvailable})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	h := newTestHarness(t, srv.Client())
	h.env["KIBOTOS_API_KEY"] = "kb_test_wait_defaults_123"
	h.env["KIBOTOS_API_URL"] = srv.URL

	cases := []struct {
		args []string
		want string
	}{
		{[]string{"ws", "wait", "wks_test", "--no-input", "--json"}, "status=available&timeout=60"},
		{[]string{"ws", "wait", "wks_test", "--no-input", "--json", "--wait-timeout", "4s"}, "status=available&timeout=4"},
		{[]string{"ws", "wait", "wks_test", "--no-input", "--json", "--status", "stopped"}, "status=stopped&timeout=60"},
	}
	for _, tc := range cases {
		mu.Lock()
		queries = nil
		mu.Unlock()
		code, _, stderr := h.run(tc.args...)
		mu.Lock()
		got := strings.Join(queries, "|")
		mu.Unlock()
		if code != ExitOK || got != tc.want {
			t.Fatalf("%v: code=%d query=%q want %q stderr=%q", tc.args, code, got, tc.want, stderr)
		}
	}
}

func TestWorkspaceWaitExplicitFailed(t *testing.T) {
	t.Parallel()
	srv := testhttp.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/workspaces/wks_test/wait" {
			writeJSON(w, http.StatusOK, kibotos.Workspace{ID: "wks_test", Zone: "global-1", Status: kibotos.WorkspaceStatusFailed,
				Failure: &kibotos.FailureInfo{Code: "resource_exhausted", Message: "No capacity", Retryable: true}})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	h := newTestHarness(t, srv.Client())
	h.env["KIBOTOS_API_KEY"] = "kb_test_explicit_failed_1"
	h.env["KIBOTOS_API_URL"] = srv.URL

	code, _, stderr := h.run("ws", "wait", "wks_test", "--status", "available,failed")
	want := "Warning: workspace wks_test failed: No capacity (resource_exhausted). Zone global-1 is out of capacity. Retry with `kibo ws start wks_test` later, recreate it in another zone (see `kibo zone list`), or delete it with `kibo ws delete wks_test`.\n"
	if code != ExitOK || !strings.Contains(stderr, want) {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
	// Non-TTY stderr has no spinner glyphs; the start line is the only progress output.
	if !strings.Contains(stderr, "Waiting for workspace wks_test to reach available or failed...") {
		t.Fatalf("stderr = %q", stderr)
	}
}

func TestVolumeWaitExplicitFailed(t *testing.T) {
	t.Parallel()
	srv := testhttp.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/volumes/vol_x/wait" {
			writeJSON(w, http.StatusOK, kibotos.Volume{ID: "vol_x", Zone: "global-1", Status: kibotos.VolumeStatusFailed,
				Failure: &kibotos.FailureInfo{Code: "storage_error", Message: "Pool unavailable", Retryable: true}})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	h := newTestHarness(t, srv.Client())
	h.env["KIBOTOS_API_KEY"] = "kb_test_vol_explicit_failed"
	h.env["KIBOTOS_API_URL"] = srv.URL

	code, _, stderr := h.run("vol", "wait", "vol_x", "--status", "available,failed")
	want := "Warning: volume vol_x failed: Pool unavailable (storage_error). Inspect it with `kibo volume get vol_x`, or delete it with `kibo volume delete vol_x`.\n"
	if code != ExitOK || !strings.Contains(stderr, want) || strings.Contains(stderr, "` vol_x`") {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
	if !strings.Contains(stderr, "Waiting for volume vol_x to reach available or failed...") {
		t.Fatalf("stderr = %q", stderr)
	}
}

type failTransport struct{ t *testing.T }

func (f failTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	f.t.Errorf("unexpected request %s %s", r.Method, r.URL)
	return nil, errors.New("no requests allowed")
}

func TestWaitValidationBeforeAuth(t *testing.T) {
	t.Parallel()
	h := newTestHarness(t, &http.Client{Transport: failTransport{t}})
	cases := [][]string{
		{"wait", "x_1", "--status", ","},
		{"wait", "x_1", "--status", "ready"},
		{"wait", "x_1", "--timeout", "10"},
		{"wait", "x_1", "--wait-timeout", "0"},
	}
	for _, kind := range []struct{ cmd, id string }{{"ws", "wks_x"}, {"vol", "vol_x"}} {
		for _, c := range cases {
			args := append([]string{kind.cmd}, c...)
			args[2] = kind.id
			code, stdout, stderr := h.run(args...)
			if code != ExitUsage || stdout != "" {
				t.Fatalf("%v: code=%d stdout=%q stderr=%q", args, code, stdout, stderr)
			}
		}
	}
}
