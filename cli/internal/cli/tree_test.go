package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func parseErrorEnvelope(t *testing.T, stderr string) jsonErrorDetail {
	t.Helper()
	var env jsonErrorEnvelope
	if err := json.Unmarshal([]byte(stderr), &env); err != nil {
		t.Fatalf("stderr is not JSON error envelope: %q: %v", stderr, err)
	}
	return env.Error
}

func TestUnknownSubcommandsExitUsage(t *testing.T) {
	cases := []struct {
		args       []string
		message    string
		suggestion string
	}{
		{[]string{"egress", "bogus"}, `unknown command "bogus" for "kibo egress"`, ""},
		{[]string{"template", "tag", "frob"}, `unknown command "frob" for "kibo template tag"`, ""},
		{[]string{"registry", "creds"}, `unknown command "creds" for "kibo registry"`, ""},
		{[]string{"workspace", "lsit"}, `unknown command "lsit" for "kibo workspace"`, "kibo workspace list"},
		{[]string{"template", "revison"}, `unknown command "revison" for "kibo template"`, "kibo template revision"},
		{[]string{"workspce"}, `unknown command "workspce" for "kibo"`, "kibo workspace"},
	}
	for _, tc := range cases {
		for _, asJSON := range []bool{false, true} {
			args := append([]string{}, tc.args...)
			if asJSON {
				args = append(args, "--json")
			}
			t.Run(strings.Join(args, "_"), func(t *testing.T) {
				h := wave3Harness(t)
				code, stdout, stderr := h.run(args...)
				if code != ExitUsage {
					t.Fatalf("exit = %d, want 2; stderr = %q", code, stderr)
				}
				if stdout != "" {
					t.Fatalf("stdout = %q, want empty", stdout)
				}
				var hint, msg, ecode string
				var details map[string]any
				if asJSON {
					d := parseErrorEnvelope(t, stderr)
					hint, msg, ecode, details = d.Hint, d.Message, d.Code, d.Details
				} else {
					ecode = "invalid_usage"
					msg, hint = stderr, stderr
				}
				if ecode != "invalid_usage" {
					t.Errorf("code = %q", ecode)
				}
				if !strings.Contains(msg, tc.message) {
					t.Errorf("message %q missing %q", msg, tc.message)
				}
				if tc.suggestion != "" {
					if !strings.Contains(hint, "Did you mean `") || !strings.Contains(hint, "`"+tc.suggestion+"`") {
						t.Errorf("hint %q missing suggestion %q", hint, tc.suggestion)
					}
					if asJSON {
						if s, _ := details["suggestions"].([]any); len(s) == 0 {
							t.Errorf("details.suggestions missing: %v", details)
						}
					}
				} else if strings.Contains(hint, "Did you mean") {
					t.Errorf("unexpected suggestion in %q", hint)
				}
			})
		}
	}
}

func TestUnknownCommandClosestSuggestion(t *testing.T) {
	h := wave3Harness(t)
	code, _, stderr := h.run("workspace", "lsit")
	l := errLines(stderr)
	if code != ExitUsage || l["Hint:"] != "Did you mean `kibo workspace list`?" {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
	// The hint already names the suggestion; human output has no Details line.
	if strings.Contains(stderr, "Details:") {
		t.Fatalf("human output repeats suggestions: %q", stderr)
	}
	code, _, stderr = h.run("workspace", "lsit", "--json")
	d := parseErrorEnvelope(t, stderr)
	if s, _ := d.Details["suggestions"].([]any); code != ExitUsage || len(s) != 1 || s[0] != "kibo workspace list" {
		t.Fatalf("exit=%d details=%v", code, d.Details)
	}

	// Ties at the minimum distance stay in command order; farther ones drop.
	root := &cobra.Command{Use: "kibo"}
	for _, name := range []string{"shop", "step", "stop"} {
		root.AddCommand(&cobra.Command{Use: name, Run: func(*cobra.Command, []string) {}})
	}
	root.SuggestionsMinimumDistance = 2
	e := unknownCommandError(root, "stap")
	if e.Hint != "Did you mean `kibo step`, `kibo stop`?" {
		t.Fatalf("tie hint = %q", e.Hint)
	}
}

func TestGroupDetailsHiddenInHumanOutput(t *testing.T) {
	if got := formatErrorDetails(map[string]any{
		"suggestions":        []string{"kibo workspace"},
		"available_commands": []string{"list", "get"},
		"field":              "name",
	}); got != "field=name" {
		t.Fatalf("got %q", got)
	}
}

func TestAliasDoesNotSuggest(t *testing.T) {
	h := wave3Harness(t)
	code, _, stderr := h.run("workspce", "--json")
	if code != ExitUsage {
		t.Fatalf("exit = %d", code)
	}
	d := parseErrorEnvelope(t, stderr)
	if strings.Contains(d.Hint, "kibo ws") {
		t.Errorf("hint suggests alias: %q", d.Hint)
	}
}

func TestEveryGroupRejectsUnknownSubcommand(t *testing.T) {
	root := NewRootCommand(Options{})
	var groups [][]string
	var walk func(c *cobra.Command, path []string)
	walk = func(c *cobra.Command, path []string) {
		for _, sub := range c.Commands() {
			if sub.Hidden || sub.Name() == "help" || sub.Name() == "completion" {
				continue
			}
			p := append(append([]string{}, path...), sub.Name())
			// Single-word Use means a pure group; commands with arguments
			// in Use are runnable themselves and keep their own behaviour.
			if len(sub.Commands()) > 0 && !strings.ContainsAny(sub.Use, " ") {
				if sub.Run == nil && sub.RunE == nil {
					t.Errorf("group %v is not runnable", p)
				}
				groups = append(groups, p)
			}
			walk(sub, p)
		}
	}
	walk(root, nil)
	if len(groups) < 5 {
		t.Fatalf("found only %d groups", len(groups))
	}
	for _, g := range groups {
		args := append(append([]string{}, g...), "zzzbogus")
		t.Run(strings.Join(g, "_"), func(t *testing.T) {
			h := wave3Harness(t)
			code, stdout, stderr := h.run(args...)
			if code != ExitUsage || stdout != "" || !strings.Contains(stderr, `unknown command "zzzbogus"`) {
				t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
		})
	}
}

func TestBareGroupHelp(t *testing.T) {
	h := wave3Harness(t)
	code, stdout, stderr := h.run("egress")
	if code != 0 || !strings.Contains(stdout, "Available Commands") {
		t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	code, stdout, stderr = h.run("egress", "--json")
	if code != ExitUsage || stdout != "" {
		t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	d := parseErrorEnvelope(t, stderr)
	if d.Message != "`kibo egress` requires a subcommand" || d.Hint != "Run `kibo egress --help` to see available commands." {
		t.Errorf("unexpected error: %+v", d)
	}
	if cmds, _ := d.Details["available_commands"].([]any); len(cmds) == 0 {
		t.Errorf("details.available_commands missing: %v", d.Details)
	}
}

func TestBareRootStillShowsHelp(t *testing.T) {
	h := wave3Harness(t)
	code, stdout, _ := h.run()
	if code != 0 || !strings.Contains(stdout, "Available Commands") {
		t.Fatalf("exit=%d stdout=%q", code, stdout)
	}
}

func TestUsageLines(t *testing.T) {
	h := wave3Harness(t)
	_, out, _ := h.run("workspace", "get", "--help")
	if !strings.Contains(out, "Usage:\n  kibo workspace get") {
		t.Errorf("leaf usage line missing: %q", out)
	}
	_, out, _ = h.run("template", "tag", "set", "--help")
	if !strings.Contains(out, "Usage:\n  kibo template tag set") {
		t.Errorf("nested leaf usage line missing: %q", out)
	}
	_, out, _ = h.run("workspace", "--help")
	if !strings.Contains(out, "Usage:\n  kibo workspace [command]\n") || strings.Contains(out, "kibo workspace [flags]") {
		t.Errorf("group usage wrong: %q", out)
	}
}
