package harness

import (
	"context"
	"errors"
	"net/http"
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

	// Builds come newest first.
	image := object{"kind": "pack", "display_name": "A", "description": "A", "source": object{"type": "image", "image": "a"}}
	first := call[v1.Build](c, http.StatusAccepted, "POST", "/builds", image)
	second := call[v1.Build](c, http.StatusAccepted, "POST", "/builds", image)
	if page := call[v1.BuildPage](c, http.StatusOK, "GET", "/builds", nil); page.Data[0].ID != second.ID || page.Data[1].ID != first.ID {
		t.Error("builds are not listed newest first")
	}
	c.steer("PATCH", "/settings", object{"unavailable_zones": []string{"global-1"}})
	page := call[v1.VolumePage](c, http.StatusOK, "GET", "/volumes", nil)
	if len(page.Data) != 0 || len(page.UnavailableZones) != 1 {
		t.Errorf("with an unavailable zone: %+v", page)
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
	if _, err := c.do("POST", c.APIURL+"/volumes", c.APIKey, http.Header{"Content-Type": {"application/json"}, "Idempotency-Key": {"k3"}}, strings.NewReader(`{"size_gib":3}`)); err == nil {
		t.Fatal("the connection was not broken")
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
		{"POST", "/workspaces", object{"template": object{"id": "ubuntu-24.04", "version": "1"}}, "version"},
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
	c.refused(http.StatusConflict, "conflict", "POST", path+"/sessions", object{"expected_generation": first.Generation})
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
	c.refused(http.StatusForbidden, "permission_denied", "DELETE", "/templates/node-24", nil)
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
