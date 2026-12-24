package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// step is one expected request in a strict transition sequence.
type step struct {
	method, uri string
	status      int // 0 means 200
	response    string
	apiError    string // when set, respond with an API error of this code
	details     map[string]any
	onRequest   func()
	failWith    error
}

func transitionHarness(t *testing.T, steps ...step) *testHarness {
	t.Helper()
	pos := 0
	h := newTestHarness(t, &http.Client{Transport: cliRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		if pos >= len(steps) {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.RequestURI())
		}
		want := steps[pos]
		pos++
		if r.Method != want.method || !sameURI(r.URL.RequestURI(), want.uri) {
			t.Fatalf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), want.method, want.uri)
		}
		if want.onRequest != nil {
			want.onRequest()
		}
		if want.failWith != nil {
			return nil, want.failWith
		}
		w := httptest.NewRecorder()
		switch {
		case want.apiError != "":
			status := want.status
			if status == 0 {
				status = http.StatusConflict
			}
			writeAPIErrorDetails(w, status, want.apiError, "api says no", false, want.details)
		default:
			_, _ = io.WriteString(w, want.response)
		}
		return w.Result(), nil
	})})
	h.env["KIBOTOS_API_KEY"] = "kb_transition"
	t.Cleanup(func() {
		if pos != len(steps) {
			t.Errorf("handled %d of %d expected requests", pos, len(steps))
		}
	})
	return h
}

func envelope(t *testing.T, stderr string) jsonErrorDetail {
	t.Helper()
	var env jsonErrorEnvelope
	// Progress lines precede the envelope on stderr.
	if i := strings.Index(stderr, "{"); i >= 0 {
		stderr = stderr[i:]
	}
	if err := json.Unmarshal([]byte(stderr), &env); err != nil {
		t.Fatalf("stderr is not a JSON envelope: %v\n%s", err, stderr)
	}
	return env.Error
}

const (
	trWS        = "/v1/workspaces/wks_test"
	trStopWait  = trWS + "/wait?status=stopped&timeout=4"
	trStartWait = trWS + "/wait?status=available&timeout=4"
	trPatchBody = `{"id":"wks_test","name":"dev","status":"stopped"}`
)

func stopSteps() []step {
	return []step{
		{method: "GET", uri: trWS, response: availableWorkspace},
		{method: "POST", uri: trWS + "/stop", response: shortcutStopping},
		{method: "GET", uri: trStopWait, response: shortcutStopped},
	}
}

func TestTransitionFailureRecovery(t *testing.T) {
	resize := []string{"ws", "resize", "wks_test", "--vcpus", "4", "--restart", "--wait-timeout", "4s", "--json"}

	t.Run("apply failure on PATCH keeps the API code and never starts", func(t *testing.T) {
		steps := append(stopSteps(),
			step{method: "PATCH", uri: trWS, apiError: "invalid_state"},
			step{method: "GET", uri: trWS, response: shortcutStopped},
		)
		h := transitionHarness(t, steps...)
		code, stdout, stderr := h.run(resize...)
		if code != ExitError || stdout != "" {
			t.Fatalf("exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
		}
		d := envelope(t, stderr)
		if d.Code != "invalid_state" || d.Status != 409 || d.Message != "api says no" {
			t.Errorf("detail = %+v", d)
		}
		if d.Transition == nil || d.Transition.Phase != "apply" || d.Transition.ChangesApplied {
			t.Errorf("transition = %+v", d.Transition)
		}
		if d.Resource == nil || d.Resource.Status != "stopped" || d.Resource.ID != "wks_test" {
			t.Errorf("resource = %+v", d.Resource)
		}
		want := "Workspace wks_test is stopped and the change was not applied. Fix the problem and rerun the command, or start the workspace with `kibo ws start wks_test`."
		if d.Hint != want {
			t.Errorf("hint = %q, want %q", d.Hint, want)
		}
	})

	t.Run("apply failure on PUT", func(t *testing.T) {
		steps := append(stopSteps(),
			step{method: "PUT", uri: trWS + "/volumes", apiError: "invalid_state"},
			step{method: "GET", uri: trWS, response: shortcutStopped},
		)
		steps = append(steps[:1], append([]step{{method: "GET", uri: "/v1/volumes/vol_x", response: `{"id":"vol_x","zone":"global-1","status":"available"}`}}, steps[1:]...)...)
		h := transitionHarness(t, steps...)
		code, _, stderr := h.run("ws", "volumes", "set", "wks_test", "vol_x:/data", "--restart", "--wait-timeout", "4s")
		if code != ExitError {
			t.Fatalf("exit = %d, stderr = %q", code, stderr)
		}
		requireText(t, stderr, "api says no", "Workspace wks_test is stopped and the change was not applied.", "`kibo ws start wks_test`")
	})

	t.Run("stop failure says nothing was applied", func(t *testing.T) {
		h := transitionHarness(t,
			step{method: "GET", uri: trWS, response: availableWorkspace},
			step{method: "POST", uri: trWS + "/stop", apiError: "invalid_state"},
			step{method: "GET", uri: trWS, response: availableWorkspace},
		)
		code, _, stderr := h.run(resize...)
		if code != ExitError {
			t.Fatalf("exit = %d, stderr = %q", code, stderr)
		}
		d := envelope(t, stderr)
		want := "No changes were applied. Workspace wks_test is available. Check it with `kibo ws get wks_test` and rerun the command."
		if d.Hint != want || d.Transition == nil || d.Transition.Phase != "stop" || d.Transition.ChangesApplied {
			t.Errorf("hint = %q, transition = %+v", d.Hint, d.Transition)
		}
	})

	t.Run("start failure says the change was applied", func(t *testing.T) {
		steps := append(stopSteps(),
			step{method: "PATCH", uri: trWS, response: trPatchBody},
			step{method: "POST", uri: trWS + "/start", apiError: "invalid_state"},
			step{method: "GET", uri: trWS, response: `{"id":"wks_test","status":"failed"}`},
		)
		h := transitionHarness(t, steps...)
		code, _, stderr := h.run(resize...)
		if code != ExitError {
			t.Fatalf("exit = %d, stderr = %q", code, stderr)
		}
		d := envelope(t, stderr)
		want := "The change was applied, but workspace wks_test is failed. Start it with `kibo ws start wks_test`."
		if d.Hint != want || d.Transition == nil || d.Transition.Phase != "start" || !d.Transition.ChangesApplied {
			t.Errorf("hint = %q, transition = %+v", d.Hint, d.Transition)
		}
		if d.Resource == nil || d.Resource.Status != "failed" {
			t.Errorf("resource = %+v", d.Resource)
		}
	})

	t.Run("start wait cut short while still starting points at ws wait", func(t *testing.T) {
		steps := append(stopSteps(),
			step{method: "PATCH", uri: trWS, response: trPatchBody},
			step{method: "POST", uri: trWS + "/start", response: shortcutStarting},
			step{method: "GET", uri: trStartWait, apiError: "invalid_state"},
			step{method: "GET", uri: trWS, response: shortcutStarting},
		)
		h := transitionHarness(t, steps...)
		code, _, stderr := h.run(resize...)
		if code != ExitError {
			t.Fatalf("exit = %d, stderr = %q", code, stderr)
		}
		d := envelope(t, stderr)
		want := "The change was applied; workspace wks_test is still starting. Wait for it with `kibo ws wait wks_test`."
		if d.Hint != want || d.Transition == nil || d.Transition.Phase != "start" || !d.Transition.ChangesApplied {
			t.Errorf("hint = %q, transition = %+v", d.Hint, d.Transition)
		}
	})

	t.Run("stop failure that ended stopped mentions ws start", func(t *testing.T) {
		h := transitionHarness(t,
			step{method: "GET", uri: trWS, response: availableWorkspace},
			step{method: "POST", uri: trWS + "/stop", apiError: "invalid_state"},
			step{method: "GET", uri: trWS, response: shortcutStopped},
		)
		code, _, stderr := h.run(resize...)
		if code != ExitError {
			t.Fatalf("exit = %d, stderr = %q", code, stderr)
		}
		requireText(t, envelope(t, stderr).Hint, "No changes were applied. Workspace wks_test is stopped.", "`kibo ws start wks_test`")
	})

	t.Run("Pack saved but stop failed", func(t *testing.T) {
		h := transitionHarness(t,
			step{method: "GET", uri: trWS, response: availableWorkspace},
			step{method: "PUT", uri: trWS + "/packs", response: availableWorkspace},
			step{method: "POST", uri: trWS + "/stop", apiError: "invalid_state"},
			step{method: "GET", uri: trWS, response: availableWorkspace},
		)
		code, _, stderr := h.run("ws", "packs", "set", "wks_test", "node", "--restart", "--wait-timeout", "4s", "--json")
		if code != ExitError {
			t.Fatalf("exit = %d, stderr = %q", code, stderr)
		}
		d := envelope(t, stderr)
		want := "The Pack changes were saved and take effect on the next start. Workspace wks_test is available. Restart it with `kibo ws restart wks_test`."
		if d.Hint != want || d.Transition == nil || d.Transition.Phase != "stop" || !d.Transition.ChangesApplied {
			t.Errorf("hint = %q, transition = %+v", d.Hint, d.Transition)
		}
	})
}

func TestTransitionYesRule(t *testing.T) {
	full := func() []step {
		return append(stopSteps(),
			step{method: "PATCH", uri: trWS, response: trPatchBody},
			step{method: "POST", uri: trWS + "/start", response: shortcutStarting},
			step{method: "GET", uri: trStartWait, response: availableWorkspace},
		)
	}
	t.Run("-y alone still asks in a terminal", func(t *testing.T) {
		h := transitionHarness(t, step{method: "GET", uri: trWS, response: availableWorkspace})
		_, stderr := guidedResult(t, h, "n\n", ExitError, "ws", "resize", "wks_test", "--vcpus", "4", "-y", "--wait-timeout", "4s")
		requireText(t, stderr, "Workspace dev (wks_test) is running. Stop it, resize, and start it again? [Y/n]:", "operation cancelled")
	})
	t.Run("--restart does not ask", func(t *testing.T) {
		h := transitionHarness(t, full()...)
		_, stderr := guidedResult(t, h, "", ExitOK, "ws", "resize", "wks_test", "--vcpus", "4", "--restart", "--wait-timeout", "4s")
		rejectText(t, stderr, "[Y/n]", "[y/N]")
	})
	t.Run("--restart --yes with a clear does not ask", func(t *testing.T) {
		steps := append(stopSteps(),
			step{method: "PUT", uri: trWS + "/volumes", response: trPatchBody},
			step{method: "POST", uri: trWS + "/start", response: shortcutStarting},
			step{method: "GET", uri: trStartWait, response: availableWorkspace},
		)
		steps[0].response = `{"id":"wks_test","name":"dev","status":"available","volumes":[{"id":"vol_old","mount_path":"/data"}]}`
		h := transitionHarness(t, steps...)
		_, stderr := guidedResult(t, h, "", ExitOK, "ws", "volumes", "set", "wks_test", "--clear", "--restart", "--yes", "--wait-timeout", "4s")
		rejectText(t, stderr, "[Y/n]", "[y/N]")
	})
	t.Run("--restart with a volume clear and no --yes asks default no", func(t *testing.T) {
		h := transitionHarness(t, step{method: "GET", uri: trWS,
			response: `{"id":"wks_test","name":"dev","status":"available","volumes":[{"id":"vol_old","mount_path":"/data"}]}`})
		_, stderr := guidedResult(t, h, "\n", ExitError, "ws", "volume", "detach", "wks_test", "vol_old", "--restart", "--wait-timeout", "4s")
		requireText(t, stderr, "Detach the last volume from dev (wks_test)? [y/N]:", "operation cancelled")
		rejectText(t, stderr, "[Y/n]")
	})
	t.Run("--restart with packs set --clear and no --yes asks default no", func(t *testing.T) {
		h := transitionHarness(t, step{method: "GET", uri: trWS,
			response: `{"id":"wks_test","name":"dev","status":"available","packs":[{"id":"node"}]}`})
		_, stderr := guidedResult(t, h, "\n", ExitError, "ws", "packs", "set", "wks_test", "--clear", "--restart", "--wait-timeout", "4s")
		requireText(t, stderr, "Clear all Packs on dev (wks_test)? [y/N]:", "operation cancelled")
		rejectText(t, stderr, "[Y/n]")
	})
	t.Run("a clear without --restart asks once with default no", func(t *testing.T) {
		h := transitionHarness(t, step{method: "GET", uri: trWS,
			response: `{"id":"wks_test","name":"dev","status":"available","volumes":[{"id":"vol_old","mount_path":"/data"}]}`})
		_, stderr := guidedResult(t, h, "\n", ExitError, "ws", "volumes", "set", "wks_test", "--clear", "--yes")
		requireText(t, stderr, "[y/N]", "operation cancelled")
		if strings.Count(stderr, "?") != 1 {
			t.Errorf("expected exactly one question: %q", stderr)
		}
	})
	t.Run("--no-input without --restart lets the API refuse and points at --restart", func(t *testing.T) {
		h := transitionHarness(t, step{method: "GET", uri: trWS, response: availableWorkspace}, step{method: "PATCH", uri: trWS, apiError: "invalid_state", details: map[string]any{"current_status": "available"}})
		code, _, stderr := h.run("ws", "resize", "wks_test", "--vcpus", "4", "--no-input", "--json")
		if code != ExitError {
			t.Fatalf("exit = %d, stderr = %q", code, stderr)
		}
		d := envelope(t, stderr)
		if d.Code != "invalid_state" || !strings.Contains(d.Hint, "Re-run with `--restart`") {
			t.Errorf("detail = %+v", d)
		}
	})
	t.Run("--no-wait skips the wait for available", func(t *testing.T) {
		steps := append(stopSteps(),
			step{method: "PATCH", uri: trWS, response: trPatchBody},
			step{method: "POST", uri: trWS + "/start", response: shortcutStarting},
		)
		h := transitionHarness(t, steps...)
		stdout := expectSuccess(t, h, "ws", "resize", "wks_test", "--vcpus", "4", "--restart", "--no-wait", "--wait-timeout", "4s", "--json")
		requireText(t, stdout, `"status": "starting"`)
	})
}

func TestTransitionCancelledMidway(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := transitionHarness(t,
		step{method: "GET", uri: trWS, response: availableWorkspace},
		step{method: "POST", uri: trWS + "/stop", response: shortcutStopping},
		step{method: "GET", uri: trStopWait, onRequest: cancel, failWith: context.Canceled},
		step{method: "GET", uri: trWS, response: shortcutStopped},
	)
	var stdout, stderr bytes.Buffer
	code := Execute(ctx, []string{"ws", "resize", "wks_test", "--vcpus", "4", "--restart", "--wait-timeout", "4s", "--json"}, Options{
		Stdout: &stdout, Stderr: &stderr, Store: h.store,
		EnvLookup:            func(k string) string { return h.env[k] },
		HTTPClient:           h.httpClient,
		PollIntervalOverride: 5 * time.Millisecond,
	})
	if code != ExitError {
		t.Fatalf("exit = %d, stderr = %q", code, stderr.String())
	}
	d := envelope(t, stderr.String())
	if d.Code != "cancelled" || !strings.Contains(d.Hint, "`kibo ws start wks_test`") {
		t.Errorf("detail = %+v", d)
	}
	if d.Transition == nil || d.Transition.Phase != "stop" || d.Transition.ChangesApplied {
		t.Errorf("transition = %+v", d.Transition)
	}
}

func TestTransitionCancelledDuringApply(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	steps := append(stopSteps(),
		step{method: "PATCH", uri: trWS, onRequest: cancel, failWith: context.Canceled},
		step{method: "GET", uri: trWS, response: shortcutStopped},
	)
	h := transitionHarness(t, steps...)
	var stdout, stderr bytes.Buffer
	code := Execute(ctx, []string{"ws", "resize", "wks_test", "--vcpus", "4", "--restart", "--wait-timeout", "4s", "--json"}, Options{
		Stdout: &stdout, Stderr: &stderr, Store: h.store,
		EnvLookup:            func(k string) string { return h.env[k] },
		HTTPClient:           h.httpClient,
		PollIntervalOverride: 5 * time.Millisecond,
	})
	if code != ExitError {
		t.Fatalf("exit = %d, stderr = %q", code, stderr.String())
	}
	d := envelope(t, stderr.String())
	if !strings.Contains(d.Hint, "The change may not have been applied; check with `kibo ws get wks_test`.") || strings.Contains(d.Hint, "was not applied") {
		t.Errorf("hint = %q", d.Hint)
	}
	if d.Transition == nil || d.Transition.Phase != "apply" || d.Transition.ChangesApplied {
		t.Errorf("transition = %+v", d.Transition)
	}
}
