package cli

import (
	"strings"
	"testing"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
)

const (
	vgBound     = `{"id":"vol_first","mount_path":"/data","delete_with_workspace":true}`
	vgSecond    = `{"id":"vol_second","mount_path":"/cache"}`
	vgStopped   = `{"id":"wks_test","name":"dev","status":"stopped","zone":"global-1","volumes":[` + vgBound + `]}`
	vgRunning   = `{"id":"wks_test","name":"dev","status":"available","zone":"global-1","volumes":[` + vgBound + `]}`
	vgNoVolumes = `{"id":"wks_test","name":"dev","status":"stopped","zone":"global-1","volumes":[]}`
	vgCacheVol  = `{"id":"vol_second","name":"cache","zone":"global-1","status":"available"}`
	vgStopping  = `{"id":"wks_test","name":"dev","status":"stopped","zone":"global-1"}`
)

func TestWorkspaceVolumeDetachNotAttached(t *testing.T) {
	const hint = "Attached: vol_first at /data. Run `kibo ws get wks_test` to see all bindings."
	for _, tc := range []struct {
		name, ref, message string
		extra              []expectedRequest
	}{
		{"by ID", "vol_x", "volume vol_x is not attached to workspace dev (wks_test)", nil},
		{"by name", "other", "volume other is not attached to workspace dev (wks_test)",
			[]expectedRequest{{"GET", "/v1/volumes", "", `{"data":[{"id":"vol_other","name":"other"}]}`}}},
		{"unknown name", "ghost", "volume ghost is not attached to workspace dev (wks_test)",
			[]expectedRequest{{"GET", "/v1/volumes", "", `{"data":[]}`}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests := append([]expectedRequest{{"GET", wave3Workspace, "", vgStopped}}, tc.extra...)
			h := wave3Harness(t, requests...)
			code, stdout, stderr := h.run("ws", "volume", "detach", "wks_test", tc.ref, "--json")
			if code != ExitError || stdout != "" {
				t.Fatalf("exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
			}
			d := envelope(t, stderr)
			if d.Code != "volume_not_attached" || d.Message != tc.message || d.Hint != hint {
				t.Errorf("detail = %+v", d)
			}
		})
	}
}

func TestWorkspaceVolumeEligibilityBeforeStop(t *testing.T) {
	const hintBase = "Run `kibo volume list --zone global-1 --attached false`."
	for _, tc := range []struct {
		name, volume, message, hint string
	}{
		{"other zone", `{"id":"vol_1","name":"data","zone":"global-2","status":"available"}`,
			"volume data (vol_1) is in zone global-2, but workspace dev (wks_test) is in global-1", hintBase},
		{"attached elsewhere", `{"id":"vol_1","name":"data","zone":"global-1","status":"available","workspace_id":"wks_9"}`,
			"volume data (vol_1) is already attached to workspace wks_9", "Detach it first with `kibo ws volume detach wks_9 vol_1`."},
		{"not available", `{"id":"vol_1","name":"data","zone":"global-1","status":"creating"}`,
			"volume data (vol_1) is creating; it must be available", "Run `kibo volume wait vol_1 --status available`."},
	} {
		for _, command := range []struct {
			name string
			args []string
		}{
			{"attach", []string{"ws", "volume", "attach", "wks_test", "vol_1", "--mount", "/cache"}},
			{"set", []string{"ws", "volume", "set", "wks_test", "vol_first:/data", "vol_1:/cache"}},
		} {
			requests := []expectedRequest{
				{"GET", wave3Workspace, "", vgRunning},
				{"GET", "/v1/volumes/vol_1", "", tc.volume},
			}
			t.Run(tc.name+" "+command.name+" restart json", func(t *testing.T) {
				h := wave3Harness(t, requests...)
				code, stdout, stderr := h.run(append(append([]string{}, command.args...), "--restart", "--json")...)
				if code != ExitError || stdout != "" {
					t.Fatalf("exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
				}
				d := envelope(t, stderr)
				if d.Code != "volume_not_eligible" || d.Message != tc.message || d.Hint != tc.hint {
					t.Errorf("detail = %+v", d)
				}
			})
			t.Run(tc.name+" "+command.name+" terminal", func(t *testing.T) {
				h := wave3Harness(t, requests...)
				_, stderr := guidedResult(t, h, "y\n", ExitError, command.args...)
				requireText(t, stderr, tc.message, tc.hint)
				rejectText(t, stderr, "[Y/n]", "[y/N]", "Stopping workspace")
			})
		}
	}
}

func TestWorkspaceVolumeMountSuggestion(t *testing.T) {
	both := `{"id":"wks_test","status":"stopped","volumes":[` + vgBound + `,` + vgSecond + `]}`
	t.Run("default is the suggestion", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", vgStopped},
			expectedRequest{"GET", "/v1/volumes/vol_second", "", vgCacheVol},
			expectedRequest{"GET", wave3Workspace, "", vgStopped},
			expectedRequest{"PUT", wave3Workspace + "/volumes", `{"volumes":[` + vgBound + `,` + vgSecond + `]}`, both},
		)
		_, stderr := guidedResult(t, h, "\n", ExitOK, "ws", "volume", "attach", "wks_test", "vol_second")
		requireText(t, stderr, "Mount path [/cache]:")
	})
	t.Run("a conflict asks again", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", vgStopped},
			expectedRequest{"GET", "/v1/volumes/vol_second", "", vgCacheVol},
			expectedRequest{"GET", wave3Workspace, "", vgStopped},
			expectedRequest{"PUT", wave3Workspace + "/volumes", `{"volumes":[` + vgBound + `,{"id":"vol_second","mount_path":"/more"}]}`, both},
		)
		_, stderr := guidedResult(t, h, "/data\n/more\n", ExitOK, "ws", "volume", "attach", "wks_test", "vol_second")
		requireText(t, stderr, "Mount path [/cache]:", "  /data is already used by vol_first; choose another path")
	})
	t.Run("the first volume uses the API default without asking", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", vgNoVolumes},
			expectedRequest{"GET", "/v1/volumes/vol_second", "", vgCacheVol},
			expectedRequest{"GET", wave3Workspace, "", vgNoVolumes},
			expectedRequest{"PUT", wave3Workspace + "/volumes", `{"volumes":[{"id":"vol_second"}]}`, both},
		)
		_, stderr := guidedResult(t, h, "", ExitOK, "ws", "volume", "attach", "wks_test", "vol_second")
		rejectText(t, stderr, "Mount path")
	})
	t.Run("non-interactive requires --mount", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", vgStopped})
		code, stdout, stderr := h.run("ws", "volume", "attach", "wks_test", "vol_second", "--json")
		if code != ExitUsage || stdout != "" {
			t.Fatalf("exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
		}
		d := envelope(t, stderr)
		want := "Workspace dev (wks_test) already mounts vol_first at /data. Pass --mount with another absolute path, for example --mount /cache."
		if d.Message != "--mount is required" || d.Hint != want {
			t.Errorf("detail = %+v", d)
		}
	})
}

func TestSuggestMountPath(t *testing.T) {
	t.Parallel()
	bound := func(paths ...string) []kibotos.WorkspaceVolume {
		var out []kibotos.WorkspaceVolume
		for _, p := range paths {
			out = append(out, kibotos.WorkspaceVolume{ID: "vol_x", MountPath: p})
		}
		return out
	}
	for _, tc := range []struct {
		name     string
		bindings []kibotos.WorkspaceVolume
		volume   string
		want     string
	}{
		{"plain name", nil, "cache", "/cache"},
		{"name with dots and dashes", nil, "my-data_1.v2", "/my-data_1.v2"},
		{"space falls back", nil, "my data", "/data"},
		{"traversal falls back", nil, "../x", "/data"},
		{"slash falls back", nil, "a/b", "/data"},
		{"leading dot falls back", nil, ".hidden", "/data"},
		{"non-ASCII letters fall back", nil, "数据", "/data"},
		{"accented letters fall back", nil, "café", "/data"},
		{"empty falls back", nil, "", "/data"},
		{"data taken", bound("/data"), "", "/data-2"},
		{"data and data-2 taken", bound("/data", "/data-2"), "my data", "/data-3"},
		{"name taken", bound("/cache"), "cache", "/data"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := suggestMountPath(tc.bindings, tc.volume); got != tc.want {
				t.Errorf("suggestMountPath = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestLooksLikeVolumeBinding(t *testing.T) {
	t.Parallel()
	for arg, want := range map[string]bool{"vol_1:/data": true, "dev": false, "wks_1": false, "a:b": false, "": false} {
		if got := looksLikeVolumeBinding(arg); got != want {
			t.Errorf("looksLikeVolumeBinding(%q) = %v", arg, got)
		}
	}
}

func TestMergeVolumeBindings(t *testing.T) {
	t.Parallel()
	current := []kibotos.WorkspaceVolume{{ID: "vol_a", MountPath: "/a", DeleteWithWorkspace: true}, {ID: "vol_b", MountPath: "/b"}}
	got := mergeVolumeBindings(current, []kibotos.VolumeMount{{ID: "vol_a", MountPath: "/moved"}, {ID: "vol_c", MountPath: "/c"}})
	want := []kibotos.VolumeMount{{ID: "vol_a", MountPath: "/moved", DeleteWithWorkspace: true}, {ID: "vol_c", MountPath: "/c"}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("merge = %+v, want %+v", got, want)
	}
}

func TestWorkspaceVolumeSoleDetachConfirms(t *testing.T) {
	reload := expectedRequest{"GET", wave3Workspace, "", vgStopped}
	mutation := expectedRequest{"PUT", wave3Workspace + "/volumes", `{"volumes":[]}`, vgStopping}
	t.Run("stopped asks", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", vgStopped})
		_, stderr := guidedResult(t, h, "\n", ExitError, "ws", "volume", "detach", "wks_test", "vol_first")
		requireText(t, stderr, "Detach the last volume from dev (wks_test)? [y/N]:", "operation cancelled")
	})
	t.Run("stopped accepted", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", vgStopped}, reload, mutation)
		_, stderr := guidedResult(t, h, "y\n", ExitOK, "ws", "volume", "detach", "wks_test", "vol_first")
		requireText(t, stderr, "[y/N]")
	})
	t.Run("stopped with -y", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", vgStopped}, reload, mutation)
		_, stderr := guidedResult(t, h, "", ExitOK, "ws", "volume", "detach", "wks_test", "vol_first", "-y")
		rejectText(t, stderr, "[y/N]", "[Y/n]")
	})
	t.Run("running asks one question defaulting to no", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", vgRunning})
		_, stderr := guidedResult(t, h, "\n", ExitError, "ws", "volume", "detach", "wks_test", "vol_first")
		requireText(t, stderr, "Workspace dev (wks_test) is running. Stop it, detach volume vol_first, and start it again? [y/N]:", "operation cancelled")
		if strings.Count(stderr, "[") != 1 {
			t.Fatalf("expected one question: %q", stderr)
		}
	})
	t.Run("running -y alone still asks", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", vgRunning})
		_, stderr := guidedResult(t, h, "\n", ExitError, "ws", "volume", "detach", "wks_test", "vol_first", "-y")
		requireText(t, stderr, "[y/N]")
	})
	t.Run("running accepted", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", vgRunning},
			expectedRequest{"POST", wave3Workspace + "/stop", "", vgStopping},
			reload,
			mutation,
			expectedRequest{"POST", wave3Workspace + "/start", "", availableWorkspace},
		)
		_, stderr := guidedResult(t, h, "y\n", ExitOK, "ws", "volume", "detach", "wks_test", "vol_first")
		if strings.Count(stderr, "[") != 1 {
			t.Fatalf("expected one question: %q", stderr)
		}
	})
	t.Run("running --restart --yes skips the question", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", wave3Workspace, "", vgRunning},
			expectedRequest{"POST", wave3Workspace + "/stop", "", vgStopping},
			reload,
			mutation,
			expectedRequest{"POST", wave3Workspace + "/start", "", availableWorkspace},
		)
		_, stderr := guidedResult(t, h, "", ExitOK, "ws", "volume", "detach", "wks_test", "vol_first", "--restart", "-y")
		rejectText(t, stderr, "[y/N]", "[Y/n]")
	})
}

func TestWorkspaceVolumeSetGuided(t *testing.T) {
	const prompt = "Volume bindings (vol_id:/path, space-separated; none to detach all) [vol_first:/data]:"
	list := `{"data":[` + vgCacheVol + `,
		{"id":"vol_zone","name":"remote","zone":"global-2","status":"available"},
		{"id":"vol_bound","name":"bound","zone":"global-1","status":"available","workspace_id":"wks_other"},
		{"id":"vol_pending","name":"pending","zone":"global-1","status":"creating"},
		{"id":"vol_first","name":"first","zone":"global-1","status":"available","workspace_id":"wks_test"}]}`
	start := []expectedRequest{
		{"GET", wave3Workspace, "", vgStopped},
		{"GET", "/v1/volumes", "", list},
	}
	t.Run("enter changes nothing", func(t *testing.T) {
		h := wave3Harness(t, start...)
		_, stderr := guidedResult(t, h, "\n", ExitOK, "ws", "volume", "set", "wks_test")
		requireText(t, stderr, "Available volumes in global-1: cache (vol_second)", prompt)
		rejectText(t, stderr, "vol_zone", "vol_bound", "vol_pending", "[y/N]")
		if strings.Index(stderr, "Available volumes") > strings.Index(stderr, "Volume bindings") {
			t.Errorf("available volumes must come first: %q", stderr)
		}
	})
	t.Run("none confirms before clearing", func(t *testing.T) {
		h := wave3Harness(t, append(append([]expectedRequest{}, start...),
			expectedRequest{"PUT", wave3Workspace + "/volumes", `{"volumes":[]}`, vgStopping})...)
		_, stderr := guidedResult(t, h, "none\ny\n", ExitOK, "ws", "volume", "set", "wks_test")
		requireText(t, stderr, "Detach all volumes from dev (wks_test)? [y/N]:")
	})
	t.Run("none declined", func(t *testing.T) {
		h := wave3Harness(t, start...)
		_, stderr := guidedResult(t, h, "none\n\n", ExitError, "ws", "volume", "set", "wks_test")
		requireText(t, stderr, "[y/N]", "operation cancelled")
	})
	t.Run("delete_with_workspace is kept", func(t *testing.T) {
		both := `{"id":"wks_test","status":"stopped","volumes":[` + vgBound + `,` + vgSecond + `]}`
		h := wave3Harness(t, append(append([]expectedRequest{}, start...),
			expectedRequest{"PUT", wave3Workspace + "/volumes", `{"volumes":[{"id":"vol_first","mount_path":"/moved","delete_with_workspace":true},{"id":"vol_second","mount_path":"/cache"}]}`, both})...)
		guidedResult(t, h, "vol_first:/moved vol_second:/cache\n", ExitOK, "ws", "volume", "set", "wks_test")
	})
	t.Run("no available volumes", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", vgStopped}, expectedRequest{"GET", "/v1/volumes", "", `{"data":[]}`})
		_, stderr := guidedResult(t, h, "\n", ExitOK, "ws", "volume", "set", "wks_test")
		requireText(t, stderr, "Available volumes in global-1: none")
	})
	t.Run("a binding first argument opens the workspace picker", func(t *testing.T) {
		const empty = `{"id":"wks_empty","name":"empty","status":"stopped","volumes":[]}`
		h := wave3Harness(t,
			expectedRequest{"GET", workspaceListPath, "", `{"data":[` + empty + `,` + vgStopped + `]}`},
			expectedRequest{"GET", "/v1/volumes/vol_second", "", vgCacheVol},
			expectedRequest{"PUT", wave3Workspace + "/volumes", `{"volumes":[{"id":"vol_second","mount_path":"/cache"}]}`, vgStopping},
		)
		_, stderr := guidedResult(t, h, "1\n", ExitOK, "ws", "volume", "set", "vol_second:/cache")
		requireText(t, stderr, "Select a workspace")
		rejectText(t, stderr, "wks_empty")
	})
}

func TestWorkspaceVolumeExplicitClear(t *testing.T) {
	t.Run("detach --all", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"PUT", wave3Workspace + "/volumes", `{"volumes":[]}`, vgStopping})
		expectSuccess(t, h, "ws", "volume", "detach", "wks_test", "--all", "--json")
	})
	t.Run("set --clear", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"PUT", wave3Workspace + "/volumes", `{"volumes":[]}`, vgStopping})
		expectSuccess(t, h, "ws", "volumes", "set", "wks_test", "--clear", "--json")
	})
	for _, tc := range []struct {
		args []string
		hint string
		msg  string
	}{
		{[]string{"ws", "volume", "detach", "wks_test"}, "Pass a volume ID or name to detach one binding, or --all to detach every volume.", ""},
		{[]string{"ws", "volume", "set", "wks_test"}, "Pass vol_id:/path bindings, or --clear to detach every volume.", ""},
		{[]string{"ws", "volume", "set", "vol_1:/data"}, "Pass the workspace first, for example `kibo ws volume set wks_123 vol_1:/data`.", "workspace ID or name is required before volume bindings"},
		{[]string{"ws", "volume", "detach", "wks_test", "vol_1", "--all"}, "", ""},
		{[]string{"ws", "volume", "set", "wks_test", "vol_1:/data", "--clear"}, "", ""},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			h := wave3Harness(t)
			for _, key := range []string{"kb_wave3_cli", ""} {
				h.env["KIBOTOS_API_KEY"] = key
				code, stdout, stderr := h.run(append(append([]string{}, tc.args...), "--no-input", "--json")...)
				if code != ExitUsage || stdout != "" {
					t.Fatalf("exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
				}
				d := envelope(t, stderr)
				if tc.hint != "" && d.Hint != tc.hint {
					t.Errorf("hint = %q, want %q", d.Hint, tc.hint)
				}
				if tc.msg != "" && d.Message != tc.msg {
					t.Errorf("message = %q, want %q", d.Message, tc.msg)
				}
			}
		})
	}
}

func TestWorkspaceVolumeGroupShape(t *testing.T) {
	h := wave3Harness(t)
	for _, args := range [][]string{
		{"ws", "volume", "attach", "wks_test", "vol_1", "--mount-path", "/data"},
		{"ws", "volume", "attach", "wks_test", "--volume", "vol_1"},
		{"ws", "create", "-t", "base", "--mount-path", "/data"},
		{"ws", "create", "-t", "base", "--delete-volume"},
	} {
		code, _, stderr := h.run(append(args, "--no-input")...)
		if code != ExitUsage || !strings.Contains(stderr, "unknown flag") {
			t.Errorf("%v = %d, %q", args, code, stderr)
		}
	}
}

func TestSingleNameMatchIgnoresStateFilter(t *testing.T) {
	// A name resolves like its ID, so a creating workspace reaches the volume
	// lookup instead of failing in the picker's state filter.
	h := wave3Harness(t,
		expectedRequest{"GET", workspaceListPath, "", `{"data":[{"id":"wks_test","name":"dev","status":"creating","zone":"global-1"}]}`},
		expectedRequest{"GET", "/v1/volumes/vol_1", "", `{"id":"vol_1","zone":"global-1","status":"available"}`},
		expectedRequest{"GET", wave3Workspace, "", `{"id":"wks_test","name":"dev","status":"creating","zone":"global-1"}`},
		expectedRequest{"PUT", wave3Workspace + "/volumes", "", `{"id":"wks_test","name":"dev","status":"creating"}`},
	)
	if code, _, stderr := h.run("ws", "volume", "attach", "dev", "vol_1", "--mount", "/data", "--json"); code != ExitOK {
		t.Errorf("exit = %d, stderr = %q", code, stderr)
	}
}

func TestVolumeSetByNameWithoutVolumes(t *testing.T) {
	const dev = `{"id":"wks_test","name":"dev","status":"stopped","zone":"global-1"}`
	h := wave3Harness(t,
		expectedRequest{"GET", workspaceListPath, "", `{"data":[` + dev + `]}`},
		expectedRequest{"GET", "/v1/volumes/vol_1", "", `{"id":"vol_1","zone":"global-1","status":"available"}`},
		expectedRequest{"PUT", wave3Workspace + "/volumes", `{"volumes":[{"id":"vol_1","mount_path":"/data"}]}`, dev},
	)
	if code, _, stderr := h.run("ws", "volume", "set", "dev", "vol_1:/data", "--no-input", "--json"); code != ExitOK {
		t.Errorf("exit = %d, stderr = %q", code, stderr)
	}
}
