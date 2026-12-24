package cli

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/felinics/kibotos-sdk/cli/internal/config"
	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
)

const (
	desktopTestURL = "https://dash.kibo.to/desktop/wks_test"
	desktopRestart = "Desktop Pack attached; it takes effect after a restart. Run `kibo desktop wks_test --restart` to restart the workspace."
	desktopCatalog = `{"data":[{"id":"kibotos-desktop-env","provided_capabilities":["desktop.v1"]}]}`
	desktopBinding = `,"packs":[{"id":"kibotos-desktop-env","provided_capabilities":["desktop.v1"]}]}`
	desktopReady   = `{"id":"wks_test","name":"dev","status":"available","zone":"global-1"` + desktopBinding
	desktopStopped = `{"id":"wks_test","name":"dev","status":"stopped","zone":"global-1","packs":[{"id":"node-22"}]}`
)

func TestDesktopWorkspaceCreate(t *testing.T) {
	const creating = `{"id":"wks_test","status":"creating"}`
	for _, tc := range []struct {
		name, request string
		args          []string
		browserError  error
		opens         bool
	}{
		{"human with browser warning", `{"template":{"id":"debian"},"zone":"global-1","packs":[{"id":"node-22"},{"id":"kibotos-desktop-env"}]}`,
			[]string{"--pack", "node-22", "--console-url", "https://dash.example.test/", "--org", "org_create"}, errors.New("browser unavailable"), true},
		{"json with explicit Pack", `{"template":{"id":"debian"},"zone":"global-1","packs":[{"id":"kibotos-desktop-env"}]}`,
			[]string{"--pack", "kibotos-desktop-env", "--json"}, nil, false},
		{"quiet", `{"template":{"id":"debian"},"zone":"global-1","packs":[{"id":"kibotos-desktop-env"}]}`,
			[]string{"-q"}, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := wave3Harness(t,
				expectedRequest{"GET", "/v1/packs?zone=global-1", "", `{"data":[{"id":"alternate","provided_capabilities":["desktop.v1"]}],"next_page_token":"next"}`},
				expectedRequest{"GET", "/v1/packs?page_token=next&zone=global-1", "", desktopCatalog},
				expectedRequest{"POST", workspaceListPath, tc.request, creating},
				expectedRequest{"GET", wave3Workspace + "/wait?status=available&timeout=60", "", availableWorkspace},
			)
			h.openBrowserErr = tc.browserError
			args := append([]string{"ws", "create", "-t", "debian", "-z", " global-1 ", "--desktop"}, tc.args...)
			code, stdout, stderr := h.runInteractive("", args...)
			if code != ExitOK {
				t.Fatalf("exit = %d, stderr = %q", code, stderr)
			}
			if !tc.opens && len(h.openedURLs) != 0 {
				t.Fatalf("opened URLs = %v", h.openedURLs)
			}
			switch {
			case slices.Contains(tc.args, "--json"):
				var got map[string]any
				if err := json.Unmarshal([]byte(stdout), &got); err != nil || got["id"] != "wks_test" || got["status"] != "available" {
					t.Fatalf("workspace JSON = %q, error = %v", stdout, err)
				}
				rejectText(t, stdout, "desktop_url", "desktop_enabled", "Desktop URL:")
			case slices.Contains(tc.args, "-q"):
				if stdout != "wks_test\n" || stderr != "" {
					t.Fatalf("quiet output = %q, stderr = %q", stdout, stderr)
				}
			default:
				const url = "https://dash.example.test/desktop/wks_test?org=org_create"
				requireText(t, stdout, "Desktop URL: "+url+"\n")
				requireText(t, stderr, "Warning:", "browser unavailable")
				if !slices.Equal(h.openedURLs, []string{url}) {
					t.Fatalf("opened URLs = %v, want [%s]", h.openedURLs, url)
				}
			}
		})
	}

	t.Run("no wait does not open a creating workspace", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", "/v1/zones", "", `{"data":[{"id":"eu-1"},{"id":"global-1","default":true}]}`},
			expectedRequest{"GET", "/v1/packs?zone=global-1", "", `{"data":[{"id":"custom-desktop","provided_capabilities":["desktop.v1"]},{"id":"other","provided_capabilities":["desktop.v1"]}]}`},
			expectedRequest{"POST", workspaceListPath, `{"template":{"id":"debian"},"packs":[{"id":"custom-desktop"}]}`, creating},
		)
		stdout, _ := guidedResult(t, h, "", ExitOK, "ws", "create", "-t", "debian", "--desktop", "--no-wait")
		requireText(t, stdout, "Desktop URL: "+desktopTestURL)
		if len(h.openedURLs) != 0 {
			t.Errorf("opened URLs = %v", h.openedURLs)
		}
	})

	t.Run("no default zone keeps the unscoped lookup", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", "/v1/zones", "", `{"data":[{"id":"eu-1"},{"id":"global-1"}]}`},
			expectedRequest{"GET", "/v1/packs", "", desktopCatalog},
			expectedRequest{"POST", workspaceListPath, `{"template":{"id":"debian"},"packs":[{"id":"kibotos-desktop-env"}]}`, creating},
			expectedRequest{"GET", wave3Workspace + "/wait?status=available&timeout=60", "", availableWorkspace},
		)
		guidedResult(t, h, "", ExitOK, "ws", "create", "-t", "debian", "--desktop")
		if !slices.Equal(h.openedURLs, []string{desktopTestURL}) {
			t.Errorf("opened URLs = %v", h.openedURLs)
		}
	})

	t.Run("no-open skips the browser", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", "/v1/packs?zone=global-1", "", desktopCatalog},
			expectedRequest{"POST", workspaceListPath, `{"template":{"id":"debian"},"zone":"global-1","packs":[{"id":"kibotos-desktop-env"}]}`, creating},
			expectedRequest{"GET", wave3Workspace + "/wait?status=available&timeout=60", "", availableWorkspace},
		)
		stdout, _ := guidedResult(t, h, "", ExitOK, "ws", "create", "-t", "debian", "-z", "global-1", "--desktop", "--no-open")
		requireText(t, stdout, "Desktop URL: "+desktopTestURL)
		if len(h.openedURLs) != 0 {
			t.Errorf("opened URLs = %v", h.openedURLs)
		}
	})
}

func TestDesktopLocalValidation(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
		hint string
	}{
		{"empty console URL", []string{"ws", "create", "-t", "debian", "--console-url="}, "--console-url", ""},
		{"invalid console URL", []string{"desktop", "wks_test", "--console-url", "ftp://dash.example.test"}, "--console-url", ""},
		{"missing workspace", []string{"desktop"}, "workspace ID or name is required", "Pass a workspace ID or name. Run `kibo workspace list --json` to see available workspaces."},
		{"blank workspace", []string{"ws", "desktop", " "}, "workspace ID or name is required", "Pass a workspace ID or name."},
		{"conflicting wait flags", []string{"desktop", "wks_test", "--wait", "--no-wait"}, "--wait and --no-wait cannot be used together", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := wave3Harness(t)
			delete(h.env, "KIBOTOS_API_KEY")
			code, stdout, stderr := h.run(append(tc.args, "--no-input", "--json")...)
			var got jsonErrorEnvelope
			if err := json.Unmarshal([]byte(stderr), &got); code != ExitUsage || stdout != "" || err != nil ||
				got.Error.Code != "invalid_usage" || !strings.Contains(got.Error.Message, tc.want) ||
				!strings.Contains(got.Error.Hint, tc.hint) {
				t.Fatalf("exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
			}
		})
	}
}

func TestDesktopPackErrors(t *testing.T) {
	t.Run("requires advertised capability", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", "/v1/packs?zone=global-1", "", `{"data":[{"id":"kibotos-desktop-env"}]}`},
		)
		code, stdout, stderr := h.run("ws", "create", "-t", "debian", "--desktop", "--zone", "global-1", "--json")
		var got jsonErrorEnvelope
		if err := json.Unmarshal([]byte(stderr), &got); code != ExitError || stdout != "" || err != nil || got.Error.Code != "desktop_pack_unavailable" {
			t.Fatalf("exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
		}
		requireText(t, got.Error.Message, "desktop.v1", "global-1")
		requireText(t, got.Error.Hint, "Run `kibo pack list` to inspect available Packs.")
	})
	t.Run("creation Pack limit", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", "/v1/zones", "", `{"data":[{"id":"global-1","default":true}]}`},
			expectedRequest{"GET", "/v1/packs?zone=global-1", "", desktopCatalog},
		)
		_, stderr := guidedResult(t, h, "", ExitUsage, "ws", "create", "-t", "debian", "--desktop", "--pack", "a", "--pack", "b", "--pack", "c", "--pack", "d")
		requireText(t, stderr, "at most four Packs")
	})
	t.Run("existing Pack limit", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", `{"id":"wks_test","status":"available","zone":"global-1","packs":[{"id":"a"},{"id":"b"},{"id":"c"},{"id":"d"}]}`},
			expectedRequest{"GET", "/v1/packs?zone=global-1", "", desktopCatalog},
		)
		_, stderr := guidedResult(t, h, "", ExitUsage, "desktop", "wks_test")
		requireText(t, stderr, "at most four Packs")
		rejectText(t, stderr, "restart it?")
	})
}

func TestDesktopPickerAlreadyEnabled(t *testing.T) {
	const legacy = `{"id":"wks_test","name":"dev","status":"available","zone":"global-1","packs":[{"id":"kibotos-desktop-env"}]}`
	h := wave3Harness(t,
		expectedRequest{"GET", workspaceListPath, "", `{"data":[` + stoppedWorkspaceJSON + `,` + legacy + `]}`},
	)
	stdout, stderr := guidedResult(t, h, "\n", ExitOK, "desktop")
	requireText(t, stderr, "Select a workspace for desktop:", "offline (wks_other)", "dev (wks_test)")
	rejectText(t, stderr, "Start it", "restart it?")
	requireText(t, stdout, "Desktop Pack:", defaultDesktopPackID, "Desktop URL:", desktopTestURL)
	if !slices.Equal(h.openedURLs, []string{desktopTestURL}) {
		t.Fatalf("opened URLs = %v", h.openedURLs)
	}
}

func TestDesktopStartStoppedWorkspace(t *testing.T) {
	const stoppedWithPack = `{"id":"wks_test","status":"stopped"` + desktopBinding
	const question = "Workspace dev (wks_test) is stopped. Attach the desktop Pack kibotos-desktop-env and start it? [Y/n]"
	for _, tc := range []struct {
		name, input string
		args        []string
		prompt, run bool
		exit        int
	}{
		{"accept", "\n", nil, true, true, ExitOK},
		{"decline start", "n\n", nil, true, false, ExitError},
		{"cancel", "", nil, true, false, ExitError},
		{"yes still asks", "\n", []string{"--yes"}, true, true, ExitOK},
		{"explicit start", "", []string{"--start", "--no-input"}, false, true, ExitOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests := []expectedRequest{
				{"GET", wave3Workspace, "", desktopStopped},
				{"GET", "/v1/packs?zone=global-1", "", desktopCatalog},
			}
			if tc.run {
				requests = append(requests,
					expectedRequest{"PUT", wave3Workspace + "/packs", `{"packs":[{"id":"node-22"},{"id":"kibotos-desktop-env"}]}`, stoppedWithPack},
					expectedRequest{"POST", wave3Workspace + "/start", "", `{"id":"wks_test","status":"starting"}`},
					expectedRequest{"GET", wave3Workspace + "/wait?status=available&timeout=60", "", desktopReady},
				)
			}
			h := wave3Harness(t, requests...)
			stdout, stderr := guidedResult(t, h, tc.input, tc.exit, append([]string{"desktop", "wks_test"}, tc.args...)...)
			if promptCount := strings.Count(stderr, question); (tc.prompt && promptCount != 1) || (!tc.prompt && promptCount != 0) {
				t.Errorf("unexpected prompt output %q", stderr)
			}
			if tc.run {
				requireText(t, stdout, desktopTestURL)
			} else if stdout != "" {
				t.Errorf("stdout after cancellation = %q", stdout)
			}
			// --no-input is not a terminal run, so it never opens the browser.
			if opens := tc.run && !slices.Contains(tc.args, "--no-input"); opens && !slices.Equal(h.openedURLs, []string{desktopTestURL}) || !opens && len(h.openedURLs) != 0 {
				t.Errorf("opened URLs = %v", h.openedURLs)
			}
		})
	}
}

func TestDesktopStoppedWithPack(t *testing.T) {
	const stoppedWithPack = `{"id":"wks_test","name":"dev","status":"stopped"` + desktopBinding
	const question = "Workspace dev (wks_test) is stopped. Start it to open the desktop? [Y/n]"
	t.Run("guided accept", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", stoppedWithPack},
			expectedRequest{"POST", wave3Workspace + "/start", "", `{"id":"wks_test","status":"starting"}`},
			expectedRequest{"GET", wave3Workspace + "/wait?status=available&timeout=60", "", desktopReady},
		)
		_, stderr := guidedResult(t, h, "\n", ExitOK, "desktop", "wks_test")
		if strings.Count(stderr, question) != 1 {
			t.Errorf("stderr = %q", stderr)
		}
		if !slices.Equal(h.openedURLs, []string{desktopTestURL}) {
			t.Errorf("opened URLs = %v", h.openedURLs)
		}
	})
	t.Run("guided decline", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", stoppedWithPack})
		guidedResult(t, h, "n\n", ExitError, "desktop", "wks_test")
	})
	t.Run("non-interactive warns and does not start", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", stoppedWithPack})
		code, stdout, stderr := h.run("desktop", "wks_test", "--no-input")
		if code != ExitOK {
			t.Fatalf("exit = %d, stderr = %q", code, stderr)
		}
		requireText(t, stdout, "Desktop URL:", desktopTestURL)
		requireText(t, stderr, "Workspace wks_test is stopped; run `kibo desktop wks_test --start` to start it.")
		if len(h.openedURLs) != 0 {
			t.Errorf("opened URLs = %v", h.openedURLs)
		}
	})
}

func TestDesktopStartingWaits(t *testing.T) {
	const starting = `{"id":"wks_test","name":"dev","status":"starting","zone":"global-1"` + desktopBinding
	h := wave3Harness(t,
		expectedRequest{"GET", wave3Workspace, "", starting},
		expectedRequest{"GET", wave3Workspace + "/wait?status=available&timeout=60", "", desktopReady},
	)
	stdout, stderr := guidedResult(t, h, "", ExitOK, "desktop", "wks_test")
	requireText(t, stdout, desktopTestURL)
	rejectText(t, stderr, "[Y/n]")
	if !slices.Equal(h.openedURLs, []string{desktopTestURL}) {
		t.Errorf("opened URLs = %v", h.openedURLs)
	}
}

func TestDesktopStoppedMissingPackDecline(t *testing.T) {
	h := wave3Harness(t,
		expectedRequest{"GET", wave3Workspace, "", desktopStopped},
		expectedRequest{"GET", "/v1/packs?zone=global-1", "", desktopCatalog},
	)
	stdout, stderr := guidedResult(t, h, "n\n", ExitError, "desktop", "wks_test")
	requireText(t, stderr, "Attach the desktop Pack kibotos-desktop-env and start it? [Y/n]")
	if stdout != "" || len(h.openedURLs) != 0 {
		t.Errorf("stdout = %q, opened = %v", stdout, h.openedURLs)
	}
}

func TestDesktopStoppingFails(t *testing.T) {
	h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", `{"id":"wks_test","status":"stopping"}`})
	_, stderr := guidedResult(t, h, "", ExitError, "desktop", "wks_test")
	requireText(t, stderr, "is stopping", "Wait for it to stop, then run `kibo desktop <workspace> --start`.")
}

func TestDesktopNoOpen(t *testing.T) {
	h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", desktopReady})
	stdout, _ := guidedResult(t, h, "", ExitOK, "desktop", "wks_test", "--no-open")
	requireText(t, stdout, "Desktop URL:", desktopTestURL)
	if len(h.openedURLs) != 0 {
		t.Errorf("opened URLs = %v", h.openedURLs)
	}
}

func TestDesktopRestartAvailableWorkspace(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		args        []string
		restart     bool
		noWait      bool
		prompt      bool
		exit        int
	}{
		{"explicit restart", "", []string{"--restart", "--json"}, true, false, false, ExitOK},
		{"restart without waiting for start", "", []string{"--restart", "--no-wait", "--wait-timeout", "15s", "--json"}, true, true, false, ExitOK},
		{"non-interactive pending", "", []string{"--json"}, false, false, false, ExitOK},
		{"guided restart", "y\n", nil, true, false, true, ExitOK},
		{"guided yes still asks", "y\n", []string{"--yes"}, true, false, true, ExitOK},
		{"guided decline", "n\n", nil, false, false, true, ExitError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests := []expectedRequest{
				{"GET", wave3Workspace, "", availableWorkspace},
				{"GET", "/v1/packs?zone=global-1", "", desktopCatalog},
			}
			if tc.exit == ExitOK {
				requests = append(requests, expectedRequest{"PUT", wave3Workspace + "/packs", `{"packs":[{"id":"kibotos-desktop-env"}]}`, desktopReady})
			}
			status := kibotos.WorkspaceStatusAvailable
			if tc.restart {
				timeout := "60"
				if tc.noWait {
					timeout = "15"
				}
				requests = append(requests,
					expectedRequest{"POST", wave3Workspace + "/stop", "", `{"id":"wks_test","status":"stopping"}`},
					expectedRequest{"GET", wave3Workspace + "/wait?status=stopped&timeout=" + timeout, "", `{"id":"wks_test","status":"stopped"}`},
					expectedRequest{"POST", wave3Workspace + "/start", "", `{"id":"wks_test","status":"starting"}`},
				)
				if tc.noWait {
					status = kibotos.WorkspaceStatusStarting
				} else {
					requests = append(requests, expectedRequest{"GET", wave3Workspace + "/wait?status=available&timeout=60", "", desktopReady})
				}
			}
			h := wave3Harness(t, requests...)
			stdout, stderr := guidedResult(t, h, tc.input, tc.exit, append([]string{"ws", "desktop", "wks_test"}, tc.args...)...)
			if tc.exit != ExitOK {
				if stdout != "" || len(h.openedURLs) != 0 {
					t.Errorf("stdout = %q, opened URLs = %v", stdout, h.openedURLs)
				}
			} else if slices.Contains(tc.args, "--json") {
				var got desktopResult
				want := desktopResult{"wks_test", status, true, defaultDesktopPackID, !tc.restart, desktopTestURL}
				if err := json.Unmarshal([]byte(stdout), &got); err != nil || got != want {
					t.Fatalf("desktop JSON = %q, want %+v, error = %v", stdout, want, err)
				}
				requireText(t, stdout, `"workspace_id"`, `"status"`, `"desktop_enabled"`, `"pack_id"`, `"restart_required"`, `"url"`)
			} else {
				requireText(t, stdout, "Desktop URL:", desktopTestURL)
				if !tc.restart {
					requireText(t, stderr, desktopRestart)
				}
			}
			promptCount := strings.Count(stderr, "Attach the desktop Pack kibotos-desktop-env to dev (wks_test) and restart it? Running processes will stop. [Y/n]")
			if (tc.prompt && promptCount != 1) || (!tc.prompt && promptCount != 0) {
				t.Errorf("unexpected prompt output %q", stderr)
			}
			if tc.exit != ExitOK {
				return
			}
			if tc.prompt && tc.restart {
				if !slices.Equal(h.openedURLs, []string{desktopTestURL}) {
					t.Errorf("opened URLs = %v", h.openedURLs)
				}
			} else if len(h.openedURLs) != 0 {
				t.Errorf("opened URLs = %v", h.openedURLs)
			}
		})
	}
}

// An earlier run attached the Pack and left the workspace running.
func TestDesktopPendingRestart(t *testing.T) {
	const question = "Restart dev (wks_test) to turn on its desktop? Running processes will stop. [Y/n]"
	restart := []expectedRequest{
		{"POST", wave3Workspace + "/stop", "", `{"id":"wks_test","status":"stopping"}`},
		{"GET", wave3Workspace + "/wait?status=stopped&timeout=60", "", `{"id":"wks_test","status":"stopped"}`},
		{"POST", wave3Workspace + "/start", "", `{"id":"wks_test","status":"starting"}`},
		{"GET", wave3Workspace + "/wait?status=available&timeout=60", "", desktopReady},
	}
	for _, tc := range []struct {
		name, input string
		args        []string
		restart     bool
		exit        int
	}{
		{"explicit restart", "", []string{"--restart", "--json"}, true, ExitOK},
		{"non-interactive", "", []string{"--json"}, false, ExitOK},
		{"guided restart", "\n", nil, true, ExitOK},
		{"guided decline", "n\n", nil, false, ExitError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests := []expectedRequest{
				{"GET", wave3Workspace, "", desktopReady},
				{"DIAL", desktopSocket, "", "!not_found"},
			}
			if tc.restart {
				requests = append(requests, restart...)
			}
			h := wave3Harness(t, requests...)
			stdout, stderr := guidedResult(t, h, tc.input, tc.exit, append([]string{"desktop", "wks_test"}, tc.args...)...)
			guided := len(tc.args) == 0
			if guided != strings.Contains(stderr, question) {
				t.Errorf("stderr = %q", stderr)
			}
			if opened := guided && tc.restart; opened != slices.Equal(h.openedURLs, []string{desktopTestURL}) {
				t.Errorf("opened URLs = %v", h.openedURLs)
			}
			if guided {
				return
			}
			var got desktopResult
			want := desktopResult{"wks_test", kibotos.WorkspaceStatusAvailable, true, defaultDesktopPackID, !tc.restart, desktopTestURL}
			if err := json.Unmarshal([]byte(stdout), &got); err != nil || got != want {
				t.Fatalf("desktop JSON = %q, want %+v, error = %v", stdout, want, err)
			}
			if tc.restart == strings.Contains(stderr, desktopRestart) {
				t.Errorf("stderr = %q", stderr)
			}
		})
	}
}

func TestDesktopQuietURLConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name, env, base, org string
		args                 []string
	}{
		{"profile", "", "https://profile.example.test", "org_saved", nil},
		{"organization override", "KIBOTOS_CONSOLE_URL", "https://env.example.test", "org%2Fa+%26", []string{"--org", "org/a &"}},
		{"short console env", "KIBO_CONSOLE_URL", "https://env.example.test", "org_saved", nil},
		{"console override", "KIBOTOS_CONSOLE_URL", "http://override.example.test/dash", "org_saved", []string{"--console-url", "http://override.example.test/dash///?from=console#home"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", desktopReady})
			if tc.env != "" {
				h.env[tc.env] = "https://env.example.test/"
			}
			savedOrg := "org_saved"
			if tc.name == "organization override" {
				// --org names the link only when the key's organization is unknown.
				savedOrg = ""
			}
			if err := h.store.Save(&config.Config{CurrentProfile: "desktop", Profiles: map[string]*config.Profile{
				"desktop": {APIKey: h.env["KIBOTOS_API_KEY"], ConsoleURL: "https://profile.example.test/", OrganizationID: savedOrg},
			}}); err != nil {
				t.Fatal(err)
			}
			code, stdout, stderr := h.run(append([]string{"desktop", "wks_test", "--no-input", "-q"}, tc.args...)...)
			if want := tc.base + "/desktop/wks_test?org=" + tc.org + "\n"; code != ExitOK || stdout != want || stderr != "" {
				t.Fatalf("exit = %d, stdout = %q, stderr = %q, want stdout = %q", code, stdout, stderr, want)
			}
		})
	}
}

func TestDesktopNameResolution(t *testing.T) {
	const exact = `{"id":"wks_exact","name":"Dev","status":"available","packs":[{"id":"custom-desktop","provided_capabilities":["desktop.v1"]}]}`
	first := expectedRequest{"GET", workspaceListPath, "", `{"data":[` + desktopReady + `],"next_page_token":"next"}`}
	second := expectedRequest{"GET", workspaceListPath + "?page_token=next", "", `{"data":[` + exact + `]}`}
	h := wave3Harness(t, first, second, first, second)
	requireText(t, expectSuccess(t, h, "desktop", "Dev", "--json"), `"workspace_id": "wks_exact"`, `"pack_id": "custom-desktop"`)
	code, stdout, stderr := h.run("desktop", "DEV", "--no-input", "--json")
	if code != ExitUsage || stdout != "" {
		t.Fatalf("exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	requireText(t, stderr, "ambiguous_name", "wks_test", "wks_exact")

	h = wave3Harness(t, expectedRequest{"GET", workspaceListPath, "", `{"data":[` + exact + `]}`})
	if stdout := expectSuccess(t, h, "desktop", "DEV", "-q"); stdout != "https://dash.kibo.to/desktop/wks_exact\n" {
		t.Fatalf("folded name URL = %q", stdout)
	}
}

func TestDesktopWarningsSurviveQuietAndJSON(t *testing.T) {
	const stoppedWithPack = `{"id":"wks_test","name":"dev","status":"stopped"` + desktopBinding
	stopped := []expectedRequest{{"GET", wave3Workspace, "", stoppedWithPack}}
	pending := []expectedRequest{
		{"GET", wave3Workspace, "", availableWorkspace},
		{"GET", "/v1/packs?zone=global-1", "", desktopCatalog},
		{"PUT", wave3Workspace + "/packs", `{"packs":[{"id":"kibotos-desktop-env"}]}`, desktopReady},
	}
	for _, tc := range []struct {
		name     string
		requests []expectedRequest
		flag     string
		warning  string
	}{
		{"stopped quiet", stopped, "-q", "Workspace wks_test is stopped; run `kibo desktop wks_test --start` to start it."},
		{"stopped json", stopped, "--json", "Workspace wks_test is stopped; run `kibo desktop wks_test --start` to start it."},
		{"restart required quiet", pending, "-q", desktopRestart},
		{"restart required json", pending, "--json", desktopRestart},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := wave3Harness(t, tc.requests...)
			code, stdout, stderr := h.run("desktop", "wks_test", "--no-input", tc.flag)
			if code != ExitOK {
				t.Fatalf("exit = %d, stderr = %q", code, stderr)
			}
			requireText(t, stderr, tc.warning)
			rejectText(t, stdout, "Warning", "stopped;", "restart the workspace")
			if tc.flag == "-q" {
				if stdout != desktopTestURL+"\n" {
					t.Fatalf("stdout = %q", stdout)
				}
			} else if !json.Valid([]byte(stdout)) {
				t.Fatalf("stdout is not JSON: %q", stdout)
			}
		})
	}
}
