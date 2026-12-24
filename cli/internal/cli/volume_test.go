package cli

import (
	"testing"
)

const (
	volListPath   = "/v1/volumes"
	volDataFree   = `{"id":"vol_1","name":"data","zone":"z1","size_gib":50,"status":"available"}`
	volDataBound  = `{"id":"vol_1","name":"data","zone":"z1","size_gib":50,"status":"available","workspace_id":"wks_123"}`
	volDeleting   = `{"id":"vol_3","name":"gone","zone":"z1","size_gib":10,"status":"deleting"}`
	volOtherBound = `{"id":"vol_2","name":"busy","zone":"z1","size_gib":10,"status":"available","workspace_id":"wks_9"}`
)

func TestVolumeDeleteEligibility(t *testing.T) {
	const placeholderHint = "Detach it first with `kibo ws volume detach <workspace> <volume>`."

	t.Run("picker lists only deletable volumes", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", volListPath, "", `{"data":[` + volOtherBound + `,` + volDeleting + `,` + volDataFree + `]}`},
			expectedRequest{"DELETE", "/v1/volumes/vol_1", "", `{"id":"vol_1","name":"data","status":"deleting"}`},
		)
		_, stderr := guidedResult(t, h, "1\ny\n", ExitOK, "volume", "delete", "--no-wait")
		requireText(t, stderr, "data (vol_1)")
		rejectText(t, stderr, "busy", "gone")
	})

	t.Run("empty picker", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", volListPath, "", `{"data":[` + volOtherBound + `,` + volDeleting + `]}`},
		)
		_, stderr := guidedResult(t, h, "", ExitError, "volume", "delete")
		requireText(t, stderr, "no unattached volumes found", placeholderHint)
	})

	t.Run("attached by name fails before confirm", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", volListPath, "", `{"data":[` + volDataBound + `]}`},
		)
		code, stdout, stderr := h.run("volume", "delete", "data", "--json")
		if code != ExitError || stdout != "" {
			t.Fatalf("exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
		}
		d := envelope(t, stderr)
		if d.Code != "volume_attached" ||
			d.Message != "volume data (vol_1) is attached to workspace wks_123" ||
			d.Hint != "Detach it first with `kibo ws volume detach wks_123 vol_1`." {
			t.Errorf("detail = %+v", d)
		}
	})

	t.Run("vol ID in a terminal is fetched and checked", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", "/v1/volumes/vol_1", "", volDataBound},
		)
		_, stderr := guidedResult(t, h, "y\n", ExitError, "volume", "delete", "vol_1")
		requireText(t, stderr, "volume data (vol_1) is attached to workspace wks_123",
			"Detach it first with `kibo ws volume detach wks_123 vol_1`.")
		rejectText(t, stderr, "[y/N]")
	})

	t.Run("non-interactive vol ID sends no GET", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"DELETE", "/v1/volumes/vol_1", "", `{"id":"vol_1","status":"deleting"}`},
		)
		code, _, stderr := h.run("volume", "delete", "vol_1", "--no-wait", "--json")
		if code != ExitOK {
			t.Fatalf("exit = %d, stderr = %q", code, stderr)
		}
	})
}

func TestVolumeIDPromptsShowCurrent(t *testing.T) {
	t.Run("delete confirm shows name and size", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", "/v1/volumes/vol_1", "", volDataFree},
			expectedRequest{"DELETE", "/v1/volumes/vol_1", "", `{"id":"vol_1","name":"data","status":"deleting"}`},
		)
		_, stderr := guidedResult(t, h, "y\n", ExitOK, "volume", "delete", "vol_1", "--no-wait")
		requireText(t, stderr, "data", "vol_1", "50 GiB")
	})

	t.Run("resize prompt shows current size", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", "/v1/volumes/vol_1", "", volDataFree},
			expectedRequest{"POST", "/v1/volumes/vol_1/resize", `{"size_gib":100}`, `{"id":"vol_1","size_gib":100,"status":"resizing"}`},
		)
		_, stderr := guidedResult(t, h, "40\n100\n", ExitOK, "volume", "resize", "vol_1", "--no-wait")
		requireText(t, stderr, "New size (current 50 GiB):", "must be larger")
	})

	t.Run("update prompt shows name", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", "/v1/volumes/vol_1", "", volDataFree},
			expectedRequest{"PATCH", "/v1/volumes/vol_1", `{"name":"data2"}`, `{"id":"vol_1","name":"data2","status":"available"}`},
		)
		_, stderr := guidedResult(t, h, "data2\n", ExitOK, "volume", "update", "vol_1")
		requireText(t, stderr, "New volume name", "[data]")
	})
}
