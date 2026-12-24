package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/felinics/kibotos-sdk/conformance/internal/contract"
	"github.com/felinics/kibotos-sdk/conformance/internal/harness"
)

func contracts(t *testing.T) string {
	t.Helper()
	directory, err := contract.Find()
	if err != nil {
		t.Fatal(err)
	}
	return directory
}

func TestReport(t *testing.T) {
	server, err := harness.Start(contracts(t))
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	if err := report([]string{"--url", server.ControlURL}); err != nil {
		t.Errorf("without --require-all: %v", err)
	}
	if err := report([]string{"--url", server.ControlURL, "--allow", "nope"}); err == nil {
		t.Error("--allow accepts an unknown operation")
	}
	get := func(path string) {
		t.Helper()
		request, _ := http.NewRequest("GET", server.APIURL+path, nil)
		request.Header.Set("Authorization", "Bearer "+server.APIKey)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
	}
	before := uncovered(t, server)
	get("/zones")
	if after := uncovered(t, server); after != before-1 {
		t.Errorf("%d operations uncovered after one call, %d before", after, before)
	}
	if err := report([]string{"--url", server.ControlURL, "--require-all"}); err == nil || !strings.Contains(err.Error(), "2 parameters were not sent") {
		t.Errorf("without the parameters of listZones: %v", err)
	}
	get("/zones?limit=1")
	if err := report([]string{"--url", server.ControlURL, "--require-all"}); err == nil || !strings.Contains(err.Error(), "1 parameters were not sent") {
		t.Errorf("without page_token: %v", err)
	}
	if err := report([]string{"--url", server.ControlURL, "--require-all", "--allow", "listZones?page_token"}); err == nil || strings.Contains(err.Error(), "parameters") {
		t.Errorf("with page_token allowed: %v", err)
	}
	if err := report([]string{"--url", server.ControlURL, "--allow", "listZones?zone"}); err == nil {
		t.Error("--allow accepts an unknown parameter")
	}
	get("/zones?nope=1")
	if err := report([]string{"--url", server.ControlURL}); err == nil || !strings.Contains(err.Error(), "1 violations") {
		t.Errorf("with a violation: %v", err)
	}
	if err := report([]string{"--url", server.ControlURL, "--ignore-violations"}); err != nil {
		t.Errorf("with --ignore-violations: %v", err)
	}
}

func uncovered(t *testing.T, server *harness.Harness) int {
	t.Helper()
	err := report([]string{"--url", server.ControlURL, "--require-all", "--ignore-violations"})
	if err == nil {
		t.Fatal("no operation is uncovered")
	}
	var count int
	for _, digit := range strings.Fields(err.Error())[0] {
		count = count*10 + int(digit-'0')
	}
	return count
}

// TestMissingOperation adds an operation to the contract that nobody
// implements.
func TestMissingOperation(t *testing.T) {
	directory := t.TempDir()
	if err := os.CopyFS(directory, os.DirFS(contracts(t))); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "v1.yaml")
	document, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	added := strings.Replace(string(document), "\npaths:\n", `
paths:
  /v1/snapshots:
    get:
      operationId: listSnapshots
      responses:
        "204":
          description: Nothing
`, 1)
	if err := os.WriteFile(path, []byte(added), 0o600); err != nil {
		t.Fatal(err)
	}
	server, err := harness.Start(directory)
	if err == nil {
		server.Close()
		t.Fatal("the server started")
	}
	if !strings.Contains(err.Error(), "listSnapshots") {
		t.Errorf("the message does not name the operation: %v", err)
	}
}
