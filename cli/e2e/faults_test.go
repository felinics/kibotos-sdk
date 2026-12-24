//go:build e2e

package e2e

import (
	"fmt"
	"strings"
	"testing"
)

// The tests in this file make the conformance server misbehave.

func inject(t *testing.T, fault map[string]any) {
	t.Helper()
	if controlURL == "" {
		t.Skip("SKIP: only the conformance server can inject faults")
	}
	need(t, control("POST", "/faults", fault, nil))
}

func TestFaultRetries(t *testing.T) {
	if controlURL == "" {
		note(t, "only the conformance server can inject faults")
		t.Skip("SKIP: only the conformance server can inject faults")
	}
	ws := newWorkspace(t)
	inject(t, map[string]any{"operation": "getWorkspace", "times": 2, "status": 503, "retry_after": "0"})
	status(t, "workspace", ws, "available")
	// The connection to the workspace breaks while a command runs.
	inject(t, map[string]any{"operation": "ProcessService/Start", "workspace_id": ws, "break_after_messages": 2})
	out := kibo(t, "exec", ws, "--", "sh", "-c", "echo one; sleep 1; echo two")
	check(t, out == "one\ntwo\n", "output %q", out)
	// Sessions expire between two requests.
	need(t, control("POST", "/sessions/expire", map[string]any{"workspace_id": ws}, nil))
	check(t, kibo(t, "exec", ws, "--", "echo", "again") == "again\n", "no new session")
}

func TestFaultErrors(t *testing.T) {
	inject(t, map[string]any{"operation": "listVolumes", "times": -1, "status": 502, "raw_body": "<html>bad gateway</html>"})
	defer func() { need(t, control("DELETE", "/faults", nil, nil)) }()
	r := call{args: []string{"volume", "list", "--json"}}.try(t)
	failure, _ := parse(t, nil, lastObject(r.stderr))["error"].(map[string]any)
	check(t, r.code == 1 && r.stdout == "" && failure["status"] == 502.0, "result %+v", r)
	need(t, control("DELETE", "/faults", nil, nil))

	inject(t, map[string]any{"operation": "createVolume", "status": 409, "code": "quota_exceeded", "message": "No more volumes."})
	failure = fails(t, 1, "quota_exceeded", "volume", "create", "--name", run+"-quota", "--size", "1", "--label", label)
	check(t, failure["message"] == "No more volumes.", "failure %v", failure)
}

func TestFaultZone(t *testing.T) {
	if controlURL == "" {
		t.Skip("SKIP: only the conformance server can inject faults")
	}
	volume := id(t, "volume", "create", "--name", run+"-zone", "--size", "1", "--label", label)
	cleanup(t, "volume", "delete", volume)
	need(t, control("PATCH", "/settings", map[string]any{"unavailable_zones": []string{"global-2"}}, nil))
	defer func() { need(t, control("PATCH", "/settings", map[string]any{"unavailable_zones": []string{}}, nil)) }()
	r := call{args: []string{"volume", "list", "--label", label}}.try(t)
	check(t, r.code == 0 && strings.Contains(r.stdout, volume) && strings.Contains(r.stderr, "global-2"), "result %+v", r)
	page := asJSON(t, "volume", "list", "--label", label)
	check(t, fmt.Sprint(page["unavailable_zones"]) == "[global-2]", "page %v", page)
}
