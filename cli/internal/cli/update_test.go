package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/felinics/kibotos-sdk/cli/internal/config"
)

func updateCommand(t *testing.T, opts Options, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	opts.Stdout, opts.Stderr = &out, &errOut
	code := Execute(t.Context(), args, opts)
	return code, out.String(), errOut.String()
}

func updateOptions(t *testing.T, env map[string]string, release http.RoundTripper) Options {
	t.Helper()
	lookup := func(k string) string { return env[k] }
	return Options{
		Store:     config.NewStoreAt(filepath.Join(t.TempDir(), "config.json"), lookup),
		EnvLookup: lookup, Build: BuildInfo{Version: "1.0.0"},
		InteractiveOverride: new(true), ColorOverride: new(false),
		HTTPClient: &http.Client{Transport: cliRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path != "/v1/zones" {
				t.Fatalf("unexpected API request %s", r.URL)
			}
			return updateResponse(`{"data":[{"id":"global-1","status":"available","region":"global"}]}`), nil
		})},
		ReleaseTransport: release,
	}
}

func updateResponse(body string) *http.Response {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{"Content-Type": {"application/json"}}}
}

func TestAutomaticUpdateCheck(t *testing.T) {
	for _, offline := range []bool{false, true} {
		env := map[string]string{"KIBOTOS_API_KEY": "kb_test"}
		calls := 0
		opts := updateOptions(t, env, cliRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			calls++
			if req.URL.Host != "api.github.com" || req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" {
				t.Fatalf("unexpected release request %s", req.URL)
			}
			if deadline, ok := req.Context().Deadline(); !ok || time.Until(deadline) > 2*time.Second {
				t.Fatal("no short deadline for automatic update check")
			}
			if offline {
				return nil, errors.New("offline")
			}
			return updateResponse(`{"tag_name":"v1.1.0"}`), nil
		}))
		for i := range 3 {
			code, out, errOut := updateCommand(t, opts, "zone", "list")
			if code != 0 || !strings.Contains(out, "global-1") || strings.Contains(out, "update") || calls != 1 {
				t.Fatalf("run %d: %d %q %q, checks=%d", i, code, out, errOut, calls)
			}
			if i == 0 && !offline {
				if !strings.Contains(errOut, "v1.1.0") || !strings.Contains(errOut, "kibo update") {
					t.Fatalf("missing notice: %q", errOut)
				}
			} else if errOut != "" {
				t.Fatalf("unexpected notice: %q", errOut)
			}
		}
	}
}

func TestAutomaticUpdateSkips(t *testing.T) {
	for _, tc := range []struct {
		args    string
		env     string
		version string
		tty     bool
	}{
		{"zone list --json", "", "1.0.0", true},
		{"zone list -o json", "", "1.0.0", true},
		{"zone list -q", "", "1.0.0", true},
		{"zone list --no-input", "", "1.0.0", true},
		{"zone list", "CI", "1.0.0", true},
		{"zone list", "KIBO_NO_UPDATE_CHECK", "1.0.0", true},
		{"zone list", "KIBOTOS_NO_UPDATE_CHECK", "1.0.0", true},
		{"zone list", "", "1.0.0", false},
		{"zone list", "", "1.0.0-rc.1", true},
		{"zone list", "", "", true},
		{"whoami --offline", "", "1.0.0", true},
		{"version", "", "1.0.0", true},
		{"--version", "", "1.0.0", true},
		{"completion bash", "", "1.0.0", true},
		{"update --help", "", "1.0.0", true},
	} {
		t.Run(tc.args+" "+tc.env, func(t *testing.T) {
			opts := updateOptions(t, map[string]string{"KIBOTOS_API_KEY": "kb_test", tc.env: "1"}, failTransport{t})
			opts.Build.Version = tc.version
			opts.InteractiveOverride = &tc.tty
			if code, _, errOut := updateCommand(t, opts, strings.Fields(tc.args)...); code != 0 {
				t.Fatalf("status %d: %s", code, errOut)
			}
			path, _ := opts.Store.Path()
			if entries, err := os.ReadDir(filepath.Dir(path)); err != nil || len(entries) != 0 {
				t.Fatalf("unexpected cache access: %v %v", entries, err)
			}
		})
	}
}

func TestUpdateCommand(t *testing.T) {
	calls := 0
	env := map[string]string{"CI": "1", "KIBO_NO_UPDATE_CHECK": "1"}
	opts := updateOptions(t, env, cliRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.String() != "https://api.github.com/repos/felinics/kibotos-sdk/releases/latest" {
			t.Fatalf("unexpected download %s", req.URL)
		}
		return updateResponse(`{"tag_name":"v1.2.0"}`), nil
	}))
	// Check-only is explicit and independent of the profile, even if its JSON is malformed.
	path, _ := opts.Store.Path()
	if err := os.WriteFile(path, []byte("invalid"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := updateCommand(t, opts, "update", "--check", "--json")
	var r updateResult
	if err := json.Unmarshal([]byte(out), &r); err != nil || code != 0 || errOut != "" || r.Current != "1.0.0" || r.Latest != "1.2.0" || !r.Available || r.Updated {
		t.Fatalf("%d %s %s", code, out, errOut)
	}
	code, out, errOut = updateCommand(t, opts, "update", "--check", "-q")
	if code != 0 || out != "1.2.0\n" || errOut != "" || calls != 2 {
		t.Fatalf("%d %q %q calls=%d", code, out, errOut, calls)
	}
	for _, v := range []string{"1.2.0", "1.3.0"} {
		opts.Build.Version = v
		code, out, errOut = updateCommand(t, opts, "update", "--no-input")
		if code != 0 || !strings.Contains(out, "up to date") || errOut != "" {
			t.Fatalf("%d %q %q", code, out, errOut)
		}
	}
	code, out, errOut = updateCommand(t, opts, "update", "extra", "--json")
	if code != 2 || out != "" || parseErrorEnvelope(t, errOut).Hint == "" || calls != 4 {
		t.Fatalf("%d %s %s calls=%d", code, out, errOut, calls)
	}
	opts.ReleaseTransport = cliRoundTripFunc(func(*http.Request) (*http.Response, error) { return nil, errors.New("offline") })
	code, out, errOut = updateCommand(t, opts, "update", "--json")
	if code != 1 || out != "" || parseErrorEnvelope(t, errOut).Code != "update_check_failed" {
		t.Fatalf("%d %s %s", code, out, errOut)
	}
}
