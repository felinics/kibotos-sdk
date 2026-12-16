package kibotos_test

import (
	"encoding/json"
	"testing"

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
