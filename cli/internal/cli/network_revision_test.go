package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// revisionHarness serves a workspace with the given network JSON and records the
// bodies of PUT /network. putStatus and putBody shape the PUT answer.
func revisionHarness(t *testing.T, network string, putStatus int, putBody string) (*testHarness, *[]string) {
	t.Helper()
	var puts []string
	ws := `{"id":"wks_test","name":"dev","status":"stopped","network":` + network + `}`
	h := newTestHarness(t, &http.Client{Transport: cliRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		switch {
		case r.Method == "PUT" && r.URL.Path == wave3Workspace+"/network":
			body, _ := io.ReadAll(r.Body)
			puts = append(puts, string(body))
			w.WriteHeader(putStatus)
			_, _ = io.WriteString(w, putBody)
		case r.Method == "GET" && r.URL.Path == wave3Workspace:
			_, _ = io.WriteString(w, ws)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.RequestURI())
			w.WriteHeader(http.StatusNotFound)
		}
		return w.Result(), nil
	})})
	h.env["KIBOTOS_API_KEY"] = "kb_wave3_cli"
	return h, &puts
}

func TestNetworkExpectedRevision(t *testing.T) {
	const withRev = `{"mode":"public_internet","allow":["203.0.113.0/24"],"revision":7}`
	const noRev = `{"mode":"public_internet","allow":["203.0.113.0/24"]}`
	const done = `{"id":"wks_test","status":"stopped","network":{"mode":"public_internet"}}`
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"allow", []string{"ws", "network", "allow", "wks_test", "192.0.2.1"}},
		{"deny", []string{"ws", "network", "deny", "wks_test", "192.0.2.1"}},
		{"use-egress", []string{"ws", "network", "use-egress", "wks_test", "egr_1", "0.0.0.0/0"}},
		{"use-resolver", []string{"ws", "network", "use-resolver", "wks_test", "rsv_1"}},
		{"rule flags", []string{"ws", "network", "wks_test", "--allow", "192.0.2.1"}},
		{"deny_all", []string{"ws", "network", "wks_test", "--mode", "deny_all"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, puts := revisionHarness(t, withRev, http.StatusOK, done)
			expectSuccess(t, h, append(tc.args, "--no-wait", "--json")...)
			if len(*puts) != 1 || !strings.Contains((*puts)[0], `"expected_revision":7`) {
				t.Fatalf("PUT bodies = %q", *puts)
			}
			h, puts = revisionHarness(t, noRev, http.StatusOK, done)
			expectSuccess(t, h, append(tc.args, "--no-wait", "--json")...)
			if len(*puts) != 1 || strings.Contains((*puts)[0], "expected_revision") {
				t.Fatalf("PUT bodies without a revision = %q", *puts)
			}
		})
	}

	t.Run("mode alone keeps rules", func(t *testing.T) {
		h, puts := revisionHarness(t, `{"mode":"deny_all","revision":3}`, http.StatusOK, done)
		expectSuccess(t, h, "ws", "network", "wks_test", "--mode", "public_internet", "--no-wait", "--json")
		if len(*puts) != 1 || !strings.Contains((*puts)[0], `"expected_revision":3`) {
			t.Fatalf("PUT bodies = %q", *puts)
		}
	})

	t.Run("interactive mode picker", func(t *testing.T) {
		h, puts := revisionHarness(t, `{"mode":"deny_all","revision":3}`, http.StatusOK, done)
		guidedResult(t, h, "1\n", ExitOK, "ws", "network", "wks_test")
		if len(*puts) != 1 || !strings.Contains((*puts)[0], `"expected_revision":3`) {
			t.Fatalf("PUT bodies = %q", *puts)
		}
	})
	t.Run("deny_all after confirmation", func(t *testing.T) {
		h, puts := revisionHarness(t, withRev, http.StatusOK, done)
		_, stderr := guidedResult(t, h, "y\n", ExitOK, "ws", "network", "wks_test", "--mode", "deny_all")
		requireText(t, stderr, "remove")
		if len(*puts) != 1 || !strings.Contains((*puts)[0], `"expected_revision":7`) {
			t.Fatalf("PUT bodies = %q", *puts)
		}
	})
	t.Run("egress rule flag", func(t *testing.T) {
		h, puts := revisionHarness(t, `{"mode":"public_internet","egresses":[{"egress_id":"egr_old","destinations":["10.0.0.0/8"]}],"resolvers":[{"resolver_id":"rsv_1","path":{"type":"egress","egress_id":"egr_old"}}],"revision":5}`, http.StatusOK, done)
		expectSuccess(t, h, "ws", "network", "wks_test", "--egress", "egr_new=0.0.0.0/0", "--no-wait", "--json")
		if len(*puts) != 1 || !strings.Contains((*puts)[0], `"expected_revision":5`) || !strings.Contains((*puts)[0], `"egress_id":"egr_new"`) {
			t.Fatalf("PUT bodies = %q", *puts)
		}
	})
	t.Run("pure replacement sends none", func(t *testing.T) {
		h, puts := revisionHarness(t, withRev, http.StatusOK, done)
		expectSuccess(t, h, "ws", "network", "wks_test", "--mode", "public_internet", "--allow", "192.0.2.1", "--no-wait", "--json")
		if len(*puts) != 1 || strings.Contains((*puts)[0], "expected_revision") {
			t.Fatalf("PUT bodies = %q", *puts)
		}
	})

	t.Run("conflict", func(t *testing.T) {
		const conflict = `{"error":{"code":"conflict","message":"network policy revision mismatch","details":{"expected_revision":7,"current_revision":8}}}`
		const hint = "The network policy of dev (wks_test) changed after kibo read it. Run the command again to apply your change on top of the new policy."
		h, puts := revisionHarness(t, withRev, http.StatusConflict, conflict)
		code, stdout, stderr := h.run("ws", "network", "allow", "wks_test", "192.0.2.1", "--no-wait")
		if code != ExitError || stdout != "" || len(*puts) != 1 {
			t.Fatalf("exit %d, stdout %q, stderr %q, PUTs %q", code, stdout, stderr, *puts)
		}
		requireText(t, stderr, "network policy revision mismatch", "Hint: "+hint)

		h, _ = revisionHarness(t, withRev, http.StatusConflict, conflict)
		code, _, stderr = h.run("ws", "network", "allow", "wks_test", "192.0.2.1", "--no-wait", "--json")
		if code != ExitError {
			t.Fatalf("exit %d", code)
		}
		requireText(t, stderr, `"code": "conflict"`, `"message": "network policy revision mismatch"`, `"current_revision": 8`, hint)
	})
}

// An API key together with --org is reported before any guided question.
func TestOrgConflictBeforePrompts(t *testing.T) {
	for _, args := range [][]string{
		{"egress", "create", "--org", "org_1"},
		{"resolver", "create", "--org", "org_1"},
		{"template", "register", "--org", "org_1"},
		{"template", "revision", "register", "tpl_1", "--org", "org_1"},
	} {
		h := wave3Harness(t)
		code, stdout, stderr := h.runInteractive("\n\n\n", args...)
		if code != ExitUsage || stdout != "" {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, stdout, stderr)
		}
		requireText(t, stderr, "--org applies only to signed-in user sessions")
		rejectText(t, stderr, "Egress protocol", "DNS upstream", "Image", "Name (optional")
	}
}
