package kibotos_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
)

func TestNetworkRevisionJSON(t *testing.T) {
	// A response carries revision and needs no expected_revision.
	var ws kibotos.Workspace
	if err := json.Unmarshal([]byte(`{"id":"wks_1","network":{"mode":"public_internet","revision":7}}`), &ws); err != nil {
		t.Fatal(err)
	}
	if ws.Network.Revision == nil || *ws.Network.Revision != 7 {
		t.Fatalf("revision = %v", ws.Network.Revision)
	}
	var null kibotos.Workspace
	if err := json.Unmarshal([]byte(`{"id":"wks_1","network":{"mode":"public_internet","revision":null}}`), &null); err != nil || null.Network.Revision != nil {
		t.Fatalf("null revision: %v %v", null.Network.Revision, err)
	}
	var old kibotos.Workspace
	if err := json.Unmarshal([]byte(`{"id":"wks_1","network":{"mode":"public_internet"}}`), &old); err != nil {
		t.Fatal(err)
	}
	if old.Network.Revision != nil {
		t.Fatalf("revision = %v, want nil", *old.Network.Revision)
	}

	// A request sends expected_revision only when set, and never revision.
	body, err := json.Marshal(kibotos.WorkspaceNetworkInput{Mode: kibotos.NetworkModePublicInternet, ExpectedRevision: kibotos.Ptr(int64(7))})
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != `{"mode":"public_internet","expected_revision":7}` {
		t.Fatalf("body = %s", body)
	}
	body, _ = json.Marshal(kibotos.WorkspaceNetworkInput{Mode: kibotos.NetworkModeDenyAll})
	if string(body) != `{"mode":"deny_all"}` {
		t.Fatalf("body = %s", body)
	}
}

func TestSetNetworkIdempotencyKey(t *testing.T) {
	var keys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		w.Header().Set("Content-Type", "application/json")
		if len(keys) == 1 {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"error":{"code":"bad_gateway","message":"x","status":502,"retryable":true}}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"wks_1"}`))
	}))
	defer srv.Close()
	c, err := kibotos.NewClient("kb_secret", kibotos.WithBaseURL(srv.URL), kibotos.WithHTTPClient(srv.Client()),
		kibotos.WithMaxRetries(2), kibotos.WithRetryBackoff(time.Millisecond, 2*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	in := kibotos.WorkspaceNetworkInput{Mode: kibotos.NetworkModeDenyAll, ExpectedRevision: kibotos.Ptr(int64(7))}
	if _, err := c.Workspaces.SetNetwork(context.Background(), "wks_1", in); err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 || keys[0] == "" || keys[0] != keys[1] {
		t.Fatalf("retry keys = %q", keys)
	}
	if _, err := c.Workspaces.SetNetwork(context.Background(), "wks_1", in); err != nil {
		t.Fatal(err)
	}
	if len(keys) != 3 || keys[2] == "" || keys[2] == keys[0] {
		t.Fatalf("separate call keys = %q", keys)
	}
	if _, err := c.Workspaces.SetNetwork(context.Background(), "wks_1", in, kibotos.WithIdempotencyKey("mine")); err != nil {
		t.Fatal(err)
	}
	if keys[3] != "mine" {
		t.Fatalf("caller key = %q", keys[3])
	}
}
