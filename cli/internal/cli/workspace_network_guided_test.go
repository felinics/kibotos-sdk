package cli

import (
	"testing"
)

const (
	guidedNetRules = `"allow":["203.0.113.0/24","192.0.2.5"],"deny":["198.51.100.2"],` +
		`"egresses":[{"egress_id":"egr_1","destinations":["10.0.0.0/8"]}],` +
		`"resolvers":[{"resolver_id":"rsv_1","path":{"type":"direct"}}]`
	guidedNetPublic  = `{"id":"wks_test","name":"dev","status":"available","zone":"global-1","network":{"mode":"public_internet",` + guidedNetRules + `}}`
	guidedNetDenyAll = `{"id":"wks_test","name":"dev","status":"available","zone":"global-1","network":{"mode":"deny_all"}}`
)

func TestWorkspaceNetworkGuidedMode(t *testing.T) {
	const endpoint = wave3Workspace + "/network"
	const nothing = "Network mode is already public_internet; nothing to change."
	const title = "Outbound network mode for dev (wks_test):"
	const confirm = "Switch dev (wks_test) to deny_all and remove 2 allow entries, 1 deny entry, the egress rule, and the resolver rule?"

	t.Run("choosing the current mode sends nothing", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", guidedNetPublic})
		_, stderr := guidedResult(t, h, "\n", ExitOK, "ws", "network", "wks_test")
		requireText(t, stderr, title, "· current", nothing)
	})
	t.Run("deny_all to public_internet", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", guidedNetDenyAll},
			expectedRequest{"PUT", endpoint, `{"mode":"public_internet"}`, shortcutStopped},
		)
		_, stderr := guidedResult(t, h, "1\n", ExitOK, "ws", "network", "wks_test")
		requireText(t, stderr, title)
		rejectText(t, stderr, "Switch dev", nothing)
	})
	t.Run("deny_all with leftover rules keeps them", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", `{"id":"wks_test","name":"dev","network":{"mode":"deny_all",` + guidedNetRules + `}}`},
			expectedRequest{"PUT", endpoint, `{"mode":"public_internet",` + guidedNetRules + `}`, shortcutStopped},
		)
		guidedResult(t, h, "1\n", ExitOK, "ws", "network", "wks_test")
	})
	t.Run("declining the rule loss sends nothing", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", guidedNetPublic})
		_, stderr := guidedResult(t, h, "2\n\n", ExitError, "ws", "network", "wks_test")
		requireText(t, stderr, confirm, "[y/N]", "cancelled")
	})
	t.Run("accepting the rule loss sends deny_all only", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", guidedNetPublic},
			expectedRequest{"PUT", endpoint, `{"mode":"deny_all"}`, shortcutStopped},
		)
		_, stderr := guidedResult(t, h, "2\ny\n", ExitOK, "ws", "network", "wks_test")
		requireText(t, stderr, confirm)
	})
	t.Run("--yes skips the confirmation", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", guidedNetPublic},
			expectedRequest{"PUT", endpoint, `{"mode":"deny_all"}`, shortcutStopped},
		)
		_, stderr := guidedResult(t, h, "2\n", ExitOK, "ws", "network", "wks_test", "-y")
		rejectText(t, stderr, "Switch dev")
	})
	t.Run("deny_all without rules needs no confirmation", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", `{"id":"wks_test","name":"dev","network":{"mode":"public_internet"}}`},
			expectedRequest{"PUT", endpoint, `{"mode":"deny_all"}`, shortcutStopped},
		)
		_, stderr := guidedResult(t, h, "2\n", ExitOK, "ws", "network", "wks_test")
		rejectText(t, stderr, "Switch dev")
	})
	t.Run("explicit deny_all confirms in a terminal", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", guidedNetPublic})
		_, stderr := guidedResult(t, h, "\n", ExitError, "ws", "network", "wks_test", "--mode", "deny_all")
		requireText(t, stderr, confirm)
	})
	t.Run("--allow alone on deny_all is refused before any PUT", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", guidedNetDenyAll})
		code, stdout, stderr := h.run("ws", "network", "wks_test", "--allow", "192.0.2.1", "--deny", "198.51.100.9", "--no-input")
		if code != ExitError || stdout != "" {
			t.Fatalf("exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
		}
		requireText(t, stderr, "dev (wks_test) uses deny_all; rule flags need public_internet",
			"Switch explicitly with `kibo ws network wks_test --mode public_internet --allow 192.0.2.1 --deny 198.51.100.9`.")
		h = wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", guidedNetDenyAll})
		code, _, stderr = h.run("ws", "network", "wks_test", "--allow", "192.0.2.1", "--no-input", "--json")
		if d := envelope(t, stderr); code != ExitError || d.Code != "invalid_state" {
			t.Errorf("exit = %d, detail = %+v", code, d)
		}
	})
	t.Run("--allow alone on public_internet infers the mode", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", `{"id":"wks_test","name":"dev","status":"available","network":{"mode":"public_internet"}}`},
			expectedRequest{"PUT", endpoint, `{"mode":"public_internet","allow":["192.0.2.1"]}`, shortcutStopped},
		)
		_, stderr := guidedResult(t, h, "", ExitOK, "ws", "network", "wks_test", "--allow", "192.0.2.1")
		rejectText(t, stderr, title, "Switch dev")
	})
	t.Run("--allow alone keeps every existing rule", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", guidedNetPublic},
			expectedRequest{"PUT", endpoint, `{"mode":"public_internet","allow":["203.0.113.0/24","192.0.2.5","192.0.2.1"],` +
				`"deny":["198.51.100.2"],"egresses":[{"egress_id":"egr_1","destinations":["10.0.0.0/8"]}],` +
				`"resolvers":[{"resolver_id":"rsv_1","path":{"type":"direct"}}]}`, shortcutStopped},
		)
		expectSuccess(t, h, "ws", "network", "wks_test", "--allow", "192.0.2.1", "--no-input", "--no-wait", "--json")
	})
	t.Run("explicit current mode without rule flags sends nothing", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", guidedNetPublic})
		code, stdout, stderr := h.run("ws", "network", "wks_test", "--mode", "public_internet", "--no-input")
		if code != ExitOK {
			t.Fatalf("exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
		}
		requireText(t, stderr, nothing)
		requireText(t, stdout, "wks_test", "public_internet")
	})
	t.Run("explicit current mode prints the workspace as JSON", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", guidedNetPublic})
		code, stdout, stderr := h.run("ws", "network", "wks_test", "--mode", "public_internet", "--json")
		if code != ExitOK {
			t.Fatalf("exit = %d, stderr = %q", code, stderr)
		}
		requireText(t, stdout, `"id": "wks_test"`)
		requireText(t, stderr, nothing)
	})
	t.Run("explicit deny_all on deny_all sends nothing and prints the workspace", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", guidedNetDenyAll})
		code, stdout, stderr := h.run("ws", "network", "wks_test", "--mode", "deny_all", "--no-input", "--json")
		if code != ExitOK {
			t.Fatalf("exit = %d, stderr = %q", code, stderr)
		}
		requireText(t, stdout, `"id": "wks_test"`, "deny_all")
		requireText(t, stderr, "Network mode is already deny_all; nothing to change.")
	})
	t.Run("explicit mode change keeps the current rules", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", `{"id":"wks_test","name":"dev","network":{"mode":"deny_all",` + guidedNetRules + `}}`},
			expectedRequest{"PUT", endpoint, `{"mode":"public_internet",` + guidedNetRules + `}`, shortcutStopped},
		)
		expectSuccess(t, h, "ws", "network", "wks_test", "--mode", "public_internet", "--no-input", "--no-wait", "--json")
	})
	t.Run("explicit mode with rule flags still replaces the policy", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"PUT", endpoint, `{"mode":"public_internet","allow":["192.0.2.1"]}`, shortcutStopped})
		expectSuccess(t, h, "ws", "network", "wks_test", "--mode", "public_internet", "--allow", "192.0.2.1", "--no-input", "--no-wait", "--json")
	})
	t.Run("--egress alone moves the resolver that used the old egress", func(t *testing.T) {
		const via = `"resolvers":[{"resolver_id":"rsv_1","path":{"type":"egress","egress_id":"egr_1"}}]`
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", `{"id":"wks_test","name":"dev","network":{"mode":"public_internet","egresses":[{"egress_id":"egr_1","destinations":["10.0.0.0/8"]}],` + via + `}}`},
			expectedRequest{"PUT", endpoint, `{"mode":"public_internet","egresses":[{"egress_id":"egr_new","destinations":["10.0.0.0/8"]}],` +
				`"resolvers":[{"resolver_id":"rsv_1","path":{"type":"egress","egress_id":"egr_new"}}]}`, shortcutStopped},
		)
		_, stderr := guidedResult(t, h, "", ExitOK, "ws", "network", "wks_test", "--egress", "egr_new=10.0.0.0/8", "--no-wait")
		requireText(t, stderr, "Resolver rsv_1 now routes DNS through egress egr_new.")
	})
	t.Run("an address is never a workspace", func(t *testing.T) {
		h := wave3Harness(t)
		for _, address := range []string{"192.0.2.1", "10.0.0.0/8", "2001:db8::1", "2001:db8::/32"} {
			code, stdout, stderr := h.runInteractive("", "ws", "network", address)
			if code != ExitUsage || stdout != "" {
				t.Fatalf("%s: exit = %d, stdout = %q, stderr = %q", address, code, stdout, stderr)
			}
			requireText(t, stderr, "Pass a workspace ID or name")
		}
	})
}

func TestIsNetworkAddressArg(t *testing.T) {
	for arg, want := range map[string]bool{
		"192.0.2.1": true, "10.0.0.0/8": true, "2001:db8::1": true, "2001:db8::/32": true,
		"dev": false, "wks_123": false, "8080": false, "": false, "1.2.3": false,
	} {
		if got := isNetworkAddressArg(arg); got != want {
			t.Errorf("isNetworkAddressArg(%q) = %v, want %v", arg, got, want)
		}
	}
}
