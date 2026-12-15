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

const (
	lifecycleBase    = "/v1/workspaces/wks_123"
	lifecycleDev     = `{"id":"wks_123","name":"dev","status":"available","zone":"global-1"}`
	lifecycleDevOne  = `{"id":"wks_123","name":"dev","status":"available","zone":"global-1","volumes":[{"id":"vol_1","mount_path":"/data","delete_with_workspace":true},{"id":"vol_keep","mount_path":"/keep","delete_with_workspace":false}]}`
	lifecycleDevTwo  = `{"id":"wks_123","name":"dev","status":"available","zone":"global-1","volumes":[{"id":"vol_1","mount_path":"/data","delete_with_workspace":true},{"id":"vol_2","mount_path":"/more","delete_with_workspace":true}]}`
	lifecycleDeleted = `{"id":"wks_123","name":"dev","status":"deleting","zone":"global-1"}`
)

func TestWorkspaceStartPicksStoppedOrFailed(t *testing.T) {
	list := `{"data":[` +
		`{"id":"wks_up","name":"up","status":"available","zone":"global-1"},` +
		`{"id":"wks_stopped","name":"off","status":"stopped","zone":"global-1"},` +
		`{"id":"wks_failed","name":"bad","status":"failed","zone":"global-1"}]}`
	h := wave3Harness(t,
		expectedRequest{"GET", "/v1/workspaces", "", list},
		expectedRequest{"POST", "/v1/workspaces/wks_failed/start", "", `{"id":"wks_failed","status":"starting"}`},
	)
	_, stderr := guidedResult(t, h, "2\n", ExitOK, "ws", "start", "--no-wait")
	requireText(t, stderr, "Select a stopped or failed workspace to start:", "off (wks_stopped)", "bad (wks_failed)")
	rejectText(t, stderr, "wks_up")

	empty := wave3Harness(t, expectedRequest{"GET", "/v1/workspaces", "", `{"data":[{"id":"wks_up","status":"available","zone":"global-1"}]}`})
	_, stderr = guidedResult(t, empty, "", ExitError, "ws", "start")
	requireText(t, stderr, "no stopped or failed workspaces found to start")
}

func TestWorkspaceRestartStoppedStartsDirectly(t *testing.T) {
	for _, status := range []string{"stopped", "failed"} {
		body := `{"id":"wks_123","name":"dev","status":"` + status + `","zone":"global-1"}`
		h := wave3Harness(t,
			expectedRequest{"GET", lifecycleBase, "", body},
			expectedRequest{"POST", lifecycleBase + "/start", "", `{"id":"wks_123","status":"starting"}`},
		)
		_, stderr := guidedResult(t, h, "", ExitOK, "ws", "restart", "wks_123", "--force", "--no-wait")
		requireText(t, stderr, "Workspace dev (wks_123) is "+status+"; starting it.")
		rejectText(t, stderr, "Force power-off", "[y/N]")
	}
}

func TestWorkspaceRestartByNameStartsStopped(t *testing.T) {
	h := wave3Harness(t,
		expectedRequest{"GET", "/v1/workspaces", "", `{"data":[{"id":"wks_123","name":"dev","status":"stopped","zone":"global-1"}]}`},
		expectedRequest{"POST", lifecycleBase + "/start", "", `{"id":"wks_123","status":"starting"}`},
	)
	_, stderr := guidedResult(t, h, "", ExitOK, "ws", "restart", "dev", "--no-wait")
	requireText(t, stderr, "Workspace dev (wks_123) is stopped; starting it.")
	rejectText(t, stderr, "no available workspaces")
}

func TestWorkspaceDeleteConfirmation(t *testing.T) {
	cases := []struct{ name, body, question string }{
		{"no volumes", lifecycleDev, "Delete workspace dev (wks_123)? [y/N]:"},
		{"one volume", lifecycleDevOne, "Delete workspace dev (wks_123) and volume vol_1 (/data)? The volume is set to delete with the workspace. [y/N]:"},
		{"two volumes", lifecycleDevTwo, "Delete workspace dev (wks_123) and 2 volumes set to delete with it (vol_1, vol_2)? [y/N]:"},
	}
	for _, tc := range cases {
		t.Run(tc.name+" cancelled", func(t *testing.T) {
			h := wave3Harness(t, expectedRequest{"GET", lifecycleBase, "", tc.body})
			_, stderr := guidedResult(t, h, "\n", ExitError, "ws", "delete", "wks_123")
			requireText(t, stderr, tc.question, "operation cancelled")
		})
	}
	t.Run("legacy single volume", func(t *testing.T) {
		body := `{"id":"wks_123","name":"dev","status":"available","zone":"global-1","volume":{"id":"vol_1","mount_path":"/data","delete_with_workspace":true}}`
		h := wave3Harness(t, expectedRequest{"GET", lifecycleBase, "", body})
		_, stderr := guidedResult(t, h, "\n", ExitError, "ws", "delete", "wks_123")
		requireText(t, stderr, "Delete workspace dev (wks_123) and volume vol_1 (/data)? The volume is set to delete with the workspace. [y/N]:")
	})
	t.Run("accepted", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", lifecycleBase, "", lifecycleDev},
			expectedRequest{"DELETE", lifecycleBase, "", lifecycleDeleted},
		)
		guidedResult(t, h, "y\n", ExitOK, "ws", "delete", "wks_123", "--no-wait")
	})
	t.Run("yes and non-interactive skip the lookup", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"DELETE", lifecycleBase, "", lifecycleDeleted})
		_, stderr := guidedResult(t, h, "", ExitOK, "ws", "delete", "wks_123", "-y", "--no-wait")
		rejectText(t, stderr, "[y/N]")
		h = wave3Harness(t, expectedRequest{"DELETE", lifecycleBase, "", lifecycleDeleted})
		expectSuccess(t, h, "ws", "delete", "wks_123", "--no-input", "--json", "--no-wait")
	})
	t.Run("picker hides deleting workspaces", func(t *testing.T) {
		list := `{"data":[{"id":"wks_gone","name":"gone","status":"deleting","zone":"global-1"},` + lifecycleDev + `]}`
		h := wave3Harness(t,
			expectedRequest{"GET", "/v1/workspaces", "", list},
			expectedRequest{"DELETE", lifecycleBase, "", lifecycleDeleted},
		)
		_, stderr := guidedResult(t, h, "1\ny\n", ExitOK, "ws", "delete", "--no-wait")
		requireText(t, stderr, "Select a workspace to delete:", "dev (wks_123)", "Delete workspace dev (wks_123)? [y/N]:")
		rejectText(t, stderr, "wks_gone")
	})
}

func TestWorkspaceForceStopPicker(t *testing.T) {
	list := `{"data":[` +
		`{"id":"wks_s","name":"stopped","status":"stopped","zone":"global-1"},` +
		`{"id":"wks_b","name":"busy","status":"stopping","zone":"global-1"},` +
		`{"id":"wks_f","name":"bad","status":"failed","zone":"global-1"}]}`
	h := wave3Harness(t,
		expectedRequest{"GET", "/v1/workspaces", "", list},
		expectedRequest{"POST", "/v1/workspaces/wks_b/stop", `{"force":true}`, `{"id":"wks_b","status":"stopping"}`},
	)
	_, stderr := guidedResult(t, h, "1\ny\n", ExitOK, "ws", "stop", "--force", "--no-wait")
	requireText(t, stderr, "Select a workspace to force stop:", "busy (wks_b)", "bad (wks_f)", "Force power-off workspace busy (wks_b) immediately?")
	rejectText(t, stderr, "wks_s")

	h = wave3Harness(t,
		expectedRequest{"GET", lifecycleBase, "", lifecycleDev},
		expectedRequest{"POST", lifecycleBase + "/stop", `{"force":true}`, `{"id":"wks_123","status":"stopping"}`},
	)
	_, stderr = guidedResult(t, h, "y\n", ExitOK, "ws", "stop", "wks_123", "--force", "--no-wait")
	requireText(t, stderr, "Force power-off workspace dev (wks_123) immediately?")
}

func TestWorkspaceResizeComparesCurrent(t *testing.T) {
	const root = "/v1/workspaces/wks_123"
	const stopped = `{"id":"wks_123","name":"dev","status":"stopped","zone":"global-1","resources":{"vcpus":2,"memory_mib":2048,"disk_mib":10240}}`
	t.Run("no changes sends only the GET", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", root, "", stopped})
		code, stdout, stderr := h.run("ws", "resize", "wks_123", "--vcpus", "2", "--memory", "2Gi", "--disk", "10Gi", "--no-input")
		if code != ExitOK {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		requireText(t, stderr, "No resource changes for dev (wks_123); nothing to apply.")
		requireText(t, stdout, "wks_123", "dev")
	})
	t.Run("disk shrink is rejected before any stop", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", root, "", strings.Replace(stopped, `"stopped"`, `"available"`, 1)})
		code, stdout, stderr := h.run("ws", "resize", "wks_123", "--disk", "5Gi", "--restart", "--no-input")
		if code != ExitUsage || stdout != "" {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		requireText(t, stderr, "--disk must be at least the current root disk size (10Gi)", "The root disk can only grow.")
	})
	t.Run("only changed fields are sent", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", root, "", stopped},
			expectedRequest{"PATCH", root, `{"resources":{"vcpus":4}}`, stopped},
		)
		expectSuccess(t, h, "ws", "resize", "wks_123", "--vcpus", "4", "--memory", "2048", "--disk", "10Gi", "--no-input", "--json")
	})
	t.Run("units are parsed to MiB", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", root, "", stopped},
			expectedRequest{"PATCH", root, `{"resources":{"memory_mib":4096}}`, stopped},
		)
		expectSuccess(t, h, "ws", "resize", "wks_123", "--memory", "4Gi", "--no-input", "--json")
	})
	t.Run("removed flags are rejected", func(t *testing.T) {
		h := wave3Harness(t)
		for _, flag := range []string{"--memory-mib", "--disk-mib"} {
			if code, _, _ := h.run("ws", "resize", "wks_123", flag, "4096", "--no-input"); code != ExitUsage {
				t.Fatalf("%s: code=%d", flag, code)
			}
		}
	})
}

func TestFormatMiB(t *testing.T) {
	for in, want := range map[int]string{2048: "2Gi", 1536: "1536Mi", 10240: "10Gi", 512: "512Mi"} {
		if got := formatMiB(in); got != want {
			t.Errorf("formatMiB(%d) = %q, want %q", in, got, want)
		}
	}
}
