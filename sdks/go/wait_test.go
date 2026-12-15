package kibotos_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
)

func newWaitClient(t *testing.T, h http.HandlerFunc) *kibotos.Client {
	t.Helper()
	srv := newPipeServer(h)
	t.Cleanup(srv.Close)
	c, err := kibotos.NewClient("kb_test", kibotos.WithBaseURL(srv.URL), kibotos.WithHTTPClient(srv.Client()))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestWaitTimeoutTypedError(t *testing.T) {
	restore := kibotos.SetWaitRequestGraceForTest(200 * time.Millisecond)
	t.Cleanup(restore)
	calls := 0
	c := newWaitClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusRequestTimeout)
			_, _ = w.Write([]byte(`{"error":{"code":"wait_timeout","message":"still starting","status":408,"retryable":true,"details":{"workspace":{"id":"wks_1","status":"starting","zone":"global-1"}}}}`))
			return
		}
		<-r.Context().Done()
	})
	_, err := c.Workspaces.Wait(context.Background(), "wks_1", kibotos.WaitWorkspaceParams{
		Statuses: []kibotos.WorkspaceStatus{kibotos.WorkspaceStatusAvailable},
		Timeout:  1500 * time.Millisecond,
	})
	var wte *kibotos.WaitTimeoutError
	if !errors.As(err, &wte) {
		t.Fatalf("expected WaitTimeoutError, got %T %v", err, err)
	}
	if wte.Kind != kibotos.ResourceKindWorkspace || wte.LastStatus != "starting" || len(wte.Statuses) != 1 || wte.Statuses[0] != "available" {
		t.Fatalf("unexpected fields: %+v", wte)
	}
	if wte.Resource == nil || wte.Resource.Zone != "global-1" {
		t.Fatalf("expected resource snapshot, got %+v", wte.Resource)
	}
	if !kibotos.IsWaitTimeout(err) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("predicates failed for %v", err)
	}
	want := "kibotos: wait_timeout: timed out after 1.5s waiting for workspace wks_1 to reach available (last status: starting)"
	if err.Error() != want {
		t.Fatalf("got %q want %q", err.Error(), want)
	}
	if wte.Code() != "wait_timeout" {
		t.Fatalf("code %q", wte.Code())
	}
}

func TestWaitTimeoutServerHang(t *testing.T) {
	restore := kibotos.SetWaitRequestGraceForTest(200 * time.Millisecond)
	t.Cleanup(restore)
	c := newWaitClient(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	_, err := c.Workspaces.Wait(context.Background(), "wks_1", kibotos.WaitWorkspaceParams{
		Statuses: []kibotos.WorkspaceStatus{kibotos.WorkspaceStatusAvailable},
		Timeout:  20 * time.Millisecond,
	})
	var wte *kibotos.WaitTimeoutError
	if !errors.As(err, &wte) {
		t.Fatalf("expected WaitTimeoutError, got %T %v", err, err)
	}
	if wte.LastStatus != "" {
		t.Fatalf("last status %q", wte.LastStatus)
	}
	want := "kibotos: wait_timeout: timed out after 20ms waiting for workspace wks_1 to reach available"
	if err.Error() != want {
		t.Fatalf("got %q want %q", err.Error(), want)
	}
}

func TestWaitCancelledIsNotTimeout(t *testing.T) {
	c := newWaitClient(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(50 * time.Millisecond); cancel() }()
	_, err := c.Workspaces.Wait(ctx, "wks_1", kibotos.WaitWorkspaceParams{
		Statuses: []kibotos.WorkspaceStatus{kibotos.WorkspaceStatusAvailable},
		Timeout:  10 * time.Second,
	})
	if !errors.Is(err, context.Canceled) || kibotos.IsWaitTimeout(err) {
		t.Fatalf("expected plain cancel, got %v", err)
	}
}

func TestVolumesWaitTimeoutKind(t *testing.T) {
	restore := kibotos.SetWaitRequestGraceForTest(100 * time.Millisecond)
	t.Cleanup(restore)
	c := newWaitClient(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	_, err := c.Volumes.Wait(context.Background(), "vol_1", kibotos.WaitVolumeParams{
		Statuses: []kibotos.VolumeStatus{kibotos.VolumeStatusAvailable},
		Timeout:  20 * time.Millisecond,
	})
	var wte *kibotos.WaitTimeoutError
	if !errors.As(err, &wte) || wte.Kind != kibotos.ResourceKindVolume || wte.ID != "vol_1" {
		t.Fatalf("got %v", err)
	}
}

func TestResourceFromError(t *testing.T) {
	mk := func(details map[string]any) error {
		return &kibotos.APIError{Code: "unexpected_status", Status: 409, Details: details}
	}
	wsErr := mk(map[string]any{"workspace": map[string]any{
		"id": "wks_1", "status": "failed", "zone": "global-1",
		"failure":   map[string]any{"code": "resource_exhausted", "message": "The zone has insufficient resources for this operation.", "retryable": true},
		"resources": map[string]any{"vcpus": 4, "memory_mib": 8192, "disk_mib": 1024},
	}})
	snap, ok := kibotos.ResourceFromError(fmt.Errorf("wrap: %w", wsErr))
	if !ok || snap.Kind != kibotos.ResourceKindWorkspace || snap.ID != "wks_1" || snap.Status != "failed" || snap.Zone != "global-1" {
		t.Fatalf("snapshot %+v", snap)
	}
	if snap.Failure == nil || *snap.Failure != (kibotos.FailureInfo{Code: "resource_exhausted", Message: "The zone has insufficient resources for this operation.", Retryable: true}) {
		t.Fatalf("failure %+v", snap.Failure)
	}
	if snap.Workspace == nil || snap.Workspace.Resources.VCPUs != 4 {
		t.Fatalf("workspace %+v", snap.Workspace)
	}

	volErr := mk(map[string]any{"volume": map[string]any{
		"id": "vol_1", "status": "failed", "zone": "global-1", "size_gib": 50,
		"failure": map[string]any{"code": "storage_full", "message": "full"},
	}})
	snap, ok = kibotos.ResourceFromError(volErr)
	if !ok || snap.Kind != kibotos.ResourceKindVolume || snap.Volume == nil || snap.Volume.SizeGiB != 50 || snap.Failure == nil || snap.Failure.Code != "storage_full" {
		t.Fatalf("volume snapshot %+v ok=%v", snap, ok)
	}

	if _, ok := kibotos.ResourceFromError(mk(nil)); ok {
		t.Fatal("expected false without details")
	}
	if _, ok := kibotos.ResourceFromError(errors.New("x")); ok {
		t.Fatal("expected false for non-API error")
	}
}

func TestCodePredicates(t *testing.T) {
	cases := []struct {
		name   string
		status int
		code   string
		fn     func(error) bool
	}{
		{"in_use", 409, "resource_in_use", kibotos.IsResourceInUse},
		{"invalid_state", 409, "invalid_state", kibotos.IsInvalidState},
		{"exhausted", 409, "resource_exhausted", kibotos.IsResourceExhausted},
		{"op_in_progress", 409, "operation_in_progress", kibotos.IsOperationInProgress},
		{"permission_code", 403, "permission_denied", kibotos.IsPermissionDenied},
		{"permission_status", 403, "whatever", kibotos.IsPermissionDenied},
		{"conflict", 409, "anything", kibotos.IsConflict},
		{"capacity", 503, "capacity_unavailable", kibotos.IsCapacityUnavailable},
		{"file_not_found", 400, "file_not_found", kibotos.IsNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := &kibotos.APIError{Status: tc.status, Code: tc.code}
			if !tc.fn(err) || !tc.fn(fmt.Errorf("wrap: %w", err)) {
				t.Fatal("expected true")
			}
			other := &kibotos.APIError{Status: 500, Code: "internal"}
			if tc.fn(other) || tc.fn(errors.New("plain")) || tc.fn(nil) {
				t.Fatal("expected false for unrelated errors")
			}
		})
	}
	if !kibotos.HasCode(fmt.Errorf("w: %w", &kibotos.APIError{Code: "b"}), "a", "b") || kibotos.HasCode(errors.New("x"), "a") {
		t.Fatal("HasCode")
	}
}
