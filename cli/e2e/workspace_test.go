//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// workspaceFlags are what every workspace of the suite has. If this program is
// killed, nothing stays for long.
func workspaceFlags(name string, flags ...string) []string {
	return append([]string{
		"workspace", "create", "--template", template, "--name", name, "--label", label,
		"--vcpus", "1", "--memory", "1Gi", "--timeout", "30m", "--timeout-action", "delete",
	}, flags...)
}

func newWorkspace(t *testing.T, flags ...string) string {
	t.Helper()
	ws := id(t, workspaceFlags(run+"-"+randomHex(3), flags...)...)
	cleanup(t, "workspace", "delete", ws)
	return ws
}

var sharedWorkspace = sync.OnceValues(func() (string, error) {
	r, err := call{args: append(workspaceFlags(run+"-shared"), "-q")}.run()
	if err == nil && r.code != 0 {
		err = fmt.Errorf("create the shared workspace: %s", r.stderr)
	}
	return strings.TrimSpace(r.stdout), err
})

// shared returns a workspace for tests that do not change it. The end of the
// suite deletes it.
func shared(t *testing.T) string {
	t.Helper()
	ws, err := sharedWorkspace()
	need(t, err)
	return ws
}

func status(t *testing.T, kind, id, want string) {
	t.Helper()
	got := asJSON(t, kind, "get", id)
	check(t, got["status"] == want, "%s %s is %v, want %s", kind, id, got["status"], want)
}

func TestWorkspaceLifecycle(t *testing.T) {
	t.Parallel()
	name := run + "-lifecycle"
	created := asJSON(t, workspaceFlags(name, "--no-wait")...)
	ws, _ := created["id"].(string)
	cleanup(t, "workspace", "delete", ws)
	check(t, ws != "" && created["name"] == name && created.at("labels", "e2e-run") == run && created.at("timeout", "action") == "delete",
		"created %v", created)
	waited := asJSON(t, "workspace", "wait", ws)
	check(t, waited["status"] == "available", "waited %v", waited)
	check(t, contains(t, ws, "workspace", "list", "--label", label), "%s is not in the list", ws)
	check(t, contains(t, ws, "workspace", "list", "--label", label, "--status", "available"), "%s is not in the list of available ones", ws)
	check(t, !contains(t, ws, "workspace", "list", "--label", label, "--status", "stopped"), "%s is in the list of stopped ones", ws)

	// The commands take a name as well.
	got := asJSON(t, "workspace", "get", name)
	check(t, got["id"] == ws && got.at("resources", "vcpus") == 1.0 && got.at("resources", "memory_mib") == 1024.0, "got %v", got)
	check(t, strings.Contains(kibo(t, "workspace", "get", ws), name), "the details do not show the name")

	updated := asJSON(t, "workspace", "update", ws, "--name", name+"-2", "--label", "extra=1")
	check(t, updated["name"] == name+"-2" && updated.at("labels", "extra") == "1" && updated.at("labels", "e2e-run") == run, "updated %v", updated)
	updated = asJSON(t, "workspace", "update", ws, "--clear-name", "--unset-label", "extra")
	check(t, updated["name"] == "" && updated.at("labels", "extra") == nil, "updated %v", updated)

	timeout := asJSON(t, "workspace", "timeout", ws, "25m", "--timeout-action", "delete")
	check(t, timeout.at("timeout", "action") == "delete", "timeout %v", timeout["timeout"])

	eventually(t, "the first sample", func() bool {
		metrics := asJSON(t, "workspace", "metrics", ws)
		return len(metrics) > 0
	})
	kibo(t, "workspace", "metrics", ws)

	stopped := asJSON(t, "workspace", "stop", ws, "--yes")
	check(t, stopped["status"] == "stopped", "stopped %v", stopped["status"])
	failure := fails(t, 1, "invalid_state", "exec", ws, "--", "true")
	check(t, strings.Contains(fmt.Sprint(failure["hint"]), "kibo ws start"), "hint %v", failure["hint"])
	resized := asJSON(t, "workspace", "resize", ws, "--memory", "2Gi")
	check(t, resized.at("resources", "memory_mib") == 2048.0, "resized %v", resized["resources"])
	started := asJSON(t, "workspace", "start", ws)
	check(t, started["status"] == "available", "started %v", started["status"])
	restarted := asJSON(t, "workspace", "restart", ws, "--yes")
	check(t, restarted["status"] == "available", "restarted %v", restarted["status"])
	check(t, kibo(t, "exec", ws, "--", "echo", "back") == "back\n", "no command runs after the restart")

	deleted := asJSON(t, "workspace", "delete", ws, "--yes")
	check(t, deleted["status"] == "deleted", "deleted %v", deleted["status"])
	fails(t, 1, "workspace_not_found", "workspace", "get", ws)
}

func TestVolumes(t *testing.T) {
	t.Parallel()
	name := run + "-volume"
	first := id(t, "volume", "create", "--name", name, "--size", "1", "--label", label)
	cleanup(t, "volume", "delete", first)
	second := asJSON(t, "volume", "create", "--name", name+"-2", "--size", "1Gi", "--label", label, "--no-wait")
	cleanup(t, "volume", "delete", fmt.Sprint(second["id"]))
	check(t, asJSON(t, "volume", "wait", fmt.Sprint(second["id"]))["status"] == "available", "the volume is not available")
	check(t, contains(t, first, "volume", "list", "--label", label), "%s is not in the list", first)
	got := asJSON(t, "volume", "get", name)
	check(t, got["id"] == first && got["size_gib"] == 1.0, "got %v", got)
	updated := asJSON(t, "volume", "update", first, "--name", name+"-1", "--label", "extra=1")
	check(t, updated["name"] == name+"-1" && updated.at("labels", "extra") == "1", "updated %v", updated)
	resized := asJSON(t, "volume", "resize", first, "--size", "2Gi")
	check(t, resized["size_gib"] == 2.0 && resized["status"] == "available", "resized %v", resized)

	ws := newWorkspace(t, "--volume", first+":/data")
	bound := func(o object) string {
		var out []string
		for _, volume := range o.list("volumes") {
			out = append(out, fmt.Sprint(volume.at("id"), ":", volume.at("mount_path")))
		}
		return strings.Join(out, ",")
	}
	got = asJSON(t, "workspace", "get", ws)
	check(t, bound(got) == first+":/data", "volumes %s", bound(got))
	kibo(t, "exec", ws, "--user", "root", "--", "sh", "-c", "echo kept > /data/file")
	attached := asJSON(t, "workspace", "volume", "attach", ws, fmt.Sprint(second["id"]), "--mount", "/more", "--restart")
	check(t, bound(attached) == first+":/data,"+fmt.Sprint(second["id"])+":/more" && attached["status"] == "available", "attached %s", bound(attached))
	check(t, kibo(t, "exec", ws, "--user", "root", "--", "cat", "/data/file") == "kept\n", "the volume lost its content")
	detached := asJSON(t, "workspace", "volume", "detach", ws, fmt.Sprint(second["id"]), "--restart", "--yes")
	check(t, bound(detached) == first+":/data", "detached %s", bound(detached))
	set := asJSON(t, "workspace", "volume", "set", ws, first+":/elsewhere", "--restart")
	check(t, bound(set) == first+":/elsewhere", "set %s", bound(set))
	set = asJSON(t, "workspace", "volume", "set", ws, "--clear", "--restart", "--yes")
	check(t, bound(set) == "", "cleared %s", bound(set))

	deleted := asJSON(t, "volume", "delete", first, "--yes")
	check(t, deleted["id"] == first, "deleted %v", deleted)
	fails(t, 1, "volume_not_found", "volume", "get", first)
}

func TestWorkspacePacks(t *testing.T) {
	t.Parallel()
	pack := os.Getenv("KIBOTOS_E2E_PACK")
	if pack == "" {
		zone := asJSON(t, "workspace", "get", shared(t))["zone"]
		for _, item := range asJSON(t, "pack", "list", "--zone", fmt.Sprint(zone)).list("data") {
			if item["owner"] == "platform" {
				pack = fmt.Sprint(item["id"])
				break
			}
		}
	}
	if pack == "" {
		skip(t, "the deployment has no Pack of the platform, set KIBOTOS_E2E_PACK",
			"workspace packs add", "workspace packs remove", "workspace packs set")
	}
	packs := func(o object) string {
		var out []string
		for _, item := range o.list("packs") {
			out = append(out, fmt.Sprint(item["id"]))
		}
		return strings.Join(out, ",")
	}
	ws := newWorkspace(t)
	added := asJSON(t, "workspace", "packs", "add", ws, pack, "--restart")
	check(t, packs(added) == pack && added["status"] == "available", "added %q", packs(added))
	removed := asJSON(t, "workspace", "packs", "remove", ws, pack, "--yes")
	check(t, packs(removed) == "", "removed %q", packs(removed))
	set := asJSON(t, "workspace", "packs", "set", ws, pack)
	check(t, packs(set) == pack, "set %q", packs(set))
	set = asJSON(t, "workspace", "packs", "set", ws, "--clear", "--yes")
	check(t, packs(set) == "", "cleared %q", packs(set))
}

func TestDesktop(t *testing.T) {
	t.Parallel()
	pack := os.Getenv("KIBOTOS_E2E_DESKTOP_PACK")
	for _, item := range asJSON(t, "pack", "list").list("data") {
		if pack == "" && item["owner"] == "platform" && strings.Contains(fmt.Sprint(item["provided_capabilities"]), "desktop") {
			pack = fmt.Sprint(item["id"])
		}
	}
	if pack == "" {
		var all []string
		for _, prefix := range []string{"", "workspace "} {
			for _, sub := range []string{"", " screenshot", " click", " type", " press"} {
				all = append(all, prefix+"desktop"+sub)
			}
		}
		skip(t, "no Pack of the platform has a desktop, set KIBOTOS_E2E_DESKTOP_PACK", all...)
	}
	ws := newWorkspace(t, "--pack", pack, "--vcpus", "2", "--memory", "4Gi")
	for _, prefix := range [][]string{{"desktop"}, {"workspace", "desktop"}} {
		desktop := func(args ...string) []string { return append(append([]string{}, prefix...), args...) }
		opened := asJSON(t, desktop(ws, "--no-open")...)
		check(t, strings.Contains(fmt.Sprint(opened["url"]), "/desktop/"+ws), "opened %v", opened)

		file := home + "/" + randomHex(4) + ".png"
		eventually(t, "the start of the desktop", func() bool {
			return call{args: desktop("screenshot", ws, file)}.try(t).code == 0
		})
		kibo(t, desktop("screenshot", ws, file)...)
		data, err := os.ReadFile(file)
		check(t, err == nil && strings.HasPrefix(string(data), "\x89PNG\r\n"), "the screenshot is no PNG: %v", err)
		check(t, strings.HasPrefix(kibo(t, desktop("screenshot", ws, "-")...), "\x89PNG\r\n"), "stdout is no PNG")

		clicked := asJSON(t, desktop("click", ws, "20", "30")...)
		check(t, clicked.at("pointer", "x") == 20.0 && clicked.at("pointer", "y") == 30.0, "clicked %v", clicked)
		kibo(t, desktop("type", ws, "hello, 你好")...)
		kibo(t, desktop("press", ws, "ctrl+a", "delete", "plus", "Enter")...)
	}
	kibo(t, "desktop", "type", ws, strings.Repeat("long ", 140)) // more than one request can type
	failure := fails(t, 1, "invalid_request", "desktop", "press", ws, "no-such-key")
	check(t, failure["message"] != "", "failure %v", failure)
	if controlURL != "" {
		var actions []map[string]any
		need(t, control("GET", "/workspaces/"+ws+"/desktop/actions", nil, &actions))
		check(t, len(actions) >= 6, "the desktop performed %v", actions)
	}
}

func TestPickers(t *testing.T) {
	t.Parallel()
	name := run + "-picked"
	ws := id(t, workspaceFlags(name)...)
	cleanup(t, "workspace", "delete", ws)

	// The question names the workspace, and "no" is the default.
	term := onTerminal(t, "workspace", "delete", name)
	term.expect(ws, "[y/N]")
	term.send("\r")
	term.exits(1)
	status(t, "workspace", ws, "available")

	term = onTerminal(t, "workspace", "delete", name)
	term.expect("[y/N]")
	term.send("y\r")
	term.exits(0)
	fails(t, 1, "workspace_not_found", "workspace", "get", ws)

	// A menu, driven with the keyboard.
	shared(t)
	term = onTerminal(t, "template", "get")
	term.expect("template", template)
	term.send("\x1b[B\r")
	term.exits(0)
	term = onTerminal(t, "template", "get")
	term.expect("template")
	term.send("\x03")
	term.exits(1)

	// Without a terminal nothing asks.
	begin := time.Now()
	fails(t, 2, "invalid_usage", "workspace", "get")
	fails(t, 2, "invalid_usage", "volume", "create", "--no-input")
	check(t, time.Since(begin) < 20*time.Second, "kibo seems to have asked")
}
