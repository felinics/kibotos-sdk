package cli

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"

	"github.com/felinics/kibotos-sdk/cli/internal/auth"
	"github.com/felinics/kibotos-sdk/cli/internal/prompt"
	"github.com/felinics/kibotos-sdk/cli/internal/testhttp"
)

func writeAPIErrorDetails(w http.ResponseWriter, status int, code, msg string, retryable bool, details map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Request-Id", "req_err_001")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{
			"code":       code,
			"message":    msg,
			"status":     status,
			"request_id": "req_err_001",
			"retryable":  retryable,
			"details":    details,
		},
	})
}

func failedWorkspaceDetails() map[string]any {
	return map[string]any{
		"workspace": map[string]any{
			"id":       "wks_1",
			"zone":     "global-1",
			"status":   "failed",
			"template": map[string]any{"id": "kibotos-minimal", "revision": "r1"},
			"resources": map[string]any{
				"vcpus": 4, "memory_mib": 4096, "disk_mib": 0,
			},
			"failure": map[string]any{
				"code":      "resource_exhausted",
				"message":   "No capacity left in zone global-1",
				"retryable": true,
			},
		},
	}
}

// jsonPart drops spinner lines printed before the JSON error envelope.
func jsonPart(stderr string) string {
	if i := strings.Index(stderr, "{"); i >= 0 {
		return stderr[i:]
	}
	return stderr
}

func errLines(stderr string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(stderr, "\n") {
		for _, label := range []string{"Error:", "Details:", "Request ID:", "Hint:", "Usage:"} {
			if strings.HasPrefix(line, label+" ") {
				out[label] = strings.TrimPrefix(line, label+" ")
			}
		}
	}
	return out
}

func TestUnexpectedStatusHumanSummary(t *testing.T) {
	t.Parallel()
	srv := testhttp.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/workspaces/wks_1/wait":
			writeAPIErrorDetails(w, http.StatusConflict, "unexpected_status", unexpectedStatusMessage, false, failedWorkspaceDetails())
		case r.Method == http.MethodPost && r.URL.Path == "/v1/workspaces":
			writeJSON(w, http.StatusAccepted, kibotos.WorkspaceData{ID: "wks_1", Zone: "global-1", Status: kibotos.WorkspaceStatusCreating})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	h := newTestHarness(t, srv.Client())
	h.env["KIBOTOS_API_KEY"] = "kb_test_human_summary_1234"
	h.env["KIBOTOS_API_URL"] = srv.URL

	code, stdout, stderr := h.run("workspace", "wait", "wks_1", "--status", "available")
	if code != ExitError || stdout != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	l := errLines(stderr)
	wantErr := "Workspace wks_1 failed: No capacity left in zone global-1"
	wantDetails := "status=failed; failure=resource_exhausted (retryable); zone=global-1; template=kibotos-minimal; 4 vCPU / 4096 MiB"
	wantHint := "Zone global-1 is out of capacity. Retry with `kibo ws start wks_1` later, recreate it in another zone (see `kibo zone list`), or delete it with `kibo ws delete wks_1`."
	if l["Error:"] != wantErr || l["Details:"] != wantDetails || l["Request ID:"] != "req_err_001" || l["Hint:"] != wantHint {
		t.Fatalf("stderr = %q", stderr)
	}
	if strings.Contains(l["Details:"], "{") {
		t.Fatalf("details has raw JSON: %q", l["Details:"])
	}

	code, _, stderr = h.run("workspace", "create", "--template", "kibotos-minimal", "--zone", "global-1")
	if code != ExitError {
		t.Fatalf("create code=%d stderr=%q", code, stderr)
	}
	wantHint = "Zone global-1 is out of capacity. Retry with `kibo ws start wks_1` later, create it in another zone with `--zone` (see `kibo zone list`), or delete it with `kibo ws delete wks_1`."
	if got := errLines(stderr)["Hint:"]; got != wantHint {
		t.Fatalf("create hint = %q\nstderr=%q", got, stderr)
	}

	code, stdout, stderr = h.run("workspace", "wait", "wks_1", "--status", "available", "--json")
	if code != ExitError || stdout != "" {
		t.Fatalf("json code=%d stdout=%q", code, stdout)
	}
	var env struct {
		Error struct {
			Code     string `json:"code"`
			Message  string `json:"message"`
			Hint     string `json:"hint"`
			Resource struct {
				Kind    string `json:"kind"`
				Failure struct {
					Code string `json:"code"`
				} `json:"failure"`
			} `json:"resource"`
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(jsonPart(stderr)), &env); err != nil {
		t.Fatalf("json: %v: %q", err, stderr)
	}
	e := env.Error
	if e.Code != "unexpected_status" || e.Resource.Kind != "workspace" || e.Resource.Failure.Code != "resource_exhausted" || e.Hint == "" || e.Details["workspace"] == nil {
		t.Fatalf("envelope = %+v", e)
	}
	// JSON keeps the API's message; the summary is only for the human Error line.
	if e.Message != unexpectedStatusMessage {
		t.Fatalf("json message = %q, want the API message", e.Message)
	}
}

const unexpectedStatusMessage = "The Kibotos workspace reached an unexpected terminal state."

// hangingWaitClient returns a client whose per-request header timeout stands in
// for the SDK's wait limit (chunk + 15s grace), so a hung wait ends in ~1s.
func hangingWaitClient(srv *testhttp.Server) *http.Client {
	hc := srv.Client()
	hc.Transport.(*http.Transport).ResponseHeaderTimeout = 1200 * time.Millisecond
	return hc
}

func TestWaitTimeoutHint(t *testing.T) {
	t.Parallel()
	var waits atomic.Int32
	srv := testhttp.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/workspaces/wks_3/start":
			writeJSON(w, http.StatusAccepted, kibotos.WorkspaceData{ID: "wks_3", Zone: "global-1", Status: kibotos.WorkspaceStatusStarting})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/workspaces/wks_3":
			writeJSON(w, http.StatusOK, kibotos.WorkspaceData{ID: "wks_3", Zone: "global-1", Status: kibotos.WorkspaceStatusStopped})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/workspaces/wks_3/wait":
			waits.Add(1)
			<-r.Context().Done() // the server never answers
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	h := newTestHarness(t, hangingWaitClient(srv))
	h.env["KIBOTOS_API_KEY"] = "kb_test_wait_timeout_1234"
	h.env["KIBOTOS_API_URL"] = srv.URL

	start := time.Now()
	code, stdout, stderr := h.run("workspace", "start", "wks_3", "--wait-timeout", "1", "--json")
	if elapsed := time.Since(start); waits.Load() != 1 || elapsed > 3*time.Second {
		t.Fatalf("wait requests=%d elapsed=%v, want 1 request and no transport retries", waits.Load(), elapsed)
	}
	if code != ExitError || stdout != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	var env struct {
		Error struct {
			Code      string `json:"code"`
			Status    int    `json:"status"`
			Retryable bool   `json:"retryable"`
			Resource  struct {
				ID string `json:"id"`
			} `json:"resource"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(jsonPart(stderr)), &env); err != nil {
		t.Fatalf("json: %v: %q", err, stderr)
	}
	if env.Error.Code != "wait_timeout" || env.Error.Status != 408 || !env.Error.Retryable || env.Error.Resource.ID != "wks_3" {
		t.Fatalf("envelope = %+v\n%s", env.Error, stderr)
	}

	waits.Store(0)
	_, _, stderr = h.run("workspace", "start", "wks_3", "--wait-timeout", "1")
	l := errLines(stderr)
	if waits.Load() != 1 || l["Error:"] != "Timed out after 1s waiting for workspace wks_3 to reach available." {
		t.Fatalf("wait requests=%d stderr = %q", waits.Load(), stderr)
	}
	wantHint := "Kibotos is still working on it. Keep waiting with `kibo workspace wait wks_3 --status available --wait-timeout 10m`, or re-run with a longer `--wait-timeout`."
	if l["Hint:"] != wantHint {
		t.Fatalf("hint = %q", l["Hint:"])
	}
}

func TestWaitTimeoutRendering(t *testing.T) {
	t.Parallel()
	cases := []struct {
		timeout time.Duration
		want    string
		next    string
	}{
		{300 * time.Second, "5m", "10m"},
		{90 * time.Second, "1m30s", "10m"},
		{45 * time.Second, "45s", "10m"},
		{3600 * time.Second, "1h", "2h"},
		{time.Second, "1s", "10m"},
	}
	for _, tc := range cases {
		err := &kibotos.WaitTimeoutError{Kind: kibotos.ResourceKindWorkspace, ID: "wks_1", Statuses: []string{"available", "stopped"}, Timeout: tc.timeout}
		code, d := classifyError(err, hintContext{})
		wantMsg := "Timed out after " + tc.want + " waiting for workspace wks_1 to reach available or stopped."
		if code != ExitError || d.Code != "wait_timeout" || !d.Retryable || d.Message != wantMsg {
			t.Fatalf("%v: %d %+v", tc.timeout, code, d)
		}
		if !strings.Contains(d.Hint, "--status available,stopped --wait-timeout "+tc.next+"`") {
			t.Fatalf("%v hint = %q", tc.timeout, d.Hint)
		}
	}
}

func TestWaitTimeoutEnvelopeKeepsLast408(t *testing.T) {
	t.Parallel()
	last := &kibotos.APIError{Status: 408, Code: "wait_timeout", Message: "still starting", RequestID: "req_408",
		Details: map[string]any{"workspace": map[string]any{"id": "wks_1", "status": "starting"}}}
	err := &kibotos.WaitTimeoutError{Kind: kibotos.ResourceKindWorkspace, ID: "wks_1", Statuses: []string{"available"},
		LastStatus: "starting", Timeout: time.Minute, RequestID: "req_408", Err: last}
	_, d := classifyError(err, hintContext{})
	if d.Status != 408 || d.Details["workspace"] == nil || d.RequestID != "req_408" {
		t.Fatalf("envelope = %+v", d)
	}
	// A server hang has no 408 to copy details from, but keeps the status.
	_, d = classifyError(&kibotos.WaitTimeoutError{Kind: kibotos.ResourceKindWorkspace, ID: "wks_1", Statuses: []string{"available"}, Timeout: time.Minute}, hintContext{})
	if d.Status != 408 || d.Details != nil {
		t.Fatalf("hang envelope = %+v", d)
	}
}

func TestWaitTimeoutStableStatusHint(t *testing.T) {
	t.Parallel()
	root := NewRootCommand(Options{})
	find := func(path ...string) *cobra.Command {
		cmd, _, err := root.Find(path)
		if err != nil {
			t.Fatalf("find %v: %v", path, err)
		}
		return cmd
	}
	ws := func(last string, targets ...string) *kibotos.WaitTimeoutError {
		return &kibotos.WaitTimeoutError{Kind: kibotos.ResourceKindWorkspace, ID: "wks_1", Statuses: targets, LastStatus: last, Timeout: time.Minute}
	}
	vol := func(last, workspace string, targets ...string) *kibotos.WaitTimeoutError {
		e := &kibotos.WaitTimeoutError{Kind: kibotos.ResourceKindVolume, ID: "vol_1", Statuses: targets, LastStatus: last, Timeout: time.Minute}
		if workspace != "" {
			e.Resource = &kibotos.ResourceSnapshot{Kind: kibotos.ResourceKindVolume, ID: "vol_1", Status: last, Volume: &kibotos.Volume{ID: "vol_1", WorkspaceID: strPtr(workspace)}}
		}
		return e
	}
	cases := []struct {
		name string
		err  *kibotos.WaitTimeoutError
		cmd  *cobra.Command
		want string
	}{
		{"ws stopped to available", ws("stopped", "available"), find("workspace", "wait"),
			"Workspace wks_1 is stopped and will not reach available on its own. Start it with `kibo ws start wks_1`, or wait for another status with `--status`."},
		{"ws start stays stopped", ws("stopped", "available"), find("workspace", "start"),
			"Workspace wks_1 is stopped and will not reach available on its own. Start it with `kibo ws start wks_1`."},
		{"ws available to stopped", ws("available", "stopped"), find("workspace", "wait"),
			"Workspace wks_1 is available and will not reach stopped on its own. Stop it with `kibo ws stop wks_1`, or wait for another status with `--status`."},
		{"vol attached to available", vol("attached", "wks_7", "available"), find("volume", "wait"),
			"Volume vol_1 is attached and will not reach available on its own. Detach it with `kibo ws volume detach wks_7 vol_1`, or wait with `--status attached` instead."},
		{"vol attached unknown workspace", vol("attached", "", "available"), find("volume", "wait"),
			"Volume vol_1 is attached and will not reach available on its own. Detach it with `kibo ws volume detach <workspace> vol_1`, or wait with `--status attached` instead."},
		{"vol available to attached", vol("available", "", "attached"), find("volume", "wait"),
			"Volume vol_1 is available and will not reach attached on its own. Attach it with `kibo ws volume attach <workspace> vol_1`, or wait for another status with `--status`."},
		{"ws in progress keeps waiting", ws("starting", "available"), find("workspace", "wait"),
			"Kibotos is still working on it. Keep waiting with `kibo workspace wait wks_1 --status available --wait-timeout 10m`, or re-run with a longer `--wait-timeout`."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, d := classifyError(tc.err, hintContext{Cmd: tc.cmd})
			if d.Hint != tc.want {
				t.Fatalf("hint = %q\nwant   %q", d.Hint, tc.want)
			}
		})
	}
}

func TestCancelledError(t *testing.T) {
	t.Parallel()
	srv := testhttp.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/workspaces/wks_1/wait" {
			<-r.Context().Done()
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	h := newTestHarness(t, srv.Client())
	h.env["KIBOTOS_API_KEY"] = "kb_test_cancel_1234567"
	h.env["KIBOTOS_API_URL"] = srv.URL

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	var stdout, stderr strings.Builder
	code := Execute(ctx, []string{"workspace", "wait", "wks_1", "--status", "available", "--json"}, Options{
		Stdout: &stdout, Stderr: &stderr, Store: h.store,
		EnvLookup: func(k string) string { return h.env[k] }, HTTPClient: h.httpClient,
	})
	if code != ExitError || !strings.Contains(stderr.String(), `"code": "cancelled"`) {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "Check it with `kibo workspace get wks_1`.") {
		t.Fatalf("missing get hint: %q", stderr.String())
	}
}

func TestHintTable(t *testing.T) {
	t.Parallel()
	root := NewRootCommand(Options{})
	find := func(path ...string) hintContext {
		cmd, _, err := root.Find(path)
		if err != nil {
			t.Fatalf("find %v: %v", path, err)
		}
		return hintContext{Cmd: cmd}
	}
	api := func(code string, status int, retryable bool, details map[string]any) error {
		return &kibotos.APIError{Code: code, Status: status, Retryable: retryable, Details: details}
	}
	login := find("login")
	_ = root.PersistentFlags().Set("api-key", "kb_x")
	envCtx := hintContext{Cmd: find("workspace", "get").Cmd, AuthSource: "env:KIBOTOS_API_KEY"}
	flagCtx := hintContext{Cmd: find("workspace", "get").Cmd, AuthSource: "flag"}
	get := find("workspace", "get")
	volGet := find("volume", "get")
	zoneFlagCtx := find("volume", "create")
	if err := zoneFlagCtx.Cmd.Flags().Set("zone", "global-3"); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		err  error
		hc   hintContext
		want string
	}{
		{"rate_limited", api("rate_limited", 429, true, nil), get, "Kibotos is rate limiting requests. Wait a few seconds before retrying, and avoid running many kibo commands in parallel."},
		{"zone_draining", api("zone_draining", 409, false, map[string]any{"zone": "global-2"}), get, "Zone global-2 is not accepting new resources. Choose another zone with `--zone` (see `kibo zone list`)."},
		{"resource_exhausted", api("resource_exhausted", 409, false, nil), get, "The request exceeds a Kibotos resource limit. Request fewer resources, or delete workspaces and volumes you no longer need."},
		{"invalid_state restart", api("invalid_state", 409, false, map[string]any{"current_status": "available"}), find("workspace", "pack", "add"), "The workspace is running. Re-run with `--restart` to stop it, apply the change, and start it again."},
		{"invalid_state start", api("invalid_state", 409, false, map[string]any{"current_status": "stopped"}), find("desktop"), "The workspace is stopped. Re-run with `--start` to start it first."},
		{"invalid_state string start flag", api("invalid_state", 409, false, map[string]any{"current_status": "stopped"}), find("workspace", "metrics"), "The workspace is stopped. Check it with `kibo workspace get <id>` and retry once it allows this operation."},
		{"invalid_state other", api("invalid_state", 409, false, map[string]any{"current_status": "starting"}), get, "The workspace is starting. Check it with `kibo workspace get <id>` and retry once it allows this operation."},
		{"invalid_state volume", api("invalid_state", 409, false, map[string]any{"current_status": "resizing"}), volGet, "The volume is resizing. Check it with `kibo volume get <id>` and retry once it allows this operation."},
		{"in_progress workspace", api("operation_in_progress", 409, false, nil), get, "Another change is still running. Wait for it with `kibo workspace wait <id> --status available,stopped,failed`, then retry."},
		{"in_progress volume", api("operation_in_progress", 409, false, nil), volGet, "Another change is still running. Wait for it with `kibo volume wait <id> --status available,failed`, then retry."},
		{"resource_in_use", api("resource_in_use", 409, false, nil), get, "A workspace network policy still references this resource. Remove the reference first (see `kibo workspace network <workspace>`)."},
		{"workspace_not_found", api("workspace_not_found", 404, false, nil), get, "No workspace matches that ID or name. Run `kibo workspace list` to see available workspaces."},
		{"volume_not_found", api("volume_not_found", 404, false, nil), get, "No volume matches that ID or name. Run `kibo volume list` to see available volumes."},
		{"exposure_not_found", api("exposure_not_found", 404, false, nil), get, "No exposure matches that ID or name. Run `kibo exposure list <workspace>` to see available exposures."},
		{"template_not_found", api("template_not_found", 404, false, nil), get, "No template matches that ID or name. Run `kibo template list` to see available templates."},
		{"revision_not_found", api("template_revision_not_found", 404, false, nil), get, "No template revision matches that ID or name. Run `kibo template revision list <template>` to see available template revisions."},
		{"pack_not_found", api("pack_not_found", 404, false, nil), get, "No pack matches that ID or name. Run `kibo pack list` to see available packs."},
		{"egress_not_found", api("egress_not_found", 404, false, nil), get, "No egress policy matches that ID or name. Run `kibo egress list` to see available egress policies."},
		{"resolver_not_found", api("resolver_not_found", 404, false, nil), get, "No resolver matches that ID or name. Run `kibo resolver list` to see available resolvers."},
		{"file_not_found", api("file_not_found", 404, false, nil), get, "No file matches that ID or name. Run `kibo files ls <workspace> <dir>` to see available files."},
		{"unauth login", api("unauthenticated", 401, false, nil), login, "Kibotos rejected this API key. Check that it is complete and not revoked, or run `kibo login` without `--api-key` to sign in in the browser."},
		{"unauth env", api("unauthenticated", 401, false, nil), envCtx, "Kibotos rejected the API key in KIBOTOS_API_KEY. Replace or unset it, then retry."},
		{"unauth flag", api("unauthenticated", 401, false, nil), flagCtx, "Kibotos rejected the key passed with `--api-key`. Check it, or omit `--api-key` to use your saved profile."},
		{"expired_token", &auth.DeviceAuthError{Code: "expired_token"}, get, "The login code expired before it was approved. Run `kibo login` again and approve it promptly."},
		{"access_denied", &auth.DeviceAuthError{Code: "access_denied"}, get, "The login request was denied. Run `kibo login` again, or use `kibo login --api-key <key>` on headless machines."},
		{"401 empty code", api("", 401, false, nil), get, "Run `kibo login` or set KIBOTOS_API_KEY to authenticate."},
		{"507 empty code", api("", 507, false, nil), get, "Free disk space inside the workspace or resize its root disk or attached volume."},
		{"501 empty code", api("", 501, false, nil), get, "This capability is not enabled in the target zone; check zone support or choose another zone."},
		{"429 empty code", api("", 429, true, nil), get, "Kibotos is rate limiting requests. Wait a few seconds before retrying, and avoid running many kibo commands in parallel."},
		{"retryable fallback", api("upstream_busy", 503, true, nil), get, "This error is retryable. Retry the command in a few seconds."},
		{"capacity with zone flag", api("capacity_unavailable", 503, true, map[string]any{"zone": "global-1"}), find("workspace", "create"), "Zone global-1 is out of capacity. Retry later, or create it in another zone with `--zone` (see `kibo zone list`)."},
		{"capacity without zone flag", api("capacity_unavailable", 503, true, map[string]any{"zone": "global-1"}), find("workspace", "start"), "Zone global-1 is out of capacity. Retry later, or recreate it in another zone (see `kibo zone list`)."},
		{"capacity zone unknown", api("capacity_unavailable", 503, true, nil), find("workspace", "start"), "The zone is out of capacity. Retry later, or recreate it in another zone (see `kibo zone list`)."},
		{"capacity zone from flag", api("capacity_unavailable", 503, true, nil), zoneFlagCtx, "Zone global-3 is out of capacity. Retry later, or create it in another zone with `--zone` (see `kibo zone list`)."},
		{"request_timeout", context.DeadlineExceeded, get, "Check your network connection and retry."},
		{"cancelled waiting", context.Canceled, hintContext{Cmd: get.Cmd, Wait: &waitTarget{Kind: kibotos.ResourceKindWorkspace, ID: "wks_1"}}, "The workspace change continues in Kibotos. Check it with `kibo workspace get wks_1`."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, d := classifyError(tc.err, tc.hc)
			if d.Hint != tc.want {
				t.Fatalf("hint = %q\nwant   %q", d.Hint, tc.want)
			}
		})
	}

	t.Run("request_timeout message", func(t *testing.T) {
		code, d := classifyError(context.DeadlineExceeded, get)
		if code != ExitError || d.Code != "request_timeout" || d.Message != "The request to Kibotos timed out." || !d.Retryable {
			t.Fatalf("%d %+v", code, d)
		}
	})
	t.Run("cancelled message", func(t *testing.T) {
		code, d := classifyError(prompt.ErrCancelled, get)
		if code != ExitError || d.Code != "cancelled" || d.Message != "operation cancelled" || d.Hint != "" {
			t.Fatalf("%d %+v", code, d)
		}
	})
	t.Run("failed workspace hints", func(t *testing.T) {
		ws := func(retry bool, code string) *kibotos.ResourceSnapshot {
			return &kibotos.ResourceSnapshot{Kind: kibotos.ResourceKindWorkspace, ID: "wks_9", Status: "failed", Zone: "z1",
				Failure: &kibotos.Failure{Code: code, Message: "m", Retryable: retry}}
		}
		if got := hintFor("unexpected_status", jsonErrorDetail{}, ws(true, "boom"), get); got != "Retry with `kibo ws start wks_9`, or delete it with `kibo ws delete wks_9`." {
			t.Fatalf("retryable = %q", got)
		}
		if got := hintFor("unexpected_status", jsonErrorDetail{}, ws(false, "boom"), get); got != "Inspect it with `kibo ws get wks_9`, or delete it with `kibo ws delete wks_9`." {
			t.Fatalf("non-retryable = %q", got)
		}
	})
	t.Run("resource summary", func(t *testing.T) {
		msg, det := summarizeResource(&kibotos.ResourceSnapshot{Kind: kibotos.ResourceKindVolume, ID: "vol_1", Status: "deleting", Zone: "global-1",
			Volume: &kibotos.Volume{SizeGib: 50, WorkspaceID: strPtr("wks_7")}})
		if msg != "Volume vol_1 entered deleting and can no longer reach the requested status." || det != "status=deleting; zone=global-1; size=50 GiB; workspace=wks_7" {
			t.Fatalf("%q / %q", msg, det)
		}
		msg, _ = summarizeResource(&kibotos.ResourceSnapshot{Kind: kibotos.ResourceKindWorkspace, ID: "wks_2", Status: "stopping", Failure: &kibotos.Failure{Message: "disk gone"}})
		if msg != "Workspace wks_2 entered stopping: disk gone" {
			t.Fatalf("%q", msg)
		}
	})
	t.Run("errorWithHint", func(t *testing.T) {
		inner := &CLIError{ExitCode: ExitError, Code: "x", Message: "boom", Hint: "inner"}
		e := &errorWithHint{Err: inner, Hint: "outer", Transition: &transitionInfo{Phase: "apply", ChangesApplied: false}}
		_, d := classifyError(e, get)
		if d.Code != "x" || d.Hint != "outer" || d.Transition == nil || d.Transition.Phase != "apply" || !errors.Is(e, inner) {
			t.Fatalf("%+v", d)
		}
	})
}

func strPtr(s string) *string { return &s }

func TestUsageLine(t *testing.T) {
	t.Parallel()
	h := newTestHarness(t, nil)
	h.env["KIBOTOS_API_KEY"] = "kb_test_usage_1234567"
	code, _, stderr := h.run("workspace", "get", "--bogus")
	if code != ExitUsage {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
	if got := errLines(stderr)["Usage:"]; got != "kibo workspace get [id-or-name] [flags]" {
		t.Fatalf("stderr = %q", stderr)
	}
	code, _, stderr = h.run("workspace", "get", "--bogus", "--json")
	if code != ExitUsage || !strings.Contains(stderr, `"usage": "kibo workspace get [id-or-name] [flags]"`) {
		t.Fatalf("json stderr = %q", stderr)
	}
}

func TestDetailsScalarOnly(t *testing.T) {
	t.Parallel()
	if got := formatErrorDetails(map[string]any{
		"current_status": "stopped", "field": "name", "nested": map[string]any{"a": 1},
		"missing_flags": []string{"--x"}, "candidates": []string{"a"}, "empty": "", "nil": nil,
	}); got != "current_status=stopped; field=name" {
		t.Fatalf("got %q", got)
	}
	if got := formatErrorDetails(map[string]any{"n": 3.0, "ok": true, "tags": []string{"a", "b"}, "big": []string{"1", "2", "3", "4", "5", "6"}}); got != "n=3; ok=true; tags=a,b" {
		t.Fatalf("got %q", got)
	}

	h := newTestHarness(t, nil)
	h.env["KIBOTOS_API_KEY"] = "kb_test_details_1234567"
	code, _, stderr := h.run("workspace", "create", "--no-input")
	if code != ExitUsage || strings.Contains(stderr, "Details:") {
		t.Fatalf("missing flag: code=%d stderr=%q", code, stderr)
	}

	srv := testhttp.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/workspaces" {
			writeJSON(w, http.StatusOK, map[string]any{"data": []kibotos.WorkspaceData{
				{ID: "wks_a", Name: new("dup"), Status: kibotos.WorkspaceStatusAvailable},
				{ID: "wks_b", Name: new("dup"), Status: kibotos.WorkspaceStatusAvailable},
			}})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	h2 := newTestHarness(t, srv.Client())
	h2.env["KIBOTOS_API_KEY"] = "kb_test_details_1234567"
	h2.env["KIBOTOS_API_URL"] = srv.URL
	code, _, stderr = h2.run("workspace", "get", "dup", "--no-input")
	if code != ExitUsage || !strings.Contains(stderr, "multiple workspaces") || strings.Contains(stderr, "Details:") {
		t.Fatalf("ambiguous: code=%d stderr=%q", code, stderr)
	}
	if strings.Contains(stderr, "Usage:") {
		t.Fatalf("ambiguous_name must not print usage: %q", stderr)
	}
}

func TestWaitCommandTimeoutHints(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	waits := map[string]int{}
	srv := testhttp.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/wait"):
			id := strings.Split(r.URL.Path, "/")[3]
			mu.Lock()
			waits[id]++
			first := waits[id] == 1
			mu.Unlock()
			if !first {
				<-r.Context().Done() // later polls hang
				return
			}
			kind := "workspace"
			if strings.HasPrefix(id, "vol_") {
				kind = "volume"
			}
			writeAPIErrorDetails(w, http.StatusRequestTimeout, "wait_timeout", "still going", true, map[string]any{
				kind: map[string]any{"id": id, "zone": "global-1", "status": "creating"},
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/v1/workspaces/wks_del":
			writeJSON(w, http.StatusAccepted, kibotos.WorkspaceData{ID: "wks_del", Zone: "global-1", Status: kibotos.WorkspaceStatusDeleting})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/workspaces/wks_del":
			writeJSON(w, http.StatusOK, kibotos.WorkspaceData{ID: "wks_del", Zone: "global-1", Status: kibotos.WorkspaceStatusDeleting})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	h := newTestHarness(t, hangingWaitClient(srv))
	h.env["KIBOTOS_API_KEY"] = "kb_test_wait_cmd_timeout_1"
	h.env["KIBOTOS_API_URL"] = srv.URL

	cases := []struct {
		args  []string
		id    string
		waits int
		msg   string
		hint  string
	}{
		{[]string{"workspace", "wait", "wks_9", "--wait-timeout", "1"}, "wks_9", 2,
			"Timed out after 1s waiting for workspace wks_9 to reach available (last status: creating).",
			"Kibotos is still working on it. Keep waiting with `kibo workspace wait wks_9 --status available --wait-timeout 10m`, or re-run with a longer `--wait-timeout`."},
		{[]string{"volume", "wait", "vol_9", "--wait-timeout", "1"}, "vol_9", 2,
			"Timed out after 1s waiting for volume vol_9 to reach available (last status: creating).",
			"Kibotos is still working on it. Keep waiting with `kibo volume wait vol_9 --status available --wait-timeout 10m`, or re-run with a longer `--wait-timeout`."},
		{[]string{"workspace", "delete", "wks_del", "--yes", "--wait-timeout", "1"}, "wks_del", 0,
			"Timed out after 1s waiting for workspace wks_del to reach deleted (last status: deleting).",
			"Kibotos is still working on it. Check progress with `kibo workspace get wks_del`."},
	}
	for _, tc := range cases {
		start := time.Now()
		code, stdout, stderr := h.run(tc.args...)
		elapsed := time.Since(start)
		l := errLines(stderr)
		if code != ExitError || stdout != "" || l["Error:"] != tc.msg || l["Hint:"] != tc.hint {
			t.Fatalf("%v: code=%d stdout=%q stderr=%q", tc.args, code, stdout, stderr)
		}
		mu.Lock()
		n := waits[tc.id]
		mu.Unlock()
		// An immediate 408, then one hung poll; no transport retries.
		if n != tc.waits || elapsed > 3*time.Second {
			t.Fatalf("%v: wait requests=%d elapsed=%v, want %d", tc.args, n, elapsed, tc.waits)
		}
	}
}

func TestErrorWithHintNilErrIsAnError(t *testing.T) {
	code, d := classifyError(&errorWithHint{Hint: "h"}, hintContext{})
	if code != ExitError || d.Code == "" || d.ExitCode != ExitError {
		t.Fatalf("code = %d, detail = %+v", code, d)
	}
}
