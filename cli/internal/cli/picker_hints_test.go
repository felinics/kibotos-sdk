package cli

import (
	"strings"
	"testing"
)

func TestEmptyPickerHintsAreOptIn(t *testing.T) {
	t.Chdir(t.TempDir())
	const hint = "Create one with `kibo ws create`."
	list := expectedRequest{"GET", workspaceListPath, "", `{"data":[]}`}
	for _, tc := range []struct {
		args    []string
		wantHit bool
	}{
		{[]string{"open"}, true},
		{[]string{"tunnel"}, true},
		{[]string{"exp", "create"}, true},
		{[]string{"files", "stat"}, true},
		{[]string{"cp", ":/app/file"}, true},
		{[]string{"ws", "stop"}, false},
		{[]string{"ws", "restart"}, false},
		{[]string{"ws", "delete"}, false},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			h := wave3Harness(t, list)
			_, stderr := guidedResult(t, h, "", ExitError, tc.args...)
			if got := strings.Contains(stderr, hint); got != tc.wantHit {
				t.Fatalf("hint present = %v, want %v; stderr %q", got, tc.wantHit, stderr)
			}
		})
	}
}
