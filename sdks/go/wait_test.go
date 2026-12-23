package kibotos

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The server has to answer before the context ends, or the error could not
// tell the last status.
func TestWaitTimeoutKnowsTheLastStatus(t *testing.T) {
	f := newFake(t)
	var mu sync.Mutex
	var asked []string
	f.mux.HandleFunc("GET /v1/volumes/{id}/wait", func(w http.ResponseWriter, r *http.Request) {
		seconds := r.URL.Query().Get("timeout")
		mu.Lock()
		asked = append(asked, seconds)
		mu.Unlock()
		limit, _ := time.ParseDuration(seconds + "s")
		select {
		case <-time.After(limit):
		case <-r.Context().Done():
			return
		}
		writeJSON(w, 408, map[string]any{"error": map[string]any{
			"code": "wait_timeout", "message": "not yet", "status": 408, "request_id": "req_1", "retryable": true,
			"details": map[string]any{"volume": map[string]any{"id": "vol_1", "status": "creating", "zone": "z"}},
		}})
	})
	ctx, cancel := context.WithTimeout(t.Context(), 1700*time.Millisecond)
	defer cancel()
	_, err := f.client.Volumes.Wait(ctx, "vol_1")
	var timeout *WaitTimeoutError
	if !errors.As(err, &timeout) || !errors.Is(err, context.DeadlineExceeded) || timeout.LastStatus != "creating" {
		t.Errorf("Wait = %v", err)
	}
	last, ok := ResourceFromError(err)
	if !ok || last.Kind != ResourceKindVolume || last.ID != "vol_1" || last.Volume == nil {
		t.Errorf("last state %+v", last)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(asked, []string{"1", "1"}) {
		t.Errorf("asked to wait for %v seconds", asked)
	}
}

// The error says why the resource failed, whether the server sends that with
// the error or not.
func TestUnexpectedStatusTellsWhy(t *testing.T) {
	failure := map[string]any{"code": "capacity_unavailable", "message": "the zone has no capacity", "retryable": true}
	failed := func(id string) map[string]any {
		return map[string]any{"id": id, "status": "failed", "zone": "z", "failure": failure}
	}
	bare := map[string]any{"id": "x", "status": "failed", "zone": "z", "failure": nil}
	for name, tt := range map[string]struct {
		details map[string]any
		gone    bool // loading the resource fails
		want    string
		loads   int32
	}{
		"in the details":     {map[string]any{"workspace": failed("x"), "volume": nil}, false, "it ended: workspace x is failed: capacity_unavailable: the zone has no capacity", 0},
		"no details":         {nil, false, "it ended: workspace x is failed: capacity_unavailable: the zone has no capacity", 1},
		"without failure":    {map[string]any{"workspace": bare}, false, "it ended: workspace x is failed: capacity_unavailable: the zone has no capacity", 1},
		"nothing to be told": {nil, true, "it ended.", 1},
		"another status":     {map[string]any{"workspace": map[string]any{"id": "x", "status": "deleting"}}, false, "it ended: workspace x is deleting", 0},
	} {
		t.Run(name, func(t *testing.T) {
			f, loads := newFake(t), atomic.Int32{}
			f.mux.HandleFunc("GET /v1/workspaces/{id}/wait", func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, 409, map[string]any{"error": map[string]any{
					"code": "unexpected_status", "message": "it ended.", "status": 409, "request_id": "req_1", "details": tt.details,
				}})
			})
			f.mux.HandleFunc("GET /v1/workspaces/{id}", func(w http.ResponseWriter, r *http.Request) {
				loads.Add(1)
				if tt.gone {
					writeError(w, 404, "workspace_not_found", "gone")
					return
				}
				writeJSON(w, 200, failed(r.PathValue("id")))
			})
			err := f.client.Workspaces.Ref("x").Wait(t.Context())
			var apiErr *APIError
			if !IsUnexpectedStatus(err) || !errors.As(err, &apiErr) || apiErr.Message != tt.want || !strings.Contains(err.Error(), tt.want) || loads.Load() != tt.loads {
				t.Errorf("Wait = %v after %d requests for the workspace", err, loads.Load())
			}
			if last, ok := ResourceFromError(err); ok == tt.gone || ok && last.Status == "failed" && last.Failure == nil {
				t.Errorf("last state %+v", last)
			}
		})
	}

	// The other resources go the same way.
	f := newFake(t)
	for _, kind := range []string{"volumes", "builds"} {
		f.mux.HandleFunc("GET /v1/"+kind+"/{id}/wait", func(w http.ResponseWriter, r *http.Request) {
			writeError(w, 409, "unexpected_status", "it ended")
		})
		f.mux.HandleFunc("GET /v1/"+kind+"/{id}", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, failed("x")) })
	}
	_, volumeErr := f.client.Volumes.Wait(t.Context(), "x")
	_, buildErr := f.client.Builds.Wait(t.Context(), "x")
	for _, err := range []error{volumeErr, buildErr} {
		if !IsUnexpectedStatus(err) || !strings.Contains(err.Error(), "x is failed: capacity_unavailable: the zone has no capacity") {
			t.Errorf("Wait = %v", err)
		}
	}
}
