package cli

import (
	"os"
	"strings"
	"testing"
)

const overwriteFiles = wave3Workspace + "/files/content"

func writeLocal(t *testing.T, name, body string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readLocal(t *testing.T, name string) string {
	t.Helper()
	got, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(got)
}

func TestCopyDefaultedDownloadExistingFile(t *testing.T) {
	download := expectedRequest{"GET", overwriteFiles + "?path=%2Fapp%2Ffile", "", "file bytes"}

	t.Run("non-interactive refuses before any request", func(t *testing.T) {
		t.Chdir(t.TempDir())
		writeLocal(t, "file", "old")
		h := wave3Harness(t)
		code, stdout, stderr := h.run("cp", "wks_test:/app/file", "--no-input")
		if code != ExitUsage || stdout != "" {
			t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
		}
		requireText(t, stderr, `local file "./file" already exists`,
			"Pass a destination, for example `kibo cp wks_test:/app/file ./file.new`, or pass --yes to overwrite.")
		if got := readLocal(t, "file"); got != "old" {
			t.Fatalf("file = %q", got)
		}
	})
	t.Run("json refuses too", func(t *testing.T) {
		t.Chdir(t.TempDir())
		writeLocal(t, "file", "old")
		h := wave3Harness(t)
		if code, _, stderr := h.run("cp", "wks_test:/app/file", "--json"); code != ExitUsage {
			t.Fatalf("exit %d, stderr %q", code, stderr)
		}
	})
	t.Run("non-interactive yes overwrites", func(t *testing.T) {
		t.Chdir(t.TempDir())
		writeLocal(t, "file", "old")
		h := wave3Harness(t, download)
		expectSuccess(t, h, "cp", "wks_test:/app/file", "--no-input", "--yes")
		if got := readLocal(t, "file"); got != "file bytes" {
			t.Fatalf("file = %q", got)
		}
	})
	t.Run("terminal decline leaves the file and sends nothing", func(t *testing.T) {
		t.Chdir(t.TempDir())
		writeLocal(t, "file", "old")
		h := wave3Harness(t)
		_, stderr := guidedResult(t, h, "n\n", ExitError, "cp", "wks_test:/app/file")
		requireText(t, stderr, `Overwrite local file "./file"?`)
		if got := readLocal(t, "file"); got != "old" {
			t.Fatalf("file = %q", got)
		}
	})
	t.Run("terminal accept overwrites", func(t *testing.T) {
		t.Chdir(t.TempDir())
		writeLocal(t, "file", "old")
		h := wave3Harness(t, download)
		guidedResult(t, h, "y\n", ExitOK, "cp", "wks_test:/app/file")
		if got := readLocal(t, "file"); got != "file bytes" {
			t.Fatalf("file = %q", got)
		}
	})
	t.Run("terminal yes flag answers the question", func(t *testing.T) {
		t.Chdir(t.TempDir())
		writeLocal(t, "file", "old")
		h := wave3Harness(t, download)
		_, stderr := guidedResult(t, h, "", ExitOK, "cp", "wks_test:/app/file", "--yes")
		rejectText(t, stderr, "Overwrite")
		if got := readLocal(t, "file"); got != "file bytes" {
			t.Fatalf("file = %q", got)
		}
	})
	t.Run("explicit destination still overwrites", func(t *testing.T) {
		t.Chdir(t.TempDir())
		writeLocal(t, "file", "old")
		h := wave3Harness(t, download)
		expectSuccess(t, h, "cp", "wks_test:/app/file", "./file", "--no-input")
		if got := readLocal(t, "file"); got != "file bytes" {
			t.Fatalf("file = %q", got)
		}
	})
	t.Run("absent file downloads without a question", func(t *testing.T) {
		t.Chdir(t.TempDir())
		h := wave3Harness(t, download)
		expectSuccess(t, h, "cp", "wks_test:/app/file", "--no-input")
		if got := readLocal(t, "file"); got != "file bytes" {
			t.Fatalf("file = %q", got)
		}
	})
}

func TestGuidedGetDefaultExistingFile(t *testing.T) {
	list := expectedRequest{"GET", workspaceListPath, "", availableWorkspaceList}
	t.Run("files get decline", func(t *testing.T) {
		t.Chdir(t.TempDir())
		writeLocal(t, "file", "old")
		h := wave3Harness(t, list)
		_, stderr := guidedResult(t, h, "\n/app/file\n\nn\n", ExitError, "files", "get")
		requireText(t, stderr, `Overwrite local file "./file"?`)
		if got := readLocal(t, "file"); got != "old" {
			t.Fatalf("file = %q", got)
		}
	})
	t.Run("cp menu accept", func(t *testing.T) {
		t.Chdir(t.TempDir())
		writeLocal(t, "file", "old")
		h := wave3Harness(t, list, expectedRequest{"GET", overwriteFiles + "?path=%2Fapp%2Ffile", "", "file bytes"})
		_, stderr := guidedResult(t, h, "2\n\n/app/file\n\ny\n", ExitOK, "cp")
		if !strings.Contains(stderr, `Overwrite local file "./file"?`) {
			t.Fatalf("stderr = %q", stderr)
		}
		if got := readLocal(t, "file"); got != "file bytes" {
			t.Fatalf("file = %q", got)
		}
	})
	t.Run("typed destination is explicit", func(t *testing.T) {
		t.Chdir(t.TempDir())
		writeLocal(t, "file", "old")
		h := wave3Harness(t, list, expectedRequest{"GET", overwriteFiles + "?path=%2Fapp%2Ffile", "", "file bytes"})
		guidedResult(t, h, "\n/app/file\nother\n", ExitOK, "files", "get")
		if got := readLocal(t, "file"); got != "old" {
			t.Fatalf("file = %q", got)
		}
	})
}
