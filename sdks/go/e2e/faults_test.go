//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"strings"
	"testing"
	"time"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	ctrlv1 "github.com/felinics/kibotos-sdk/sdks/go/rpc/kibotos/ctrl/v1"
)

// The tests in this file inject faults through the control API of the
// conformance server.
func control(t *testing.T, method, path string, body, answer any) {
	t.Helper()
	if controlURL == "" {
		t.Skip("SKIP: fault injection needs the conformance server, set KIBOTOS_CONTROL_URL")
	}
	data, err := json.Marshal(body)
	need(t, err)
	req, err := http.NewRequest(method, controlURL+path, bytes.NewReader(data))
	need(t, err)
	response, err := http.DefaultClient.Do(req)
	need(t, err)
	defer response.Body.Close()
	content, err := io.ReadAll(response.Body)
	need(t, err)
	if response.StatusCode >= 300 {
		t.Fatalf("%s %s: %s", method, path, content)
	}
	if answer != nil {
		need(t, json.Unmarshal(content, answer))
	}
}

type fault map[string]any

// inject queues faults: one that has been used up makes way for the next.
func inject(t *testing.T, ws *kibotos.Workspace, faults ...fault) {
	t.Helper()
	for _, f := range faults {
		if ws != nil {
			f["workspace_id"] = ws.ID
		}
		control(t, "POST", "/faults", f, nil)
	}
}

func faultWorkspace(t *testing.T) *kibotos.Workspace {
	t.Helper()
	control(t, "GET", "/settings", nil, nil) // skips without the server
	return newWorkspace(t, nil)
}

func TestFaultBrokenOutput(t *testing.T) {
	t.Parallel()
	ws := faultWorkspace(t)
	inject(t, ws, fault{"operation": "ProcessService/Start", "break_after_messages": 3},
		fault{"operation": "ProcessService/Attach", "break_after_messages": 2, "times": 3},
		fault{"operation": "ProcessService/Attach", "status": 503, "retryable": true})
	var want strings.Builder
	for i := range 40 {
		want.WriteString("line " + string(rune('A'+i%26)) + "\n")
	}
	var script strings.Builder
	for i := range 40 {
		script.WriteString("echo line " + string(rune('A'+i%26)) + "; sleep 0.01; ")
	}
	out, err := ws.Command("sh", "-c", script.String()).Output(t.Context())
	check(t, err == nil && string(out) == want.String(), "output %q, %v", out, err)
}

func TestFaultLostAnswers(t *testing.T) {
	t.Parallel()
	ctx, ws := t.Context(), faultWorkspace(t)
	inject(t, ws, fault{"operation": "ProcessService/SendInput", "disconnect": true, "after": true, "times": 2})
	cmd := ws.Command("cat")
	cmd.Stdin = strings.NewReader(strings.Repeat("0123456789", 20_000))
	out, err := cmd.Output(ctx)
	check(t, err == nil && string(out) == strings.Repeat("0123456789", 20_000), "cat returned %d bytes, %v", len(out), err)

	// What is not safe to repeat is not repeated.
	need(t, ws.Files.WriteFile(ctx, "/tmp/f", nil, 0o600))
	inject(t, ws, fault{"operation": "FilesystemService/Remove", "disconnect": true, "after": true})
	err = ws.Files.Remove(ctx, "/tmp/f")
	check(t, kibotos.IsConnectionError(err) && strings.Contains(err.Error(), "connection failed"), "Remove = %v", err)
	_, err = ws.Files.Stat(ctx, "/tmp/f")
	check(t, kibotos.IsNotFound(err), "Stat = %v", err)
}

func TestFaultTransfers(t *testing.T) {
	t.Parallel()
	ctx, ws := t.Context(), faultWorkspace(t)
	content := bytes.Repeat([]byte("0123456789abcdef"), 300_000)
	file := path.Join("/tmp", "transfer")
	inject(t, ws, fault{"operation": "appendUpload", "break_request_after_bytes": 300_000, "times": 2},
		fault{"operation": "appendUpload", "disconnect": true, "after": true},
		fault{"operation": "readFile", "break_after_bytes": 1_000_000, "times": 3})
	need(t, ws.Files.Upload(ctx, file, bytes.NewReader(content)))
	got, err := ws.Files.ReadFile(ctx, file)
	check(t, err == nil && bytes.Equal(got, content), "read %d bytes, %v", len(got), err)
}

func TestFaultSessions(t *testing.T) {
	t.Parallel()
	ctx, ws := t.Context(), faultWorkspace(t)
	process, err := ws.Command("cat").Spawn(ctx)
	need(t, err)
	for _, end := range []string{"expire", "revoke"} {
		control(t, "POST", "/sessions/"+end, map[string]string{"workspace_id": ws.ID}, nil)
		need(t, ws.Files.WriteFile(ctx, "/tmp/f", []byte(end), 0o600))
		data, err := ws.Files.ReadFile(ctx, "/tmp/f")
		check(t, err == nil && string(data) == end, "after %s: %q, %v", end, data, err)
		need(t, process.SendInput(ctx, []byte("x")))
		conn, err := ws.DialContext(ctx, "tcp", "127.0.0.1:7")
		need(t, err)
		conn.Close()
	}
	// Refusals of an opened session, also by the generated clients.
	session, err := ws.OpenSession(ctx)
	need(t, err)
	for _, end := range []string{"expire", "revoke"} {
		control(t, "POST", "/sessions/"+end, map[string]string{"workspace_id": ws.ID}, nil)
		_, err = session.RPC.Filesystem.Stat(ctx, &ctrlv1.StatRequest{Path: "/tmp"})
		need(t, err)
		control(t, "POST", "/sessions/"+end, map[string]string{"workspace_id": ws.ID}, nil)
		stream, err := session.RPC.Filesystem.WatchDir(ctx, &ctrlv1.WatchDirRequest{Path: "/tmp"})
		need(t, err)
		_, err = stream.Receive()
		check(t, err == nil, "WatchDir after %s: %v", end, err)
		stream.Close()
		control(t, "POST", "/sessions/"+end, map[string]string{"workspace_id": ws.ID}, nil)
		req, err := http.NewRequest("GET", "/v1/files?path=/tmp/f", nil)
		need(t, err)
		response, err := session.Do(req)
		need(t, err)
		response.Body.Close()
		check(t, response.StatusCode == http.StatusOK, "Do after %s: %s", end, response.Status)
	}
	// Somebody else restarts the workspace.
	control(t, "POST", "/workspaces/"+ws.ID+"/restart", nil, nil)
	_, err = process.Wait(ctx)
	check(t, errors.Is(err, kibotos.ErrWorkspaceRestarted), "a process after a restart: %v", err)
	eventually(t, "the end of the session", func() bool {
		_, err := session.Files.Stat(ctx, "/tmp")
		check(t, kibotos.IsConflict(err), "an opened session after a restart: %v", err)
		return errors.Is(err, kibotos.ErrWorkspaceRestarted)
	})
	eventually(t, "the restart", func() bool {
		out, err := ws.Command("echo", "again").Output(ctx)
		return err == nil && string(out) == "again\n"
	})
}

func TestFaultConnections(t *testing.T) {
	t.Parallel()
	ctx, ws := t.Context(), faultWorkspace(t)
	inject(t, ws, fault{"operation": "service", "status": 503, "retryable": true},
		fault{"operation": "service", "break_after_messages": 1, "close_code": 1001, "close_reason": "unavailable: guest data plane is unavailable"})
	conn, err := ws.DialContext(ctx, "tcp", "127.0.0.1:9002") // after one refusal
	need(t, err)
	defer conn.Close()
	n, err := io.Copy(io.Discard, conn)
	check(t, n < 4<<20 && kibotos.HasCode(err, "unavailable"), "read %d bytes, %v", n, err)
}

func TestFaultControlPlane(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	ws := faultWorkspace(t)
	inject(t, ws, fault{"operation": "getWorkspace", "status": 502, "raw_body": "<html>bad gateway</html>"},
		fault{"operation": "getWorkspace", "status": 429, "retry_after": "1"})
	started := time.Now()
	need(t, ws.Refresh(ctx))
	check(t, time.Since(started) >= time.Second, "did not wait as long as Retry-After says")

	control(t, "POST", "/workspaces/"+ws.ID+"/fail", map[string]string{"code": "platform_error", "message": "it broke"}, nil)
	need(t, ws.Refresh(ctx))
	check(t, ws.Status == kibotos.WorkspaceStatusFailed && ws.Failure != nil && ws.Failure.Message == "it broke", "failed %+v", ws.WorkspaceData)

	broken := workspaceRequest(t.Name())
	broken.Template.ID = "broken"
	never, err := client.Workspaces.Create(ctx, broken)
	if never == nil || err == nil {
		t.Fatalf("Create = %v, %v", never, err)
	}
	cleanup(t, func(ctx context.Context) error { return never.Delete(ctx) })
	last, ok := kibotos.ResourceFromError(err)
	check(t, kibotos.IsUnexpectedStatus(err) && ok && last.Failure != nil && never.Status == kibotos.WorkspaceStatusFailed &&
		strings.Contains(err.Error(), last.Failure.Code+": "+last.Failure.Message), "Create = %+v, %v", never.WorkspaceData, err)
}

func TestFaultErrorCodes(t *testing.T) {
	t.Parallel()
	ctx, ws := t.Context(), faultWorkspace(t)
	for _, tt := range []struct {
		status int
		code   string
		is     func(error) bool
	}{
		{403, "permission_denied", kibotos.IsPermissionDenied},
		{409, "template_unavailable", kibotos.IsTemplateUnavailable},
		{409, "pack_unavailable", kibotos.IsPackUnavailable},
		{409, "resource_in_use", kibotos.IsResourceInUse},
		{409, "operation_in_progress", kibotos.IsOperationInProgress},
		{409, "capacity_unavailable", kibotos.IsCapacityUnavailable},
		{429, "resource_exhausted", kibotos.IsResourceExhausted},
		{429, "rate_limited", kibotos.IsRateLimited},
	} {
		inject(t, ws, fault{"operation": "getWorkspace", "status": tt.status, "code": tt.code, "message": "a fault", "retryable": false})
		err := ws.Refresh(ctx)
		var apiErr *kibotos.APIError
		check(t, tt.is(err) && errors.As(err, &apiErr) && apiErr.Status == tt.status && strings.Contains(err.Error(), "a fault"), "%s: %v", tt.code, err)
	}
	inject(t, ws, fault{"operation": "FilesystemService/Stat", "code": "failed_precondition", "reason": "FAILURE_REASON_CAPABILITY_UNAVAILABLE"},
		fault{"operation": "FilesystemService/Stat", "code": "resource_exhausted", "reason": "FAILURE_REASON_STORAGE_FULL"})
	_, err := ws.Files.Stat(ctx, "/tmp")
	check(t, kibotos.IsCapabilityUnavailable(err), "a missing capability: %v", err)
	_, err = ws.Files.Stat(ctx, "/tmp")
	check(t, kibotos.IsStorageFull(err), "a full disk: %v", err)
}

func TestFaultClientOptions(t *testing.T) {
	t.Parallel()
	control(t, "GET", "/settings", nil, nil)
	agent := "e2e/" + randomHex(4)
	custom, err := kibotos.NewClient(os.Getenv("KIBOTOS_API_KEY"), kibotos.WithBaseURL(client.BaseURL()),
		kibotos.WithHTTPClient(&http.Client{Transport: http.DefaultTransport}), kibotos.WithUserAgent(agent),
		kibotos.WithDefaultHeader("X-E2E", "1"), kibotos.WithOrganization("org_e2e"), kibotos.WithTimeout(10*time.Second),
		kibotos.WithMaxRetries(1), kibotos.WithRetryBackoff(time.Millisecond, time.Millisecond))
	need(t, err)
	_, err = custom.Zones.List(t.Context(), kibotos.ListZonesRequest{})
	need(t, err)
	var log []struct {
		Headers map[string]string `json:"headers"`
	}
	control(t, "GET", "/requests", nil, &log)
	found := false
	for _, request := range log {
		headers := http.Header{}
		for key, value := range request.Headers {
			headers.Set(key, value)
		}
		if strings.Contains(headers.Get("User-Agent"), agent) {
			found = true
			check(t, headers.Get("X-E2E") == "1" && headers.Get("X-Kibotos-Organization") == "org_e2e", "headers %v", headers)
		}
	}
	check(t, found, "no request of %s", agent)
}

// These change settings of the whole server, so they run alone.
func TestFaultServerWide(t *testing.T) {
	ctx, ws := t.Context(), faultWorkspace(t)
	set := func(settings map[string]any) { t.Helper(); control(t, "PATCH", "/settings", settings, nil) }
	t.Cleanup(func() { set(map[string]any{"future": false, "unavailable_zones": []string{}}) })

	set(map[string]any{"unavailable_zones": []string{"global-2"}})
	page, err := client.Workspaces.List(ctx, kibotos.ListWorkspacesRequest{Labels: labels})
	check(t, err == nil && len(page.UnavailableZones) == 1, "page %+v, %v", page, err)

	// Whatever a newer server adds must not break this SDK.
	set(map[string]any{"unavailable_zones": []string{}, "future": true})
	need(t, ws.Refresh(ctx))
	out, err := ws.Command("sh", "-c", "echo out; echo err >&2; sleep 0.2; exit 0").CombinedOutput(ctx)
	check(t, err == nil && strings.Contains(string(out), "out") && strings.Contains(string(out), "err"), "output %q, %v", out, err)
	need(t, ws.Files.WriteFile(ctx, "/tmp/future", []byte("x"), 0o600))
	_, err = ws.Files.ReadDir(ctx, "/tmp")
	need(t, err)
	watch := ws.Files.Watch(ctx, "/tmp")
	need(t, ws.Files.Remove(ctx, "/tmp/future"))
	for event, err := range watch {
		need(t, err)
		if event.Type == kibotos.FileEventRemove {
			break
		}
	}
	for _, err := range client.Templates.Iter(ctx, kibotos.ListTemplatesRequest{}) {
		need(t, err)
	}
	for _, err := range client.Packs.Iter(ctx, kibotos.ListPacksRequest{}) {
		need(t, err)
	}
	for _, err := range client.Zones.Iter(ctx, kibotos.ListZonesRequest{}) {
		need(t, err)
	}
}
