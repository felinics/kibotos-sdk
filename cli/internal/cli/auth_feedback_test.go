package cli

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/felinics/kibotos-sdk/cli/internal/auth"
	"github.com/felinics/kibotos-sdk/cli/internal/config"
	"github.com/felinics/kibotos-sdk/cli/internal/testhttp"
	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
)

const fakeSessionToken = "kbs_user_session_secret_9876543210"

// authFake is a Console + API fake pair that records every request.
type authFake struct {
	api     *testhttp.Server
	console *testhttp.Server

	mu           sync.Mutex
	paths        []string
	orgs         []map[string]any
	orgsStatus   int
	logoutStatus int
	apiHits      atomic.Int32
}

func authOrg(id, name, status string) map[string]any {
	return map[string]any{"id": id, "display_name": name, "region": "global", "role": "member", "status": status}
}

func newAuthFake(t *testing.T, orgs ...map[string]any) *authFake {
	t.Helper()
	f := &authFake{orgs: orgs}
	f.api = testhttp.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.apiHits.Add(1)
		if r.URL.Path == "/v1/zones" {
			writeJSON(w, http.StatusOK, map[string]any{
				"data":            []kibotos.Zone{{ID: "global-1", Status: kibotos.ZoneStatusAvailable, Default: true}},
				"next_page_token": nil,
			})
			return
		}
		http.NotFound(w, r)
	}))
	f.console = testhttp.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.paths = append(f.paths, r.Method+" "+r.URL.Path)
		f.mu.Unlock()
		switch r.URL.Path {
		case "/api/auth/device/start":
			writeJSON(w, http.StatusCreated, map[string]any{
				"device_code":               "dev_code_1",
				"user_code":                 "ABCD-EFGH",
				"verification_url":          "https://dash.kibo.to/device",
				"verification_url_complete": "https://dash.kibo.to/device?user_code=ABCD-EFGH",
				"expires_in":                600,
				"interval":                  1,
			})
		case "/api/auth/device/token":
			writeJSON(w, http.StatusOK, map[string]any{
				"status":            "approved",
				"token_type":        "user_session",
				"access_token":      fakeSessionToken,
				"session_id":        "ses_01abc",
				"user_id":           "usr_01abc",
				"user_email":        "dev@acme.com",
				"organization_id":   "org_alpha",
				"organization_name": "Alpha Org",
				"organizations":     f.orgs,
				"api_url":           f.api.URL + "/v1",
			})
		case "/api/organizations":
			if f.orgsStatus != 0 {
				writeAPIError(w, f.orgsStatus, "unauthenticated", "session revoked", false)
				return
			}
			writeJSON(w, http.StatusOK, f.orgs)
		case "/api/auth/logout":
			if f.logoutStatus != 0 {
				w.WriteHeader(f.logoutStatus)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(func() { f.api.Close(); f.console.Close() })
	return f
}

func (f *authFake) consoleRequests() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.paths)
}

func (f *authFake) harness(t *testing.T) *testHarness {
	return newTestHarness(t, f.api.Client(f.console))
}

func (f *authFake) sessionProfile(org, orgName string) *config.Profile {
	return &config.Profile{
		AccessToken:      fakeSessionToken,
		SessionID:        "ses_01abc",
		APIURL:           f.api.URL + "/v1",
		ConsoleURL:       f.console.URL,
		OrganizationID:   org,
		OrganizationName: orgName,
		UserID:           "usr_01abc",
		UserEmail:        "dev@acme.com",
	}
}

func seedConfig(t *testing.T, h *testHarness, current string, profiles map[string]*config.Profile) {
	t.Helper()
	if err := h.store.Save(&config.Config{CurrentProfile: current, Profiles: profiles}); err != nil {
		t.Fatalf("seed config: %v", err)
	}
}

func loadConfig(t *testing.T, h *testHarness) *config.Config {
	t.Helper()
	cfg, err := h.store.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	return cfg
}

const verificationLines = "To sign in to Kibotos, open this URL in your browser:\n" +
	"  https://dash.kibo.to/device?user_code=ABCD-EFGH\n" +
	"Verification code: ABCD-EFGH\n"

func TestLoginQuietAndJSONShowVerification(t *testing.T) {
	t.Parallel()
	f := newAuthFake(t, authOrg("org_alpha", "Alpha Org", "active"), authOrg("org_beta", "Beta Org", "active"))
	h := f.harness(t)

	code, stdout, stderr := h.run("login", "--console-url", f.console.URL, "-q")
	if code != ExitOK {
		t.Fatalf("login -q exit=%d stderr=%s", code, stderr)
	}
	if stdout != "default\n" {
		t.Fatalf("login -q stdout = %q, want only the profile name", stdout)
	}
	if !strings.Contains(stderr, verificationLines) {
		t.Fatalf("login -q stderr missing verification lines: %q", stderr)
	}

	code, stdout, stderr = h.run("login", "--console-url", f.console.URL, "--json")
	if code != ExitOK {
		t.Fatalf("login --json exit=%d stderr=%s", code, stderr)
	}
	var res loginResult
	if err := json.Unmarshal([]byte(stdout), &res); err != nil || res.Profile != "default" {
		t.Fatalf("login --json stdout = %q (%v)", stdout, err)
	}
	if !strings.Contains(stderr, verificationLines) {
		t.Fatalf("login --json stderr missing verification lines: %q", stderr)
	}
	if strings.Contains(stdout, "Verification code") {
		t.Fatalf("verification lines leaked to stdout: %q", stdout)
	}
}

func TestLoginOrgFlagSelectsOrganization(t *testing.T) {
	t.Parallel()
	f := newAuthFake(t, authOrg("org_alpha", "Alpha Org", "active"), authOrg("org_beta", "Beta Org", "active"))
	h := f.harness(t)

	code, stdout, stderr := h.runInteractive("", "login", "--console-url", f.console.URL, "--org", "Beta Org", "--json")
	if code != ExitOK {
		t.Fatalf("login --org exit=%d stderr=%s", code, stderr)
	}
	var res loginResult
	if err := json.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if res.OrganizationID != "org_beta" || res.OrganizationName != "Beta Org" {
		t.Fatalf("login --org result = %+v", res)
	}
	if got := loadConfig(t, h).Profiles["default"].OrganizationID; got != "org_beta" {
		t.Fatalf("saved org = %q, want org_beta", got)
	}

	// --org given: no picker even in a terminal.
	code, _, stderr = h.runInteractive("", "login", "--console-url", f.console.URL, "--org", "org_beta")
	if code != ExitOK || strings.Contains(stderr, "Select default organization") {
		t.Fatalf("expected no picker with --org: code=%d stderr=%s", code, stderr)
	}

	// Unknown org: warn and fall back to the server default, but still save.
	code, _, stderr = h.run("login", "--console-url", f.console.URL, "--org", "org_missing")
	if code != ExitOK {
		t.Fatalf("login unknown --org exit=%d stderr=%s", code, stderr)
	}
	want := "Warning: Organization \"org_missing\" is not available to this account; using Alpha Org (org_alpha). Switch with `kibo org use`."
	if !strings.Contains(stderr, want) {
		t.Fatalf("stderr missing %q:\n%s", want, stderr)
	}
	if got := loadConfig(t, h).Profiles["default"].OrganizationID; got != "org_alpha" {
		t.Fatalf("saved org = %q, want org_alpha", got)
	}
}

func TestLoginOrgPickerCancelAndSuspended(t *testing.T) {
	t.Parallel()
	f := newAuthFake(t,
		authOrg("org_alpha", "Alpha Org", "active"),
		authOrg("org_beta", "Beta Org", "active"),
		authOrg("org_gamma", "Gamma Org", "suspended"),
	)
	h := f.harness(t)

	// Suspended organizations are not offered; pick the second eligible one.
	code, _, stderr := h.runInteractive("2\n", "login", "--console-url", f.console.URL)
	if code != ExitOK {
		t.Fatalf("login picker exit=%d stderr=%s", code, stderr)
	}
	if strings.Contains(stderr, "org_gamma") {
		t.Fatalf("suspended org offered in picker: %s", stderr)
	}
	if got := loadConfig(t, h).Profiles["default"].OrganizationID; got != "org_beta" {
		t.Fatalf("saved org = %q, want org_beta", got)
	}

	// Cancelling keeps the server default but still saves the session.
	code, _, stderr = h.runInteractive("", "login", "--console-url", f.console.URL)
	if code != ExitOK {
		t.Fatalf("login cancelled picker exit=%d stderr=%s", code, stderr)
	}
	want := "Organization selection cancelled; using Alpha Org (org_alpha). Switch with `kibo org use`."
	if !strings.Contains(stderr, want) {
		t.Fatalf("stderr missing %q:\n%s", want, stderr)
	}
	prof := loadConfig(t, h).Profiles["default"]
	if prof.OrganizationID != "org_alpha" || prof.AccessToken == "" {
		t.Fatalf("session not saved after cancel: %+v", prof)
	}

	// A single eligible organization is used without asking.
	f.mu.Lock()
	f.orgs = []map[string]any{authOrg("org_beta", "Beta Org", "active"), authOrg("org_gamma", "Gamma Org", "suspended")}
	f.mu.Unlock()
	code, _, stderr = h.runInteractive("", "login", "--console-url", f.console.URL, "--profile", "solo")
	if code != ExitOK || strings.Contains(stderr, "Select default organization") || strings.Contains(stderr, "cancelled") {
		t.Fatalf("expected no picker for one eligible org: code=%d stderr=%s", code, stderr)
	}
	if got := loadConfig(t, h).Profiles["solo"].OrganizationID; got != "org_beta" {
		t.Fatalf("saved org = %q, want org_beta", got)
	}
}

func TestOrgExpiredSessionExit3(t *testing.T) {
	t.Parallel()
	f := newAuthFake(t, authOrg("org_alpha", "Alpha Org", "active"), authOrg("org_beta", "Beta Org", "active"))
	h := f.harness(t)
	seedConfig(t, h, "default", map[string]*config.Profile{"default": f.sessionProfile("org_alpha", "Alpha Org")})
	f.orgsStatus = http.StatusUnauthorized

	for _, args := range [][]string{{"org", "use", "Beta Org"}, {"org", "list"}} {
		code, stdout, stderr := h.run(args...)
		if code != ExitUnauthenticated {
			t.Fatalf("%v exit=%d, want 3; stderr=%s", args, code, stderr)
		}
		if stdout != "" || !strings.Contains(stderr, "Kibotos session expired or was revoked") ||
			!strings.Contains(stderr, "Run `kibo login` to sign in again.") {
			t.Fatalf("%v unexpected output stdout=%q stderr=%q", args, stdout, stderr)
		}
	}

	// Not signed in at all.
	h2 := f.harness(t)
	code, _, stderr := h2.run("org", "use", "org_alpha")
	if code != ExitUnauthenticated || !strings.Contains(stderr, "not signed in to Kibotos") ||
		!strings.Contains(stderr, "Run `kibo login` to sign in.") {
		t.Fatalf("signed-out org use: code=%d stderr=%s", code, stderr)
	}
}

func TestOrgUseNoInputZeroHTTP(t *testing.T) {
	t.Parallel()
	f := newAuthFake(t, authOrg("org_alpha", "Alpha Org", "active"), authOrg("org_beta", "Beta Org", "active"))
	h := f.harness(t)
	seedConfig(t, h, "default", map[string]*config.Profile{"default": f.sessionProfile("org_alpha", "Alpha Org")})
	empty := f.harness(t)

	for _, tc := range []struct {
		name string
		h    *testHarness
		args []string
	}{
		{"no-input", h, []string{"org", "use", "--no-input"}},
		{"json", h, []string{"org", "use", "--json"}},
		{"signed-out", empty, []string{"org", "use", "--no-input"}},
	} {
		code, stdout, stderr := tc.h.run(tc.args...)
		if code != ExitUsage || stdout != "" || !strings.Contains(stderr, "Pass an organization ID or name") {
			t.Fatalf("%s: code=%d stdout=%q stderr=%q", tc.name, code, stdout, stderr)
		}
	}
	if n := f.consoleRequests(); n != 0 {
		t.Fatalf("console requests = %d, want 0", n)
	}
}

func TestOrgUseNameMatching(t *testing.T) {
	t.Parallel()
	f := newAuthFake(t,
		authOrg("org_alpha", "Alpha Org", "active"),
		authOrg("org_t1", "Team", "active"),
		authOrg("org_t2", "team", "active"),
		authOrg("org_d1", "Dup", "active"),
		authOrg("org_d2", "Dup", "active"),
	)
	h := f.harness(t)
	seedConfig(t, h, "default", map[string]*config.Profile{"default": f.sessionProfile("org_alpha", "Alpha Org")})

	saved := func() string { return loadConfig(t, h).Profiles["default"].OrganizationID }

	// Exact name beats a case-insensitive match.
	if code, _, stderr := h.run("org", "use", "Team", "--json"); code != ExitOK || saved() != "org_t1" {
		t.Fatalf("exact name: code=%d saved=%s stderr=%s", code, saved(), stderr)
	}
	// ID is matched first.
	if code, _, stderr := h.run("org", "use", "org_t2", "--json"); code != ExitOK || saved() != "org_t2" {
		t.Fatalf("id: code=%d saved=%s stderr=%s", code, saved(), stderr)
	}
	// Unique case-insensitive name.
	if code, _, stderr := h.run("org", "use", "alpha org", "--json"); code != ExitOK || saved() != "org_alpha" {
		t.Fatalf("folded name: code=%d saved=%s stderr=%s", code, saved(), stderr)
	}
	// Non-interactive ambiguity: exit 2 with candidates.
	code, stdout, stderr := h.run("org", "use", "Dup", "--no-input")
	if code != ExitUsage || stdout != "" || !strings.Contains(stderr, "org_d1") || !strings.Contains(stderr, "org_d2") {
		t.Fatalf("ambiguous: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	code, _, stderr = h.run("org", "use", "Dup", "--json")
	if code != ExitUsage || !strings.Contains(stderr, `"code": "ambiguous_name"`) || !strings.Contains(stderr, `"candidates"`) {
		t.Fatalf("ambiguous json: code=%d stderr=%q", code, stderr)
	}
	// Interactive ambiguity: picker.
	code, _, stderr = h.runInteractive("2\n", "org", "use", "Dup")
	if code != ExitOK || saved() != "org_d2" || !strings.Contains(stderr, `Multiple organizations named "Dup":`) {
		t.Fatalf("picker: code=%d saved=%s stderr=%s", code, saved(), stderr)
	}
	// Unknown.
	code, _, stderr = h.run("org", "use", "nope")
	if code != ExitError || !strings.Contains(stderr, `organization "nope" not found`) {
		t.Fatalf("not found: code=%d stderr=%s", code, stderr)
	}
}

func TestOrgAndProfileUseAlreadyUsing(t *testing.T) {
	t.Parallel()
	f := newAuthFake(t, authOrg("org_alpha", "Alpha Org", "active"), authOrg("org_gamma", "Gamma Org", "suspended"))
	h := f.harness(t)
	seedConfig(t, h, "default", map[string]*config.Profile{"default": f.sessionProfile("org_alpha", "Alpha Org")})

	code, stdout, stderr := h.runInteractive("", "org", "use")
	if code != ExitOK || stdout != "Already using organization Alpha Org (org_alpha).\n" {
		t.Fatalf("org use already: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if strings.Contains(stderr, "Select active organization") {
		t.Fatalf("picker shown for single eligible org: %s", stderr)
	}

	// JSON prints the organization object instead of the sentence.
	code, stdout, _ = h.runInteractive("", "org", "use", "org_alpha", "--json")
	var obj map[string]any
	if code != ExitOK || json.Unmarshal([]byte(stdout), &obj) != nil || obj["organization_id"] != "org_alpha" {
		t.Fatalf("org use --json already: code=%d stdout=%q", code, stdout)
	}

	// Different stored org: switch directly without a picker.
	seedConfig(t, h, "default", map[string]*config.Profile{"default": f.sessionProfile("org_old", "Old Org")})
	code, stdout, stderr = h.runInteractive("", "org", "use")
	if code != ExitOK || stdout != "Active organization set to Alpha Org (org_alpha).\n" || strings.Contains(stderr, "Select") {
		t.Fatalf("org use switch: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	// profile use with only one profile that is already current.
	code, stdout, stderr = h.runInteractive("", "profile", "use")
	if code != ExitOK || stdout != "Already using profile \"default\".\n" {
		t.Fatalf("profile use already: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if strings.Contains(stderr, "Select") {
		t.Fatalf("picker shown for single profile: %s", stderr)
	}

	// KIBO_PROFILE override warns on stderr.
	h.env["KIBO_PROFILE"] = "other"
	code, stdout, stderr = h.runInteractive("", "profile", "use")
	if code != ExitOK || !strings.Contains(stderr, "KIBO_PROFILE=other overrides the active profile in this shell.") {
		t.Fatalf("profile use env warn: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if strings.Contains(stdout, "KIBO_PROFILE") {
		t.Fatalf("warning leaked to stdout: %q", stdout)
	}
}

func TestLogoutKeepsProfileURLs(t *testing.T) {
	t.Parallel()
	f := newAuthFake(t, authOrg("org_alpha", "Alpha Org", "active"))
	h := f.harness(t)
	seedConfig(t, h, "default", map[string]*config.Profile{
		"default": f.sessionProfile("org_alpha", "Alpha Org"),
		"work":    {APIKey: "kb_work_key_12345678", APIURL: "https://api.work.example/v1"},
	})

	code, stdout, stderr := h.run("logout", "--json")
	if code != ExitOK {
		t.Fatalf("logout exit=%d stderr=%s", code, stderr)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out["credentials_removed"] != true || out["session_revoked"] != true || out["removed"] != true || out["profile"] != "default" {
		t.Fatalf("logout json = %v", out)
	}
	if _, ok := out["revoke_error"]; ok {
		t.Fatalf("revoke_error should be omitted: %v", out)
	}

	cfg := loadConfig(t, h)
	if cfg.CurrentProfile != "default" {
		t.Fatalf("current profile = %q, logout must not switch profiles", cfg.CurrentProfile)
	}
	p := cfg.Profiles["default"]
	if p == nil {
		t.Fatalf("profile removed by logout")
	}
	if p.AccessToken != "" || p.SessionID != "" || p.APIKey != "" || p.KeyID != "" || p.UserID != "" || p.UserName != "" || p.UserEmail != "" {
		t.Fatalf("credentials not cleared: %+v", p)
	}
	if p.APIURL != f.api.URL+"/v1" || p.ConsoleURL != f.console.URL || p.OrganizationID != "org_alpha" || p.OrganizationName != "Alpha Org" {
		t.Fatalf("urls/org not preserved: %+v", p)
	}
	if cfg.Profiles["work"] == nil || cfg.Profiles["work"].APIKey == "" {
		t.Fatalf("other profile touched: %+v", cfg.Profiles["work"])
	}

	// Second logout: nothing to remove, no revoke attempted (null).
	before := f.consoleRequests()
	code, stdout, _ = h.run("logout", "--json")
	out = nil
	if code != ExitOK || json.Unmarshal([]byte(stdout), &out) != nil {
		t.Fatalf("second logout: code=%d stdout=%q", code, stdout)
	}
	if v, ok := out["session_revoked"]; !ok || v != nil || out["credentials_removed"] != false {
		t.Fatalf("second logout json = %v", out)
	}
	if f.consoleRequests() != before {
		t.Fatalf("second logout hit the console")
	}

	// Human output.
	seedConfig(t, h, "default", map[string]*config.Profile{"default": f.sessionProfile("org_alpha", "Alpha Org")})
	code, stdout, _ = h.run("logout")
	if code != ExitOK || stdout != "Logged out of profile \"default\".\n" {
		t.Fatalf("human logout: code=%d stdout=%q", code, stdout)
	}

	// API key profile: hint that the key itself stays valid; no revoke request.
	seedConfig(t, h, "ci", map[string]*config.Profile{"ci": {APIKey: "kb_ci_key_123456789", APIURL: "https://api.ci.example/v1"}})
	before = f.consoleRequests()
	code, stdout, stderr = h.run("logout", "--json")
	out = nil
	if code != ExitOK || json.Unmarshal([]byte(stdout), &out) != nil || out["credentials_removed"] != true || out["session_revoked"] != nil {
		t.Fatalf("api key logout: code=%d stdout=%q", code, stdout)
	}
	if !strings.Contains(stderr, "The API key itself remains valid; revoke it in the Kibotos Console if you no longer need it.") {
		t.Fatalf("missing API key hint: %q", stderr)
	}
	if f.consoleRequests() != before {
		t.Fatalf("api key logout hit the console")
	}

	// Env key still authenticates.
	seedConfig(t, h, "default", map[string]*config.Profile{"default": f.sessionProfile("org_alpha", "Alpha Org")})
	h.env["KIBOTOS_API_KEY"] = "kb_env_key_123456789"
	_, _, stderr = h.run("logout", "--json")
	if !strings.Contains(stderr, "KIBOTOS_API_KEY is still set, so kibo keeps authenticating with it.") {
		t.Fatalf("missing env key warning: %q", stderr)
	}
}

func TestLogoutRevokeFailureWarns(t *testing.T) {
	t.Parallel()
	f := newAuthFake(t, authOrg("org_alpha", "Alpha Org", "active"))
	f.logoutStatus = http.StatusInternalServerError
	h := f.harness(t)
	seedConfig(t, h, "default", map[string]*config.Profile{"default": f.sessionProfile("org_alpha", "Alpha Org")})

	code, stdout, stderr := h.run("logout", "--json")
	if code != ExitOK {
		t.Fatalf("logout exit=%d stderr=%s", code, stderr)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out["session_revoked"] != false || out["credentials_removed"] != true {
		t.Fatalf("logout json = %v", out)
	}
	if s, _ := out["revoke_error"].(string); !strings.Contains(s, "500") {
		t.Fatalf("revoke_error = %v", out["revoke_error"])
	}
	for _, want := range []string{
		"Warning: Kibotos could not revoke the session on the server: server returned HTTP 500. Local",
		"Local credentials were removed; revoke the session in Account → Sessions if it is still listed.",
	} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("stderr missing %q:\n%s", want, stderr)
		}
	}
	if strings.Contains(stderr, "device authorization") {
		t.Fatalf("logout warning uses device-authorization wording:\n%s", stderr)
	}
	if loadConfig(t, h).Profiles["default"].AccessToken != "" {
		t.Fatalf("local credentials must be removed even when revoke fails")
	}
}

func TestProfileDeleteAnnouncesSwitch(t *testing.T) {
	t.Parallel()
	h := newTestHarness(t, http.DefaultClient)
	mk := func() map[string]*config.Profile {
		return map[string]*config.Profile{
			"default": {APIKey: "kb_a_key_123456789"},
			"work":    {APIKey: "kb_b_key_123456789"},
			"zzz":     {APIKey: "kb_c_key_123456789"},
		}
	}

	// Deleting the active profile announces the new one, even under -q.
	seedConfig(t, h, "default", mk())
	code, stdout, stderr := h.run("profile", "delete", "default", "--yes", "-q")
	if code != ExitOK || stdout != "default\n" || !strings.Contains(stderr, `Active profile is now "work".`) {
		t.Fatalf("delete active: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if got := loadConfig(t, h).CurrentProfile; got != "work" {
		t.Fatalf("current = %q", got)
	}

	// The picker preselects the first non-current profile (not the active one).
	seedConfig(t, h, "default", mk())
	code, _, stderr = h.runInteractive("\ny\n", "profile", "delete")
	cfg := loadConfig(t, h)
	if code != ExitOK || cfg.Profiles["work"] != nil || cfg.Profiles["default"] == nil || cfg.CurrentProfile != "default" {
		t.Fatalf("picker default: code=%d profiles=%v current=%q stderr=%s", code, cfg.Profiles, cfg.CurrentProfile, stderr)
	}
	if strings.Contains(stderr, "Active profile is now") {
		t.Fatalf("announced a switch although active profile was kept: %s", stderr)
	}

	// Last profile.
	seedConfig(t, h, "default", map[string]*config.Profile{"default": {APIKey: "kb_a_key_123456789"}})
	code, _, stderr = h.run("profile", "delete", "default", "--yes", "--json")
	if code != ExitOK || !strings.Contains(stderr, "No profiles remain. Run `kibo login` to sign in.") {
		t.Fatalf("delete last: code=%d stderr=%q", code, stderr)
	}
}

func TestOrgFlagRejectedForAPIKey(t *testing.T) {
	t.Parallel()
	f := newAuthFake(t)
	h := f.harness(t)
	h.env["KIBOTOS_API_URL"] = f.api.URL + "/v1"
	h.env["KIBOTOS_API_KEY"] = "kb_env_key_123456789"

	wantMsg := "--org applies only to signed-in user sessions; API keys are fixed to one organization"
	wantHint := "Remove --org, or run `kibo login` to use a user session."
	check := func(name string, h *testHarness, args ...string) {
		t.Helper()
		before := f.apiHits.Load()
		code, stdout, stderr := h.run(args...)
		if code != ExitUsage || stdout != "" || !strings.Contains(stderr, wantMsg) || !strings.Contains(stderr, wantHint) {
			t.Fatalf("%s: code=%d stdout=%q stderr=%q", name, code, stdout, stderr)
		}
		if f.apiHits.Load() != before {
			t.Fatalf("%s: sent HTTP requests", name)
		}
	}
	check("env key", h, "zone", "list", "--org", "org_x")
	check("whoami", h, "whoami", "--org", "org_x")

	// Key from the flag.
	h2 := f.harness(t)
	h2.env["KIBOTOS_API_URL"] = f.api.URL + "/v1"
	check("flag key", h2, "zone", "list", "--api-key", "kb_flag_key_123456789", "--org", "org_x")

	// Key from the profile.
	h3 := f.harness(t)
	seedConfig(t, h3, "ci", map[string]*config.Profile{"ci": {APIKey: "kb_ci_key_123456789", APIURL: f.api.URL + "/v1"}})
	check("profile key", h3, "zone", "list", "--org", "org_x")

	// KIBO_ORG from the environment only warns, once.
	h4 := f.harness(t)
	h4.env["KIBOTOS_API_URL"] = f.api.URL + "/v1"
	h4.env["KIBOTOS_API_KEY"] = "kb_env_key_123456789"
	h4.env["KIBO_ORG"] = "org_x"
	code, _, stderr := h4.run("zone", "list", "--json")
	if code != ExitOK {
		t.Fatalf("KIBO_ORG warn: code=%d stderr=%s", code, stderr)
	}
	warn := "KIBO_ORG is ignored for API keys; an API key is fixed to one organization."
	if strings.Count(stderr, warn) != 1 {
		t.Fatalf("warning count = %d in %q", strings.Count(stderr, warn), stderr)
	}
}

func TestProfileListEffectiveProfile(t *testing.T) {
	t.Parallel()
	h := newTestHarness(t, http.DefaultClient)
	seedConfig(t, h, "default", map[string]*config.Profile{
		"default": {APIKey: "kb_a_key_123456789"},
		"work":    {APIKey: "kb_b_key_123456789"},
	})

	type listOut struct {
		CurrentProfile         string `json:"current_profile"`
		EffectiveProfile       string `json:"effective_profile"`
		EffectiveProfileSource string `json:"effective_profile_source"`
		Profiles               []struct {
			Name   string `json:"name"`
			Active bool   `json:"active"`
		} `json:"profiles"`
	}
	run := func(args ...string) listOut {
		t.Helper()
		code, stdout, stderr := h.run(args...)
		if code != ExitOK {
			t.Fatalf("%v exit=%d stderr=%s", args, code, stderr)
		}
		var out listOut
		if err := json.Unmarshal([]byte(stdout), &out); err != nil {
			t.Fatalf("decode %q: %v", stdout, err)
		}
		return out
	}

	out := run("profile", "list", "--json")
	if out.CurrentProfile != "default" || out.EffectiveProfile != "default" || out.EffectiveProfileSource != "config" {
		t.Fatalf("config source: %+v", out)
	}

	h.env["KIBO_PROFILE"] = "work"
	out = run("profile", "list", "--json")
	if out.CurrentProfile != "default" || out.EffectiveProfile != "work" || out.EffectiveProfileSource != "env" {
		t.Fatalf("env source: %+v", out)
	}
	for _, p := range out.Profiles {
		if p.Active != (p.Name == "work") {
			t.Fatalf("active marker wrong: %+v", out.Profiles)
		}
	}

	out = run("profile", "list", "--json", "--profile", "default")
	if out.EffectiveProfile != "default" || out.EffectiveProfileSource != "flag" {
		t.Fatalf("flag source: %+v", out)
	}

	// Table marker follows the effective profile.
	_, stdout, _ := h.run("profile", "list")
	for _, line := range strings.Split(stdout, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 1 && fields[0] == "*" && fields[1] != "work" {
			t.Fatalf("table marks %q as active: %s", fields[1], stdout)
		}
	}
	if !strings.Contains(stdout, "*") {
		t.Fatalf("no active marker: %s", stdout)
	}
}

func TestWhoamiSourceAnnotations(t *testing.T) {
	t.Parallel()
	f := newAuthFake(t)
	h := f.harness(t)
	seedConfig(t, h, "default", map[string]*config.Profile{
		"default": f.sessionProfile("org_alpha", "Alpha Org"),
		"work":    f.sessionProfile("org_alpha", "Alpha Org"),
	})

	h.env["KIBO_PROFILE"] = "work"
	h.env["KIBO_ORG"] = "org_beta"
	code, stdout, stderr := h.run("whoami", "--offline")
	if code != ExitOK || !strings.Contains(stdout, "work (from KIBO_PROFILE)") || !strings.Contains(stdout, "org_beta (from KIBO_ORG)") {
		t.Fatalf("env annotations: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	// Flags are typed by the user: no annotation.
	code, stdout, _ = h.run("whoami", "--offline", "--profile", "default", "--org", "org_beta")
	if code != ExitOK || strings.Contains(stdout, "(from ") {
		t.Fatalf("flag annotations: code=%d stdout=%q", code, stdout)
	}

	code, stdout, _ = h.run("whoami", "--offline", "-q")
	if code != ExitOK || stdout != "work\n" {
		t.Fatalf("whoami -q: code=%d stdout=%q", code, stdout)
	}
}

func TestOrganizationHelpers(t *testing.T) {
	t.Parallel()
	orgs := []auth.OrganizationSummary{
		{ID: "org_a", DisplayName: "Alpha", Status: "active"},
		{ID: "org_b", DisplayName: "Team", Status: "active"},
		{ID: "org_c", DisplayName: "team", Status: "active"},
		{ID: "org_s", DisplayName: "Sleepy", Status: "suspended"},
		{ID: "org_p", DisplayName: "New", Status: "provisioning"},
		{ID: "org_f", DisplayName: "Later", Status: "a status of a later version"},
	}
	if got := eligibleOrganizations(orgs); len(got) != 4 || got[3].ID != "org_f" {
		t.Fatalf("eligible = %+v", got)
	}

	if m, c := matchOrganizations(orgs, "org_c"); m == nil || m.ID != "org_c" || c != nil {
		t.Fatalf("id match = %v %v", m, c)
	}
	if m, _ := matchOrganizations(orgs, "Team"); m == nil || m.ID != "org_b" {
		t.Fatalf("exact match = %v", m)
	}
	if m, c := matchOrganizations(orgs, "TEAM"); m != nil || len(c) != 2 {
		t.Fatalf("folded ambiguity = %v %v", m, c)
	}
	if m, c := matchOrganizations(orgs, "alpha"); m == nil || m.ID != "org_a" || c != nil {
		t.Fatalf("folded unique = %v %v", m, c)
	}
	if m, c := matchOrganizations(orgs, "nope"); m != nil || c != nil {
		t.Fatalf("no match = %v %v", m, c)
	}

	// Suspended organizations are never selected.
	if _, ok := selectLoginOrganization(orgs, "Sleepy", ""); ok {
		t.Fatalf("suspended org selected by name")
	}
	if o, ok := selectLoginOrganization(orgs, "", "org_c"); !ok || o.ID != "org_c" {
		t.Fatalf("preferred = %v %v", o, ok)
	}
	if _, ok := selectLoginOrganization(orgs, "New", ""); ok {
		t.Fatalf("an organization that is not ready was selected by name")
	}
	if _, ok := selectLoginOrganization(orgs, "", "org_s"); ok {
		t.Fatalf("suspended preferred org selected")
	}
	only := []auth.OrganizationSummary{orgs[0], orgs[3]}
	if o, ok := selectLoginOrganization(only, "", ""); !ok || o.ID != "org_a" {
		t.Fatalf("single eligible = %v %v", o, ok)
	}

	var ce *CLIError
	if err := consoleSessionError(&auth.DeviceAuthError{Status: 401}); !errors.As(err, &ce) || ce.ExitCode != ExitUnauthenticated {
		t.Fatalf("401 not mapped: %v", err)
	}
	plain := &auth.DeviceAuthError{Status: 500}
	if consoleSessionError(plain) != error(plain) {
		t.Fatalf("non-401 must pass through")
	}
}

func TestResolvedSources(t *testing.T) {
	t.Parallel()
	env := map[string]string{}
	store := config.NewStoreAt(t.TempDir()+"/c.json", func(k string) string { return env[k] })
	cfg := &config.Config{CurrentProfile: "work", Profiles: map[string]*config.Profile{
		"work": {AccessToken: "kbs_tok_123456789", OrganizationID: "org_p"},
	}}
	res := store.Resolve(cfg, config.Overrides{})
	if res.ProfileSource != "config" || res.OrgSource != "profile" {
		t.Fatalf("config/profile: %+v", res)
	}
	if res := store.Resolve(&config.Config{}, config.Overrides{}); res.ProfileSource != "default" || res.OrgSource != "" {
		t.Fatalf("default: %+v", res)
	}
	env["KIBO_PROFILE"], env["KIBO_ORG"] = "work", "org_e"
	if res := store.Resolve(cfg, config.Overrides{}); res.ProfileSource != "env" || res.OrgSource != "env" {
		t.Fatalf("env: %+v", res)
	}
	if res := store.Resolve(cfg, config.Overrides{Profile: "work", Org: "org_f"}); res.ProfileSource != "flag" || res.OrgSource != "flag" {
		t.Fatalf("flag: %+v", res)
	}
}

func TestLoginSuspendedServerDefaultNotSaved(t *testing.T) {
	t.Parallel()
	// The fake server reports org_alpha as its default; it is suspended here.
	f := newAuthFake(t,
		authOrg("org_alpha", "Alpha Org", "suspended"),
		authOrg("org_beta", "Beta Org", "active"),
		authOrg("org_gamma", "Gamma Org", "active"),
	)
	h := f.harness(t)
	code, _, stderr := h.run("login", "--console-url", f.console.URL, "-q")
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	if got := loadConfig(t, h).Profiles["default"].OrganizationID; got != "org_beta" {
		t.Fatalf("saved org = %q, want first eligible org_beta", got)
	}

	// No eligible organization: today's behavior (keep the server default).
	f.mu.Lock()
	f.orgs = []map[string]any{authOrg("org_alpha", "Alpha Org", "suspended")}
	f.mu.Unlock()
	code, _, stderr = h.run("login", "--console-url", f.console.URL, "--profile", "none", "-q")
	if code != ExitOK || loadConfig(t, h).Profiles["none"].OrganizationID != "org_alpha" {
		t.Fatalf("no eligible: code=%d stderr=%s", code, stderr)
	}
}

func TestLoginOrgFlagAmbiguousNameWarns(t *testing.T) {
	t.Parallel()
	f := newAuthFake(t,
		authOrg("org_alpha", "Alpha Org", "active"),
		authOrg("org_d1", "Dup", "active"),
		authOrg("org_d2", "Dup", "active"),
	)
	h := f.harness(t)
	code, _, stderr := h.run("login", "--console-url", f.console.URL, "--org", "Dup", "-q")
	want := "Organization name \"Dup\" matches several organizations; using Alpha Org (org_alpha). Pass the organization ID, or switch with `kibo org use`."
	if code != ExitOK || !strings.Contains(stderr, want) || strings.Contains(stderr, "not available") {
		t.Fatalf("code=%d stderr=%s", code, stderr)
	}
}

func TestProfileUseNoWarningWhenEnvEqual(t *testing.T) {
	t.Parallel()
	h := newTestHarness(t, http.DefaultClient)
	seedConfig(t, h, "default", map[string]*config.Profile{"default": {APIKey: "kb_a_key_123456789"}})
	h.env["KIBO_PROFILE"] = "default"
	code, _, stderr := h.run("profile", "use", "default")
	if code != ExitOK || strings.Contains(stderr, "overrides") {
		t.Fatalf("code=%d stderr=%s", code, stderr)
	}
}

func TestDesktopOrgFlagWithSavedAPIKeyOrg(t *testing.T) {
	t.Parallel()
	f := newAuthFake(t)
	h := f.harness(t)
	seedConfig(t, h, "ci", map[string]*config.Profile{"ci": {
		APIKey: "kb_ci_key_123456789", APIURL: f.api.URL + "/v1", OrganizationID: "org_known",
	}})

	// A different organization is rejected before any request.
	before := f.apiHits.Load()
	code, _, stderr := h.run("desktop", "wks_1", "--no-input", "--json", "--org", "org_other")
	if code != ExitUsage || !strings.Contains(stderr, "--org applies only to signed-in user sessions") {
		t.Fatalf("conflict: code=%d stderr=%s", code, stderr)
	}
	if f.apiHits.Load() != before {
		t.Fatalf("conflicting --org sent requests")
	}

	// The saved organization is accepted (the command proceeds to the API).
	_, _, stderr = h.run("desktop", "wks_1", "--no-input", "--json", "--org", "org_known")
	if strings.Contains(stderr, "--org applies only") || f.apiHits.Load() == before {
		t.Fatalf("matching --org should pass the check: hits=%d stderr=%s", f.apiHits.Load()-before, stderr)
	}
}

func TestEnvOrgPrecedenceNamesKiboOrg(t *testing.T) {
	t.Parallel()
	h := newTestHarness(t, nil)
	seedConfig(t, h, "default", map[string]*config.Profile{"default": {AccessToken: "tok_123456789", OrganizationID: "org_real"}})
	h.env["KIBO_ORG"], h.env["KIBOTOS_ORG"] = "org_a", "org_b"
	code, stdout, stderr := h.run("whoami", "--offline")
	if code != ExitOK || !strings.Contains(stdout, "org_a (from KIBO_ORG)") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestEnvSourceUsesTheVariableThatWasSet(t *testing.T) {
	t.Parallel()
	for _, names := range [][2]string{{"KIBO_PROFILE", "KIBO_ORG"}, {"KIBOTOS_PROFILE", "KIBOTOS_ORG"}} {
		profileVar, orgVar := names[0], names[1]
		t.Run(profileVar, func(t *testing.T) {
			t.Parallel()
			h := newTestHarness(t, nil)
			h.env["KIBOTOS_API_KEY"] = "kb_test_key_123456789"
			seedConfig(t, h, "default", map[string]*config.Profile{"work": {APIKey: "kb_test_key_123456789", OrganizationID: "org_real", OrganizationName: "Real Org"}})
			h.env[profileVar] = "work"
			code, stdout, stderr := h.run("whoami", "--offline")
			if code != ExitOK || !strings.Contains(stdout, "work (from "+profileVar+")") {
				t.Fatalf("profile: code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
			h.env[orgVar] = "org_x"
			code, stdout, stderr = h.run("whoami", "--offline")
			if code != ExitOK || !strings.Contains(stderr, orgVar+" is ignored for API keys") {
				t.Fatalf("org warning: code=%d stderr=%q", code, stderr)
			}
			// A session credential shows the organization source.
			h2 := newTestHarness(t, nil)
			seedConfig(t, h2, "default", map[string]*config.Profile{"default": {AccessToken: "tok_123456789", OrganizationID: "org_real"}})
			h2.env[orgVar] = "org_x"
			code, stdout, stderr = h2.run("whoami", "--offline")
			if code != ExitOK || !strings.Contains(stdout, "org_x (from "+orgVar+")") {
				t.Fatalf("org: code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
		})
	}
}
