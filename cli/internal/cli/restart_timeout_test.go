package cli

import "testing"

// A start without a timeout sets one hour. A command that stops and starts a
// workspace must not give an expiration to one that has none.
func TestRestartKeepsNoTimeout(t *testing.T) {
	const (
		expiring = `{"id":"wks_test","name":"dev","status":"available","zone":"global-1","timeout":{"action":"stop","expires_at":"2026-12-26T12:00:00Z"}}`
		off      = `{"timeout":{"action":"stop","seconds":0}}`
	)
	stopped := func(start string) []expectedRequest {
		return []expectedRequest{
			{"POST", wave3Workspace + "/stop", "", shortcutStopping},
			{"GET", wave3Workspace + "/wait?status=stopped&timeout=4", "", shortcutStopped},
			{"POST", wave3Workspace + "/start", start, availableWorkspace},
		}
	}
	for _, tt := range []struct {
		name          string
		args          []string
		before, apply *expectedRequest // requests before the stop and between the stop and the start
	}{
		{name: "restart", args: []string{"restart", "wks_test"}},
		{
			name: "resize", args: []string{"resize", "wks_test", "--vcpus", "4", "--restart"},
			apply: &expectedRequest{"PATCH", wave3Workspace, `{"resources":{"vcpus":4}}`, shortcutStopped},
		},
		{
			name: "packs", args: []string{"packs", "set", "wks_test", "node", "--restart"},
			before: &expectedRequest{"PUT", wave3Workspace + "/packs", `{"packs":[{"id":"node"}]}`, ""},
		},
	} {
		for _, workspace := range []struct{ name, json, start string }{
			{"without timeout", availableWorkspace, off},
			{"with timeout", expiring, `{}`},
		} {
			t.Run(tt.name+" "+workspace.name, func(t *testing.T) {
				requests := []expectedRequest{{"GET", wave3Workspace, "", workspace.json}}
				if tt.before != nil {
					before := *tt.before
					before.response = workspace.json
					requests = append(requests, before)
				}
				sequence := stopped(workspace.start)
				requests = append(requests, sequence[:2]...)
				if tt.apply != nil {
					requests = append(requests, *tt.apply)
				}
				requests = append(requests, sequence[2])
				args := append([]string{"ws"}, tt.args...)
				expectSuccess(t, wave3Harness(t, requests...), append(args, "--no-wait", "--wait-timeout", "4s", "--json")...)
			})
		}
	}

	t.Run("an explicit timeout wins", func(t *testing.T) {
		requests := append([]expectedRequest{{"GET", wave3Workspace, "", availableWorkspace}}, stopped(`{"timeout":{"seconds":7200}}`)...)
		expectSuccess(t, wave3Harness(t, requests...), "ws", "restart", "wks_test", "--timeout", "2h", "--no-wait", "--wait-timeout", "4s", "--json")
	})
}
