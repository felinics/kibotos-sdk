package kibotos_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
)

func TestTerminalAPIErrors(t *testing.T) {
	for _, tc := range []struct {
		status  int
		code    string
		flag    bool
		matches func(error) bool
	}{
		{507, "storage_full", true, kibotos.IsStorageFull},
		{501, "capability_unavailable", true, kibotos.IsCapabilityUnavailable},
		{503, "storage_full", true, kibotos.IsStorageFull},
		{409, "template_unavailable", true, kibotos.IsTemplateUnavailable},
		{409, "pack_unavailable", true, kibotos.IsPackUnavailable},
		{409, "resource_exhausted", true, nil},
		{503, "capacity_unavailable", false, nil},
		{429, "rate_limited", false, kibotos.IsRateLimited},
	} {
		t.Run(fmt.Sprintf("%d-%s", tc.status, tc.code), func(t *testing.T) {
			calls := 0
			c := clientForHandler(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.WriteHeader(tc.status)
				fmt.Fprintf(w, `{"error":{"code":%q,"retryable":%t}}`, tc.code, tc.flag)
			}, kibotos.WithMaxRetries(1))
			_, err := c.Workspaces.Get(context.Background(), "ws")
			var api *kibotos.APIError
			if !errors.As(err, &api) || api.Retryable || kibotos.IsRetryable(err) || calls != 1 {
				t.Fatalf("error = %+v, attempts = %d", err, calls)
			}
			if tc.matches != nil && !tc.matches(fmt.Errorf("wrapped: %w", err)) {
				t.Fatal(err)
			}
		})
	}
}

func TestTerminalStatusWithTruncatedBody(t *testing.T) {
	for _, tc := range []struct {
		status int
		code   string
	}{
		{http.StatusInsufficientStorage, "storage_full"},
		{http.StatusNotImplemented, "capability_unavailable"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			calls := 0
			transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
				calls++
				return &http.Response{
					StatusCode: tc.status,
					Header:     http.Header{"Request-Id": {"req-truncated"}},
					Body:       io.NopCloser(iotest.ErrReader(io.ErrUnexpectedEOF)),
				}, nil
			})
			c, err := kibotos.NewClient("test", kibotos.WithHTTPClient(&http.Client{Transport: transport}), kibotos.WithMaxRetries(1))
			if err != nil {
				t.Fatal(err)
			}
			_, err = c.Workspaces.Get(context.Background(), "ws")
			var api *kibotos.APIError
			if calls != 1 || !errors.As(err, &api) || api.Status != tc.status || api.Code != tc.code || api.Retryable || api.RequestID != "req-truncated" {
				t.Fatalf("attempts = %d, error = %+v", calls, err)
			}
		})
	}
}

func TestSetTagRetryReusesIdempotencyKey(t *testing.T) {
	for _, explicit := range []bool{false, true} {
		t.Run(fmt.Sprintf("explicit=%t", explicit), func(t *testing.T) {
			var keys []string
			c := clientForHandler(t, func(w http.ResponseWriter, r *http.Request) {
				keys = append(keys, r.Header.Get("Idempotency-Key"))
				if len(keys) == 1 {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				io.WriteString(w, `{"tag":"stable","revision":"r1"}`)
			}, kibotos.WithMaxRetries(1), kibotos.WithRetryBackoff(1, 1))
			var opts []kibotos.RequestOption
			if explicit {
				opts = append(opts, kibotos.WithIdempotencyKey("caller-key"))
			}
			body := kibotos.SetTemplateTagRequest{Revision: "r1", ExpectAbsent: kibotos.Ptr(true)}
			tag, err := c.Templates.SetTag(context.Background(), "demo", "stable", body, opts...)
			if err != nil || tag.Revision != "r1" || len(keys) != 2 || keys[0] != keys[1] {
				t.Fatalf("tag = %+v, keys = %q, error = %v", tag, keys, err)
			}
			if explicit && keys[0] != "caller-key" || !explicit && !uuidV4Re.MatchString(keys[0]) {
				t.Fatalf("unexpected key %q", keys[0])
			}
		})
	}
}

func TestCustomTemplateLifecycle(t *testing.T) {
	const revision = `{"id":"r2","template_id":"custom","status":"disabled","selection_state":"not_selectable","selection_reason":"disabled","delivery_state":"ready","delivery_reason":null,"published_at":"2026-01-01T00:00:00Z","source":null}`
	digest := "sha256:" + strings.Repeat("1", 64)
	nextDigest := "sha256:" + strings.Repeat("2", 64)
	const root = "/v1/templates/custom"
	const tagPath = root + "/tags/canary%2Ftest"
	steps := []struct {
		method, path, body string
		status             int
		response           string
	}{
		{"POST", "/v1/registry/credentials", `{"repository":"demo","zone":"z","lifetime_seconds":60}`, 201, `{"zone":"z","registry":"oci.example","repository":"demo","repository_prefix":"org/","username":"writer","password":"example","expires_at":"2026-01-01T01:00:00Z"}`},
		{"POST", "/v1/templates", `{"display_name":"Demo","description":"Test image","repository":"org/demo","digest":"` + digest + `","tags":["stable"]}`, 201, `{"id":"custom","zone":"z","tags":{"stable":"r2"},"revision":` + revision + `}`},
		{"POST", root + "/revisions", `{"repository":"org/demo","digest":"` + nextDigest + `","user":"runner"}`, 201, revision},
		{"PUT", tagPath, `{"revision":"r1","expect_absent":true}`, 200, `{"tag":"canary/test","revision":"r1"}`},
		{"PUT", tagPath, `{"revision":"r2","expected_revision":"r1"}`, 200, `{"tag":"canary/test","revision":"r2"}`},
		{"DELETE", tagPath + "?expected_revision=r2", "", 204, ""},
		{"DELETE", root + "/revisions/r2", "", 204, ""},
		{"DELETE", root, "", 204, ""},
	}
	index := 0
	c := clientForHandler(t, func(w http.ResponseWriter, r *http.Request) {
		if index >= len(steps) {
			t.Fatal("unexpected extra request")
		}
		step := steps[index]
		index++
		if r.URL.RequestURI() != step.path || r.Method != step.method || r.Header.Get("Idempotency-Key") != fmt.Sprint(index) {
			t.Fatalf("unexpected request %s %s, key %q", r.Method, r.URL, r.Header.Get("Idempotency-Key"))
		}
		if step.body != "" {
			checkJSONBody(t, r, step.body)
		} else if r.Body != nil {
			t.Fatal("unexpected delete body")
		}
		w.WriteHeader(step.status)
		io.WriteString(w, step.response)
	})
	ctx := context.Background()
	key := func() kibotos.RequestOption { return kibotos.WithIdempotencyKey(fmt.Sprint(index + 1)) }
	cred, err := c.Registry.CreateCredential(ctx, kibotos.CreateRegistryCredentialRequest{Repository: "demo", Zone: "z", LifetimeSeconds: 60}, key())
	if err != nil || cred.Password != "example" || cred.RepositoryPrefix != "org/" || cred.Repository != "demo" || cred.ExpiresAt.IsZero() {
		t.Fatalf("credential response error: %v", err)
	}
	tpl, err := c.Templates.Create(ctx, kibotos.CreateTemplateRequest{Description: "Test image", DisplayName: "Demo", Repository: "org/demo", Digest: digest, Tags: []string{"stable"}}, key())
	if err != nil || tpl.ID != "custom" || tpl.Zone == nil || *tpl.Zone != "z" || tpl.Tags["stable"] != tpl.Revision.ID {
		t.Fatalf("template = %+v, err = %v", tpl, err)
	}
	rev, err := c.Templates.CreateRevision(ctx, tpl.ID, kibotos.CreateTemplateRevisionRequest{Repository: "org/demo", Digest: nextDigest, User: "runner"}, key())
	if err != nil || rev.PublishedAt == nil || rev.Source != nil || rev.SelectionState != "not_selectable" || rev.Status != kibotos.TemplateRevisionStatusDisabled {
		t.Fatalf("revision = %+v, err = %v", rev, err)
	}
	for _, cas := range []kibotos.SetTemplateTagRequest{{Revision: "r1", ExpectAbsent: kibotos.Ptr(true)}, {Revision: "r2", ExpectedRevision: "r1"}} {
		tag, err := c.Templates.SetTag(ctx, tpl.ID, "canary/test", cas, key())
		if err != nil || tag.Revision != cas.Revision || tag.Tag != "canary/test" {
			t.Fatalf("tag = %+v, err = %v", tag, err)
		}
	}
	if err := c.Templates.DeleteTag(ctx, tpl.ID, "canary/test", "r2", key()); err != nil {
		t.Fatal(err)
	}
	if err := c.Templates.DeleteRevision(ctx, tpl.ID, rev.ID, key()); err != nil {
		t.Fatal(err)
	}
	if err := c.Templates.Delete(ctx, tpl.ID, key()); err != nil {
		t.Fatal(err)
	}
	if index != len(steps) {
		t.Fatalf("missing requests: %d/%d", index, len(steps))
	}
}

func TestPackSelectorsAndGuestObservations(t *testing.T) {
	const packs = `["desktop",{"id":"compiler","tag":"stable"},{"id":"node","revision":"r2"}]`
	const workspace = `{"packs":[{"id":"compiler","revision":"r3","tag":"stable"},{"id":"node","revision":"r2","tag":null}],
"last_stop":{"cause":"execution_lost","durability":null,"message":"host lost"},
"storage_observations":[{"target":"volume","volume_id":"vol","observed_at":"2026-02-01T00:00:00Z"}],
"guest_observation":{"condition":"unresponsive","observed_at":"2026-02-01T00:00:00Z","memory_condition":"saturated","latest_memory_kill":{"window_ms":700,"saturated_for_ms":500},"process_limits":{"guest_oom_kills":3},"tmpfs":[{"path":"/tmp","used_bytes":4}],"default_account":{"available":false,"unavailable_reason":"no_home"}}}`
	ctx := context.Background()
	c := clientForHandler(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/workspaces":
			checkJSONBody(t, r, `{"template":{"id":"demo","tag":"stable"},"packs":`+packs+`}`)
		case "PUT /v1/workspaces/ws/packs":
			checkJSONBody(t, r, `{"packs":`+packs+`}`)
		case "GET /v1/workspaces":
			if r.URL.Query().Get("guest_condition") != "unresponsive" {
				t.Fatal(r.URL)
			}
			fmt.Fprintf(w, `{"data":[%s]}`, workspace)
			return
		default:
			t.Fatal(r.Method, r.URL)
		}
		io.WriteString(w, workspace)
	})
	selectors := []kibotos.WorkspacePackSelectorInput{{ID: "desktop"}, {ID: "compiler", Tag: "stable"}, {ID: "node", Revision: "r2"}}
	ws, err := c.Workspaces.Create(ctx, kibotos.CreateWorkspaceRequest{Template: kibotos.WorkspaceTemplateSpec{ID: "demo", Tag: "stable"}, PackSelectors: selectors})
	if err != nil || ws.Packs[0].Tag == nil || *ws.Packs[0].Tag != "stable" || ws.Packs[1].Tag != nil {
		t.Fatalf("workspace = %+v, err = %v", ws, err)
	}
	if _, err = c.Workspaces.SetPackSelectors(ctx, "ws", selectors); err != nil {
		t.Fatal(err)
	}
	count := 0
	for item, err := range c.Workspaces.Iter(ctx, &kibotos.WorkspaceListParams{GuestCondition: "unresponsive"}) {
		if err != nil {
			t.Fatal(err)
		}
		count++
		g := item.GuestObservation
		if item.LastStop.Cause != "execution_lost" || item.LastStop.Durability != nil || *item.StorageObservations[0].VolumeID != "vol" || g.LatestMemoryKill.WindowMS != 700 || g.LatestMemoryKill.SaturatedForMS != 500 || g.ProcessLimits.GuestOOMKills != 3 || g.Tmpfs[0].UsedBytes != 4 || *g.DefaultAccount.UnavailableReason != "no_home" {
			t.Fatalf("observations = %+v", item)
		}
	}
	if count != 1 {
		t.Fatalf("got %d workspaces", count)
	}
}

func TestEgressProtocols(t *testing.T) {
	wg := &kibotos.EgressWireGuardInput{Endpoint: "vpn:51820", Addresses: []string{"10.0.0.1"}, PeerPublicKey: "peer", PrivateKey: "secret", PresharedKey: kibotos.Ptr("shared"), MTU: 1320}
	ss := &kibotos.EgressShadowsocksInput{Address: "proxy:1234", Method: "2022-blake3-aes-256-gcm", Password: "secret"}
	for _, tc := range []struct {
		protocol      kibotos.EgressProtocol
		wireguard     *kibotos.EgressWireGuardInput
		shadowsocks   *kibotos.EgressShadowsocksInput
		input, output string
	}{
		{kibotos.EgressProtocolWireGuard, wg, nil, `{"endpoint":"vpn:51820","addresses":["10.0.0.1"],"peer_public_key":"peer","private_key":"secret","preshared_key":"shared","mtu":1320}`, `{"endpoint":"vpn:51820","addresses":["10.0.0.1"],"peer_public_key":"peer","public_key":"derived","mtu":1320}`},
		{kibotos.EgressProtocolShadowsocks, nil, ss, `{"address":"proxy:1234","method":"2022-blake3-aes-256-gcm","password":"secret"}`, `{"address":"proxy:1234","method":"2022-blake3-aes-256-gcm"}`},
	} {
		t.Run(string(tc.protocol), func(t *testing.T) {
			ctx := context.Background()
			icmp := tc.wireguard != nil
			c := clientForHandler(t, func(w http.ResponseWriter, r *http.Request) {
				path := "/v1/egresses/e"
				if r.Method == "POST" {
					path = "/v1/egresses"
				}
				if r.URL.Path != path {
					t.Fatal(r.URL)
				}
				if r.Method != "GET" {
					extra := ""
					if r.Method == "PUT" {
						extra = `,"drain_seconds":0`
					}
					checkJSONBody(t, r, fmt.Sprintf(`{"protocol":%q,%q:%s,"udp_enabled":true,"icmp_enabled":%t%s}`, tc.protocol, tc.protocol, tc.input, icmp, extra))
				}
				fmt.Fprintf(w, `{"id":"e","protocol":%q,%q:%s,"udp_enabled":true,"icmp_enabled":%t}`, tc.protocol, tc.protocol, tc.output, icmp)
			})
			created, err := c.Egresses.Create(ctx, kibotos.CreateEgressRequest{Protocol: tc.protocol, WireGuard: tc.wireguard, Shadowsocks: tc.shadowsocks, UDPEnabled: true, ICMPEnabled: &icmp})
			if err != nil {
				t.Fatal(err)
			}
			got, err := c.Egresses.Get(ctx, created.ID)
			if err != nil {
				t.Fatal(err)
			}
			updated, err := c.Egresses.Replace(ctx, got.ID, kibotos.ReplaceEgressRequest{Protocol: tc.protocol, WireGuard: tc.wireguard, Shadowsocks: tc.shadowsocks, UDPEnabled: true, ICMPEnabled: &icmp, DrainSeconds: kibotos.Ptr(0)})
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range []*kibotos.Egress{created, got, updated} {
				if e.Protocol != tc.protocol || e.ICMPEnabled != icmp {
					t.Fatal(e)
				}
				if icmp && (e.WireGuard.PublicKey != "derived" || e.WireGuard.MTU != 1320) {
					t.Fatal(e.WireGuard)
				}
				if !icmp && e.Shadowsocks.Method != ss.Method {
					t.Fatal(e.Shadowsocks)
				}
			}
		})
	}
}

func TestInvalidWorkspaceSelectors(t *testing.T) {
	for _, req := range []kibotos.CreateWorkspaceRequest{
		{Template: kibotos.WorkspaceTemplateSpec{ID: "demo", Tag: "latest", Revision: "r1"}},
		{PackSelectors: []kibotos.WorkspacePackSelectorInput{{ID: "pack", Tag: "latest", Revision: "r1"}}},
		{Packs: []string{"a"}, PackSelectors: []kibotos.WorkspacePackSelectorInput{{ID: "b"}}},
	} {
		if _, err := json.Marshal(req); err == nil {
			t.Fatalf("accepted conflicting selectors: %+v", req)
		}
	}
}

func TestPackTagResolution(t *testing.T) {
	c := clientForHandler(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/packs/demo":
			io.WriteString(w, `{"id":"demo","architecture":"x86_64","architectures":["x86_64","aarch64"],"default_revision":"r1","tags":{"preview":"r2"}}`)
		case "/v1/packs/demo/revisions/r2":
			io.WriteString(w, `{"id":"r2","architectures":["aarch64"],"selection_state":"selectable","selection_reason":null,"delivery_state":"not_ready","delivery_reason":"replicating"}`)
		default:
			t.Fatal(r.URL)
		}
	})
	ctx := context.Background()
	pack, err := c.Packs.Get(ctx, "demo")
	if err != nil || len(pack.Architectures) != 2 || pack.DefaultRevision != "r1" {
		t.Fatalf("pack = %+v, err = %v", pack, err)
	}
	rev, err := c.Packs.GetRevision(ctx, pack.ID, pack.Tags["preview"])
	if err != nil || len(rev.Architectures) != 1 || rev.SelectionState != "selectable" || rev.SelectionReason != nil || rev.DeliveryState != "not_ready" || *rev.DeliveryReason != "replicating" {
		t.Fatalf("revision = %+v, err = %v", rev, err)
	}
}

func TestMissingRetryFlagFallsBackToHTTPStatus(t *testing.T) {
	for _, tc := range []struct{ status, attempts int }{{503, 2}, {408, 1}, {501, 1}, {507, 1}} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			calls := 0
			c := clientForHandler(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.WriteHeader(tc.status)
				io.WriteString(w, `{"error":{"message":"failed"}}`)
			}, kibotos.WithMaxRetries(1), kibotos.WithRetryBackoff(1, 1))
			_, err := c.Workspaces.Get(context.Background(), "ws")
			if calls != tc.attempts || kibotos.IsRetryable(err) != (tc.attempts > 1) {
				t.Fatalf("attempts = %d, error = %v", calls, err)
			}
		})
	}
}
