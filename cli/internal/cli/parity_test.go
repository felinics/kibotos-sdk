package cli

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
)

const (
	testImage      = "org/base@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	manifestDigest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	templateJSON   = `{"id":"base","owner":"organization","display_name":"Base","zone":"z1","tags":{"stable":"r1","beta":"r2"}}`
	revisionJSON   = `{"id":"r2","template_id":"base","selection_state":"selectable","selection_reason":"selected","delivery_state":"pending","delivery_reason":"replicating"}`
	registryJSON   = `{"zone":"z1","registry":"oci.example","repository":"tools","repository_prefix":"org/","username":"writer","password":"temporary","expires_at":"2026-01-01T12:00:00Z"}`
	wgPublicJSON   = `{"id":"egr_wg","protocol":"wireguard","icmp_enabled":true,"udp_enabled":true,"wireguard":{"public_key":"derived","peer_public_key":"peer","endpoint":"wg.example:51820","addresses":["10.0.0.2","fd00::2"],"mtu":1400,"private_key":"secret-fixture","preshared_key":"secret-fixture"}}`
	ssPublicJSON   = `{"id":"egr_ss","protocol":"shadowsocks","udp_enabled":true,"shadowsocks":{"address":"ss.example:443","method":"2022-blake3-aes-128-gcm","password":"secret-fixture"}}`
)

func TestRegistryCredentialOutputs(t *testing.T) {
	const uri = "/v1/registry/credentials"
	h := wave3Harness(t, expectedRequest{"POST", uri, `{"repository":"tools","zone":"z1","lifetime_seconds":60}`, registryJSON},
		expectedRequest{"POST", uri, `{"repository":"tools","lifetime_seconds":3600}`, registryJSON}, expectedRequest{"POST", uri, `{"repository":"tools"}`, registryJSON},
		expectedRequest{"POST", uri, `{"repository":"tools"}`, registryJSON})
	stdout, stderr := guidedResult(t, h, "", ExitOK, "registry", "credential", "tools", "-z", "z1", "--lifetime", "1m", "--json", "--no-input")
	var fields map[string]string
	if err := json.Unmarshal([]byte(stdout), &fields); err != nil || len(fields) != 7 || fields["repository"] != "tools" || fields["password"] != "temporary" || stderr != "" {
		t.Fatalf("stdout=%q stderr=%q", stdout, stderr)
	}
	stdout, stderr = guidedResult(t, h, "", ExitOK, "registry", "credentials", "tools", "--lifetime", "1h", "-q")
	if stdout != "temporary\n" || stderr != "" {
		t.Fatalf("quiet stdout=%q stderr=%q", stdout, stderr)
	}
	stdout, stderr = guidedResult(t, h, "", ExitOK, "registry", "cred", "tools")
	requireText(t, stdout, "Zone:", "Registry:", "Repository Prefix:", "Repository:", "Username:", "Password:", "Expires At:", "temporary")
	requireText(t, stderr, "docker login oci.example", "--password-stdin")
	requireText(t, stderr, "Push to oci.example/org/tools, then run `kibo template register --image org/tools@sha256:…`.")
	rejectText(t, stderr, "temporary")
	_, stderr = guidedResult(t, h, "tools\n", ExitOK, "registry", "credential")
	requireText(t, stderr, "Repository (for example images/runner)")
}

func TestTemplateWritesAndRevisionReadRouting(t *testing.T) {
	const uri = "/v1/templates/base"
	const reg = `{"display_name":"Base","description":"Tools","repository":"org/base","digest":"` + manifestDigest + `","user":"worker","shell":"/bin/sh","tags":["beta","stable"]`
	const revs = uri + "/revisions"
	const tag = uri + "/tags/stable"
	h := wave3Harness(t,
		expectedRequest{"POST", "/v1/templates", reg + `,"zone":"z1"}`, `{"id":"base","revision":{"id":"r1"}}`},
		expectedRequest{"POST", revs, reg + "}", revisionJSON},
		expectedRequest{"GET", revs + "/r2", "", revisionJSON},
		expectedRequest{"PUT", tag, `{"revision":"r2","expect_absent":true}`, `{"tag":"stable","revision":"r2"}`},
		expectedRequest{"PUT", tag, `{"revision":"r3","expected_revision":"r2"}`, `{"tag":"stable","revision":"r3"}`})
	transport := h.httpClient.Transport
	h.httpClient.Transport = cliRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" && r.Header.Get("Idempotency-Key") != "request-1" {
			t.Errorf("missing explicit idempotency key for %s", r.URL.Path)
		}
		return transport.RoundTrip(r)
	})
	fields := []string{"--display-name", "Base", "--description", "Tools", "--repository", "org/base", "--digest", manifestDigest, "--user", "worker", "--shell", "/bin/sh", "--tag", "beta", "--tag", "stable", "--idempotency-key", "request-1"}
	args := append([]string{"template", "create", "--zone", "z1", "--json"}, fields...)
	requireText(t, expectSuccess(t, h, args...), `"id": "base"`, `"revision": {`)
	args = append([]string{"tpl", "revision", "add", "base", "-q"}, fields...)
	if got := expectSuccess(t, h, args...); got != "r2\n" {
		t.Fatal(got)
	}
	requireText(t, expectSuccess(t, h, "template", "revision", "get", "base", "r2"), "Selection State:", "selected", "Delivery State:", "replicating")
	requireText(t, expectSuccess(t, h, "template", "tag", "set", "base", "stable", "r2", "--expect-absent", "--idempotency-key", "request-1", "--json"), `"revision": "r2"`)
	if got := expectSuccess(t, h, "template", "tag", "set", "base", "stable", "r3", "--expected-revision", "r2", "--idempotency-key", "request-1", "-q"); got != "r3\n" {
		t.Fatal(got)
	}
}

func TestTemplateDeleteConfirmations(t *testing.T) {
	for _, tc := range []struct {
		name     string
		args     []string
		path, id string
		deleted  string
	}{
		{"template", []string{"template", "delete", "base"}, "/v1/templates/base", "base", "Deleted template base."},
		{"revision", []string{"template", "revision", "delete", "base", "r1"}, "/v1/templates/base/revisions/r1", "r1", "Deleted revision r1 of template base."},
		{"tag", []string{"template", "tag", "delete", "base", "stable", "--expected-revision", "r1"}, "/v1/templates/base/tags/stable?expected_revision=r1", "stable", "Deleted tag stable from template base."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, stderr := guidedResult(t, wave3Harness(t), "\n", ExitError, tc.args...)
			requireText(t, stderr, "[y/N]", "cancelled")
			for _, mode := range []string{"accept", "--yes", "--json", "-q"} {
				h := wave3Harness(t, expectedRequest{"DELETE", tc.path, "", ""})
				args := append([]string{}, tc.args...)
				input := "y\n"
				if mode != "accept" {
					args = append(args, mode)
					input = ""
				}
				out, stderr := guidedResult(t, h, input, ExitOK, args...)
				if mode == "accept" {
					requireText(t, stderr, "[y/N]")
				} else {
					rejectText(t, stderr, "[y/N]")
				}
				switch mode {
				case "--json":
					requireText(t, out, `"deleted": true`)
				case "-q":
					if out != tc.id+"\n" {
						t.Fatal(out)
					}
				default:
					if out != tc.deleted+"\n" {
						t.Fatalf("%s: %q", mode, out)
					}
				}
			}
		})
	}
}

func TestTemplateGuidedRegistrationAndTag(t *testing.T) {
	const list = "/v1/templates?owner=organization"
	const tpl = `{"id":"base","owner":"organization","display_name":"Base","default_revision":"r1","zone":"z1","tags":{"stable":"r1","beta":"r2"}}`
	const revs = `{"data":[{"id":"r1","status":"ready","selection_state":"selectable"},{"id":"r2","status":"ready","selection_state":"selectable"},{"id":"r3","status":"building","selection_state":"pending"}]}`
	h := wave3Harness(t,
		expectedRequest{"POST", "/v1/templates", `{"display_name":"tools","description":"tools","repository":"org/tools","digest":"` + manifestDigest + `"}`, `{"id":"base","revision":{"id":"r1"}}`},
		expectedRequest{"GET", list, "", `{"data":[` + tpl + `]}`},
		expectedRequest{"POST", "/v1/templates/base/revisions", `{"description":"","digest":"` + manifestDigest + `","repository":"org/base"}`, revisionJSON},
		expectedRequest{"GET", list, "", `{"data":[` + tpl + `]}`},
		expectedRequest{"POST", "/v1/templates/base/revisions", `{"digest":"` + manifestDigest + `","repository":"org/base"}`, revisionJSON},
		expectedRequest{"GET", "/v1/templates/base", "", tpl},
		expectedRequest{"PUT", "/v1/templates/base/tags/stable", `{"expected_revision":"r1","revision":"r2"}`, `{"tag":"stable","revision":"r2"}`},
		expectedRequest{"GET", list, "", `{"data":[` + tpl + `]}`},
		expectedRequest{"GET", "/v1/templates/base", "", tpl},
		expectedRequest{"GET", "/v1/templates/base/revisions", "", revs},
		expectedRequest{"PUT", "/v1/templates/base/tags/test", `{"expect_absent":true,"revision":"r1"}`, `{"tag":"test","revision":"r1"}`},
		expectedRequest{"GET", "/v1/templates/base", "", tpl},
		expectedRequest{"GET", "/v1/templates/base/revisions", "", revs})
	_, stderr := guidedResult(t, h, "org/tools@"+manifestDigest+"\n\n\n", ExitOK, "template", "register")
	requireText(t, stderr, "Image (repository@sha256:digest):", "Display name [tools]:", "Description [tools]:")
	_, stderr = guidedResult(t, h, "\n", ExitOK, "template", "revision", "create", "--description=", "--repository", "org/base", "--digest", manifestDigest)
	requireText(t, stderr, "Select an organization template:", "default r1 · tags: beta, stable · z1")
	rejectText(t, stderr, "Image (", "Digest (")
	_, stderr = guidedResult(t, h, "\norg/base@"+manifestDigest+"\n", ExitOK, "template", "revision", "register")
	if strings.Index(stderr, "Select an organization template:") > strings.Index(stderr, "Image (repository@sha256:digest):") || !strings.Contains(stderr, "Image (") {
		t.Fatal(stderr)
	}
	_, stderr = guidedResult(t, h, "", ExitOK, "template", "tag", "set", "base", "stable", "r2")
	requireText(t, stderr, "Tag stable currently points to r1; moving it to r2.")
	_, stderr = guidedResult(t, h, "\ntest\n\n", ExitOK, "template", "tag", "set")
	requireText(t, stderr, "Select an organization template:", "Tag:", "Select a revision of base:", "Tag test is new.")
	rejectText(t, stderr, "building")
	// An existing tag preselects its current revision (beta -> r2).
	_, stderr = guidedResult(t, h, "\n", ExitOK, "template", "tag", "set", "base", "beta")
	// Re-selecting the current revision is a no-op: no PUT is sent (the
	// harness fails on any request beyond the two GETs above).
	requireText(t, stderr, "Tag beta already points to r2.")
	rejectText(t, stderr, "moving it")
}

func TestTemplateRegisterImageModes(t *testing.T) {
	body := `{"display_name":"base","description":"base","repository":"org/base","digest":"` + manifestDigest + `"}`
	h := wave3Harness(t,
		expectedRequest{"POST", "/v1/templates", body, `{"id":"base","revision":{"id":"r1"}}`},
		expectedRequest{"POST", "/v1/templates", body, `{"id":"base","revision":{"id":"r1"}}`},
		expectedRequest{"POST", "/v1/templates", body, `{"id":"base","revision":{"id":"r1"}}`},
		expectedRequest{"POST", "/v1/templates", body, `{"id":"base","revision":{"id":"r1"}}`})
	expectSuccess(t, h, "template", "register", "--image", "registry.example.com/org/base:v1@"+manifestDigest, "--no-input", "-q")
	_, stderr := guidedResult(t, h, "org/base\n\n\n", ExitOK, "template", "register", "--digest", manifestDigest)
	requireText(t, stderr, "Repository:")
	rejectText(t, stderr, "Image (", "Digest (")
	_, stderr = guidedResult(t, h, manifestDigest+"\n\n\n", ExitOK, "template", "register", "--repository", "org/base")
	requireText(t, stderr, "Digest (sha256:…):")
	rejectText(t, stderr, "Image (", "Repository:")
	expectSuccess(t, h, "template", "register", "--repository", "org/base", "--digest", manifestDigest, "--no-input", "-q")
}

func TestParseImageReference(t *testing.T) {
	d := strings.Repeat("a", 64)
	for _, tc := range []struct{ in, repo string }{
		{"org/base@sha256:" + d, "org/base"},
		{"registry.example.com/org/base@sha256:" + d, "org/base"},
		{"localhost/org/base:v1@sha256:" + d, "org/base"},
		{"localhost:5000/org/base@sha256:" + d, "org/base"},
		{"base@sha256:" + d, "base"},
		{"base:tag@sha256:" + d, "base"},
		{"registry.example.com:443/base@sha256:" + d, "base"},
	} {
		repo, digest, err := parseImageReference(tc.in)
		if err != nil || repo != tc.repo || digest != "sha256:"+d {
			t.Errorf("%s: %q %q %v", tc.in, repo, digest, err)
		}
	}
	// A single dotted segment is a repository, not a registry host.
	if repo, _, err := parseImageReference("my.repo@sha256:" + d); err != nil || repo != "my.repo" {
		t.Errorf("single segment: %q %v", repo, err)
	}
	for _, bad := range []string{"", "org/base", "org/base@sha256:" + d[:63], "org/base@sha256:" + strings.ToUpper(d), "@sha256:" + d, "org/base@sha512:" + d, "host.example/@sha256:" + d} {
		if _, _, err := parseImageReference(bad); err == nil {
			t.Errorf("%q: expected error", bad)
		}
	}
}

func TestValidateTemplateTag(t *testing.T) {
	for _, ok := range []string{"latest", "v1.2", "a", "latest-1", "0_x", strings.Repeat("a", 63)} {
		if err := validateTemplateTag(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	const want = "tag must be 1 to 63 lowercase letters, digits, '.', '_' or '-', starting with a letter or digit"
	for _, bad := range []string{"Stable", "v1+beta", "-x", ".x", strings.Repeat("a", 64), "my tag", "a/b", ""} {
		err := validateTemplateTag(bad)
		if err == nil || err.Error() != want {
			t.Errorf("%q: error = %v", bad, err)
		}
	}
}

func TestPackSelectorTagRule(t *testing.T) {
	if got, err := parsePackSelectors([]string{"pk_1:v1.2", "pk_2@Rev_1"}); err != nil || got[0].Tag != "v1.2" || got[1].Revision != "Rev_1" {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := parsePackSelectors([]string{"pk_1:Stable"}); err == nil || !strings.Contains(err.Error(), "lowercase letters") {
		t.Fatalf("err = %v", err)
	}
}

func TestInvalidTagExitsBeforeAuth(t *testing.T) {
	for _, args := range [][]string{
		{"template", "tag", "set", "base", "Stable", "r1", "--expect-absent"},
		{"template", "tag", "delete", "base", "v1+beta", "--expected-revision", "r1"},
		{"template", "register", "--image", "org/base@sha256:" + manifestDigest[7:], "--tag", "Stable"},
		{"ws", "create", "--template", "base", "--template-tag", "Stable"},
		{"ws", "pack", "set", "ws", "pk_1:Stable"},
	} {
		h := wave3Harness(t)
		code, stdout, stderr := h.run(append(args, "--no-input")...)
		if code != ExitUsage || stdout != "" || !strings.Contains(stderr, "lowercase letters") {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, stdout, stderr)
		}
		code, stdout, stderr = h.run(append(args, "--no-input", "--json")...)
		if code != ExitUsage || stdout != "" || !strings.Contains(stderr, `"hint"`) || !strings.Contains(stderr, "lowercase letters") {
			t.Errorf("%v --json: exit %d, stdout %q, stderr %q", args, code, stdout, stderr)
		}
	}
}

func TestGuidedTagDelete(t *testing.T) {
	const list = "/v1/templates?owner=organization"
	const tpl = `{"id":"base","owner":"organization","default_revision":"r1","tags":{"stable":"r1","beta":"r2"}}`
	h := wave3Harness(t,
		expectedRequest{"GET", list, "", `{"data":[` + tpl + `]}`},
		expectedRequest{"GET", "/v1/templates/base", "", tpl},
		expectedRequest{"GET", list, "", `{"data":[` + tpl + `]}`},
		expectedRequest{"GET", "/v1/templates/base", "", tpl},
		expectedRequest{"DELETE", "/v1/templates/base/tags/beta?expected_revision=r2", "", ""})
	_, stderr := guidedResult(t, h, "\n\n\n", ExitError, "template", "tag", "delete")
	requireText(t, stderr, "→ r2", "Delete tag beta (→ r2) from template base?", "cancelled")
	out, stderr := guidedResult(t, h, "\n\ny\n", ExitOK, "template", "tag", "delete")
	requireText(t, stderr, "Delete tag beta (→ r2) from template base?")
	if out != "Deleted tag beta from template base.\n" {
		t.Fatal(out)
	}
}

func TestGuidedTagDeleteErrors(t *testing.T) {
	const list = "/v1/templates?owner=organization"
	const tpl = `{"id":"base","owner":"organization","default_revision":"r1","tags":{"stable":"r1"}}`
	const bare = `{"id":"base","owner":"organization","default_revision":"r1","tags":{}}`
	for _, tc := range []struct {
		name, message string
		args          []string
		requests      []expectedRequest
	}{
		{"tag_not_found", "template base has no tag nope", []string{"template", "tag", "delete", "base", "nope"},
			[]expectedRequest{{"GET", "/v1/templates/base", "", tpl}}},
		{"no_template_tags", "template base has no tags", []string{"template", "tag", "delete"},
			[]expectedRequest{{"GET", list, "", `{"data":[` + bare + `]}`}, {"GET", "/v1/templates/base", "", bare}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := wave3Harness(t, tc.requests...)
			// --json would make the command non-interactive, so the code is not visible; the
			// message identifies the path and exit 1 separates it from a usage error.
			out, stderr := guidedResult(t, h, "\n", ExitError, tc.args...)
			if out != "" {
				t.Fatal(out)
			}
			requireText(t, stderr, "Error: "+tc.message)
			rejectText(t, stderr, "Usage:")
		})
	}
}

func TestRevisionDeleteNoDeletable(t *testing.T) {
	const tpl = `{"id":"base","owner":"organization","default_revision":"r1","tags":{"stable":"r1","beta":"r2"}}`
	const revs = `{"data":[{"id":"r1","status":"ready","selection_state":"selectable"},{"id":"r2","status":"ready","selection_state":"selectable"},{"id":"r3","status":"deleting","selection_state":"pending"}]}`
	h := wave3Harness(t,
		expectedRequest{"GET", "/v1/templates/base", "", tpl},
		expectedRequest{"GET", "/v1/templates/base/revisions", "", revs})
	out, stderr := guidedResult(t, h, "", ExitError, "template", "revision", "delete", "base")
	requireText(t, stderr, "every revision of base is referenced by a tag", "Move or delete tags first with `kibo template tag delete`.")
	rejectText(t, stderr, "Select a revision")
	if out != "" {
		t.Fatal(out)
	}
}

func TestTemplateAndPackCatalogDetails(t *testing.T) {
	const pack = `{"id":"tools","architecture":"amd64","architectures":["amd64","arm64"],"tags":{"stable":"r1","beta":"r2"}}`
	const rev = `{"id":"r2","pack_id":"tools","architectures":["arm64","amd64"],"selection_state":"selectable","delivery_state":"pending","delivery_reason":"replicating"}`
	h := wave3Harness(t,
		expectedRequest{"GET", "/v1/templates", "", `{"data":[` + templateJSON + `]}`}, expectedRequest{"GET", "/v1/templates/base", "", templateJSON},
		expectedRequest{"GET", "/v1/templates/base/revisions", "", `{"data":[` + revisionJSON + `]}`},
		expectedRequest{"GET", "/v1/packs", "", `{"data":[` + pack + `]}`}, expectedRequest{"GET", "/v1/packs/tools", "", pack},
		expectedRequest{"GET", "/v1/packs/tools/revisions/r2", "", rev})
	requireText(t, expectSuccess(t, h, "tpl", "list"), "organization", "beta=r2, stable=r1")
	requireText(t, expectSuccess(t, h, "tpl", "get", "base"), "Zone:", "z1", "beta=r2, stable=r1")
	requireText(t, expectSuccess(t, h, "tpl", "revision", "list", "base"), "SELECTION STATE", "selected", "DELIVERY REASON", "replicating")
	for _, args := range [][]string{{"pack", "list"}, {"pack", "get", "tools"}} {
		requireText(t, expectSuccess(t, h, args...), "amd64, arm64", "beta=r2, stable=r1")
	}
	requireText(t, expectSuccess(t, h, "pack", "revision", "get", "tools", "r2"), "arm64, amd64", "selectable", "pending", "replicating")
}

func TestWorkspacePackSelectorRequestsAndObservations(t *testing.T) {
	const ws = `{"id":"wks_test","status":"stopped","packs":[{"id":"tools","revision":"r2","tag":"beta"},{"id":"node","revision":"r1","tag":null}],"last_stop":{"cause":"shutdown","durability":"retained","message":"maintenance"},"storage_observations":[{"target":"writable_layer"},{"target":"volume","volume_id":"vol_2"}],"guest_observation":{"condition":"responding","memory_condition":"normal","memory_kill_count":2,"default_account":{"name":"runner","available":true},"process_limits":{"managed_task_limit_hits":3},"tmpfs":[{"path":"/tmp","used_bytes":9,"size_bytes":20}]}}`
	const packs = `["base",{"id":"tools","tag":"beta"},{"id":"node","revision":"r1"}]`
	get := expectedRequest{"GET", wave3Workspace, "", ws}
	h := wave3Harness(t,
		expectedRequest{"POST", "/v1/workspaces", `{"template":{"id":"base","tag":"stable"},"packs":` + packs + `}`, ws},
		expectedRequest{"POST", "/v1/workspaces", `{"template":{"id":"base","revision":"r2"}}`, ws},
		expectedRequest{"PUT", wave3Workspace + "/packs", `{"packs":` + packs + `}`, ws},
		get, expectedRequest{"PUT", wave3Workspace + "/packs", `{"packs":[{"id":"tools","tag":"beta"},{"id":"node","revision":"r1"},{"id":"extra","tag":"stable"}]}`, ws},
		get, expectedRequest{"PUT", wave3Workspace + "/packs", `{"packs":[{"id":"tools","tag":"beta"}]}`, ws},
		expectedRequest{"GET", "/v1/workspaces?guest_condition=unresponsive", "", `{"data":[],"next_page_token":"n"}`},
		expectedRequest{"GET", "/v1/workspaces?guest_condition=unresponsive&page_token=n", "", `{"data":[]}`}, get)
	expectSuccess(t, h, "ws", "create", "-t", "base", "--template-tag", "stable", "--pack", "base", "--pack", "tools:beta", "--pack", "node@r1", "--no-wait", "--json")
	expectSuccess(t, h, "ws", "create", "-t", "base", "--revision", "r2", "--no-wait", "-q")
	expectSuccess(t, h, "ws", "packs", "set", "wks_test", "base", "tools:beta", "node@r1", "--json")
	expectSuccess(t, h, "ws", "pack", "add", "wks_test", "extra:stable", "--json")
	expectSuccess(t, h, "ws", "pack", "remove", "wks_test", "node", "--json")
	expectSuccess(t, h, "ws", "list", "--guest-condition", "unresponsive", "--json")
	requireText(t, expectSuccess(t, h, "ws", "get", "wks_test"), "tools:beta (r2), node@r1", "Last Stop:", "shutdown", "retained", "maintenance", "writable_layer, volume vol_2", "Guest Observation:", "responding", "memory_condition=normal", "memory_kill_count=2", "runner", "managed_task_limit_hits=3", "/tmp (9/20 bytes)")
}

func TestEgressProtocols(t *testing.T) {
	const wg = `"protocol":"wireguard","wireguard":{"endpoint":"wg.example:51820","private_key":"secret-fixture","peer_public_key":"peer","preshared_key":"secret-fixture","addresses":["10.0.0.2","fd00::2"],"mtu":1400},"udp_enabled":true,"icmp_enabled":true`
	const ss = `"protocol":"shadowsocks","shadowsocks":{"address":"ss.example:443","method":"2022-blake3-aes-128-gcm","password":"secret-fixture"},"udp_enabled":true`
	h := wave3Harness(t, expectedRequest{"POST", "/v1/egresses", "{" + wg + "}", wgPublicJSON}, expectedRequest{"GET", "/v1/egresses/egr_wg", "", wgPublicJSON}, expectedRequest{"PUT", "/v1/egresses/egr_wg", "{" + wg + `,"drain_seconds":0}`, wgPublicJSON},
		expectedRequest{"POST", "/v1/egresses", "{" + ss + "}", ssPublicJSON}, expectedRequest{"GET", "/v1/egresses/egr_ss", "", ssPublicJSON}, expectedRequest{"PUT", "/v1/egresses/egr_ss", "{" + ss + `,"drain_seconds":60}`, ssPublicJSON},
		expectedRequest{"GET", "/v1/egresses", "", `{"data":[` + wgPublicJSON + "," + ssPublicJSON + `]}`},
		expectedRequest{"GET", "/v1/egresses/egr_wg", "", wgPublicJSON}, expectedRequest{"GET", "/v1/egresses/egr_ss", "", ssPublicJSON})
	h.env["TEST_SECRET"] = "secret-fixture"
	common := []string{"--protocol", "wireguard", "--peer-public-key", "peer", "--tunnel-address", "10.0.0.2", "--tunnel-address", "fd00::2", "--mtu", "1400", "--icmp-enabled", "--udp-enabled"}
	args := append([]string{"egress", "create", "--private-key-env", "TEST_SECRET", "--preshared-key-env", "TEST_SECRET"}, common...)
	out, stderr := guidedResult(t, h, "wg.example:51820\n\n", ExitOK, args...)
	requireText(t, stderr, "WireGuard endpoint (host:port):", "Name (optional):")
	rejectText(t, out+stderr, "secret-fixture")
	args = append([]string{"egress", "update", "egr_wg", "--private-key", "secret-fixture", "--preshared-key", "secret-fixture", "--endpoint", "wg.example:51820", "--drain-seconds", "0", "--json"}, common...)
	out = expectSuccess(t, h, args...)
	requireText(t, out, `"public_key": "derived"`)
	rejectText(t, out, "secret-fixture", "private_key", "preshared_key")
	common = []string{"--protocol", "shadowsocks", "--method", "2022-blake3-aes-128-gcm", "--udp-enabled"}
	args = append([]string{"egress", "create", "--password-env", "TEST_SECRET"}, common...)
	out, stderr = guidedResult(t, h, "ss.example:443\n\n", ExitOK, args...)
	requireText(t, stderr, "Shadowsocks address (host:port):")
	rejectText(t, out+stderr, "secret-fixture")
	args = append([]string{"egress", "update", "egr_ss", "--password", "secret-fixture", "--address", "ss.example:443", "--drain-seconds", "60", "-q"}, common...)
	if out = expectSuccess(t, h, args...); out != "egr_ss\n" {
		t.Fatal(out)
	}
	out = expectSuccess(t, h, "egress", "list")
	requireText(t, out, "PROTOCOL", "wireguard", "wg.example:51820", "shadowsocks", "ss.example:443", "derived", "fd00::2")
	rejectText(t, out, "secret-fixture")
	out = expectSuccess(t, h, "egress", "get", "egr_wg")
	requireText(t, out, "Public Key:", "Peer Public Key:", "Addresses:", "MTU:", "1400", "UDP Enabled:", "ICMP Enabled:")
	rejectText(t, out, "secret-fixture")
	out = expectSuccess(t, h, "egress", "get", "egr_ss")
	requireText(t, out, "Method:", "2022-blake3-aes-128-gcm", "UDP Enabled:")
	rejectText(t, out, "secret-fixture")
}

func TestWireGuardMTU(t *testing.T) {
	const body = `{"protocol":"wireguard","wireguard":{"endpoint":"wg.example:51820","private_key":"test","peer_public_key":"peer","addresses":["10.0.0.2"]},"udp_enabled":false}`
	h := wave3Harness(t, expectedRequest{"POST", "/v1/egresses", body, wgPublicJSON})
	args := []string{"egress", "create", "--no-input", "--json", "--protocol", "wireguard", "--endpoint", "wg.example:51820", "--private-key", "test", "--peer-public-key", "peer", "--tunnel-address", "10.0.0.2", "--mtu"}
	_, stderr := guidedResult(t, h, "", ExitUsage, append(args, "1279")...)
	requireText(t, stderr, "--mtu")
	expectSuccess(t, h, append(args, "0")...)
}

func TestParityUsageBeforeAuth(t *testing.T) {
	for _, command := range []string{
		"registry credential", "registry credential tools:v1", "registry credential tools@sha256:abc", "registry credential tools --zone=", "registry credential tools --lifetime 0", "registry credential tools --lifetime 59s", "registry credential tools --lifetime 61m", "registry credential tools --lifetime=", "registry credential tools --lifetime soon",
		"template register --image org/base", "template register --image org/base@sha256:no", "template register --image " + testImage + " --repository org/base", "template register --image " + testImage + " --digest " + manifestDigest, "template revision register base --image " + testImage + " --repository org/base", "template revision register base --image host.example/@sha256:abc",
		"template get", "template revision list", "template revision get", "template revision get base", "pack revision get", "pack revision get tools", "template register", "template register --display-name Base", "template register --display-name Base --description Test",
		"template register --display-name Base --description Test --repository org/base", "template register --display-name Base --description Test --repository org/base --digest sha256:no",
		"template revision register base", "template revision register base --repository org/base", "template revision register --repository org/base --digest " + manifestDigest,
		"template delete", "template revision delete base", "template tag set base stable r1", "template tag set base stable r1 --expected-revision r2 --expect-absent",
		"template tag set base stable r1 --expect-absent=false", "template tag set base stable --expect-absent", "template tag delete base stable", "template tag delete --expected-revision r1",
		"template register --idempotency-key=", "pack revision get base --revision r1", "ws create -t base --template-tag=", "ws create -t base --template-tag x --revision r1", "ws create -t base@r1 --template-tag x", "ws create -t base --revision r1 --template-tag x",
		"ws create -t base --pack :beta", "ws create -t base --pack node@", "ws create -t base --pack node:beta --pack node@r1", "ws packs set wks_test a b c d e", "ws packs set wks_test node:beta@r1", "ws pack add wks_test node:", "ws list --guest-condition unknown",
		"egress create --protocol other", "egress create --icmp-enabled=false", "egress create --protocol shadowsocks --icmp-enabled", "egress create --protocol shadowsocks --method unknown",
		"egress create --protocol shadowsocks --password x", "egress create --protocol shadowsocks --method 2022-blake3-aes-128-gcm", "egress create --protocol shadowsocks --method 2022-blake3-aes-128-gcm --password-env MISSING",
		"egress update egr_test --protocol wireguard --drain-seconds 1", "egress create --protocol wireguard --private-key x --private-key-env KEY", "egress create --protocol wireguard --preshared-key x --preshared-key-env KEY",
		"egress create --protocol wireguard --mtu 1279", "egress create --protocol wireguard --mtu 1421", "egress create --protocol wireguard --private-key-env MISSING", "egress create --protocol wireguard --private-key x",
		"egress create --protocol wireguard --private-key x --peer-public-key y", "egress create --protocol wireguard --private-key x --peer-public-key y --tunnel-address 10.0.0.2/32",
		"egress create --protocol wireguard --private-key x --peer-public-key y --tunnel-address 10.0.0.2 --tunnel-address 10.0.0.3",
		"egress create --protocol wireguard --private-key x --peer-public-key y --tunnel-address 10.0.0.2 --endpoint invalid",
		"egress create --wireguard-config /nonexistent", "egress update egr_test --wireguard-config /nonexistent", "egress create --shadowsocks-uri ss://bad", "egress update egr_test --shadowsocks-uri ss://bad",
		"egress create --tls=false --server-name x", "egress update egr_test --tls=false --server-name x", "egress create", "egress create --username bob",
	} {
		t.Run(command, func(t *testing.T) {
			h := wave3Harness(t)
			for _, key := range []string{"", "kb_wave3_cli"} {
				h.env["KIBOTOS_API_KEY"] = key
				stdout, stderr := guidedResult(t, h, "", ExitUsage, append([]string{"--no-input", "--json"}, strings.Fields(command)...)...)
				var envelope jsonErrorEnvelope
				if stdout != "" || json.Unmarshal([]byte(stderr), &envelope) != nil || envelope.Error.Hint == "" || envelope.Error.Code != "invalid_usage" {
					t.Fatalf("stdout=%q stderr=%q", stdout, stderr)
				}
			}
		})
	}
}

func TestParityErrorHints(t *testing.T) {
	for _, tc := range []struct {
		status     int
		code, hint string
	}{
		{507, "storage_full", "Free disk space inside the workspace or resize its root disk or attached volume."},
		{501, "capability_unavailable", "This capability is not enabled in the target zone; check zone support or choose another zone."},
		{409, "template_unavailable", "The template or revision is unavailable in this zone; check available templates with `kibo template list`."},
		{409, "pack_unavailable", "A selected Pack is unavailable in this zone; check available Packs with `kibo pack list`."},
	} {
		code, e := classifyError(&kibotos.APIError{Status: tc.status, Code: tc.code, RequestID: "req_example"}, hintContext{})
		if code != ExitError || e.Hint != tc.hint || e.RequestID != "req_example" || e.Status != tc.status {
			t.Errorf("%s: %+v", tc.code, e)
		}
	}
}

func TestGuidedRevisionGet(t *testing.T) {
	const tpl = `{"id":"base","owner":"organization","display_name":"Base","default_revision":"r1","tags":{"stable":"r1","latest":"r1","beta":"r2"}}`
	const revs = `{"data":[{"id":"r2","template_id":"base","status":"building","selection_state":"pending"},{"id":"r1","template_id":"base","status":"ready","selection_state":"selectable"}]}`
	const rev = `{"id":"r1","template_id":"base","status":"ready","selection_state":"selectable"}`
	h := wave3Harness(t,
		expectedRequest{"GET", "/v1/templates", "", `{"data":[` + tpl + `]}`},
		expectedRequest{"GET", "/v1/templates/base/revisions", "", revs},
		expectedRequest{"GET", "/v1/templates/base/revisions/r1", "", rev},
		expectedRequest{"GET", "/v1/templates/base", "", tpl},
		expectedRequest{"GET", "/v1/templates/base/revisions", "", revs},
		expectedRequest{"GET", "/v1/templates/base/revisions/r1", "", rev},
		expectedRequest{"GET", "/v1/packs", "", `{"data":[{"id":"tools","default_revision":"r1"}]}`},
		expectedRequest{"GET", "/v1/packs/tools/revisions/r1", "", `{"id":"r1","pack_id":"tools"}`},
		expectedRequest{"GET", "/v1/packs/tools", "", `{"id":"tools","default_revision":"r1"}`},
		expectedRequest{"GET", "/v1/packs/tools/revisions/r1", "", `{"id":"r1","pack_id":"tools"}`})
	_, stderr := guidedResult(t, h, "\n\n", ExitOK, "template", "revision", "get")
	requireText(t, stderr, "Select a revision of base:", "ready · selectable · default · tags: latest, stable", "building · pending · tags: beta")
	_, stderr = guidedResult(t, h, "\n", ExitOK, "template", "revision", "get", "base")
	requireText(t, stderr, "Select a revision of base:")
	_, stderr = guidedResult(t, h, "\n\n", ExitOK, "pack", "revision", "get")
	requireText(t, stderr, "Select a Pack:", "Revision [r1]:")
	_, stderr = guidedResult(t, h, "\n", ExitOK, "pack", "revision", "get", "tools")
	requireText(t, stderr, "Revision [r1]:")

	for _, tc := range []struct {
		hint string
		args []string
	}{
		{"Pass a template ID and revision ID, for example `kibo template revision get tpl_123 r2`.", []string{"template", "revision", "get"}},
		{"Pass a Pack ID and revision ID, for example `kibo pack revision get pack_123 r2`.", []string{"pack", "revision", "get", "tools"}},
		{"Pass a template ID, for example `kibo template revision list tpl_123`.", []string{"template", "revision", "list"}},
	} {
		stdout, stderr := guidedResult(t, wave3Harness(t), "", ExitUsage, append([]string{"--no-input"}, tc.args...)...)
		requireText(t, stderr, tc.hint)
		if stdout != "" {
			t.Fatal(stdout)
		}
	}
}

func TestGuidedRevisionDeleteAvoidsDefault(t *testing.T) {
	const list = "/v1/templates?owner=organization"
	const tpl = `{"id":"base","owner":"organization","default_revision":"r1","tags":{}}`
	const revs = `{"data":[{"id":"r1","template_id":"base","status":"ready","selection_state":"selectable"},{"id":"r2","template_id":"base","status":"ready","selection_state":"selectable"}]}`
	prefix := []expectedRequest{
		{"GET", list, "", `{"data":[` + tpl + `]}`},
		{"GET", "/v1/templates/base", "", tpl},
		{"GET", "/v1/templates/base/revisions", "", revs},
	}
	// Enter at the picker lands on r2, not the default r1; Enter at the
	// confirm defaults to No and sends no DELETE.
	h := wave3Harness(t, prefix...)
	_, stderr := guidedResult(t, h, "\n\n\n", ExitError, "template", "revision", "delete")
	requireText(t, stderr, "Select a revision of base:", "ready · selectable · default", "Delete revision base/r2?", "[y/N]", "cancelled")
	h = wave3Harness(t, append(prefix, expectedRequest{"DELETE", "/v1/templates/base/revisions/r2", "", ""})...)
	out, _ := guidedResult(t, h, "\n\ny\n", ExitOK, "template", "revision", "delete")
	if out != "Deleted revision r2 of template base.\n" {
		t.Fatal(out)
	}
}

func TestResolverProtocolInference(t *testing.T) {
	const udp = `{"id":"rsv_test","zone":"global-1","protocol":"udp","udp":{"address":"10.0.0.53"}}`
	const tls = `{"id":"rsv_tls","zone":"global-1","protocol":"tls","tls":{"address":"dns.example:853"}}`
	const doh = `{"id":"rsv_doh","zone":"global-1","protocol":"https","https":{"url":"https://dns.example/dns-query"}}`
	for _, tc := range []struct {
		name     string
		args     []string
		requests []expectedRequest
	}{
		{"https from URL", []string{"resolver", "create", "--upstream", "https://dns.example/dns-query"},
			[]expectedRequest{{"POST", "/v1/resolvers", `{"protocol":"https","https":{"url":"https://dns.example/dns-query"}}`, doh}}},
		{"udp from host", []string{"resolver", "create", "--upstream", "10.0.0.53"},
			[]expectedRequest{{"POST", "/v1/resolvers", `{"protocol":"udp","udp":{"address":"10.0.0.53"}}`, udp}}},
		{"udp from host and port", []string{"resolver", "create", "--upstream", "dns.example:5353"},
			[]expectedRequest{{"POST", "/v1/resolvers", `{"protocol":"udp","udp":{"address":"dns.example:5353"}}`, udp}}},
		{"tls explicit", []string{"resolver", "create", "--upstream", "dns.example:853", "--protocol", "tls"},
			[]expectedRequest{{"POST", "/v1/resolvers", `{"protocol":"tls","tls":{"address":"dns.example:853"}}`, tls}}},
		{"tcp explicit", []string{"resolver", "create", "--upstream", "dns.example", "--protocol", "tcp"},
			[]expectedRequest{{"POST", "/v1/resolvers", `{"protocol":"tcp","tcp":{"address":"dns.example"}}`, udp}}},
		{"update keeps tls", []string{"resolver", "update", "rsv_tls", "--upstream", "new.example"},
			[]expectedRequest{{"GET", "/v1/resolvers/rsv_tls", "", tls}, {"PUT", "/v1/resolvers/rsv_tls", `{"protocol":"tls","tls":{"address":"new.example"}}`, tls}}},
		{"update udp to https", []string{"resolver", "update", "rsv_test", "--upstream", "https://dns.example/dns-query"},
			[]expectedRequest{{"GET", "/v1/resolvers/rsv_test", "", udp}, {"PUT", "/v1/resolvers/rsv_test", `{"protocol":"https","https":{"url":"https://dns.example/dns-query"}}`, doh}}},
		{"update https to host", []string{"resolver", "update", "rsv_doh", "--upstream", "10.0.0.53"},
			[]expectedRequest{{"GET", "/v1/resolvers/rsv_doh", "", doh}, {"PUT", "/v1/resolvers/rsv_doh", `{"protocol":"udp","udp":{"address":"10.0.0.53"}}`, udp}}},
		{"update protocol keeps address", []string{"resolver", "update", "rsv_test", "--protocol", "tcp"},
			[]expectedRequest{{"GET", "/v1/resolvers/rsv_test", "", udp}, {"PUT", "/v1/resolvers/rsv_test", `{"protocol":"tcp","tcp":{"address":"10.0.0.53"}}`, udp}}},
		{"update both replaces", []string{"resolver", "update", "rsv_tls", "--upstream", "10.0.0.53", "--protocol", "udp"},
			[]expectedRequest{{"PUT", "/v1/resolvers/rsv_tls", `{"protocol":"udp","udp":{"address":"10.0.0.53"}}`, udp}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := wave3Harness(t, tc.requests...)
			expectSuccess(t, h, append([]string{"--no-input", "--json"}, tc.args...)...)
		})
	}

	for _, tc := range []struct {
		name string
		args []string
		msg  string
	}{
		{"URL with tls", []string{"resolver", "create", "--upstream", "https://dns.example/q", "--protocol", "tls"}, "--protocol tls needs a host or host:port upstream, not a URL"},
		{"URL with udp", []string{"resolver", "create", "--upstream", "https://dns.example/q", "--protocol", "udp"}, "--protocol udp needs a host or host:port upstream, not a URL"},
		{"host with https", []string{"resolver", "create", "--upstream", "dns.example", "--protocol", "https"}, "--protocol https needs an https:// URL"},
		{"http URL", []string{"resolver", "create", "--upstream", "http://dns.example"}, "enter an IP address, host, host:port, or https:// URL"},
		{"other scheme", []string{"resolver", "create", "--upstream", "ftp://dns.example"}, "enter an IP address, host, host:port, or https:// URL"},
		{"empty upstream", []string{"resolver", "create", "--upstream", ""}, "enter an IP address, host, host:port, or https:// URL"},
		{"bad port", []string{"resolver", "create", "--upstream", "dns.example:70000"}, "enter an IP address, host, host:port, or https:// URL"},
		{"removed address flag", []string{"resolver", "create", "--address", "dns.example"}, "unknown flag"},
		{"removed url flag", []string{"resolver", "create", "--url", "https://dns.example"}, "unknown flag"},
		{"update empty upstream", []string{"resolver", "update", "rsv_test", "--upstream", ""}, "enter an IP address, host, host:port, or https:// URL"},
		{"update both conflict", []string{"resolver", "update", "rsv_test", "--upstream", "dns.example", "--protocol", "https"}, "--protocol https needs an https:// URL"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := wave3Harness(t)
			h.env["KIBOTOS_API_KEY"] = ""
			stdout, stderr := guidedResult(t, h, "", ExitUsage, append([]string{"--no-input"}, tc.args...)...)
			if stdout != "" {
				t.Errorf("stdout = %q", stdout)
			}
			requireText(t, stderr, tc.msg)
		})
	}

	t.Run("missing upstream", func(t *testing.T) {
		h := wave3Harness(t)
		h.env["KIBOTOS_API_KEY"] = ""
		_, stderr := guidedResult(t, h, "", ExitUsage, "--no-input", "resolver", "create", "--protocol", "tls")
		requireText(t, stderr, "--upstream is required", "Pass --upstream <host[:port]> for udp (add --protocol tcp or tls), or --upstream <https://endpoint> for DNS-over-HTTPS.")
	})
	t.Run("update protocol incompatible with current URL", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", "/v1/resolvers/rsv_doh", "", doh})
		_, stderr := guidedResult(t, h, "", ExitUsage, "--no-input", "resolver", "update", "rsv_doh", "--protocol", "tls")
		requireText(t, stderr, "--protocol tls needs a host or host:port upstream, not a URL")
	})
	t.Run("prompt rejects invalid then accepts", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"POST", "/v1/resolvers", `{"protocol":"udp","udp":{"address":"10.0.0.53"}}`, udp})
		_, stderr := guidedResult(t, h, "http://x\n10.0.0.53\n\n", ExitOK, "resolver", "create")
		requireText(t, stderr, "enter an IP address, host, host:port, or https:// URL")
	})
}

func TestParseResolverUpstreamAndValidateDNSAddress(t *testing.T) {
	for _, ok := range []string{"10.0.0.53", "10.0.0.53:53", "dns.example", "dns.example:853", "2001:db8::1", "[2001:db8::1]:53", "[2001:db8::1]", "localhost", "dns-1.example.com:65535"} {
		if err := validateDNSAddress(ok); err != nil {
			t.Errorf("validateDNSAddress(%q) = %v", ok, err)
		}
	}
	for _, bad := range []string{"", " ", "dns.example:0", "dns.example:65536", "dns.example:", "2001:db8::zz", "[2001:db8::1", "[dns.example]:53", "dns example", "dns.example/path", "-bad.example", "https://dns.example"} {
		if err := validateDNSAddress(bad); err == nil {
			t.Errorf("validateDNSAddress(%q) accepted", bad)
		}
	}
	got, err := parseResolverUpstream("https://dns.example/dns-query", "")
	if err != nil || got.Protocol != kibotos.ResolverProtocolHTTPS || got.HTTPS == nil || got.HTTPS.URL != "https://dns.example/dns-query" {
		t.Errorf("https: %+v %v", got, err)
	}
	if _, err := parseResolverUpstream("https://user@dns.example", ""); err == nil {
		t.Error("userinfo accepted")
	}
}

func TestNetworkRenameAndDeleteOutput(t *testing.T) {
	const egress = `{"id":"egr_test","name":"proxy","zone":"global-1","protocol":"socks5","socks5":{"address":"proxy:1080"}}`
	const resolver = `{"id":"rsv_test","name":"internal","zone":"global-1","protocol":"udp","udp":{"address":"10.0.0.53"}}`
	h := wave3Harness(t, expectedRequest{"GET", "/v1/resolvers/rsv_test", "", resolver})
	stdout, stderr := guidedResult(t, h, "\n", ExitOK, "resolver", "update", "rsv_test")
	if stdout != "" {
		t.Errorf("stdout = %q", stdout)
	}
	requireText(t, stderr, "No changes to resolver internal (rsv_test).")

	h = wave3Harness(t, expectedRequest{"GET", "/v1/egresses", "", `{"data":[` + egress + `]}`}, expectedRequest{"DELETE", "/v1/egresses/egr_test", "", ""})
	stdout, _ = guidedResult(t, h, "\ny\n", ExitOK, "egress", "delete")
	if stdout != "Deleted egress proxy (egr_test).\n" {
		t.Errorf("delete stdout = %q", stdout)
	}
	h = wave3Harness(t, expectedRequest{"GET", "/v1/resolvers", "", `{"data":[` + resolver + `]}`}, expectedRequest{"DELETE", "/v1/resolvers/rsv_test", "", ""})
	stdout, _ = guidedResult(t, h, "\ny\n", ExitOK, "resolver", "delete")
	if stdout != "Deleted resolver internal (rsv_test).\n" {
		t.Errorf("delete stdout = %q", stdout)
	}
	h = wave3Harness(t, expectedRequest{"DELETE", "/v1/resolvers/rsv_test", "", ""})
	if out := expectSuccess(t, h, "resolver", "delete", "rsv_test", "--yes", "-q"); out != "rsv_test\n" {
		t.Errorf("quiet delete stdout = %q", out)
	}
	h = wave3Harness(t, expectedRequest{"DELETE", "/v1/resolvers/rsv_test", "", ""})
	if out := expectSuccess(t, h, "resolver", "delete", "rsv_test", "--yes", "--json"); !strings.Contains(out, `"deleted": true`) {
		t.Errorf("json delete stdout = %q", out)
	}
}

func TestPickerWarnsUnavailableZones(t *testing.T) {
	const down = `"unavailable_zones":["z2","z3"]`
	const tpl = `{"id":"base","owner":"organization","display_name":"Base","default_revision":"r1","tags":{"stable":"r1"}}`
	const revs = `{"data":[{"id":"r1","template_id":"base","status":"ready","selection_state":"selectable"}]}`
	for _, tc := range []struct {
		name, input, warn, prompt string
		reqs                      []expectedRequest
		status                    int
		args                      []string
	}{
		{"egress", "\n", "Some zones did not respond, so their egresses are not listed: z2, z3", "Select an egress:",
			[]expectedRequest{{"GET", "/v1/egresses", "", `{"data":[{"id":"egr_1","name":"a","zone":"z1"}],` + down + `}`}, {"GET", "/v1/egresses/egr_1", "", `{"id":"egr_1","name":"a","zone":"z1"}`}},
			ExitOK, []string{"egress", "get"}},
		{"resolver empty", "", "Some zones did not respond, so their resolvers are not listed: z2, z3", "",
			[]expectedRequest{{"GET", "/v1/resolvers", "", `{"data":[],` + down + `}`}},
			ExitError, []string{"resolver", "get"}},
		{"templates", "\n\n", "Some zones did not respond, so their templates are not listed: z2, z3", "Select a template:",
			[]expectedRequest{{"GET", "/v1/templates", "", `{"data":[` + tpl + `],` + down + `}`}, {"GET", "/v1/templates/base/revisions", "", revs}, {"GET", "/v1/templates/base/revisions/r1", "", `{"id":"r1","template_id":"base"}`}},
			ExitOK, []string{"template", "revision", "get"}},
		{"template write target", "\ntest\n\n", "Some zones did not respond, so their templates are not listed: z2, z3", "Select an organization template:",
			[]expectedRequest{{"GET", "/v1/templates?owner=organization", "", `{"data":[` + tpl + `],` + down + `}`}, {"GET", "/v1/templates/base", "", tpl}, {"GET", "/v1/templates/base/revisions", "", revs}, {"PUT", "/v1/templates/base/tags/test", `{"expect_absent":true,"revision":"r1"}`, `{"tag":"test","revision":"r1"}`}},
			ExitOK, []string{"template", "tag", "set"}},
		{"Packs", "\n\n", "Some zones did not respond, so their Packs are not listed: z2, z3", "Select a Pack:",
			[]expectedRequest{{"GET", "/v1/packs", "", `{"data":[{"id":"tools","default_revision":"r1"}],` + down + `}`}, {"GET", "/v1/packs/tools/revisions/r1", "", `{"id":"r1","pack_id":"tools"}`}},
			ExitOK, []string{"pack", "revision", "get"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := wave3Harness(t, tc.reqs...)
			_, stderr := guidedResult(t, h, tc.input, tc.status, tc.args...)
			requireText(t, stderr, tc.warn+"\n")
			if tc.prompt != "" && strings.Index(stderr, tc.warn) > strings.Index(stderr, tc.prompt) {
				t.Errorf("warning after picker prompt: %q", stderr)
			}
		})
	}
	t.Run("explicit ref", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", "/v1/packs/tools", "", `{"id":"tools","default_revision":"r1"}`}, expectedRequest{"GET", "/v1/packs/tools/revisions/r1", "", `{"id":"r1","pack_id":"tools"}`})
		_, stderr := guidedResult(t, h, "\n", ExitOK, "pack", "revision", "get", "tools")
		rejectText(t, stderr, "did not respond")
	})
}
