package cli

import (
	"strings"
	"testing"
)

func TestExecArgumentErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		msg  string
		hint string
	}{
		{"extra argument", []string{"exec", "wks_test", "pwd"},
			`unexpected argument "pwd" after the workspace`,
			"Put the remote command after --, for example `kibo exec wks_test -- pwd`."},
		{"extra arguments keep order", []string{"exec", "wks_test", "ls", "/tmp"},
			`unexpected argument "ls" after the workspace`,
			"Put the remote command after --, for example `kibo exec wks_test -- ls /tmp`."},
		{"unknown flag", []string{"exec", "wks_test", "ls", "-la"},
			"unknown shorthand flag: 'l' in -la",
			"If -la belongs to the remote command, put the command after --, for example `kibo exec <workspace> -- ls -la`."},
		{"unknown long flag", []string{"exec", "wks_test", "ls", "--color"},
			"unknown flag: --color",
			"If --color belongs to the remote command, put the command after --, for example `kibo exec <workspace> -- ls --color`."},
		{"empty command", []string{"exec", "wks_test", "--", ""},
			"command cannot be empty", ""},
	} {
		for _, mode := range []string{"non-interactive", "interactive"} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				h := wave3Harness(t)
				var code int
				var stdout, stderr string
				if mode == "interactive" {
					code, stdout, stderr = h.runInteractive("", tc.args...)
				} else {
					code, stdout, stderr = h.run(tc.args...)
				}
				if code != ExitUsage {
					t.Fatalf("exit = %d, want %d; stderr %q", code, ExitUsage, stderr)
				}
				if stdout != "" {
					t.Errorf("stdout = %q", stdout)
				}
				requireText(t, stderr, tc.msg)
				if tc.hint != "" {
					requireText(t, stderr, "Hint: "+tc.hint)
				}
				rejectText(t, stderr, "Command:", "Select a")
			})
		}
	}
}

func TestExecDashWithoutCommand(t *testing.T) {
	t.Run("non-interactive", func(t *testing.T) {
		h := wave3Harness(t)
		code, _, stderr := h.run("exec", "wks_test", "--")
		if code != ExitUsage {
			t.Fatalf("exit = %d; stderr %q", code, stderr)
		}
		requireText(t, stderr, "command is required", "-- <command>")
		rejectText(t, stderr, "expected a command after --")
	})
	t.Run("interactive prompts for command", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"POST", wave3Workspace + "/exec", `{"argv":["/bin/sh","-c","pwd"]}`, `{"exit_code":0,"stdout":"/root\n"}`},
		)
		stdout, stderr := guidedResult(t, h, "pwd\n", ExitOK, "exec", "wks_test", "--")
		if stdout != "/root\n" {
			t.Errorf("stdout = %q", stdout)
		}
		requireText(t, stderr, "Command:")
	})
}

func TestExecStdinTerminalNotice(t *testing.T) {
	const notice = "Reading stdin from the terminal; press Ctrl-D to finish."
	h := wave3Harness(t,
		expectedRequest{"POST", wave3Workspace + "/exec", `{"argv":["cat"],"stdin":"payload"}`, `{"exit_code":0,"stdout":"payload"}`},
	)
	_, stderr := guidedResult(t, h, "payload", ExitOK, "exec", "wks_test", "--stdin", "-", "--", "cat")
	requireText(t, stderr, notice)
}

func TestExecStdinNoticeComesAfterPrompts(t *testing.T) {
	const notice = "Reading stdin from the terminal; press Ctrl-D to finish."
	h := wave3Harness(t,
		expectedRequest{"POST", wave3Workspace + "/exec", `{"argv":["/bin/sh","-c","cat"],"stdin":"payload"}`, `{"exit_code":0,"stdout":"payload"}`},
	)
	_, stderr := guidedResult(t, h, "cat\npayload", ExitOK, "exec", "wks_test", "--stdin", "-", "--")
	before, _, found := strings.Cut(stderr, notice)
	if !found || !strings.Contains(before, "Command:") {
		t.Fatalf("notice must follow the Command prompt: %q", stderr)
	}
}
