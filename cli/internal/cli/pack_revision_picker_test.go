package cli

import "testing"

func TestPackRevisionPicker(t *testing.T) {
	const pack = `{"id":"tools","default_revision":"r3","tags":{"stable":"r2","beta":"r3","latest":"r3"}}`
	const rev = `{"id":"r2","pack_id":"tools"}`
	get := expectedRequest{"GET", "/v1/packs/tools", "", pack}
	t.Run("options and default", func(t *testing.T) {
		h := wave3Harness(t, get, expectedRequest{"GET", "/v1/packs/tools/revisions/r3", "", rev})
		_, stderr := guidedResult(t, h, "\n", ExitOK, "pack", "revision", "get", "tools")
		requireText(t, stderr, "Select a revision of tools:", "1) r3 · latest, beta\n  2) r2 · stable\n  3) Enter another revision…")
		requireText(t, stderr, "r3 · latest, beta", "r2 · stable")
		rejectText(t, stderr, "Revision [r3]:")
	})
	t.Run("choose option", func(t *testing.T) {
		h := wave3Harness(t, get, expectedRequest{"GET", "/v1/packs/tools/revisions/r2", "", rev})
		guidedResult(t, h, "2\n", ExitOK, "pack", "revision", "get", "tools")
	})
	t.Run("enter another", func(t *testing.T) {
		h := wave3Harness(t, get, expectedRequest{"GET", "/v1/packs/tools/revisions/r9", "", rev})
		_, stderr := guidedResult(t, h, "3\nr9\n", ExitOK, "pack", "revision", "get", "tools")
		requireText(t, stderr, "Revision [r3]:")
	})
	t.Run("no tags", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", "/v1/packs/tools", "", `{"id":"tools","default_revision":"r1"}`},
			expectedRequest{"GET", "/v1/packs/tools/revisions/r1", "", rev})
		_, stderr := guidedResult(t, h, "\n", ExitOK, "pack", "revision", "get", "tools")
		requireText(t, stderr, "Revision [r1]:")
		rejectText(t, stderr, "Select a revision")
	})
}
