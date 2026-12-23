package kibotos

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"
)

// The server has to answer before the context ends, or the error could not
// tell the last status.
func TestWaitTimeoutKnowsTheLastStatus(t *testing.T) {
	f := newFake(t)
	var asked []string
	f.mux.HandleFunc("GET /v1/volumes/{id}/wait", func(w http.ResponseWriter, r *http.Request) {
		seconds := r.URL.Query().Get("timeout")
		asked = append(asked, seconds)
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
	if !slices.Equal(asked, []string{"1", "1"}) {
		t.Errorf("asked to wait for %v seconds", asked)
	}
}
