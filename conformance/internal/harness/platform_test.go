package harness

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	v1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/v1"
)

func TestPaging(t *testing.T) {
	c := start(t)
	var created []string
	for range 5 {
		created = append(created, call[v1.Volume](c, http.StatusAccepted, "POST", "/volumes", object{"size_gib": 1, "labels": object{"set": "a"}}).ID)
	}
	call[v1.Volume](c, http.StatusAccepted, "POST", "/volumes", object{"size_gib": 1})
	var listed []string
	pages, token := 0, ""
	for {
		page := call[v1.VolumePage](c, http.StatusOK, "GET", "/volumes?limit=50&label.set=a"+token, nil)
		for _, volume := range page.Data {
			listed = append(listed, volume.ID)
		}
		if pages++; page.NextPageToken == nil {
			break
		}
		token = "&page_token=" + *page.NextPageToken
	}
	if strings.Join(listed, " ") != strings.Join(created, " ") || pages != 3 {
		t.Errorf("listed %v in %d pages, want %v in 3", listed, pages, created)
	}
	c.refused(http.StatusBadRequest, "invalid_request", "GET", "/volumes?label.set=b"+token, nil) // a token of another list

	// Builds come in the order of their creation, too.
	image := object{"kind": "pack", "display_name": "A", "description": "A", "source": object{"type": "image", "image": "a"}}
	first := call[v1.Build](c, http.StatusAccepted, "POST", "/builds", image)
	second := call[v1.Build](c, http.StatusAccepted, "POST", "/builds", image)
	if page := call[v1.BuildPage](c, http.StatusOK, "GET", "/builds", nil); page.Data[0].ID != first.ID || page.Data[1].ID != second.ID {
		t.Error("builds are not listed oldest first")
	}
	c.steer("PATCH", "/settings", object{"unavailable_zones": []string{"nrt-1"}})
	page := call[v1.VolumePage](c, http.StatusOK, "GET", "/volumes", nil)
	if len(page.Data) != 0 || len(page.UnavailableZones) != 1 {
		t.Errorf("with an unavailable zone: %+v", page)
	}
	if page := call[v1.BuildPage](c, http.StatusOK, "GET", "/builds", nil); len(page.Data) != 0 || len(page.UnavailableZones) != 1 {
		t.Errorf("builds with an unavailable zone: %+v", page)
	}
	if problem := c.refused(http.StatusServiceUnavailable, "zone_unavailable", "GET", "/volumes/"+created[0], nil); !problem.Retryable {
		t.Error("zone_unavailable is not retryable")
	}
}

func TestIdempotency(t *testing.T) {
	c := start(t)
	body := object{"size_gib": 1, "name": "data"}
	first := call[v1.Volume](c, http.StatusAccepted, "POST", "/volumes", body, "Idempotency-Key", "k1")
	if again := call[v1.Volume](c, http.StatusAccepted, "POST", "/volumes", body, "Idempotency-Key", "k1"); again.ID != first.ID || again.Status != "creating" {
		t.Errorf("the replay answered %+v", again)
	}
	c.refused(http.StatusConflict, "idempotency_key_reused", "POST", "/volumes", object{"size_gib": 2}, "Idempotency-Key", "k1")
	if other := call[v1.Volume](c, http.StatusAccepted, "POST", "/volumes", body, "Idempotency-Key", "k2"); other.ID == first.ID {
		t.Error("another key returned the same volume")
	}
	// The client does not learn that the first call succeeded.
	c.steer("POST", "/faults", object{"operation": "createVolume", "disconnect": true, "after": true})
	if got := c.raw("POST", c.APIURL+"/volumes", c.APIKey, `{"size_gib":3}`, "Content-Type: application/json", "Idempotency-Key: k3"); got != "" {
		t.Fatalf("the connection was not broken: %q", got)
	}
	call[v1.Volume](c, http.StatusAccepted, "POST", "/volumes", object{"size_gib": 3}, "Idempotency-Key", "k3")
	count, token := 0, ""
	for {
		page := call[v1.VolumePage](c, http.StatusOK, "GET", "/volumes"+token, nil)
		for _, volume := range page.Data {
			if volume.SizeGib == 3 {
				count++
			}
		}
		if page.NextPageToken == nil {
			break
		}
		token = "?page_token=" + *page.NextPageToken
	}
	if count != 1 {
		t.Errorf("the retry made %d volumes, want 1", count)
	}
}

func TestValidation(t *testing.T) {
	c := start(t)
	w := c.workspace(object{})
	for _, test := range []struct {
		method, path string
		body         any
		message      string
	}{
		{"POST", "/volumes", object{"size_gib": 1, "sizeGib": 1}, "sizeGib"},
		{"POST", "/volumes", object{}, "size_gib"},
		{"POST", "/volumes", object{"size_gib": "1"}, "size_gib"},
		{"POST", "/workspaces", object{"template": object{"id": "kibotos-minimal", "version": "1"}}, "version"},
		{"PUT", "/workspaces/" + w.ID + "/network", object{"mode": "open"}, "mode"},
		{"GET", "/workspaces?state=available", nil, "state"},
		{"GET", "/workspaces?status=running", nil, "status"},
		{"GET", "/workspaces/" + w.ID + "/wait", nil, "status"},
		{"POST", "/builds/none/start", object{"force": true}, "body"},
		{"GET", "/workspace", nil, "GET /v1/workspace"},
	} {
		got, err := c.do(test.method, c.APIURL+test.path, c.APIKey, http.Header{"Content-Type": {"application/json"}}, encode(test.body))
		if err != nil {
			t.Fatal(err)
		}
		if got.StatusCode != http.StatusBadRequest && got.StatusCode != http.StatusNotFound {
			t.Errorf("%s %s: status %d", test.method, test.path, got.StatusCode)
		}
		if c.violations(test.message) == 0 {
			t.Errorf("%s %s: no violation mentions %q: %+v", test.method, test.path, test.message, c.report().Violations)
		}
		c.steer("POST", "/reset?report=true", nil)
	}
	// Credentials that end up at the wrong server.
	w = c.workspace(object{})
	session := c.session(w.ID)
	c.send(http.StatusUnauthorized, "GET", session.Endpoint+"/v1/files?path=a", c.APIKey, nil, nil)
	c.send(http.StatusUnauthorized, "GET", c.APIURL+"/zones", session.Credential, nil, nil)
	if c.violations("sent to the") != 2 {
		t.Errorf("violations: %+v", c.report().Violations)
	}
}

func TestWorkspaceLifecycle(t *testing.T) {
	c := start(t)
	w := c.workspace(object{"labels": object{"a": "1", "b": "2"}})
	path := "/workspaces/" + w.ID
	first := c.session(w.ID)
	if w.Timeout == nil || w.GuestObservation == nil || w.Resources.Vcpus != 1 || w.Network.Revision != nil {
		t.Errorf("workspace %+v", w)
	}
	c.steer("PATCH", "/settings", object{"transition_ms": 1000}) // so that the workspace is still stopping
	call[any](c, http.StatusAccepted, "POST", path+"/stop", object{})
	c.refused(http.StatusConflict, "invalid_state", "POST", path+"/start", nil)
	c.steer("PATCH", "/settings", object{"transition_ms": 30})
	stopped := call[v1.Workspace](c, http.StatusOK, "GET", path+"/wait?status=stopped", nil)
	if stopped.LastStop == nil || stopped.LastStop.Cause != "requested" || stopped.GuestObservation != nil {
		t.Errorf("stopped workspace %+v", stopped)
	}
	c.send(http.StatusForbidden, "GET", first.Endpoint+"/v1/files?path=a", first.Credential, nil, nil)
	call[any](c, http.StatusAccepted, "POST", path+"/start", nil)
	call[any](c, http.StatusOK, "GET", path+"/wait?status=available", nil)
	second := c.session(w.ID)
	if second.Generation != first.Generation+1 {
		t.Errorf("generation %d after %d", second.Generation, first.Generation)
	}
	if refused := c.refused(http.StatusConflict, "invalid_state", "POST", path+"/sessions", object{"expected_generation": first.Generation}); refused.Details["current_status"] != "available" {
		t.Errorf("a session of an earlier generation: %+v", refused)
	}
	patched := call[v1.Workspace](c, http.StatusOK, "PATCH", path, object{"labels": object{"a": nil, "c": "3"}})
	if len(patched.Labels) != 2 || patched.Labels["c"] != "3" {
		t.Errorf("labels %v", patched.Labels)
	}
	timeout := c.refused(http.StatusRequestTimeout, "wait_timeout", "GET", path+"/wait?status=stopped&timeout=1", nil)
	if !timeout.Retryable || timeout.Details["workspace"] == nil {
		t.Errorf("wait_timeout %+v", timeout)
	}
	c.steer("POST", "/workspaces/"+w.ID+"/restart", nil)
	if third := c.session(w.ID); third.Generation != second.Generation+1 {
		t.Errorf("generation %d after a restart", third.Generation)
	}
	broken := call[v1.Workspace](c, http.StatusAccepted, "POST", "/workspaces", object{"template": object{"id": "broken"}})
	failed := c.refused(http.StatusConflict, "unexpected_status", "GET", "/workspaces/"+broken.ID+"/wait?status=available", nil)
	if failed.Details["workspace"].(object)["status"] != "failed" {
		t.Errorf("details %v", failed.Details)
	}
	short := c.workspace(object{"timeout": object{"seconds": 1, "action": "delete"}})
	time.Sleep(time.Second)
	eventually(t, "the expiration", func() bool {
		got, _ := c.do("GET", c.APIURL+"/workspaces/"+short.ID, c.APIKey, nil, nil)
		return got.StatusCode == http.StatusNotFound
	})
}

// TestSingleVolume uses the operations for one volume in a workspace that has
// several: the one replaces them all, the other detaches them all.
func TestSingleVolume(t *testing.T) {
	c := start(t)
	var ids []string
	for range 3 {
		volume := call[v1.Volume](c, http.StatusAccepted, "POST", "/volumes", object{"size_gib": 1})
		call[v1.Volume](c, http.StatusOK, "GET", "/volumes/"+volume.ID+"/wait?status=available", nil)
		ids = append(ids, volume.ID)
	}
	w := c.workspace(object{})
	path := "/workspaces/" + w.ID
	c.refused(http.StatusConflict, "invalid_state", "PUT", path+"/volume", object{"id": ids[0]}) // it runs
	call[any](c, http.StatusAccepted, "POST", path+"/stop", nil)
	call[any](c, http.StatusOK, "GET", path+"/wait?status=stopped", nil)
	// bound checks which of the volumes belong to the workspace.
	bound := func(got v1.Workspace, want ...string) {
		t.Helper()
		var volumes []string
		for _, volume := range got.Volumes {
			volumes = append(volumes, volume.ID)
		}
		if !slices.Equal(volumes, want) || (got.Volume != nil) != (len(want) == 1) {
			t.Errorf("volumes %v and volume %+v, want %v", volumes, got.Volume, want)
		}
		for _, id := range ids {
			volume := call[v1.Volume](c, http.StatusOK, "GET", "/volumes/"+id, nil)
			if (volume.WorkspaceID != nil) != slices.Contains(want, id) {
				t.Errorf("volume %s is bound to %v, want %v", id, volume.WorkspaceID, want)
			}
		}
	}
	two := object{"volumes": []object{{"id": ids[0], "mount_path": "/a"}, {"id": ids[1], "mount_path": "/b"}}}
	bound(call[v1.Workspace](c, http.StatusOK, "PUT", path+"/volumes", two), ids[0], ids[1])
	bound(call[v1.Workspace](c, http.StatusOK, "PUT", path+"/volume", object{"id": ids[2]}), ids[2])
	bound(call[v1.Workspace](c, http.StatusOK, "PUT", path+"/volume", object{"id": ids[0]}), ids[0])
	bound(call[v1.Workspace](c, http.StatusOK, "PUT", path+"/volumes", two), ids[0], ids[1])
	bound(call[v1.Workspace](c, http.StatusOK, "PUT", path+"/volume", object{"id": ids[1]}), ids[1]) // one of the two
	c.refused(http.StatusNotFound, "volume_not_found", "PUT", path+"/volume", object{"id": "vol_missing"})
	bound(call[v1.Workspace](c, http.StatusOK, "GET", path, nil), ids[1]) // a refusal changes nothing
	bound(call[v1.Workspace](c, http.StatusOK, "PUT", path+"/volumes", two), ids[0], ids[1])
	bound(call[v1.Workspace](c, http.StatusOK, "DELETE", path+"/volume", nil))
	bound(call[v1.Workspace](c, http.StatusOK, "DELETE", path+"/volume", nil)) // there is none left
}

func TestTagsAreCompareAndSet(t *testing.T) {
	c := start(t)
	digest := "sha256:" + strings.Repeat("ab", 32)
	created := call[v1.TemplateWithRevision](c, http.StatusCreated, "POST", "/templates", object{"display_name": "A", "description": "A", "repository": "a", "digest": digest})
	path := "/templates/" + created.ID
	next := call[v1.TemplateRevision](c, http.StatusCreated, "POST", path+"/revisions", object{"repository": "a", "digest": digest})
	c.refused(http.StatusConflict, "conflict", "PUT", path+"/tags/latest", object{"revision": next.ID, "expect_absent": true})
	c.refused(http.StatusConflict, "conflict", "PUT", path+"/tags/latest", object{"revision": next.ID, "expected_revision": next.ID})
	c.refused(http.StatusBadRequest, "invalid_request", "PUT", path+"/tags/latest", object{"revision": next.ID})
	c.refused(http.StatusConflict, "resource_in_use", "DELETE", path+"/revisions/"+created.Revision.ID, nil)
	call[any](c, http.StatusOK, "PUT", path+"/tags/latest", object{"revision": next.ID, "expected_revision": created.Revision.ID})
	call[any](c, http.StatusNoContent, "DELETE", path+"/revisions/"+created.Revision.ID, nil)
	c.refused(http.StatusConflict, "template_unavailable", "POST", path+"/revisions", object{"repository": "a", "digest": "sha256:" + strings.Repeat("0", 64)})
	c.refused(http.StatusForbidden, "permission_denied", "DELETE", "/templates/kibotos-minimal", nil)
}

// TestRevisionInUse deletes revisions that a tag or a workspace refers to. The
// platform has different codes for templates and Packs.
func TestRevisionInUse(t *testing.T) {
	c := start(t)
	image := object{"display_name": "A", "description": "A", "repository": "a", "digest": "sha256:" + strings.Repeat("ab", 32)}
	template := call[v1.TemplateWithRevision](c, http.StatusCreated, "POST", "/templates", image)
	pack := call[v1.PackRevision](c, http.StatusCreated, "POST", "/packs", image)
	w := c.workspace(object{"template": object{"id": template.ID}, "packs": []object{{"id": pack.PackID}}})
	type refusal struct{ code, message string }
	packState := refusal{"invalid_state", "The Pack or revision cannot be changed in its current state."}
	items := []struct {
		path, revision string
		filled, used   refusal
	}{
		{"/templates/" + template.ID, template.Revision.ID,
			refusal{"invalid_state", "The template's current state does not allow this operation."},
			refusal{"resource_in_use", "The revision is still referenced by a tag or workspace."}},
		{"/packs/" + pack.PackID, pack.ID, packState, packState},
	}
	refused := func(path string, want refusal) {
		t.Helper()
		if problem := c.refused(http.StatusConflict, want.code, "DELETE", path, nil); problem.Message != want.message {
			t.Errorf("%s: %s", path, problem.Message)
		}
	}
	for _, item := range items {
		refused(item.path, item.filled)
		refused(item.path+"/revisions/"+item.revision, item.used) // the tag latest
		call[any](c, http.StatusNoContent, "DELETE", item.path+"/tags/latest?expected_revision="+item.revision, nil)
		refused(item.path+"/revisions/"+item.revision, item.used) // the workspace
	}
	call[any](c, http.StatusAccepted, "DELETE", "/workspaces/"+w.ID, nil)
	eventually(t, "the deletion of the workspace", func() bool {
		got, _ := c.do("GET", c.APIURL+"/workspaces/"+w.ID, c.APIKey, nil, nil)
		return got.StatusCode == http.StatusNotFound
	})
	for _, item := range items {
		call[any](c, http.StatusNoContent, "DELETE", item.path+"/revisions/"+item.revision, nil)
		call[any](c, http.StatusNoContent, "DELETE", item.path, nil)
	}
}

func TestFaults(t *testing.T) {
	c := start(t)
	c.steer("POST", "/faults", object{"operation": "listZones", "times": 2, "status": 429, "retry_after": "1"})
	for range 2 {
		got := c.send(http.StatusTooManyRequests, "GET", c.APIURL+"/zones", c.APIKey, nil, nil)
		if got.Header.Get("Retry-After") != "1" || !strings.Contains(string(got.body), `"rate_limited"`) {
			t.Errorf("got %v %s", got.Header, got.body)
		}
	}
	call[any](c, http.StatusOK, "GET", "/zones", nil)
	// Statuses the contract does not list for these operations.
	c.steer("POST", "/faults", object{"operation": "createEgress", "status": 500})
	c.refused(http.StatusInternalServerError, "internal_error", "POST", "/egresses", object{"protocol": "socks5", "socks5": object{"address": "a:1"}})
	c.steer("POST", "/faults", object{"operation": "startWorkspace", "status": 501, "code": "capability_unavailable"})
	c.refused(http.StatusNotImplemented, "capability_unavailable", "POST", "/workspaces/any/start", nil)
	c.steer("POST", "/faults", object{"operation": "listZones", "status": 502, "raw_body": "<html>bad gateway</html>"})
	c.send(http.StatusBadGateway, "GET", c.APIURL+"/zones", c.APIKey, nil, nil)
	c.steer("POST", "/faults", object{"operation": "listZones", "break_after_bytes": 10})
	if _, err := c.do("GET", c.APIURL+"/zones", c.APIKey, nil, nil); err == nil {
		t.Error("the answer was not cut")
	}
	c.steer("POST", "/faults", object{"operation": "listZones", "merge": object{"next_page_token": nil, "extra": 1}})
	if got := call[object](c, http.StatusOK, "GET", "/zones", nil); got["extra"] == nil {
		t.Errorf("not merged: %v", got)
	}
	got := c.send(http.StatusBadRequest, "POST", c.ControlURL+"/faults", "", nil, strings.NewReader(`{"operation":"listZone","status":500}`))
	if !strings.Contains(string(got.body), "listZone") {
		t.Errorf("a fault for an unknown operation: %s", got.body)
	}
}

// TestDisconnect checks that a dropped connection has no answer at all, as when
// the network fails.
func TestDisconnect(t *testing.T) {
	c := start(t)
	w := c.workspace(object{})
	session := c.session(w.ID, object{"tcp_family": "ipv4", "tcp_port": 7})
	c.send(http.StatusOK, "PUT", session.Endpoint+"/v1/files?path=a", session.Credential, nil, strings.NewReader("x"))
	created := c.send(http.StatusCreated, "POST", session.Endpoint+"/v1/files?path=b", session.Credential, http.Header{"Upload-Draft-Interop-Version": {"11"}, "Upload-Complete": {"?0"}}, nil)
	for _, test := range []struct {
		operation, method, url, token, body string
		headers                             []string
		faults                              []object
	}{
		{"listZones", "GET", c.APIURL + "/zones", c.APIKey, "", nil, []object{{"disconnect": true}, {"disconnect": true, "after": true}}},
		{"createVolume", "POST", c.APIURL + "/volumes", c.APIKey, `{"size_gib":1}`, []string{"Content-Type: application/json"}, []object{{"disconnect": true}, {"disconnect": true, "after": true}, {"break_request_after_bytes": 3}}},
		{"readFile", "GET", session.Endpoint + "/v1/files?path=a", session.Credential, "", nil, []object{{"disconnect": true}, {"disconnect": true, "after": true}}},
		{"writeFile", "PUT", session.Endpoint + "/v1/files?path=a", session.Credential, "content", nil, []object{{"disconnect": true}, {"disconnect": true, "after": true}, {"break_request_after_bytes": 3}}},
		{"appendUpload", "PATCH", session.Endpoint + created.Header.Get("Location"), session.Credential, "content",
			[]string{"Upload-Draft-Interop-Version: 11", "Upload-Offset: 0", "Upload-Complete: ?0", "Content-Type: application/partial-upload"}, []object{{"disconnect": true}, {"break_request_after_bytes": 3}}},
		{"FilesystemService/Stat", "POST", session.Endpoint + "/kibotos.ctrl.v1.FilesystemService/Stat", session.Credential, `{"path":"/tmp"}`,
			[]string{"Content-Type: application/json"}, []object{{"disconnect": true}, {"disconnect": true, "after": true}, {"break_request_after_bytes": 3}}},
		{"service", "GET", session.Endpoint + "/v1/service?tcp_family=ipv4&tcp_port=7", session.Credential, "", nil, []object{{"disconnect": true}}},
	} {
		for _, fault := range test.faults {
			fault["operation"] = test.operation
			c.steer("POST", "/faults", fault)
			if got := c.raw(test.method, test.url, test.token, test.body, test.headers...); got != "" {
				t.Errorf("%v: %q", fault, got)
			}
		}
	}
	// A cut inside the answer still has its status line.
	c.steer("POST", "/faults", object{"operation": "listZones", "break_after_bytes": 5})
	if got := c.raw("GET", c.APIURL+"/zones", c.APIKey, ""); !strings.HasPrefix(got, "HTTP/1.1 200 OK\r\n") {
		t.Errorf("break_after_bytes: %q", got)
	}
}

func TestEgressAddresses(t *testing.T) {
	c := start(t)
	key := "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	inputs := map[string]func(address string) object{
		"socks5.address": func(address string) object { return object{"protocol": "socks5", "socks5": object{"address": address}} },
		"shadowsocks.address": func(address string) object {
			return object{"protocol": "shadowsocks", "shadowsocks": object{"address": address, "method": "2022-blake3-aes-256-gcm", "password": key}}
		},
		"wireguard.endpoint": func(address string) object {
			return object{"protocol": "wireguard", "wireguard": object{"private_key": key, "peer_public_key": key, "endpoint": address, "addresses": []string{"10.0.0.2"}}}
		},
	}
	for field, input := range inputs {
		for _, address := range []string{
			"0.0.0.0:1080", "10.0.0.1:1080", "100.64.0.1:1080", "127.0.0.1:1080", "169.254.1.1:1080", "172.31.255.255:1080", "192.0.0.1:1080",
			"192.0.2.10:1080", "192.168.1.1:1080", "198.19.0.1:1080", "198.51.100.1:1080", "203.0.113.255:1080", "224.0.0.1:1080", "255.255.255.255:1080",
			"[::]:1080", "[::1]:1080", "[::ffff:8.8.8.8]:1080", "[64:ff9b::1]:1080", "[100::1]:1080", "[2001:db8::1]:1080", "[fd00::1]:1080",
			"[fe80::1]:1080", "[fe80::1%eth0]:1080", "[ff02::1]:1080", "localhost:1080", "LOCALHOST:1080",
		} {
			if problem := c.refused(http.StatusBadRequest, "invalid_request", "POST", "/egresses", input(address)); problem.Details["field"] != field {
				t.Errorf("%s: %+v", address, problem)
			}
		}
		for _, address := range []string{"proxy.example.com:1080", "8.8.8.8:1080", "100.63.255.255:1080", "172.32.0.1:1080", "[2620:fe::fe]:1080"} {
			call[any](c, http.StatusCreated, "POST", "/egresses", input(address))
		}
	}
	for _, address := range []string{"10.0.0.1:53", "100.64.0.1:53", "[2001:db8::1]:53", "[fd00::1]:53", "8.8.8.8:53"} { // a resolver may be private
		call[any](c, http.StatusCreated, "POST", "/resolvers", object{"protocol": "udp", "udp": object{"address": address}})
	}
	egress := call[v1.Egress](c, http.StatusCreated, "POST", "/egresses", inputs["socks5.address"]("proxy.example.com:1080"))
	c.refused(http.StatusBadRequest, "invalid_request", "PUT", "/egresses/"+egress.ID, inputs["socks5.address"]("192.0.2.10:1080"))
	if same := call[v1.Egress](c, http.StatusOK, "GET", "/egresses/"+egress.ID, nil); same.Revision != egress.Revision || same.Socks5.Address != "proxy.example.com:1080" {
		t.Errorf("a refused address changed the egress: %+v", same)
	}
}

// TestFuture checks answers outside the contract, none of which is a
// violation.
func TestFuture(t *testing.T) {
	c := start(t)
	digest := "sha256:" + strings.Repeat("ab", 32)
	image := object{"display_name": "A", "description": "A", "repository": "a", "digest": digest}
	pack := call[v1.PackRevision](c, http.StatusCreated, "POST", "/packs", image)
	path := "/packs/" + pack.PackID
	call[any](c, http.StatusNoContent, "DELETE", path+"/tags/latest?expected_revision="+pack.ID, nil)
	call[any](c, http.StatusNoContent, "DELETE", path+"/revisions/"+pack.ID, nil)
	w := c.workspace(object{"labels": object{"team": "a"}})
	if len(w.StorageObservations) != 0 || w.GuestObservation.Condition != "responding" {
		t.Errorf("without the switch: %+v", w)
	}

	c.steer("PATCH", "/settings", object{"future": true})
	got := call[object](c, http.StatusOK, "GET", "/workspaces/"+w.ID, nil)
	observation := got["guest_observation"].(object)
	storage := got["storage_observations"].([]any)
	if got["field_from_the_future"] == nil || observation["condition"] != "" || storage[0].(object)["target"] != "" || len(got["labels"].(object)) != 1 {
		t.Errorf("workspace %v", got)
	}
	call[any](c, http.StatusAccepted, "POST", "/workspaces/"+w.ID+"/stop", nil)
	stopped := call[v1.Workspace](c, http.StatusOK, "GET", "/workspaces/"+w.ID+"/wait?status=stopped", nil)
	if stopped.LastStop.Cause != "" {
		t.Errorf("cause %q", stopped.LastStop.Cause)
	}
	empty := call[object](c, http.StatusOK, "GET", path, nil)
	if empty["default_revision"] != "" || empty["architecture"] != "" || empty["published_at"] != "0001-01-01T00:00:00Z" {
		t.Errorf("pack %v", empty)
	}
}

// TestAbsentFields checks that optional fields are left out, not null.
func TestAbsentFields(t *testing.T) {
	c := start(t)
	egress := call[object](c, http.StatusCreated, "POST", "/egresses", object{"protocol": "socks5", "socks5": object{"address": "proxy.example.com:1080"}})
	resolver := call[object](c, http.StatusCreated, "POST", "/resolvers", object{"protocol": "tcp", "tcp": object{"address": "9.9.9.9"}})
	w := c.workspace(object{"directories": []string{"/srv"}, "network": object{"mode": "public_internet", "resolvers": []any{object{"resolver_id": resolver["id"], "path": object{"type": "direct"}}}}})
	raw := call[object](c, http.StatusOK, "GET", "/workspaces/"+w.ID, nil)
	rule := raw["network"].(object)["resolvers"].([]any)[0].(object)["path"].(object)
	directory := raw["directory_observations"].([]any)[0].(object)
	metrics := call[object](c, http.StatusOK, "GET", "/workspaces/"+w.ID+"/metrics", nil)["host"].([]any)[0].(object)
	for _, test := range []struct {
		name   string
		object object
		absent []string
	}{
		{"egress", egress, []string{"wireguard", "shadowsocks"}},
		{"resolver", resolver, []string{"udp", "tls", "https"}},
		{"path", rule, []string{"egress_id"}},
		{"directory", directory, []string{"unmounted_reason"}},
		{"metrics", metrics, []string{"cpu_pressure_some_ratio", "network_receive_bytes_per_second"}},
	} {
		for _, field := range test.absent {
			if value, ok := test.object[field]; ok {
				t.Errorf("%s has %s: %v", test.name, field, value)
			}
		}
	}
}

// A client with a deadline of its own hangs up during a wait. That is no fault
// of anybody, so the report stays clean, which the cleanup of start checks.
func TestClientHangsUp(t *testing.T) {
	c := start(t)
	path := "/workspaces/" + c.workspace(object{}).ID
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, "GET", c.APIURL+path+"/wait?status=stopped&timeout=30", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+c.APIKey)
	if response, err := http.DefaultClient.Do(request); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v, %v", response, err)
	}
	time.Sleep(200 * time.Millisecond) // until the server has noticed
	call[v1.Workspace](c, http.StatusOK, "GET", path, nil)
}
