//go:build e2e

package e2e

import (
	"cmp"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestHelp(t *testing.T) {
	t.Parallel()
	check(t, strings.Contains(kibo(t, "help", "workspace", "create"), "kibo workspace create"), "help shows another command")
	for _, shell := range []string{"bash", "zsh", "fish", "powershell"} {
		check(t, strings.Contains(kibo(t, "completion", shell), "kibo"), "no completion for %s", shell)
	}
	version := asJSON(t, "version")
	check(t, version["version"] != "" && strings.Contains(kibo(t, "version"), fmt.Sprint(version["version"])), "version %v", version)
	failure := fails(t, 2, "invalid_usage", "workspace", "lsit")
	check(t, strings.Contains(fmt.Sprint(failure["hint"]), "kibo workspace list"), "hint %v", failure["hint"])
}

// signedIn returns a kibo with an own configuration and without variables.
func signedIn(t *testing.T) func(args ...string) call {
	t.Helper()
	config := t.TempDir()
	return func(args ...string) call {
		return call{args: args, env: []string{"KIBO_CONFIG_DIR=" + config, "KIBOTOS_API_KEY=", "KIBOTOS_API_URL="}}
	}
}

func TestProfiles(t *testing.T) {
	t.Parallel()
	as := signedIn(t)
	object := func(args ...string) object {
		t.Helper()
		return parse(t, args, as(append(args, "--json")...).ok(t))
	}
	r := as("workspace", "list", "--json").try(t)
	check(t, r.code == 3 && strings.Contains(r.stderr, "kibo login"), "not signed in: %+v", r)
	r = as("login", "--api-key", "kb_wrong", "--api-url", apiURL, "--json").try(t)
	check(t, r.code == 3, "a wrong key: %+v", r)

	login := object("login", "--api-key", apiKey, "--api-url", apiURL)
	check(t, login["verified"] == true && login["profile"] == "default", "login %v", login)
	check(t, !strings.Contains(fmt.Sprint(login), apiKey), "the output has the key")
	object("login", "--api-key", apiKey, "--api-url", apiURL, "--profile", "second")
	who := object("whoami")
	check(t, who["authenticated"] == true && who["profile"] == "second" && len(who.list("zones")) > 0, "whoami %v", who)
	list := object("profile", "list")
	check(t, len(list.list("profiles")) == 2 && list["current_profile"] == "second", "profiles %v", list)
	object("profile", "use", "default")
	check(t, object("whoami", "--offline")["profile"] == "default", "the profile did not change")
	as("workspace", "list", "--label", label).ok(t)

	object("logout")
	check(t, as("workspace", "list").try(t).code == 3, "the key still works after logout")
	object("profile", "delete", "second", "--yes")
	check(t, len(object("profile", "list").list("profiles")) == 1, "the profile is still there")

	if info, err := os.Stat(filepath.Join(strings.TrimPrefix(as().env[0], "KIBO_CONFIG_DIR="), "config.json")); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("config.json: %v, %v", info, err)
	}
	note(t, "kibo login without --api-key: a person has to approve it in a browser")
}

func TestOrganizations(t *testing.T) {
	t.Parallel()
	token := os.Getenv("KIBOTOS_E2E_SESSION_TOKEN")
	if token == "" {
		skip(t, "they need a user session, set KIBOTOS_E2E_SESSION_TOKEN", "org list", "org use")
	}
	as := signedIn(t)
	console := cmp.Or(os.Getenv("KIBOTOS_E2E_CONSOLE_URL"), "https://dash.kibo.to")
	as("login", "--api-key", token, "--api-url", apiURL, "--console-url", console, "--skip-verify").ok(t)
	list := parse(t, nil, as("org", "list", "--json").ok(t)).list("organizations")
	if len(list) == 0 {
		t.Fatal("the user has no organization")
	}
	used := parse(t, nil, as("org", "use", fmt.Sprint(list[0]["id"]), "--json").ok(t))
	check(t, strings.Contains(fmt.Sprint(used), fmt.Sprint(list[0]["id"])), "used %v", used)
	as("zone", "list").ok(t)
}

// Keep the deployment suite offline with respect to GitHub. The internal
// update tests exercise downloads and replacement on a disposable executable.
func TestUpdateCommand(t *testing.T) {
	t.Parallel()
	help := kibo(t, "update", "--help")
	check(t, strings.Contains(help, "--check") && strings.Contains(help, "SHA256SUMS"), "update help: %s", help)
	fails(t, 2, "invalid_usage", "update", "unexpected", "--check")

	// Exercise a real metadata check without reaching GitHub or replacing
	// the suite's executable. A failed check must only emit the JSON error.
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || r.Host != "api.github.com:443" {
			t.Errorf("unexpected update request: %s %s", r.Method, r.Host)
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer proxy.Close()
	args := []string{"update", "--check", "--json"}
	cmd, cancel := call{args: args}.command()
	defer cancel()
	cmd.Env = append(cmd.Env, "HTTPS_PROXY="+proxy.URL, "NO_PROXY=")
	out, err := cmd.Output()
	exit, ok := err.(*exec.ExitError)
	if !ok || exit.ExitCode() != 1 || len(out) != 0 {
		t.Fatalf("update --check: stdout=%q err=%v", out, err)
	}
	if code := parse(t, args, string(exit.Stderr)).at("error", "code"); code != "update_check_failed" {
		t.Fatalf("unexpected check error: %v", code)
	}
}
