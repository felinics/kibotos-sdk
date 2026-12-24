package cli

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"

	"github.com/felinics/kibotos-sdk/cli/internal/prompt"
)

const (
	sessionStopped  = `{"id":"wks_test","name":"dev","status":"stopped","zone":"global-1"}`
	sessionStarting = `{"id":"wks_test","name":"dev","status":"starting","zone":"global-1"}`
	sessionCreating = `{"id":"wks_test","name":"dev","status":"creating","zone":"global-1"}`
	sessionStopping = `{"id":"wks_test","name":"dev","status":"stopping","zone":"global-1"}`
)

// sessionCall runs resolveSessionWorkspace against a scripted terminal.
func sessionCall(t *testing.T, h *testHarness, input string, interactive, yes bool, ref string, start bool) (string, *kibotos.Workspace, string, error) {
	t.Helper()
	return sessionCallKind(t, h, input, interactive, yes, ref, start, shellSession)
}

func sessionCallKind(t *testing.T, h *testHarness, input string, interactive, yes bool, ref string, start bool, kind sessionKind) (string, *kibotos.Workspace, string, error) {
	t.Helper()
	var stderr bytes.Buffer
	app := newApp(Options{
		Stdin: strings.NewReader(input), Stdout: &bytes.Buffer{}, Stderr: &stderr,
		Store: h.store, EnvLookup: func(k string) string { return h.env[k] }, HTTPClient: h.httpClient,
		InteractiveOverride: &interactive, PollIntervalOverride: 5e6,
	})
	app.flagYes = yes
	client, err := kibotos.NewClient("kb_wave3_cli", kibotos.WithHTTPClient(h.httpClient))
	if err != nil {
		t.Fatal(err)
	}
	id, ws, err := app.resolveSessionWorkspace(context.Background(), client, ref, start, 60e9, kind)
	return id, ws, stderr.String(), err
}

func TestResolveSessionWorkspaceStates(t *testing.T) {
	const sessionFailed = `{"id":"wks_test","name":"dev","status":"failed","zone":"global-1"}`
	startRequests := func(first string) []expectedRequest {
		return []expectedRequest{
			{"GET", wave3Workspace, "", first},
			{"POST", wave3Workspace + "/start", "", sessionStarting},
			{"GET", wave3Workspace + "/wait?status=available&timeout=60", "", availableWorkspace},
		}
	}
	t.Run("exec -it speaks about a terminal", func(t *testing.T) {
		h := wave3Harness(t, startRequests(sessionStopped)...)
		_, _, stderr, err := sessionCallKind(t, h, "\n", true, false, "wks_test", false, execTerminalSession)
		if err != nil || strings.Count(stderr, "Workspace dev (wks_test) is stopped. Start it and open a terminal? [Y/n]") != 1 {
			t.Fatalf("err = %v, stderr = %q", err, stderr)
		}
		rejectText(t, stderr, "open shell")
	})
	t.Run("exec -it stopping hint names exec", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", sessionStopping})
		_, _, _, err := sessionCallKind(t, h, "", true, false, "wks_test", false, execTerminalSession)
		var cliErr *CLIError
		if !errors.As(err, &cliErr) || cliErr.Hint != "Wait for it to stop, then run `kibo exec <workspace> -it --start`." {
			t.Fatalf("err = %#v", err)
		}
	})
	t.Run("exec -it picker title", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", workspaceListPath, "", availableWorkspaceList})
		_, _, stderr, err := sessionCallKind(t, h, "\n", true, false, "", false, execTerminalSession)
		if err != nil {
			t.Fatal(err)
		}
		requireText(t, stderr, "Select a workspace for the terminal:")
	})
	t.Run("non-interactive stopped error names the workspace", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", sessionStopped})
		_, _, _, err := sessionCall(t, h, "", false, false, "wks_test", false)
		var cliErr *CLIError
		if !errors.As(err, &cliErr) || cliErr.Code != "invalid_state" || cliErr.Message != "workspace dev (wks_test) is stopped" ||
			cliErr.Hint != "Pass --start to start the workspace and open a terminal." {
			t.Fatalf("err = %#v", err)
		}
	})
	t.Run("failed workspace asks like a stopped one", func(t *testing.T) {
		h := wave3Harness(t, startRequests(sessionFailed)...)
		_, _, stderr, err := sessionCall(t, h, "\n", true, false, "wks_test", false)
		if err != nil || strings.Count(stderr, "Workspace dev (wks_test) is failed. Start it and open shell? [Y/n]") != 1 {
			t.Fatalf("err = %v, stderr = %q", err, stderr)
		}
	})
	t.Run("failed workspace honors --start", func(t *testing.T) {
		h := wave3Harness(t, startRequests(sessionFailed)...)
		if _, _, _, err := sessionCall(t, h, "", false, false, "wks_test", true); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("failed workspace non-interactive points at --start", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", sessionFailed})
		_, _, _, err := sessionCall(t, h, "", false, false, "wks_test", false)
		var cliErr *CLIError
		if !errors.As(err, &cliErr) || cliErr.Code != "invalid_state" || cliErr.Message != "workspace dev (wks_test) is failed" || cliErr.Hint == "" {
			t.Fatalf("err = %#v", err)
		}
	})
}

func TestResolveSessionWorkspace(t *testing.T) {
	const question = "Workspace dev (wks_test) is stopped. Start it and open shell? [Y/n]"
	startRequests := []expectedRequest{
		{"GET", wave3Workspace, "", sessionStopped},
		{"POST", wave3Workspace + "/start", "", sessionStarting},
		{"GET", wave3Workspace + "/wait?status=available&timeout=60", "", availableWorkspace},
	}

	t.Run("accept", func(t *testing.T) {
		h := wave3Harness(t, startRequests...)
		id, ws, stderr, err := sessionCall(t, h, "\n", true, false, "wks_test", false)
		if err != nil || id != "wks_test" || ws.Status != kibotos.WorkspaceStatusAvailable {
			t.Fatalf("id = %q, ws = %+v, err = %v", id, ws, err)
		}
		if strings.Count(stderr, question) != 1 {
			t.Errorf("stderr = %q", stderr)
		}
	})
	t.Run("decline sends no start", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", sessionStopped})
		_, _, _, err := sessionCall(t, h, "n\n", true, false, "wks_test", false)
		if !errors.Is(err, prompt.ErrCancelled) {
			t.Fatalf("err = %v, want cancelled", err)
		}
	})
	t.Run("yes still asks", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", sessionStopped})
		_, _, stderr, err := sessionCall(t, h, "n\n", true, true, "wks_test", false)
		if !errors.Is(err, prompt.ErrCancelled) || strings.Count(stderr, question) != 1 {
			t.Fatalf("err = %v, stderr = %q", err, stderr)
		}
	})
	t.Run("yes with accept starts", func(t *testing.T) {
		h := wave3Harness(t, startRequests...)
		_, _, stderr, err := sessionCall(t, h, "\n", true, true, "wks_test", false)
		if err != nil || strings.Count(stderr, question) != 1 {
			t.Fatalf("err = %v, stderr = %q", err, stderr)
		}
	})
	t.Run("start flag skips the question", func(t *testing.T) {
		h := wave3Harness(t, startRequests...)
		_, _, stderr, err := sessionCall(t, h, "", true, false, "wks_test", true)
		if err != nil {
			t.Fatal(err)
		}
		rejectText(t, stderr, "[Y/n]")
	})
	t.Run("non-interactive without start", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", sessionStopped})
		_, _, _, err := sessionCall(t, h, "", false, false, "wks_test", false)
		var cliErr *CLIError
		if !errors.As(err, &cliErr) || cliErr.Code != "invalid_state" || cliErr.ExitCode != ExitError ||
			cliErr.Hint != "Pass --start to start the workspace and open a terminal." {
			t.Fatalf("err = %#v", err)
		}
	})
	t.Run("non-interactive with start", func(t *testing.T) {
		h := wave3Harness(t, startRequests...)
		if _, _, _, err := sessionCall(t, h, "", false, false, "wks_test", true); err != nil {
			t.Fatal(err)
		}
	})
	for _, tc := range []struct{ name, body string }{{"starting", sessionStarting}, {"creating", sessionCreating}} {
		t.Run(tc.name+" only waits", func(t *testing.T) {
			h := wave3Harness(t,
				expectedRequest{"GET", wave3Workspace, "", tc.body},
				expectedRequest{"GET", wave3Workspace + "/wait?status=available&timeout=60", "", availableWorkspace},
			)
			_, ws, stderr, err := sessionCall(t, h, "", true, false, "wks_test", false)
			if err != nil || ws.Status != kibotos.WorkspaceStatusAvailable {
				t.Fatalf("ws = %+v, err = %v", ws, err)
			}
			rejectText(t, stderr, "[Y/n]")
		})
	}
	t.Run("stopping", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", sessionStopping})
		_, _, _, err := sessionCall(t, h, "", true, false, "wks_test", true)
		var cliErr *CLIError
		if !errors.As(err, &cliErr) || cliErr.Code != "invalid_state" || cliErr.ExitCode != ExitError ||
			cliErr.Hint != "Wait for it to stop, then run `kibo shell <workspace> --start`." {
			t.Fatalf("err = %#v", err)
		}
	})
	t.Run("picker order and filter", func(t *testing.T) {
		list := `{"data":[` +
			`{"id":"wks_stop","name":"c-stopped","status":"stopped"},` +
			`{"id":"wks_failed","name":"failed-one","status":"failed"},` +
			`{"id":"wks_start","name":"b-starting","status":"starting"},` +
			`{"id":"wks_new","name":"creating-one","status":"creating"},` +
			`{"id":"wks_up","name":"a-available","status":"available"}]}`
		h := wave3Harness(t, expectedRequest{"GET", workspaceListPath, "", list})
		id, _, stderr, err := sessionCall(t, h, "\n", true, false, "", false)
		if err != nil || id != "wks_up" {
			t.Fatalf("id = %q, err = %v", id, err)
		}
		requireText(t, stderr, "Select a workspace for the shell:")
		rejectText(t, stderr, "failed-one", "creating-one")
		up, start, stop := strings.Index(stderr, "a-available"), strings.Index(stderr, "b-starting"), strings.Index(stderr, "c-stopped")
		if up < 0 || !(up < start && start < stop) {
			t.Errorf("picker order wrong: %q", stderr)
		}
	})
	t.Run("picker is empty", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", workspaceListPath, "", `{"data":[{"id":"wks_f","status":"failed"}]}`})
		_, _, _, err := sessionCall(t, h, "", true, false, "", false)
		var cliErr *CLIError
		if !errors.As(err, &cliErr) || cliErr.Message != "no running or stopped workspaces found" {
			t.Fatalf("err = %#v", err)
		}
	})
}

func TestSessionEligible(t *testing.T) {
	for status, want := range map[kibotos.WorkspaceStatus]bool{
		kibotos.WorkspaceStatusAvailable: true, kibotos.WorkspaceStatusStarting: true, kibotos.WorkspaceStatusStopped: true,
		kibotos.WorkspaceStatusCreating: false, kibotos.WorkspaceStatusStopping: false, kibotos.WorkspaceStatusFailed: false,
	} {
		ws := (&kibotos.WorkspacesService{}).Ref("wks_test")
		ws.Status = status
		if got := sessionEligible(ws); got != want {
			t.Errorf("sessionEligible(%s) = %v, want %v", status, got, want)
		}
	}
}

func TestExecStartRequiresTTY(t *testing.T) {
	h := wave3Harness(t)
	for _, args := range [][]string{
		{"exec", "wks_test", "--start", "--", "pwd"},
		{"exec", "wks_test", "--start", "--no-input", "--json", "--", "pwd"},
	} {
		code, stdout, stderr := h.run(args...)
		if code != ExitUsage || stdout != "" {
			t.Fatalf("%v: exit = %d, stdout = %q, stderr = %q", args, code, stdout, stderr)
		}
		requireText(t, stderr, "--start requires -it", "Start the workspace with `kibo ws start <workspace>` before running a command.")
	}
	// -it without a terminal fails locally before any request.
	code, _, stderr := h.run("exec", "wks_test", "-it", "--start")
	if code != ExitUsage {
		t.Fatalf("exit = %d, stderr = %q", code, stderr)
	}
	requireText(t, stderr, "-it requires a terminal on stdin")
	// An invalid wait timeout is a usage error too.
	code, _, stderr = h.run("exec", "wks_test", "-it", "--wait-timeout", "bogus")
	if code != ExitUsage {
		t.Fatalf("exit = %d, stderr = %q", code, stderr)
	}
}

func TestPTYUnsupported(t *testing.T) {
	old := ptySupported
	ptySupported = false
	t.Cleanup(func() { ptySupported = old })

	for _, tc := range []struct {
		args []string
		want string
		cmd  string
	}{
		{[]string{"shell", "wks_test"}, "shell requires Unix PTY support", "shell"},
		{[]string{"exec", "wks_test", "-it"}, "exec -it requires Unix PTY support", "exec -it"},
	} {
		h := wave3Harness(t)
		code, stdout, stderr := h.run(tc.args...)
		if code != ExitUsage || stdout != "" {
			t.Fatalf("%v: exit = %d, stdout = %q, stderr = %q", tc.args, code, stdout, stderr)
		}
		requireText(t, stderr, tc.want, "Run "+tc.cmd+" from a Unix terminal, or use `kibo exec -- <command>` without -it.")
	}
	if err := requirePTY("shell"); err == nil {
		t.Fatal("requirePTY returned nil")
	}
}

func TestWorkspaceRestartTransitionFailure(t *testing.T) {
	h := transitionHarness(t,
		step{method: "GET", uri: trWS, response: availableWorkspace},
		step{method: "POST", uri: trWS + "/stop", apiError: "invalid_state"},
		step{method: "GET", uri: trWS, response: shortcutStopped},
	)
	code, _, stderr := h.run("ws", "restart", "wks_test", "--json")
	if code != ExitError {
		t.Fatalf("exit = %d, stderr = %q", code, stderr)
	}
	d := envelope(t, stderr)
	if d.Transition == nil || d.Transition.Phase != "stop" || d.Code != "invalid_state" {
		t.Errorf("detail = %+v", d)
	}
	// Rerunning ws restart on a stopped workspace starts it.
	rejectText(t, d.Hint, "Rerunning the command leaves it stopped")
	if want := "No changes were applied. Workspace wks_test is stopped. Start it with `kibo ws start wks_test`."; d.Hint != want {
		t.Errorf("hint = %q, want %q", d.Hint, want)
	}
}

func TestWorkspaceRestartStartFailure(t *testing.T) {
	h := transitionHarness(t,
		step{method: "GET", uri: trWS, response: availableWorkspace},
		step{method: "POST", uri: trWS + "/stop", response: shortcutStopping},
		step{method: "GET", uri: "/v1/workspaces/wks_test/wait?status=stopped&timeout=60", response: shortcutStopped},
		step{method: "POST", uri: trWS + "/start", apiError: "invalid_state"},
		step{method: "GET", uri: trWS, response: shortcutStopped},
	)
	code, _, stderr := h.run("ws", "restart", "wks_test", "--json")
	if code != ExitError {
		t.Fatalf("exit = %d, stderr = %q", code, stderr)
	}
	d := envelope(t, stderr)
	if d.Transition == nil || d.Transition.Phase != "start" || d.Transition.ChangesApplied {
		t.Errorf("transition = %+v", d.Transition)
	}
	if want := "Workspace wks_test is stopped. Start it with `kibo ws start wks_test`."; d.Hint != want {
		t.Errorf("hint = %q, want %q", d.Hint, want)
	}
	rejectText(t, d.Hint, "change was applied")
}

func TestWorkspaceCreateNoOpenFlag(t *testing.T) {
	h := wave3Harness(t,
		expectedRequest{"POST", workspaceListPath, `{"template":{"id":"debian"}}`, `{"id":"wks_test","status":"creating"}`},
		expectedRequest{"GET", wave3Workspace + "/wait?status=available&timeout=60", "", availableWorkspace},
	)
	guidedResult(t, h, "", ExitOK, "ws", "create", "-t", "debian", "--no-open")
	if len(h.openedURLs) != 0 {
		t.Errorf("opened URLs = %v", h.openedURLs)
	}
}

// A template that already provides a desktop is not the --desktop request, so
// create prints the URL but never opens the browser on its own.
func TestWorkspaceCreateDesktopCapableTemplateDoesNotOpenBrowser(t *testing.T) {
	h := wave3Harness(t,
		expectedRequest{"POST", workspaceListPath, `{"template":{"id":"debian"}}`, `{"id":"wks_test","status":"creating"}`},
		expectedRequest{"GET", wave3Workspace + "/wait?status=available&timeout=60", "", desktopReady},
	)
	stdout, _ := guidedResult(t, h, "", ExitOK, "ws", "create", "-t", "debian")
	requireText(t, stdout, "Desktop URL:")
	if len(h.openedURLs) != 0 {
		t.Errorf("opened URLs = %v", h.openedURLs)
	}
}
