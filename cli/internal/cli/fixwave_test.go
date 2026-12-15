package cli

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/felinics/kibotos-sdk/cli/internal/config"
	"github.com/felinics/kibotos-sdk/cli/internal/prompt"
	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
)

func TestHelpAPIKeyUsageIsNotGarbled(t *testing.T) {
	t.Parallel()
	h := newTestHarness(t, nil)
	code, stdout, stderr := h.run("zone", "list", "--help")
	out := stdout + stderr
	if code != ExitOK || !strings.Contains(out, "--api-key string") || strings.Contains(out, "--api-key kibo login") {
		t.Fatalf("help: code=%d %s", code, out)
	}
}

func TestWhoamiIgnoresEnvOrgForAPIKey(t *testing.T) {
	t.Parallel()
	warn := "KIBO_ORG is ignored for API keys; an API key is fixed to one organization."
	for _, tc := range []struct {
		name     string
		seed     bool
		wantOrg  string
		wantName string
	}{
		{"unknown org", false, "", ""},
		{"profile org", true, "org_real", "Real Org"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newTestHarness(t, nil)
			h.env["KIBOTOS_API_KEY"] = "kb_test_key_123456789"
			h.env["KIBO_ORG"] = "org_x"
			if tc.seed {
				seedConfig(t, h, "default", map[string]*config.Profile{"default": {APIKey: "kb_test_key_123456789", OrganizationID: "org_real", OrganizationName: "Real Org"}})
			}
			code, stdout, stderr := h.run("whoami", "--offline")
			if code != ExitOK || strings.Contains(stdout, "org_x") || strings.Contains(stdout, "(from KIBO_ORG)") || !strings.Contains(stderr, warn) {
				t.Fatalf("human: code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
			if tc.seed && !strings.Contains(stdout, "org_real") {
				t.Fatalf("known org missing: %q", stdout)
			}
			code, stdout, stderr = h.run("whoami", "--offline", "--json")
			if code != ExitOK || strings.Contains(stdout, "org_x") || strings.Contains(stdout, `"organization_source": "env"`) || !strings.Contains(stderr, warn) {
				t.Fatalf("json: code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
			if tc.seed && !strings.Contains(stdout, `"organization_id": "`+tc.wantOrg+`"`) {
				t.Fatalf("json org: %q", stdout)
			}
		})
	}
}

func TestLoginAPIKeyRejectsOrg(t *testing.T) {
	t.Parallel()
	f := newAuthFake(t)
	h := f.harness(t)
	h.env["KIBOTOS_API_URL"] = f.api.URL + "/v1"
	before := f.apiHits.Load()
	code, stdout, stderr := h.run("login", "--api-key", "kb_login_key_123456789", "--org", "org_x")
	if code != ExitUsage || stdout != "" || !strings.Contains(stderr, "--org applies only to signed-in user sessions") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if f.apiHits.Load() != before {
		t.Fatal("login sent an HTTP request")
	}
	if cfg := loadConfig(t, h); len(cfg.Profiles) != 0 {
		t.Fatalf("profile saved: %+v", cfg.Profiles)
	}
}

func TestOrgUseWarnsWhenEnvOverrides(t *testing.T) {
	t.Parallel()
	f := newAuthFake(t, authOrg("org_alpha", "Alpha Org", "active"))
	for _, key := range []string{"KIBO_ORG", "KIBOTOS_ORG"} {
		h := f.harness(t)
		seedConfig(t, h, "default", map[string]*config.Profile{"default": f.sessionProfile("org_old", "Old Org")})
		h.env[key] = "org_env"
		code, stdout, stderr := h.runInteractive("", "org", "use")
		want := key + "=org_env overrides the active organization in this shell."
		if code != ExitOK || !strings.Contains(stderr, want) || strings.Contains(stdout, "overrides") {
			t.Fatalf("%s: code=%d stdout=%q stderr=%q", key, code, stdout, stderr)
		}
		h.env[key] = "org_alpha"
		_, _, stderr = h.runInteractive("", "org", "use")
		if strings.Contains(stderr, "overrides") {
			t.Fatalf("%s: warned for matching env: %q", key, stderr)
		}
	}
}

func TestEgressCreateMissingProtocolHint(t *testing.T) {
	t.Parallel()
	h := newTestHarness(t, nil)
	code, stdout, stderr := h.run("egress", "create", "--no-input", "--json")
	want := "Pass --address <host:port> for SOCKS5, --wireguard-config <file>, or --shadowsocks-uri-env <VAR> (or --protocol)."
	if code != ExitUsage || stdout != "" || !strings.Contains(stderr, want) {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestEgressPasswordHintByProtocolAndMode(t *testing.T) {
	t.Parallel()
	socks := &kibotos.ReplaceEgressRequest{}
	ss := &kibotos.ReplaceEgressRequest{Shadowsocks: &kibotos.EgressShadowsocksInput{}}
	for _, tc := range []struct {
		body   *kibotos.ReplaceEgressRequest
		update bool
		want   string
	}{
		{socks, false, "Pass --password-env <VAR> with the SOCKS5 password."},
		{socks, true, "Kibotos never returns egress secrets. Pass --password-env <VAR> with the SOCKS5 password."},
		{ss, false, "Pass --password-env <VAR> or --shadowsocks-uri-env <VAR>."},
		{ss, true, "Kibotos never returns egress secrets. Pass --password-env <VAR> or --shadowsocks-uri-env <VAR>."},
	} {
		if got := egressPasswordHint(tc.body, tc.update); got != tc.want {
			t.Errorf("hint = %q, want %q", got, tc.want)
		}
	}
}

// A terminal prompt cannot be driven in tests (it needs a real tty), so the
// Prompter's fail-closed behavior is covered in the prompt package and this
// checks the CLI mapping of its error.
func TestHiddenInputUnavailableMapsToMissingFlag(t *testing.T) {
	t.Parallel()
	err := hiddenInputError(fmt.Errorf("%w: boom", prompt.ErrHiddenInputUnavailable), "--password", "hint")
	var cliErr *CLIError
	if !errors.As(err, &cliErr) || cliErr.ExitCode != ExitUsage || cliErr.Hint != "hint" || !strings.Contains(cliErr.Message, "--password") {
		t.Fatalf("err = %#v", err)
	}
	if other := errors.New("x"); hiddenInputError(other, "--password", "hint") != other {
		t.Fatal("unrelated error was rewrapped")
	}
}
