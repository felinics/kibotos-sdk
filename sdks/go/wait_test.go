package kibotos_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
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
	var calls atomic.Int32
	c := newWaitClient(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusRequestTimeout)
			_, _ = w.Write([]byte(`{"error":{"code":"wait_timeout","message":"still starting","status":408,"retryable":true,"details":{"workspace":{"id":"wks_1","status":"starting","zone":"global-1"}}}}`))
			return
		}
		<-r.Context().Done()
	})
	start := time.Now()
	_, err := c.Workspaces.Wait(context.Background(), "wks_1", kibotos.WaitWorkspaceParams{
		Statuses: []kibotos.WorkspaceStatus{kibotos.WorkspaceStatusAvailable},
		Timeout:  1500 * time.Millisecond,
	})
	elapsed := time.Since(start)
	var wte *kibotos.WaitTimeoutError
	if !errors.As(err, &wte) {
		t.Fatalf("expected WaitTimeoutError, got %T %v", err, err)
	}
	// One immediate 408, then one hung poll bounded by budget + grace; no transport retries.
	if n := calls.Load(); n != 2 || elapsed > 2200*time.Millisecond {
		t.Fatalf("requests=%d elapsed=%v, want 2 requests within budget+grace", n, elapsed)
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
	var calls atomic.Int32
	c := newWaitClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		<-r.Context().Done()
	})
	start := time.Now()
	_, err := c.Workspaces.Wait(context.Background(), "wks_1", kibotos.WaitWorkspaceParams{
		Statuses: []kibotos.WorkspaceStatus{kibotos.WorkspaceStatusAvailable},
		Timeout:  20 * time.Millisecond,
	})
	elapsed := time.Since(start)
	var wte *kibotos.WaitTimeoutError
	if !errors.As(err, &wte) {
		t.Fatalf("expected WaitTimeoutError, got %T %v", err, err)
	}
	if n := calls.Load(); n != 1 || elapsed > time.Second {
		t.Fatalf("requests=%d elapsed=%v, want exactly 1 request and < 1s", n, elapsed)
	}
	if wte.LastStatus != "" {
		t.Fatalf("last status %q", wte.LastStatus)
	}
	want := "kibotos: wait_timeout: timed out after 20ms waiting for workspace wks_1 to reach available"
	if err.Error() != want {
		t.Fatalf("got %q want %q", err.Error(), want)
	}
}

func TestWaitRepollsAfterClientTimeoutWithoutTransportRetries(t *testing.T) {
	t.Cleanup(kibotos.SetWaitRequestGraceForTest(100 * time.Millisecond))
	t.Cleanup(kibotos.SetMaxWaitChunkForTest(time.Second))
	var mu sync.Mutex
	var timeouts []string
	c := newWaitClient(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		timeouts = append(timeouts, r.URL.Query().Get("timeout"))
		mu.Unlock()
		<-r.Context().Done()
	})
	start := time.Now()
	_, err := c.Workspaces.Wait(context.Background(), "wks_1", kibotos.WaitWorkspaceParams{
		Statuses: []kibotos.WorkspaceStatus{kibotos.WorkspaceStatusAvailable},
		Timeout:  2500 * time.Millisecond,
	})
	elapsed := time.Since(start)
	var wte *kibotos.WaitTimeoutError
	if !errors.As(err, &wte) || wte.Timeout != 2500*time.Millisecond || wte.LastStatus != "" {
		t.Fatalf("expected WaitTimeoutError, got %T %v", err, err)
	}
	mu.Lock()
	defer mu.Unlock()
	// Polls end at ~1.1s, ~2.2s and ~2.6s (1s chunks + 100ms grace, last chunk
	// capped by the remaining 0.3s): one request per poll, no transport retries.
	if len(timeouts) != 3 || elapsed > 3100*time.Millisecond {
		t.Fatalf("requests=%v elapsed=%v, want 3 polls within budget+grace", timeouts, elapsed)
	}
	for _, q := range timeouts {
		if q != "1" {
			t.Fatalf("timeout params %v, want 1s chunks", timeouts)
		}
	}
}

func TestWaitGatewayTimeoutStaysWithinBudget(t *testing.T) {
	t.Cleanup(kibotos.SetWaitRequestGraceForTest(100 * time.Millisecond))
	var calls atomic.Int32
	c := newWaitClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusGatewayTimeout)
		_, _ = w.Write([]byte(`{"error":{"code":"gateway_timeout","message":"upstream timed out","status":504,"retryable":true}}`))
	})
	start := time.Now()
	_, err := c.Workspaces.Wait(context.Background(), "wks_1", kibotos.WaitWorkspaceParams{
		Statuses: []kibotos.WorkspaceStatus{kibotos.WorkspaceStatusAvailable},
		Timeout:  time.Second,
	})
	elapsed := time.Since(start)
	var wte *kibotos.WaitTimeoutError
	if !errors.As(err, &wte) {
		t.Fatalf("expected WaitTimeoutError, got %T %v (requests=%d elapsed=%v)", err, err, calls.Load(), elapsed)
	}
	// Transport retries of the 504 are bounded by the chunk's budget + grace.
	if elapsed > 1500*time.Millisecond {
		t.Fatalf("elapsed=%v (requests=%d), want <= budget+grace", elapsed, calls.Load())
	}
}

func TestWaitRequestTimeoutIsNotRetried(t *testing.T) {
	for _, tc := range []struct {
		name   string
		handle func(w http.ResponseWriter, r *http.Request)
	}{
		{"headers", func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }},
		{"body", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"id":`))
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			c := newWaitClient(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				tc.handle(w, r)
			})
			// The caller's ctx stays live; only the per-attempt limit expires.
			err := c.WaitRequestForTest(context.Background(), "/workspaces/wks_1/wait", 100*time.Millisecond)
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("expected deadline error, got %T %v", err, err)
			}
			if n := calls.Load(); n != 1 {
				t.Fatalf("requests=%d, want 1 (no transport retry)", n)
			}
		})
	}
}

func TestWaitParentDeadlineBudget(t *testing.T) {
	c := newWaitClient(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	params := kibotos.WaitWorkspaceParams{Statuses: []kibotos.WorkspaceStatus{kibotos.WorkspaceStatusAvailable}}

	// A live parent deadline still ends in a typed timeout.
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := c.Workspaces.Wait(ctx, "wks_1", params)
	var wte *kibotos.WaitTimeoutError
	if !errors.As(err, &wte) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected WaitTimeoutError, got %T %v", err, err)
	}

	// An already expired deadline reports a zero, never negative, budget.
	expired, cancelExpired := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancelExpired()
	_, err = c.Workspaces.Wait(expired, "wks_1", params)
	if !errors.As(err, &wte) || wte.Timeout != 0 {
		t.Fatalf("expected zero-budget WaitTimeoutError, got %T %v", err, err)
	}
	if want := "kibotos: wait_timeout: timed out after 0s waiting for workspace wks_1 to reach available"; err.Error() != want {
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

	// One undecodable field drops the full model, not the snapshot basics.
	badWs := mk(map[string]any{"workspace": map[string]any{
		"id": "wks_2", "status": "failed", "zone": "global-1", "created_at": "",
		"failure": map[string]any{"code": "resource_exhausted", "message": "full", "retryable": true},
	}})
	snap, ok = kibotos.ResourceFromError(badWs)
	if !ok || snap.Kind != kibotos.ResourceKindWorkspace || snap.ID != "wks_2" || snap.Status != "failed" || snap.Zone != "global-1" || snap.Workspace != nil {
		t.Fatalf("best-effort workspace snapshot %+v ok=%v", snap, ok)
	}
	if snap.Failure == nil || *snap.Failure != (kibotos.FailureInfo{Code: "resource_exhausted", Message: "full", Retryable: true}) {
		t.Fatalf("best-effort failure %+v", snap.Failure)
	}
	badVol := mk(map[string]any{"volume": map[string]any{"id": "vol_2", "status": "lost", "zone": "global-1", "size_gib": "big", "failure": "oops"}})
	snap, ok = kibotos.ResourceFromError(badVol)
	if !ok || snap.Kind != kibotos.ResourceKindVolume || snap.ID != "vol_2" || snap.Status != "lost" || snap.Volume != nil || snap.Failure != nil {
		t.Fatalf("best-effort volume snapshot %+v ok=%v", snap, ok)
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

func TestWaitTimeoutPredicatesWithoutCause(t *testing.T) {
	// A server hang or caller deadline leaves Err nil; predicates still match.
	wte := &kibotos.WaitTimeoutError{Kind: kibotos.ResourceKindWorkspace, ID: "wks_1", Statuses: []string{"available"}, Timeout: time.Second}
	for _, err := range []error{wte, fmt.Errorf("wrap: %w", wte)} {
		if !kibotos.IsRetryable(err) || !kibotos.HasCode(err, "wait_timeout") || !kibotos.HasCode(err, "x", "wait_timeout") || !kibotos.IsWaitTimeout(err) {
			t.Fatalf("predicates failed for %v", err)
		}
		if kibotos.HasCode(err, "unexpected_status") {
			t.Fatalf("HasCode matched another code for %v", err)
		}
	}
}
