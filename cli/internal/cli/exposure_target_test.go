package cli

import (
	"errors"
	"strings"
	"testing"
)

func TestParseExposureArgs(t *testing.T) {
	for _, tc := range []struct {
		name    string
		args    []string
		want    exposureTarget
		wantErr string
	}{
		{"none", nil, exposureTarget{}, ""},
		{"lone exposure id", []string{"exp_1"}, exposureTarget{ExposureRef: "exp_1"}, ""},
		{"lone port", []string{"8080"}, exposureTarget{Port: 8080}, ""},
		{"lone workspace", []string{"dev"}, exposureTarget{WorkspaceRef: "dev"}, ""},
		{"workspace and exposure", []string{"dev", "exp_1"}, exposureTarget{WorkspaceRef: "dev", ExposureRef: "exp_1"}, ""},
		{"workspace and port", []string{"dev", "8080"}, exposureTarget{WorkspaceRef: "dev", Port: 8080}, ""},
		{"non-integer second arg is an exposure id", []string{"dev", "other"}, exposureTarget{WorkspaceRef: "dev", ExposureRef: "other"}, ""},
		{"lone out-of-range port", []string{"70000"}, exposureTarget{}, "invalid port"},
		{"second arg out-of-range port", []string{"dev", "0"}, exposureTarget{}, "invalid port"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseExposureArgs(tc.args)
			if tc.wantErr != "" {
				var cliErr *CLIError
				if !errors.As(err, &cliErr) || cliErr.ExitCode != ExitUsage || !strings.Contains(cliErr.Message, tc.wantErr) {
					t.Fatalf("err = %v, want usage error containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("got %+v, %v; want %+v", got, err, tc.want)
			}
		})
	}
}

const (
	expEndpoint   = wave3Workspace + "/exposures"
	expActiveJSON = `{"id":"exp_active","port":8080,"url":"https://a.example.test","status":"active"}`
	expExpired    = `{"id":"exp_old","port":8080,"url":"https://old.example.test","status":"active","expires_at":"2000-01-01T00:00:00Z"}`
	expOther      = `{"id":"exp_other","port":9090,"url":"https://o.example.test","status":"active"}`
)

func TestExposureByPort(t *testing.T) {
	t.Run("revoke finds the active exposure for the port", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", expEndpoint, "", `{"data":[` + expExpired + `,` + expOther + `,` + expActiveJSON + `]}`},
			expectedRequest{"DELETE", expEndpoint + "/exp_active", "", `{"id":"exp_active","port":8080,"status":"revoked"}`},
		)
		stdout := expectSuccess(t, h, "exp", "revoke", "wks_test", "8080", "--json")
		requireText(t, stdout, `"id": "exp_active"`)
	})
	t.Run("get finds the active exposure for the port", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", expEndpoint, "", `{"data":[` + expActiveJSON + `]}`},
			expectedRequest{"GET", expEndpoint + "/exp_active", "", expActiveJSON},
		)
		requireText(t, expectSuccess(t, h, "exp", "get", "wks_test", "8080", "--json"), `"id": "exp_active"`)
	})
	t.Run("miss", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", expEndpoint, "", `{"data":[` + expExpired + `]}`})
		_, stderr := guidedResult(t, h, "", ExitError, "exp", "get", "wks_test", "8080", "--json")
		requireText(t, stderr, "no active exposure for port 8080 on workspace wks_test", "Run `kibo open wks_test 8080` to create one.")
	})
	t.Run("several matches are ambiguous non-interactively", func(t *testing.T) {
		second := `{"id":"exp_two","port":8080,"url":"https://b.example.test","status":"active"}`
		h := wave3Harness(t, expectedRequest{"GET", expEndpoint, "", `{"data":[` + expActiveJSON + `,` + second + `]}`})
		_, stderr := guidedResult(t, h, "", ExitUsage, "exp", "revoke", "wks_test", "8080", "--no-input")
		requireText(t, stderr, "multiple active exposures match port 8080", "exp_active", "exp_two")
	})
	t.Run("several matches show a picker in a terminal", func(t *testing.T) {
		second := `{"id":"exp_two","port":8080,"url":"https://b.example.test","status":"active"}`
		h := wave3Harness(t,
			expectedRequest{"GET", expEndpoint, "", `{"data":[` + expActiveJSON + `,` + second + `]}`},
			expectedRequest{"GET", expEndpoint + "/exp_two", "", second},
		)
		_, stderr := guidedResult(t, h, "2\n", ExitOK, "exp", "get", "wks_test", "8080")
		requireText(t, stderr, "Multiple exposures for port 8080:")
	})
}

func TestExposureLoneID(t *testing.T) {
	for _, cmd := range []string{"get", "revoke"} {
		t.Run("non-interactive "+cmd, func(t *testing.T) {
			h := wave3Harness(t)
			stdout, stderr := guidedResult(t, h, "", ExitUsage, "exp", cmd, "exp_1", "--no-input")
			requireText(t, stderr, "Pass the workspace before the exposure, for example `kibo exp "+cmd+" wks_123 exp_123`.")
			if stdout != "" {
				t.Fatalf("stdout = %q", stdout)
			}
		})
		t.Run("non-interactive lone port "+cmd, func(t *testing.T) {
			h := wave3Harness(t)
			_, stderr := guidedResult(t, h, "", ExitUsage, "exp", cmd, "8080", "--json")
			requireText(t, stderr, "Pass the workspace before the port, for example `kibo exp "+cmd+" wks_123 8080`.")
		})
	}
	t.Run("interactive picks an unfiltered workspace", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", workspaceListPath, "", availableWorkspaceList},
			expectedRequest{"GET", wave3Workspace + "/exposures/exp_1", "", expActiveJSON},
		)
		_, stderr := guidedResult(t, h, "2\n", ExitOK, "exp", "get", "exp_1")
		requireText(t, stderr, "Select a workspace with the exposure:", "offline", "dev")
	})
}

func TestExposureRevokeSkipsExpired(t *testing.T) {
	t.Run("picker omits expired", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", expEndpoint, "", `{"data":[` + expExpired + `,` + expActiveJSON + `]}`},
			expectedRequest{"DELETE", expEndpoint + "/exp_active", "", `{"id":"exp_active","port":8080,"status":"revoked"}`},
		)
		_, stderr := guidedResult(t, h, "1\ny\n", ExitOK, "exp", "revoke", "wks_test")
		requireText(t, stderr, "exp_active")
		rejectText(t, stderr, "exp_old")
	})
	t.Run("get picker marks expired", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", expEndpoint, "", `{"data":[` + expExpired + `]}`},
			expectedRequest{"GET", expEndpoint + "/exp_old", "", expExpired},
		)
		_, stderr := guidedResult(t, h, "1\n", ExitOK, "exp", "get", "wks_test")
		requireText(t, stderr, "exp_old", "expired · https://old.example.test")
	})
	t.Run("only expired leaves nothing to revoke", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", workspaceListPath, "", availableWorkspaceList},
			expectedRequest{"GET", expEndpoint, "", `{"data":[` + expExpired + `]}`},
		)
		_, stderr := guidedResult(t, h, "", ExitError, "exp", "revoke", "dev")
		requireText(t, stderr, "no active exposures found for workspace dev (wks_test)")
	})
}

func TestExposureEmptyHint(t *testing.T) {
	h := wave3Harness(t,
		expectedRequest{"GET", workspaceListPath, "", availableWorkspaceList},
		expectedRequest{"GET", expEndpoint, "", `{"data":[]}`},
	)
	_, stderr := guidedResult(t, h, "", ExitError, "exp", "get", "dev")
	requireText(t, stderr, "no exposures found for workspace dev (wks_test)", "Create one with `kibo open wks_test <port>`.")

	h = wave3Harness(t, expectedRequest{"GET", expEndpoint, "", `{"data":[]}`}, expectedRequest{"GET", wave3Workspace, "", availableWorkspace})
	_, stderr = guidedResult(t, h, "", ExitError, "exp", "revoke", "wks_test")
	requireText(t, stderr, "no active exposures found for workspace dev (wks_test)", "Create one with `kibo open wks_test <port>`.")
}
