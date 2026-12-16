package cli

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
)

const (
	shortcutStopped  = `{"id":"wks_test","name":"dev","status":"stopped"}`
	shortcutStopping = `{"id":"wks_test","status":"stopping"}`
	shortcutStarting = `{"id":"wks_test","status":"starting"}`
)

func TestShortcutOfflineOrchestration(t *testing.T) {
	for _, operation := range []struct {
		name, action  string
		args          []string
		mutation      expectedRequest
		readByDefault bool
		checks        []expectedRequest // read-only validation between the workspace read and the first stop
	}{
		{"resize", "resize", []string{"ws", "resize", "wks_test", "--vcpus", "4"},
			expectedRequest{"PATCH", wave3Workspace, `{"resources":{"vcpus":4}}`, shortcutStopped}, true, nil},
		{"attach", "update volumes", []string{"ws", "volume", "attach", "wks_test", "vol_new", "--mount", "/data"},
			expectedRequest{"PUT", wave3Workspace + "/volumes", `{"volumes":[{"id":"vol_new","mount_path":"/data"}]}`, shortcutStopped}, true,
			[]expectedRequest{{"GET", "/v1/volumes/vol_new", "", `{"id":"vol_new","zone":"global-1","status":"available"}`}}},
	} {
		t.Run(operation.name, func(t *testing.T) {
			const stopWait = wave3Workspace + "/wait?status=stopped&timeout=4"
			const startWait = wave3Workspace + "/wait?status=available&timeout=4"
			current := expectedRequest{"GET", wave3Workspace, "", availableWorkspace}
			before := append([]expectedRequest{current}, operation.checks...)
			sequence := append(slices.Clone(before),
				expectedRequest{"POST", wave3Workspace + "/stop", "", shortcutStopping},
				expectedRequest{"GET", stopWait, "", shortcutStopped},
				operation.mutation,
				expectedRequest{"POST", wave3Workspace + "/start", "", shortcutStarting},
				expectedRequest{"GET", startWait, "", availableWorkspace},
			)
			args := append(slices.Clone(operation.args), "--wait-timeout", "4s")
			question := "Workspace dev (wks_test) is running. Stop it, " + operation.action + ", and start it again? [Y/n]:"
			t.Run("interactive accept", func(t *testing.T) {
				stdout, stderr := guidedResult(t, wave3Harness(t, sequence...), "\n", ExitOK, args...)
				requireText(t, stdout, "available")
				requireText(t, stderr, question, "Stopping workspace", "Applying changes", "Starting workspace")
				if strings.Count(stderr, "[Y/n]") != 1 {
					t.Fatalf("expected one confirmation, got %q", stderr)
				}
			})
			t.Run("interactive decline", func(t *testing.T) {
				stdout, stderr := guidedResult(t, wave3Harness(t, before...), "n\n", ExitError, args...)
				requireText(t, stderr, question, "operation cancelled")
				rejectText(t, stderr, "Stopping workspace")
				if stdout != "" {
					t.Fatalf("stdout = %q", stdout)
				}
			})
			t.Run("explicit restart in JSON mode", func(t *testing.T) {
				h := wave3Harness(t, sequence...)
				stdout, stderr := guidedResult(t, h, "", ExitOK, append(slices.Clone(args), "--restart", "--json")...)
				requireText(t, stdout, `"status": "available"`)
				rejectText(t, stderr, "[Y/n]")
			})
			for _, flag := range []string{"--no-input", "--json", "-q", "CI"} {
				t.Run("running default "+flag, func(t *testing.T) {
					var requests []string
					h := newTestHarness(t, &http.Client{Transport: cliRoundTripFunc(func(r *http.Request) (*http.Response, error) {
						requests = append(requests, r.Method+" "+r.URL.Path)
						w := httptest.NewRecorder()
						switch {
						case operation.readByDefault && r.Method == "GET" && r.URL.Path == wave3Workspace:
							_, _ = w.WriteString(availableWorkspace)
						case len(operation.checks) > 0 && r.Method == "GET" && r.URL.Path == operation.checks[0].uri:
							_, _ = w.WriteString(operation.checks[0].response)
						case r.Method == operation.mutation.method && r.URL.Path == operation.mutation.uri:
							writeAPIError(w, http.StatusConflict, "invalid_state", "workspace must be stopped", false)
						default:
							t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
						}
						return w.Result(), nil
					})})
					h.env["KIBOTOS_API_KEY"] = "kb_shortcuts"
					invocation := slices.Clone(args)
					if flag == "CI" {
						h.env["CI"] = "true"
					} else {
						invocation = append(invocation, flag)
					}
					stdout, stderr := guidedResult(t, h, "", ExitError, invocation...)
					requireText(t, stderr, "workspace must be stopped")
					rejectText(t, stderr, "[Y/n]")
					if flag == "--json" {
						requireText(t, stderr, `"code": "invalid_state"`, `"status": 409`)
					}
					want := []string{operation.mutation.method + " " + operation.mutation.uri}
					if operation.readByDefault {
						want = append([]string{"GET " + wave3Workspace}, want...)
					}
					if len(operation.checks) > 0 {
						want = append([]string{"GET " + wave3Workspace, "GET " + operation.checks[0].uri}, want[1:]...)
					}
					if stdout != "" || !slices.Equal(requests, want) {
						t.Fatalf("requests = %v, want %v, stdout = %q", requests, want, stdout)
					}
				})
			}
		})
	}
}

func TestShortcutVolumeRemoval(t *testing.T) {
	const one = `{"id":"wks_test","name":"dev","status":"available","volumes":[{"id":"vol_old","mount_path":"/data"}]}`
	const two = `{"id":"wks_test","name":"dev","status":"available","volumes":[{"id":"vol_old","mount_path":"/data"},{"id":"vol_keep","mount_path":"/keep"}]}`
	for _, tc := range []struct {
		args     []string
		current  string
		marker   string // [y/N] when the change clears all volumes
		mutation expectedRequest
		checks   []expectedRequest
	}{
		{[]string{"volume", "detach", "wks_test", "vol_old"}, one, "y/N", expectedRequest{"PUT", wave3Workspace + "/volumes", `{"volumes":[]}`, shortcutStopped}, nil},
		{[]string{"volume", "detach", "wks_test", "vol_old"}, two, "Y/n", expectedRequest{"PUT", wave3Workspace + "/volumes", `{"volumes":[{"id":"vol_keep","mount_path":"/keep"}]}`, shortcutStopped}, nil},
		{[]string{"volumes", "set", "wks_test", "vol_new:/data"}, one, "Y/n", expectedRequest{"PUT", wave3Workspace + "/volumes", `{"volumes":[{"id":"vol_new","mount_path":"/data"}]}`, shortcutStopped},
			[]expectedRequest{{"GET", "/v1/volumes/vol_new", "", `{"id":"vol_new","zone":"global-1","status":"available"}`}}},
		{[]string{"volume", "detach", "wks_test"}, one, "y/N", expectedRequest{"DELETE", wave3Workspace + "/volume", "", shortcutStopped}, nil},
		{[]string{"volumes", "set", "wks_test", "--clear"}, one, "y/N", expectedRequest{"PUT", wave3Workspace + "/volumes", `{"volumes":[]}`, shortcutStopped}, nil},
	} {
		t.Run(strings.Join(tc.args, " ")+" "+tc.marker, func(t *testing.T) {
			get := expectedRequest{"GET", wave3Workspace, "", tc.current}
			before := append([]expectedRequest{get}, tc.checks...)
			h := wave3Harness(t, append(slices.Clone(before),
				expectedRequest{"POST", wave3Workspace + "/stop", "", shortcutStopped},
				tc.mutation,
				expectedRequest{"POST", wave3Workspace + "/start", "", availableWorkspace},
			)...)
			_, stderr := guidedResult(t, h, "y\n", ExitOK, append([]string{"ws"}, tc.args...)...)
			requireText(t, stderr, "is running. Stop it,", "and start it again? ["+tc.marker+"]:")
			if strings.Count(stderr, "[") != 1 {
				t.Fatalf("expected one confirmation, got %q", stderr)
			}
			if tc.marker == "y/N" {
				// Enter takes the default, which is No: nothing may be stopped.
				h := wave3Harness(t, before...)
				_, stderr := guidedResult(t, h, "\n", ExitError, append([]string{"ws"}, tc.args...)...)
				requireText(t, stderr, "["+tc.marker+"]:", "operation cancelled")
			}
		})
	}
}

func TestShortcutWorkspacePacks(t *testing.T) {
	const current = `{"id":"wks_test","name":"dev","status":"available","zone":"global-1","packs":[{"id":"node"},{"id":"python"}]}`
	get := expectedRequest{"GET", wave3Workspace, "", current}
	add := expectedRequest{"PUT", wave3Workspace + "/packs", `{"packs":["node","python","desk"]}`, current}
	remove := expectedRequest{"PUT", wave3Workspace + "/packs", `{"packs":["node"]}`, current}
	const question = "Workspace dev (wks_test) is running. Save the Pack changes and restart it now? [Y/n]:"
	t.Run("add and remove are incremental without an implicit restart", func(t *testing.T) {
		h := wave3Harness(t, get, add, get, remove)
		expectSuccess(t, h, "ws", "pack", "add", "wks_test", "desk", "--json")
		expectSuccess(t, h, "ws", "packs", "remove", "wks_test", "python", "--no-input")
	})
	t.Run("duplicate add and absent remove are no-ops", func(t *testing.T) {
		h := wave3Harness(t, get, get)
		expectSuccess(t, h, "ws", "packs", "add", "wks_test", "node", "--restart", "--json")
		expectSuccess(t, h, "ws", "pack", "remove", "wks_test", "desk", "--restart", "--json")
	})
	t.Run("a fifth Pack is rejected before mutation", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", `{"id":"wks_test","status":"available","packs":[{"id":"one"},{"id":"two"},{"id":"three"},{"id":"four"}]}`})
		code, _, stderr := h.run("ws", "pack", "add", "wks_test", "five", "--restart", "--json")
		if code != ExitUsage {
			t.Fatalf("exit = %d, stderr = %q", code, stderr)
		}
		requireText(t, stderr, "at most four Packs")
	})
	t.Run("interactive add filters Packs by zone and confirms once", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", workspaceListPath, "", availableWorkspaceList},
			get,
			expectedRequest{"GET", "/v1/packs?zone=global-1", "", `{"data":[{"id":"desk"}]}`},
			add,
			expectedRequest{"POST", wave3Workspace + "/stop", "", shortcutStopped},
			expectedRequest{"POST", wave3Workspace + "/start", "", availableWorkspace},
		)
		_, stderr := guidedResult(t, h, "2\n\ny\n", ExitOK, "ws", "pack", "add")
		requireText(t, stderr, "Select a workspace:", "Select a Pack to add:", question)
		if strings.Count(stderr, "[Y/n]") != 1 {
			t.Fatalf("expected one confirmation, got %q", stderr)
		}
	})
	t.Run("interactive remove can cancel before mutation", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", workspaceListPath, "", `{"data":[` + stoppedWorkspaceJSON + `,` + current + `]}`}, get,
		)
		_, stderr := guidedResult(t, h, "\n2\nn\n", ExitError, "ws", "packs", "remove")
		requireText(t, stderr, "Select a workspace with bound Packs:", "Select a bound Pack to remove:", question, "operation cancelled")
		rejectText(t, stderr, "wks_other")
	})
	t.Run("explicit Pack restart always waits stopped", func(t *testing.T) {
		h := wave3Harness(t, get, remove,
			expectedRequest{"POST", wave3Workspace + "/stop", "", shortcutStopping},
			expectedRequest{"GET", wave3Workspace + "/wait?status=stopped&timeout=4", "", shortcutStopped},
			expectedRequest{"POST", wave3Workspace + "/start", "", shortcutStarting},
		)
		stdout, stderr := guidedResult(t, h, "", ExitOK, "ws", "pack", "remove", "wks_test", "python", "--restart", "--no-wait", "--wait-timeout", "4s", "--json")
		requireText(t, stdout, `"status": "starting"`)
		rejectText(t, stderr, "[Y/n]")
	})
	t.Run("set offers restart only when the selection changes", func(t *testing.T) {
		h := wave3Harness(t, get, get)
		_, stderr := guidedResult(t, h, "", ExitOK, "ws", "packs", "set", "wks_test", "node", "python")
		requireText(t, stderr, "Packs unchanged on dev (wks_test).")
		rejectText(t, stderr, question)
		_, stderr = guidedResult(t, h, "n\n", ExitError, "ws", "packs", "set", "wks_test", "desk")
		requireText(t, stderr, question)
	})
	const tagged = `{"id":"wks_test","name":"dev","status":"stopped","zone":"global-1","packs":[{"id":"node-22","tag":"lts","revision":"r42"},{"id":"python-3.12","tag":"latest","revision":"r7"}]}`
	const taggedRunning = `{"id":"wks_test","name":"dev","status":"available","zone":"global-1","packs":[{"id":"node-22","tag":"lts","revision":"r42"}]}`
	catalog := expectedRequest{"GET", "/v1/packs?zone=global-1", "", `{"data":[{"id":"node-22","tags":{"latest":"r42","lts":"r42"}},{"id":"python-3.12"}]}`}
	t.Run("guided set keeps current on Enter", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", tagged}, catalog)
		_, stderr := guidedResult(t, h, "\n", ExitOK, "ws", "packs", "set", "wks_test")
		requireText(t, stderr, "Available Packs in global-1: node-22 (tags: latest, lts), python-3.12",
			"Pack selectors (ID, ID:tag or ID@revision; none to clear) [node-22:lts python-3.12]:",
			"Packs unchanged on dev (wks_test).")
	})
	t.Run("guided set treats a bare ID like latest", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", tagged}, catalog)
		_, stderr := guidedResult(t, h, "node-22:lts python-3.12:latest\n", ExitOK, "ws", "packs", "set", "wks_test")
		requireText(t, stderr, "Packs unchanged on dev (wks_test).")
	})
	t.Run("guided set sends a reorder", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", tagged}, catalog,
			expectedRequest{"PUT", wave3Workspace + "/packs", `{"packs":["python-3.12",{"id":"node-22","tag":"lts"}]}`, tagged})
		_, stderr := guidedResult(t, h, "python-3.12 node-22:lts\n", ExitOK, "ws", "packs", "set", "wks_test")
		rejectText(t, stderr, "Packs unchanged")
	})
	t.Run("none on running asks [y/N] once", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", taggedRunning}, catalog,
			expectedRequest{"PUT", wave3Workspace + "/packs", `{"packs":[]}`, taggedRunning},
			expectedRequest{"POST", wave3Workspace + "/stop", "", shortcutStopped},
			expectedRequest{"POST", wave3Workspace + "/start", "", availableWorkspace},
		)
		_, stderr := guidedResult(t, h, "none\ny\n", ExitOK, "ws", "packs", "set", "wks_test")
		requireText(t, stderr, "Workspace dev (wks_test) is running. Clear all Packs and restart it now? [y/N]:")
		if strings.Count(stderr, "[y/N]") != 1 || strings.Contains(stderr, "[Y/n]") || strings.Contains(stderr, "Clear all Packs on") {
			t.Fatalf("expected one [y/N] confirmation, got %q", stderr)
		}
	})
	t.Run("none on running defaults to No", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", taggedRunning}, catalog)
		_, stderr := guidedResult(t, h, "none\n\n", ExitError, "ws", "packs", "set", "wks_test")
		requireText(t, stderr, "operation cancelled")
	})
	t.Run("clear asks on a stopped workspace", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", tagged})
		_, stderr := guidedResult(t, h, "\n", ExitError, "ws", "packs", "set", "wks_test", "--clear")
		requireText(t, stderr, "Clear all Packs on dev (wks_test)? [y/N]:", "operation cancelled")
	})
	t.Run("add hides bound Packs", func(t *testing.T) {
		h := wave3Harness(t,
			get,
			expectedRequest{"GET", "/v1/packs?zone=global-1", "", `{"data":[{"id":"node"},{"id":"python"},{"id":"desk"}]}`},
			add,
			expectedRequest{"POST", wave3Workspace + "/stop", "", shortcutStopped},
			expectedRequest{"POST", wave3Workspace + "/start", "", availableWorkspace},
		)
		_, stderr := guidedResult(t, h, "\ny\n", ExitOK, "ws", "pack", "add", "wks_test")
		requireText(t, stderr, "Select a Pack to add:", "desk")
		rejectText(t, stderr, "python", "node")
	})
	t.Run("add fails when every Pack is bound", func(t *testing.T) {
		h := wave3Harness(t, get, expectedRequest{"GET", "/v1/packs?zone=global-1", "", `{"data":[{"id":"node"},{"id":"python"}]}`})
		_, stderr := guidedResult(t, h, "", ExitError, "ws", "pack", "add", "wks_test")
		requireText(t, stderr, "every Pack available in global-1 is already bound to dev (wks_test)")
	})
	t.Run("add lists only workspaces with room", func(t *testing.T) {
		const full = `{"id":"wks_full","name":"full","status":"stopped","zone":"global-1","packs":[{"id":"a"},{"id":"b"},{"id":"c"},{"id":"d"}]}`
		h := wave3Harness(t,
			expectedRequest{"GET", workspaceListPath, "", `{"data":[` + full + `,` + current + `]}`},
			get,
			expectedRequest{"GET", "/v1/packs?zone=global-1", "", `{"data":[{"id":"desk"}]}`},
			add,
			expectedRequest{"POST", wave3Workspace + "/stop", "", shortcutStopped},
			expectedRequest{"POST", wave3Workspace + "/start", "", availableWorkspace},
		)
		_, stderr := guidedResult(t, h, "\n\ny\n", ExitOK, "ws", "pack", "add")
		rejectText(t, stderr, "wks_full")
	})
	t.Run("four Packs fails before /v1/packs", func(t *testing.T) {
		const full = `{"id":"wks_test","name":"dev","status":"available","zone":"global-1","packs":[{"id":"one"},{"id":"two"},{"id":"three"},{"id":"four"}]}`
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", full})
		_, stderr := guidedResult(t, h, "", ExitUsage, "ws", "pack", "add", "wks_test")
		requireText(t, stderr, "at most four Packs", "Remove one first with `kibo ws pack remove wks_test`.")
	})
	t.Run("four Packs by name fails with the same hint", func(t *testing.T) {
		const full = `{"id":"wks_test","name":"dev","status":"available","zone":"global-1","packs":[{"id":"one"},{"id":"two"},{"id":"three"},{"id":"four"}]}`
		h := wave3Harness(t,
			expectedRequest{"GET", workspaceListPath, "", `{"data":[` + full + `]}`},
			expectedRequest{"GET", wave3Workspace, "", full},
		)
		_, stderr := guidedResult(t, h, "", ExitUsage, "ws", "pack", "add", "dev", "node")
		requireText(t, stderr, "at most four Packs", "Remove one first with `kibo ws pack remove wks_test`.")
	})
	t.Run("remove labels show tag and revision", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", tagged},
			expectedRequest{"PUT", wave3Workspace + "/packs", `{"packs":[{"id":"node-22","tag":"lts"}]}`, tagged})
		_, stderr := guidedResult(t, h, "2\n", ExitOK, "ws", "pack", "remove", "wks_test")
		requireText(t, stderr, "node-22:lts (r42)", "python-3.12 (r7)")
	})
	t.Run("--clear required without a TTY", func(t *testing.T) {
		h := wave3Harness(t)
		code, stdout, stderr := h.run("ws", "packs", "set", "wks_test", "--no-input")
		if code != ExitUsage || stdout != "" {
			t.Fatalf("exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
		}
		requireText(t, stderr, "Pass Pack selectors, or --clear to remove every Pack.")
		code, _, stderr = h.run("ws", "packs", "set", "wks_test", "node", "--clear", "--no-input")
		if code != ExitUsage {
			t.Fatalf("exit = %d, stderr = %q", code, stderr)
		}
		h = wave3Harness(t, expectedRequest{"PUT", wave3Workspace + "/packs", `{"packs":[]}`, shortcutStopped})
		expectSuccess(t, h, "ws", "packs", "set", "wks_test", "--clear", "--no-input", "--json")
	})
}

func TestShortcutWorkspaceRestart(t *testing.T) {
	t.Run("graceful restart waits for both states", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", availableWorkspace},
			expectedRequest{"POST", wave3Workspace + "/stop", "", shortcutStopping},
			expectedRequest{"GET", wave3Workspace + "/wait?status=stopped&timeout=4", "", shortcutStopped},
			expectedRequest{"POST", wave3Workspace + "/start", "", shortcutStarting},
			expectedRequest{"GET", wave3Workspace + "/wait?status=available&timeout=4", "", availableWorkspace},
		)
		stdout, _ := guidedResult(t, h, "", ExitOK, "ws", "restart", "wks_test", "--json", "--wait-timeout", "4s")
		requireText(t, stdout, `"status": "available"`)
	})
	t.Run("restart with --no-timeout", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", availableWorkspace},
			expectedRequest{"POST", wave3Workspace + "/stop", "", shortcutStopping},
			expectedRequest{"GET", wave3Workspace + "/wait?status=stopped&timeout=4", "", shortcutStopped},
			expectedRequest{"POST", wave3Workspace + "/start", `{"timeout":{"seconds":0}}`, availableWorkspace},
		)
		stdout := expectSuccess(t, h, "ws", "restart", "wks_test", "--no-timeout", "--no-wait", "--wait-timeout", "4s", "--json")
		requireText(t, stdout, `"status": "available"`)
	})
	t.Run("timeout with --no-timeout", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"POST", wave3Workspace + "/timeout", `{"seconds":0}`, availableWorkspace},
		)
		stdout := expectSuccess(t, h, "ws", "timeout", "wks_test", "--no-timeout", "--json")
		requireText(t, stdout, `"status": "available"`)
	})
	t.Run("force confirmation defaults to no", func(t *testing.T) {
		_, stderr := guidedResult(t, wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", availableWorkspace}), "\n", ExitError, "ws", "restart", "wks_test", "--force")
		requireText(t, stderr, "Force power-off workspace dev (wks_test) before starting it again? [y/N]:", "operation cancelled")
	})
	for _, confirm := range []bool{true, false} {
		name, input := "confirm", "y\n"
		args := []string{"ws", "restart", "wks_test", "--force", "--timeout", "1h", "--timeout-action", "stop", "--no-wait", "--wait-timeout", "4s"}
		if !confirm {
			name, input = "yes flag", ""
			args = append(args, "--yes")
		}
		t.Run(name, func(t *testing.T) {
			h := wave3Harness(t,
				expectedRequest{"GET", wave3Workspace, "", availableWorkspace},
				expectedRequest{"POST", wave3Workspace + "/stop", `{"force":true}`, shortcutStopping},
				expectedRequest{"GET", wave3Workspace + "/wait?status=stopped&timeout=4", "", shortcutStopped},
				expectedRequest{"POST", wave3Workspace + "/start", `{"timeout":{"seconds":3600,"action":"stop"}}`, shortcutStarting},
			)
			stdout, stderr := guidedResult(t, h, input, ExitOK, args...)
			requireText(t, stdout, "starting")
			if confirm {
				requireText(t, stderr, "[y/N]")
			} else {
				rejectText(t, stderr, "[y/N]")
			}
		})
	}
}

func TestShortcutCopy(t *testing.T) {
	const endpoint = wave3Workspace + "/files/content"
	dir := t.TempDir()
	source := filepath.Join(dir, "report.txt")
	if err := os.WriteFile(source, []byte("upload"), 0600); err != nil {
		t.Fatal(err)
	}
	h := wave3Harness(t,
		expectedRequest{"PUT", endpoint + "?create_only=true&mode=0640&path=%2Fdata%2Freport.txt&user=app", "upload", `{"path":"/data/report.txt","size_bytes":6}`},
		expectedRequest{"PUT", endpoint + "?path=.%2Freport.txt", "upload", `{"path":"./report.txt","size_bytes":6}`},
		expectedRequest{"GET", endpoint + "?path=%2Fdata%2Ftarget.txt&user=app", "", "from workspace"},
		expectedRequest{"GET", endpoint + "?path=%2Fdata%2Fother.txt", "", "other"},
		expectedRequest{"GET", endpoint + "?path=%2Fdata%2Ftarget.txt", "", "stream"},
	)
	stdout := expectSuccess(t, h, "cp", source, "wks_test:/data/", "--mode", "0640", "--user", "app", "--create-only", "--json")
	requireText(t, stdout, `"path": "/data/report.txt"`, `"size_bytes": 6`)
	expectSuccess(t, h, "cp", source, "wks_test:.")
	stdout = expectSuccess(t, h, "cp", "wks_test:/data/target.txt", dir, "--user", "app", "--json")
	requireText(t, stdout, `"path": "/data/target.txt"`, `"size_bytes": 14`)
	expectSuccess(t, h, "cp", "wks_test:/data/other.txt", dir+"/")
	for name, want := range map[string]string{"target.txt": "from workspace", "other.txt": "other"} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(got) != want {
			t.Fatalf("download %s = %q, %v", name, got, err)
		}
	}
	if stdout := expectSuccess(t, h, "cp", "wks_test:/data/target.txt", "-", "-q"); stdout != "stream" {
		t.Fatalf("stdout = %q, want stream", stdout)
	}
	for _, local := range []string{`C:\data\local.txt`, "d:/data/local.txt", "./file:name"} {
		if _, got, remote := splitCopyOperand(local); remote || got != local {
			t.Errorf("%q parsed as remote=%v, path=%q", local, remote, got)
		}
	}
}

func TestShortcutCopyUploadSizeLimit(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "oversize-")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(1<<30 + 1); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := wave3Harness(t).run("cp", f.Name(), "wks_test:/data/", "--json")
	if code != ExitUsage || stdout != "" {
		t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	requireText(t, stderr, "exceeds the 1 GiB upload limit")
}

func TestShortcutNetworkEdits(t *testing.T) {
	const allow = `,"allow":["203.0.113.0/24"]`
	const deny = `,"deny":["198.51.100.2"]`
	const egress = `,"egresses":[{"egress_id":"egr_old","destinations":["10.0.0.0/8"]}]`
	const resolver = `,"resolvers":[{"resolver_id":"rsv_old","path":{"type":"direct"}}]`
	const mode = `{"mode":"public_internet"`
	const current = `{"id":"wks_test","status":"available","network":` + mode + allow + deny + egress + resolver + `,"applied":true}}`
	const endpoint = wave3Workspace + "/network"
	for _, tc := range []struct {
		name   string
		args   []string
		fields string
	}{
		{"allow adds and deduplicates", []string{"allow", "wks_test", "203.0.113.2/24", "2001:db8::1", "2001:0db8::1"},
			`,"allow":["203.0.113.0/24","2001:db8::1"]` + deny + egress + resolver},
		{"allow removes", []string{"allow", "wks_test", "203.0.113.0/24", "--remove"}, deny + egress + resolver},
		{"deny adds", []string{"deny", "wks_test", "192.0.2.1", "198.51.100.2/32"},
			allow + `,"deny":["198.51.100.2","192.0.2.1"]` + egress + resolver},
		{"deny removes", []string{"deny", "wks_test", "198.51.100.2", "--remove"}, allow + egress + resolver},
		{"egress replaces", []string{"use-egress", "wks_test", "egr_new", "0.0.0.0/0", "2001:db8::/32"},
			allow + deny + `,"egresses":[{"egress_id":"egr_new","destinations":["0.0.0.0/0","2001:db8::/32"]}]` + resolver},
		{"egress clears", []string{"use-egress", "wks_test", "--clear"}, allow + deny + resolver},
		{"resolver replaces", []string{"use-resolver", "wks_test", "rsv_new"},
			allow + deny + egress + `,"resolvers":[{"resolver_id":"rsv_new","path":{"type":"direct"}}]`},
		{"resolver through egress", []string{"use-resolver", "wks_test", "rsv_new", "--via-egress"},
			allow + deny + egress + `,"resolvers":[{"resolver_id":"rsv_new","path":{"type":"egress","egress_id":"egr_old"}}]`},
		{"resolver clears", []string{"use-resolver", "wks_test", "--clear"}, allow + deny + egress},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := wave3Harness(t,
				expectedRequest{"GET", wave3Workspace, "", current},
				expectedRequest{"PUT", endpoint, mode + tc.fields + "}", `{"id":"wks_test","status":"available","network":` + mode + tc.fields + `,"applied":false}}`},
			)
			args := append([]string{"ws", "network"}, tc.args...)
			expectSuccess(t, h, append(args, "--no-wait", "--json")...)
		})
	}

	t.Run("waits for the edited policy by default", func(t *testing.T) {
		const edited = `{"mode":"public_internet","deny":["198.51.100.2","192.0.2.1"]`
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", `{"id":"wks_test","status":"available","network":` + mode + deny + `,"applied":true}}`},
			expectedRequest{"PUT", endpoint, edited + "}", `{"id":"wks_test","status":"available","network":` + edited + `,"applied":false}}`},
			expectedRequest{"GET", wave3Workspace, "", `{"id":"wks_test","status":"available","network":` + mode + deny + `,"applied":true}}`},
			expectedRequest{"GET", wave3Workspace, "", `{"id":"wks_test","status":"available","network":` + edited + `,"applied":true}}`},
		)
		stdout := expectSuccess(t, h, "ws", "network", "deny", "wks_test", "192.0.2.1", "--json")
		requireText(t, stdout, `"applied": true`, "192.0.2.1")
	})
	t.Run("deny_all asks caller to switch mode before adding", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", `{"id":"wks_test","network":{"mode":"deny_all"}}`})
		code, _, stderr := h.run("ws", "network", "allow", "wks_test", "192.0.2.1", "--json")
		if code != ExitError {
			t.Fatalf("exit = %d, stderr = %q", code, stderr)
		}
		requireText(t, stderr, `"code": "invalid_state"`, "Switch to public_internet first")
	})
	t.Run("deny_all by name still asks to switch mode", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", workspaceListPath, "", `{"data":[{"id":"wks_test","name":"dev","status":"stopped","network":{"mode":"deny_all"}}]}`},
			expectedRequest{"GET", wave3Workspace, "", `{"id":"wks_test","network":{"mode":"deny_all"}}`},
		)
		code, _, stderr := h.run("ws", "network", "allow", "dev", "192.0.2.1", "--json")
		if code != ExitError {
			t.Fatalf("exit = %d, stderr = %q", code, stderr)
		}
		requireText(t, stderr, `"code": "invalid_state"`, "Switch to public_internet first")
	})
	t.Run("guided egress supplies a default destination", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", current},
			expectedRequest{"GET", "/v1/egresses", "", `{"data":[{"id":"egr_new","name":"office"}]}`},
			expectedRequest{"PUT", endpoint, mode + allow + deny + `,"egresses":[{"egress_id":"egr_new","destinations":["0.0.0.0/0"]}]` + resolver + "}", shortcutStopped},
		)
		_, stderr := guidedResult(t, h, "\n\n", ExitOK, "ws", "network", "use-egress", "wks_test")
		requireText(t, stderr, "Select an egress:", "Destination CIDRs (comma-separated) [0.0.0.0/0]:")
	})
	t.Run("guided egress default follows the egress IPv6 support", func(t *testing.T) {
		for _, tc := range []struct {
			name, egress, dests string
			note                bool
		}{
			{"socks5", `{"id":"egr_new","name":"office","protocol":"socks5"}`, `"0.0.0.0/0","::/0"`, false},
			{"shadowsocks", `{"id":"egr_new","name":"office","protocol":"shadowsocks"}`, `"0.0.0.0/0","::/0"`, false},
			{"wireguard with IPv6", `{"id":"egr_new","name":"office","protocol":"wireguard","wireguard":{"addresses":["10.0.0.2/32","fd00::2/128"]}}`, `"0.0.0.0/0","::/0"`, false},
			{"wireguard IPv4 only", `{"id":"egr_new","name":"office","protocol":"wireguard","wireguard":{"addresses":["10.0.0.2/32"]}}`, `"0.0.0.0/0"`, true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				h := wave3Harness(t,
					expectedRequest{"GET", wave3Workspace, "", current},
					expectedRequest{"GET", "/v1/egresses", "", `{"data":[` + tc.egress + `]}`},
					expectedRequest{"PUT", endpoint, mode + allow + deny + `,"egresses":[{"egress_id":"egr_new","destinations":[` + tc.dests + `]}]` + resolver + "}", shortcutStopped},
				)
				_, stderr := guidedResult(t, h, "\n\n", ExitOK, "ws", "network", "use-egress", "wks_test")
				const note = "office (egr_new) has no IPv6 tunnel address, so IPv6 destinations stay on the direct path."
				if tc.note {
					requireText(t, stderr, note)
				} else {
					rejectText(t, stderr, "no IPv6 tunnel address")
				}
			})
		}
	})
	t.Run("guided egress default reads an explicit egress", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", current},
			expectedRequest{"GET", "/v1/egresses/egr_new", "", `{"id":"egr_new","protocol":"socks5"}`},
			expectedRequest{"PUT", endpoint, mode + allow + deny + `,"egresses":[{"egress_id":"egr_new","destinations":["0.0.0.0/0","::/0"]}]` + resolver + "}", shortcutStopped},
		)
		guidedResult(t, h, "\n", ExitOK, "ws", "network", "use-egress", "wks_test", "egr_new")
	})
	t.Run("guided allow can omit workspace", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", workspaceListPath, "", availableWorkspaceList},
			expectedRequest{"GET", wave3Workspace, "", current},
			expectedRequest{"PUT", endpoint, mode + `,"allow":["203.0.113.0/24","192.0.2.1"]` + deny + egress + resolver + "}", shortcutStopped},
		)
		_, stderr := guidedResult(t, h, "2\n", ExitOK, "ws", "network", "allow", "192.0.2.1")
		requireText(t, stderr, "Select a workspace to update network policy:")
	})
	t.Run("guided allow asks for addresses", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", current},
			expectedRequest{"PUT", endpoint, mode + `,"allow":["203.0.113.0/24","192.0.2.1","10.0.0.0/8"]` + deny + egress + resolver + "}", shortcutStopped},
		)
		_, stderr := guidedResult(t, h, "192.0.2.1 10.0.0.0/8\n", ExitOK, "ws", "network", "allow", "wks_test")
		requireText(t, stderr, "IP addresses or CIDRs to allow (space- or comma-separated):")
	})
	t.Run("guided deny accepts commas and reasks on invalid input", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", current},
			expectedRequest{"PUT", endpoint, mode + allow + `,"deny":["198.51.100.2","192.0.2.1","192.0.2.2"]` + egress + resolver + "}", shortcutStopped},
		)
		_, stderr := guidedResult(t, h, "bogus\n192.0.2.1,192.0.2.2\n", ExitOK, "ws", "network", "deny", "wks_test")
		requireText(t, stderr, "IP addresses or CIDRs to deny (space- or comma-separated):", "bogus")
	})
	t.Run("guided remove selects from existing entries", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", `{"id":"wks_test","name":"dev","network":{"mode":"public_internet","allow":["203.0.113.0/24","192.0.2.9"]}}`},
			expectedRequest{"PUT", endpoint, `{"mode":"public_internet","allow":["203.0.113.0/24"]}`, shortcutStopped},
		)
		_, stderr := guidedResult(t, h, "2\n", ExitOK, "ws", "network", "allow", "wks_test", "--remove")
		requireText(t, stderr, "Select an address to remove from the allow list:", "192.0.2.9")
	})
	t.Run("guided remove with an empty list", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", `{"id":"wks_test","name":"dev","network":{"mode":"public_internet"}}`})
		_, stderr := guidedResult(t, h, "", ExitError, "ws", "network", "allow", "wks_test", "--remove")
		requireText(t, stderr, "workspace dev (wks_test) has no allow entries")
	})
	t.Run("deny_all is checked before asking for addresses", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", `{"id":"wks_test","name":"dev","network":{"mode":"deny_all"}}`})
		_, stderr := guidedResult(t, h, "", ExitError, "ws", "network", "allow", "wks_test")
		requireText(t, stderr, "cannot add network rules in deny_all mode")
		rejectText(t, stderr, "IP addresses or CIDRs")
	})
	t.Run("workspace picker hides deny_all workspaces", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", workspaceListPath, "", `{"data":[{"id":"wks_closed","name":"closed","status":"available","network":{"mode":"deny_all"}},{"id":"wks_test","name":"dev","status":"available","network":{"mode":"public_internet"}}]}`},
			expectedRequest{"GET", wave3Workspace, "", current},
			expectedRequest{"PUT", endpoint, mode + `,"allow":["203.0.113.0/24","192.0.2.1"]` + deny + egress + resolver + "}", shortcutStopped},
		)
		_, stderr := guidedResult(t, h, "1\n", ExitOK, "ws", "network", "allow", "192.0.2.1")
		requireText(t, stderr, "dev (wks_test)")
		rejectText(t, stderr, "closed")
	})
	t.Run("no workspace in public_internet mode", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", workspaceListPath, "", `{"data":[{"id":"wks_closed","name":"closed","status":"available","network":{"mode":"deny_all"}}]}`})
		_, stderr := guidedResult(t, h, "", ExitError, "ws", "network", "deny", "192.0.2.1")
		requireText(t, stderr, "no workspaces in public_internet mode found",
			"Switch one with `kibo ws network <workspace> --mode public_internet`.")
	})
	t.Run("egress picker is limited to the workspace zone", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", `{"id":"wks_test","name":"dev","zone":"global-1","network":{"mode":"public_internet"}}`},
			expectedRequest{"GET", "/v1/egresses?zone=global-1", "", `{"data":[{"id":"egr_new","name":"office","zone":"global-1"}]}`},
			expectedRequest{"PUT", endpoint, `{"mode":"public_internet","egresses":[{"egress_id":"egr_new","destinations":["0.0.0.0/0"]}]}`, shortcutStopped},
		)
		guidedResult(t, h, "\n\n", ExitOK, "ws", "network", "use-egress", "wks_test")
	})
	t.Run("empty egress picker names the zone", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", `{"id":"wks_test","name":"dev","zone":"global-1","network":{"mode":"public_internet"}}`},
			expectedRequest{"GET", "/v1/egresses?zone=global-1", "", `{"data":[]}`},
		)
		_, stderr := guidedResult(t, h, "", ExitError, "ws", "network", "use-egress", "wks_test")
		requireText(t, stderr, "no egresses found in zone global-1", "Create one with `kibo egress create --zone global-1`.")
	})
	t.Run("empty resolver picker names the zone", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", `{"id":"wks_test","name":"dev","zone":"global-1","network":{"mode":"public_internet"}}`},
			expectedRequest{"GET", "/v1/resolvers?zone=global-1", "", `{"data":[]}`},
		)
		_, stderr := guidedResult(t, h, "", ExitError, "ws", "network", "use-resolver", "wks_test")
		requireText(t, stderr, "no resolvers found in zone global-1", "Create one with `kibo resolver create --zone global-1`.")
	})
	t.Run("egress from another zone is rejected by name and by ID", func(t *testing.T) {
		const dev = `{"id":"wks_test","name":"dev","zone":"global-1","network":{"mode":"public_internet"}}`
		const message = "egress office (egr_1) is in zone global-2, but workspace dev (wks_test) is in global-1"
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", dev},
			expectedRequest{"GET", "/v1/egresses", "", `{"data":[{"id":"egr_1","name":"office","zone":"global-2"}]}`},
		)
		code, stdout, stderr := h.run("ws", "network", "use-egress", "wks_test", "office", "0.0.0.0/0", "--no-input")
		if code != ExitUsage || stdout != "" {
			t.Fatalf("exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
		}
		requireText(t, stderr, message)
		h = wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", dev},
			expectedRequest{"GET", "/v1/egresses/egr_1", "", `{"id":"egr_1","name":"office","zone":"global-2"}`},
		)
		code, _, stderr = h.run("ws", "network", "use-egress", "wks_test", "egr_1", "0.0.0.0/0", "--no-input")
		if code != ExitUsage {
			t.Fatalf("exit = %d, stderr = %q", code, stderr)
		}
		requireText(t, stderr, message)
	})
	t.Run("resolver from another zone is rejected", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", `{"id":"wks_test","name":"dev","zone":"global-1","network":{"mode":"public_internet"}}`},
			expectedRequest{"GET", "/v1/resolvers/rsv_9", "", `{"id":"rsv_9","name":"dns","zone":"global-2"}`},
		)
		code, _, stderr := h.run("ws", "network", "use-resolver", "wks_test", "rsv_9", "--no-input")
		if code != ExitUsage {
			t.Fatalf("exit = %d, stderr = %q", code, stderr)
		}
		requireText(t, stderr, "resolver dns (rsv_9) is in zone global-2, but workspace dev (wks_test) is in global-1")
	})
	t.Run("clearing the egress is blocked while a resolver uses it", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", `{"id":"wks_test","network":{"mode":"public_internet",` +
			`"egresses":[{"egress_id":"egr_1","destinations":["10.0.0.0/8"]}],` +
			`"resolvers":[{"resolver_id":"rsv_1","path":{"type":"egress","egress_id":"egr_1"}}]}}`})
		code, stdout, stderr := h.run("ws", "network", "use-egress", "wks_test", "--clear", "--json")
		if code != ExitError || stdout != "" {
			t.Fatalf("exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
		}
		requireText(t, stderr, `"code": "invalid_state"`, "resolver rsv_1 routes DNS through egress egr_1",
			"Clear it first with `kibo ws network use-resolver wks_test --clear`, or route it directly with `kibo ws network use-resolver wks_test rsv_1`.")
	})
	t.Run("switching egress moves a resolver that used the old one", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", `{"id":"wks_test","network":{"mode":"public_internet",` +
				`"egresses":[{"egress_id":"egr_1","destinations":["10.0.0.0/8"]}],` +
				`"resolvers":[{"resolver_id":"rsv_1","path":{"type":"egress","egress_id":"egr_1"}}]}}`},
			expectedRequest{"PUT", endpoint, `{"mode":"public_internet","egresses":[{"egress_id":"egr_new","destinations":["10.0.0.0/8"]}],` +
				`"resolvers":[{"resolver_id":"rsv_1","path":{"type":"egress","egress_id":"egr_new"}}]}`, shortcutStopped},
		)
		_, stderr := guidedResult(t, h, "", ExitOK, "ws", "network", "use-egress", "wks_test", "egr_new", "10.0.0.0/8")
		requireText(t, stderr, "Resolver rsv_1 now routes DNS through egress egr_new.")
	})
	t.Run("missing address in automation fails before auth", func(t *testing.T) {
		h := wave3Harness(t)
		h.env["KIBOTOS_API_KEY"] = ""
		code, stdout, stderr := h.run("ws", "network", "allow", "wks_test", "--no-input")
		if code != ExitUsage || stdout != "" {
			t.Fatalf("exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
		}
		requireText(t, stderr, "Pass one or more IP addresses or CIDRs, for example 192.0.2.10 or 10.0.0.0/8.")
	})
	t.Run("legacy full policy supports a workspace named allow", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", workspaceListPath, "", `{"data":[{"id":"wks_test","name":"allow","status":"available"}]}`},
			expectedRequest{"PUT", endpoint, `{"mode":"deny_all","drain_seconds":0}`, shortcutStopped},
		)
		expectSuccess(t, h, "ws", "network", "allow", "--mode", "deny_all", "--drain-seconds", "0", "--no-wait", "--json")
	})
}

func TestShortcutOpen(t *testing.T) {
	const endpoint = wave3Workspace + "/exposures"
	const url = "https://preview.example.test"
	const active = `{"id":"exp_active","port":8080,"url":"` + url + `","status":"active"}`
	const activeList = `{"data":[` + active + `]}`
	t.Run("reuse matching active exposure across pages", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", availableWorkspace},
			expectedRequest{"GET", endpoint, "", `{"data":[{"port":8080,"url":"https://expired.example.test","status":"active","expires_at":"2000-01-01T00:00:00Z"}],"next_page_token":"second"}`},
			expectedRequest{"GET", endpoint + "?page_token=second", "", activeList},
		)
		stdout := expectSuccess(t, h, "open", "wks_test", "8080", "--ttl", "30m", "-q")
		if stdout != url+"\n" || len(h.openedURLs) != 0 {
			t.Fatalf("stdout = %q, opened = %v", stdout, h.openedURLs)
		}
	})
	t.Run("create with TTL and return JSON without opening browser", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", availableWorkspace},
			expectedRequest{"GET", endpoint, "", `{"data":[{"port":8080,"status":"revoked"},{"port":9090,"status":"active"}]}`},
			expectedRequest{"POST", endpoint, `{"port":8080,"ttl_seconds":1800}`, active},
		)
		stdout := expectSuccess(t, h, "open", "wks_test", "8080", "--ttl", "30m", "--json")
		requireText(t, stdout, `"id": "exp_active"`, `"url": "`+url+`"`)
		if len(h.openedURLs) != 0 {
			t.Fatalf("opened = %v", h.openedURLs)
		}
	})
	t.Run("guided open picks available workspace and defaults port", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", workspaceListPath, "", availableWorkspaceList},
			expectedRequest{"GET", endpoint, "", activeList},
		)
		stdout, stderr := guidedResult(t, h, "\n\n", ExitOK, "open")
		requireText(t, stderr, "Select an available workspace:", "Select a port to open:", "8080", "Other port…", "active · "+url)
		rejectText(t, stderr, "wks_other")
		if stdout != url+"\n" || !slices.Equal(h.openedURLs, []string{url}) {
			t.Fatalf("stdout = %q, opened = %v", stdout, h.openedURLs)
		}
	})
	t.Run("guided open defaults the port when nothing is active", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", workspaceListPath, "", availableWorkspaceList},
			expectedRequest{"GET", endpoint, "", `{"data":[]}`},
			expectedRequest{"POST", endpoint, `{"port":8080}`, active},
		)
		stdout, stderr := guidedResult(t, h, "\n\n", ExitOK, "open")
		requireText(t, stderr, "Port (1-65535) [8080]:")
		rejectText(t, stderr, "Select a port to open:")
		if stdout != url+"\n" || !slices.Equal(h.openedURLs, []string{url}) {
			t.Fatalf("stdout = %q, opened = %v", stdout, h.openedURLs)
		}
	})
	t.Run("Other port creates a new exposure", func(t *testing.T) {
		const created = `{"id":"exp_new","port":9090,"url":"https://new.example.test","status":"active"}`
		h := wave3Harness(t,
			expectedRequest{"GET", workspaceListPath, "", availableWorkspaceList},
			expectedRequest{"GET", endpoint, "", `{"data":[{"id":"exp_b","port":9000,"url":"https://b.example.test","status":"active"},` + active + `]}`},
			expectedRequest{"POST", endpoint, `{"port":9090}`, created},
		)
		stdout, stderr := guidedResult(t, h, "\n3\n9090\n", ExitOK, "open")
		requireText(t, stderr, "Select a port to open:", "Port (1-65535) [8080]:")
		var labels []string
		_, portMenu, _ := strings.Cut(stderr, "Select a port to open:")
		for _, line := range strings.Split(portMenu, "\n") {
			if f := strings.Fields(line); len(f) >= 2 && strings.HasSuffix(f[0], ")") {
				labels = append(labels, f[0]+" "+f[1])
			}
		}
		if got := strings.Join(labels, ","); got != "1) 8080,2) 9000,3) Other" {
			t.Errorf("option lines = %q in %q", got, stderr)
		}
		if stdout != "https://new.example.test\n" || !slices.Equal(h.openedURLs, []string{"https://new.example.test"}) {
			t.Fatalf("stdout = %q, opened = %v", stdout, h.openedURLs)
		}
	})
	t.Run("reusing with --ttl warns", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", availableWorkspace}, expectedRequest{"GET", endpoint, "", activeList})
		code, stdout, stderr := h.run("open", "wks_test", "8080", "--ttl", "30m")
		if code != ExitOK || stdout != url+"\n" {
			t.Fatalf("code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
		}
		requireText(t, stderr, "Reusing exposure exp_active for port 8080", "--ttl applies only to new exposures. Run `kibo exp create wks_test 8080 --ttl 30m` for a new URL.")
	})
	t.Run("no-input never opens the browser", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", availableWorkspace}, expectedRequest{"GET", endpoint, "", activeList})
		stdout, _ := guidedResult(t, h, "", ExitOK, "open", "wks_test", "8080", "--no-input")
		if stdout != url+"\n" || len(h.openedURLs) != 0 {
			t.Fatalf("stdout = %q, opened = %v", stdout, h.openedURLs)
		}
	})
	t.Run("no-open prints the URL without opening browser", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", availableWorkspace}, expectedRequest{"GET", endpoint, "", activeList})
		stdout := expectSuccess(t, h, "open", "wks_test", "8080", "--no-open")
		if stdout != url+"\n" || len(h.openedURLs) != 0 {
			t.Fatalf("stdout = %q, opened = %v", stdout, h.openedURLs)
		}
	})
	t.Run("stopped workspace with an active exposure is rejected before any exposure request", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", `{"id":"wks_test","name":"dev","status":"stopped"}`})
		code, stdout, stderr := h.run("open", "wks_test", "8080")
		if code != ExitError || stdout != "" || len(h.openedURLs) != 0 {
			t.Fatalf("code = %d, stdout = %q, opened = %v, stderr = %q", code, stdout, h.openedURLs, stderr)
		}
		requireText(t, stderr, "workspace wks_test must be available to open a port (status: stopped)", "Start it with `kibo ws start wks_test`.")
	})
	t.Run("stopped workspace is rejected in JSON mode", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", `{"id":"wks_test","status":"stopped"}`})
		code, _, stderr := h.run("open", "wks_test", "8080", "--json")
		if code != ExitError {
			t.Fatalf("code = %d, stderr = %q", code, stderr)
		}
		requireText(t, stderr, `"code": "invalid_state"`)
	})
}

func TestShortcutValidationBeforeAuth(t *testing.T) {
	h := newTestHarness(t, &http.Client{Transport: cliRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		t.Fatalf("unexpected request: %s %s", r.Method, r.URL)
		return nil, nil
	})})
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"ws", "restart"}, "Pass a workspace ID or name"},
		{[]string{"ws", "restart", "wks_test", "--timeout-action", "stop"}, "Pass --timeout with --timeout-action"},
		{[]string{"ws", "restart", "wks_test", "--no-timeout", "--timeout", "1h"}, "--no-timeout cannot be combined"},
		{[]string{"ws", "start", "wks_test", "--no-timeout", "--timeout", "1h"}, "--no-timeout cannot be combined"},
		{[]string{"ws", "create", "-t", "debian", "--no-timeout", "--timeout", "1h"}, "--no-timeout cannot be combined"},
		{[]string{"ws", "timeout", "wks_test", "--no-timeout", "--timeout", "1h"}, "--no-timeout cannot be combined with a duration, --timeout, or --timeout-action"},
		{[]string{"ws", "timeout", "wks_test", "1h", "--no-timeout"}, "--no-timeout cannot be combined with a duration, --timeout, or --timeout-action"},
		{[]string{"ws", "timeout", "wks_test", "--no-timeout", "--timeout-action", "stop"}, "--no-timeout cannot be combined with a duration, --timeout, or --timeout-action"},
		{[]string{"ws", "timeout", "wks_test", "1h", "--timeout", "2h"}, "pass the duration as an argument or with --timeout, not both"},
		{[]string{"ws", "timeout", "wks_test"}, "Pass a duration such as `kibo ws timeout <workspace> 2h`, or --no-timeout to disable expiration."},
		{[]string{"ws", "timeout", "wks_test", "--timeout-action", "stop"}, "Pass a duration such as `kibo ws timeout <workspace> 2h`"},
		{[]string{"ws", "timeout", "wks_test", "1h", "--timeout-action", "pause"}, "invalid timeout action"},
		{[]string{"ws", "timeout", "wks_test", "--seconds", "1h"}, "unknown flag: --seconds"},
		{[]string{"ws", "restart", "wks_test", "--no-wait", "--wait-timeout", "bogus"}, "--wait-timeout"},
		{[]string{"ws", "network", "allow", "192.0.2.1"}, "Pass a workspace ID or name"},
		{[]string{"ws", "pack", "add"}, "Pass a workspace ID or name"},
		{[]string{"ws", "pack", "add", "wks_test"}, "Pass a Pack ID"},
		{[]string{"ws", "packs", "remove", "wks_test"}, "Pass a Pack ID"},
		{[]string{"cp", `C:\local.txt`, "d:/out.txt"}, "Use exactly one workspace:path"},
		{[]string{"cp", "wks_one:/file", "wks_two:/file"}, "Use exactly one workspace:path"},
		{[]string{"cp", "wks_one:", "./file"}, "remote path is required"},
		{[]string{"cp", "wks_one:/file", "out", "--create-only"}, "upload options"},
		{[]string{"ws", "network", "allow"}, "Pass a workspace ID or name"},
		{[]string{"ws", "network", "deny", "wks_test"}, "Pass one or more IP addresses"},
		{[]string{"ws", "network", "allow", "wks_test", "10.0.0.0/99"}, "requires IP addresses or CIDRs"},
		{[]string{"ws", "network", "use-egress", "wks_test", "egr_test"}, "Pass destination CIDRs"},
		{[]string{"ws", "network", "use-egress", "wks_test", "egr_test", "bad"}, "invalid destination CIDR"},
		{[]string{"ws", "network", "use-egress", "wks_test", "egr_test", "--clear"}, "--clear cannot be combined"},
		{[]string{"ws", "network", "use-resolver", "wks_test"}, "resolver ID or name"},
		{[]string{"ws", "network", "use-resolver", "wks_test", "--clear", "--via-egress"}, "--clear cannot be combined"},
		{[]string{"open"}, "Pass a workspace ID or name"},
		{[]string{"open", "wks_test"}, "Pass the port after the workspace"},
		{[]string{"open", "wks_test", "65536"}, "invalid port"},
		{[]string{"open", "wks_test", "8080", "--ttl", "25h"}, "--ttl must be at most 24h"},
		{[]string{"shell"}, "Pass a workspace ID or name"},
		{[]string{"shell", "wks_test", "--env", "invalid"}, "invalid --env entry"},
	} {
		for _, flag := range []string{"--no-input", "--json"} {
			t.Run(strings.Join(tc.args, " ")+" "+flag, func(t *testing.T) {
				stdout, stderr := guidedResult(t, h, "", ExitUsage, append(slices.Clone(tc.args), flag)...)
				requireText(t, stderr, tc.want)
				if stdout != "" {
					t.Fatalf("stdout = %q", stdout)
				}
				if flag == "--json" {
					requireText(t, stderr, `"code": "invalid_usage"`, `"exit_code": 2`)
				}
			})
		}
	}
	_, stderr := guidedResult(t, h, "", ExitUsage, "ws", "create", "-t", "debian", "--timeout-action", "stop", "--json")
	requireText(t, stderr, `"missing_flags"`, `"--timeout"`, "Pass --timeout with --timeout-action, for example --timeout 1h.")
	for _, args := range [][]string{{"shell"}, {"shell", "wks_test", "--start"}, {"shell", "wks_test", "--no-input"}} {
		_, stderr := guidedResult(t, h, "", ExitUsage, args...)
		requireText(t, stderr, "shell requires a terminal on stdin")
	}
	_, stderr = guidedResult(t, h, "", ExitUsage, "shell", "wks_test", "--json")
	requireText(t, stderr, "shell cannot be combined with JSON output")
}

func TestShortcutVersionFlags(t *testing.T) {
	h := wave3Harness(t)
	for _, tc := range []struct {
		flags, subcommand []string
		check             string
	}{
		{[]string{"--version"}, []string{"version"}, "CLI Version:"},
		{[]string{"-v", "--json"}, []string{"version", "--json"}, `"version": "0.1.0-test"`},
		{[]string{"--version", "-q"}, []string{"version", "-q"}, "0.1.0-test\n"},
	} {
		actual := expectSuccess(t, h, tc.flags...)
		baseline := expectSuccess(t, h, tc.subcommand...)
		requireText(t, actual, tc.check)
		if actual != baseline {
			t.Fatalf("%v output = %q, want %q", tc.flags, actual, baseline)
		}
		if slices.Contains(tc.flags, "-q") && actual != tc.check {
			t.Fatalf("quiet output = %q, want %q", actual, tc.check)
		}
	}
}

func TestSamePackSelectors(t *testing.T) {
	sel := func(id, tag, rev string) kibotos.WorkspacePackSelectorInput {
		return kibotos.WorkspacePackSelectorInput{ID: id, Tag: tag, Revision: rev}
	}
	a, b := sel("node-22", "", ""), sel("python-3.12", "", "")
	for _, tc := range []struct {
		name string
		x, y []kibotos.WorkspacePackSelectorInput
		want bool
	}{
		{"same order", []kibotos.WorkspacePackSelectorInput{a, b}, []kibotos.WorkspacePackSelectorInput{a, b}, true},
		{"reordered", []kibotos.WorkspacePackSelectorInput{a, b}, []kibotos.WorkspacePackSelectorInput{b, a}, false},
		{"bare equals latest", []kibotos.WorkspacePackSelectorInput{a}, []kibotos.WorkspacePackSelectorInput{sel("node-22", "latest", "")}, true},
		{"different pins", []kibotos.WorkspacePackSelectorInput{sel("node-22", "", "r2")}, []kibotos.WorkspacePackSelectorInput{sel("node-22", "", "r3")}, false},
		{"different lengths", []kibotos.WorkspacePackSelectorInput{a}, []kibotos.WorkspacePackSelectorInput{a, b}, false},
	} {
		if got := samePackSelectors(tc.x, tc.y); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
