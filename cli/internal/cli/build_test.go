package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
)

const (
	buildsURI = "/v1/builds"
	buildURI  = buildsURI + "/bld_1"
	buildEnd  = buildURI + "/wait?status=succeeded&status=failed&status=canceled&timeout=60"
)

// buildJSON is a build with some more fields.
func buildJSON(status, more string) string {
	return `{"id":"bld_1","kind":"template","zone":"z1","status":"` + status + `","tags":[],"source":{"type":"image","image":"python:3.12"},"created_at":"2026-01-02T03:04:05Z"` + more + `}`
}

// buildStarted starts the build without secrets.
var buildStarted = expectedRequest{"POST", buildURI + "/start", "{}", buildJSON("building", "")}

func logJSON(data string, complete bool) string {
	raw, _ := json.Marshal(map[string]any{"data": data, "offset": 0, "next_offset": len(data), "complete": complete})
	return string(raw)
}

// buildDir returns a directory with files, each with its name as content.
func buildDir(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range names {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestBuildImage(t *testing.T) {
	const create = `{"kind":"template","display_name":"python","description":"python","source":{"type":"image","image":"docker.io/library/python:3.12"},"tags":["stable"],"add_user":true,"builder_resources":{"memory_mib":4096}}`
	const start = `{"registry_logins":[{"registry":"docker.io","username":"me","password":"hunter22"}]}`
	const result = `,"result":{"id":"tpl_1","revision":"r1","base_images":[]}`
	args := []string{"template", "build", "--image", "docker.io/library/python:3.12", "--display-name", "python", "--tag", "stable", "--add-user",
		"--builder-memory", "4Gi", "--registry-login", "registry=docker.io,username=me,env=HUB_TOKEN"}
	created := expectedRequest{"POST", buildsURI, create, buildJSON("preparing", "")}
	started := expectedRequest{"POST", buildURI + "/start", start, buildJSON("building", "")}
	log := expectedRequest{"GET", buildURI + "/logs?timeout=60", "", logJSON("STEP 1/1\n", true)}
	get := expectedRequest{"GET", buildURI, "", buildJSON("succeeded", result)}

	h := wave3Harness(t, created, started, log, get)
	h.env["HUB_TOKEN"] = "hunter22"
	code, stdout, stderr := h.run(append(args, "--no-input", "--json")...)
	var build kibotos.Build
	if err := json.Unmarshal([]byte(stdout), &build); code != ExitOK || err != nil || build.Result == nil || build.Result.ID != "tpl_1" {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	requireText(t, stderr, "STEP 1/1")
	rejectText(t, stdout+stderr, "hunter22")

	h = wave3Harness(t, created, started, expectedRequest{"GET", buildEnd, "", buildJSON("succeeded", result)})
	h.env["HUB_TOKEN"] = "hunter22"
	if code, stdout, stderr = h.run(append(args, "-q")...); code != ExitOK || stdout != "tpl_1\n" || stderr != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}

	h = wave3Harness(t, created, started)
	h.env["HUB_TOKEN"] = "hunter22"
	if code, stdout, stderr = h.run(append(args, "-q", "--no-wait")...); code != ExitOK || stdout != "bld_1\n" || stderr != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestBuildAsksForNames(t *testing.T) {
	h := wave3Harness(t,
		expectedRequest{"POST", buildsURI, `{"kind":"pack","display_name":"Tools","description":"Tools","source":{"type":"image","image":"acme/tools:2"}}`, buildJSON("preparing", "")},
		buildStarted,
		expectedRequest{"GET", buildURI + "/logs?timeout=60", "", logJSON("", true)},
		expectedRequest{"GET", buildURI, "", buildJSON("succeeded", `,"result":{"id":"pck_1","revision":"r1","base_images":[]}`)})
	stdout, stderr := guidedResult(t, h, "Tools\n\n", ExitOK, "pack", "build", "--image", "acme/tools:2")
	requireText(t, stderr, "Display name", "[tools]", "Description", "kibo ws create --pack pck_1")
	requireText(t, stdout, "Pack:", "pck_1", "Revision:", "r1", "Build:", "bld_1")
}

// TestBuildWithoutReadScope uses a key that may build but not read.
func TestBuildWithoutReadScope(t *testing.T) {
	h := newTestHarness(t, &http.Client{Transport: cliRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		if r.Method == http.MethodPost {
			_, _ = w.WriteString(strings.Replace(buildJSON("building", ""), `"template"`, `"pack"`, 1))
		} else {
			writeAPIError(w, http.StatusForbidden, "permission_denied", "The key lacks a scope.", false)
		}
		return w.Result(), nil
	})})
	h.env["KIBOTOS_API_KEY"] = "kb_test"
	code, _, stderr := h.run("pack", "build", "--image", "acme/tools:2", "--display-name", "x", "--no-input")
	if code != ExitError {
		t.Errorf("exit %d", code)
	}
	requireText(t, stderr, "Hint: Build bld_1 continues in Kibotos", "packs:read")
}

func TestRevisionBuild(t *testing.T) {
	h := wave3Harness(t,
		expectedRequest{"POST", buildsURI, `{"kind":"template","revision_of":"tpl_1","source":{"type":"image","image":"python:3.13"}}`, buildJSON("preparing", "")},
		buildStarted,
		expectedRequest{"GET", buildEnd, "", buildJSON("succeeded", `,"result":{"id":"tpl_1","revision":"r2","base_images":[]}`)})
	if code, stdout, stderr := h.run("template", "revision", "build", "tpl_1", "--image", "python:3.13", "-q"); code != ExitOK || stdout != "r2\n" {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestBuildFailureHints(t *testing.T) {
	const logs = "kibo build logs bld_1"
	for code, hint := range map[string]string{
		"source_invalid": ".dockerignore", "start_timeout": "Run the command again", "build_failed": logs, "build_timeout": "--builder-vcpus",
		"image_invalid": "--add-user", "registration_rejected": logs, "quota_exceeded": "limits of the organization",
		"capacity_unavailable": "--zone", "platform_error": "few minutes", "something_new": logs,
	} {
		t.Run(code, func(t *testing.T) {
			h := wave3Harness(t,
				expectedRequest{"POST", buildsURI, "", buildJSON("preparing", "")},
				buildStarted,
				expectedRequest{"GET", buildURI + "/logs?timeout=60", "", logJSON("last line\n", true)},
				expectedRequest{"GET", buildURI, "", buildJSON("failed", `,"failure":{"code":"`+code+`","message":"It broke.","retryable":false}`)})
			status, stdout, stderr := h.run("template", "build", "--image", "python:3.12", "--display-name", "x", "--json")
			var envelope jsonErrorEnvelope
			_, problem, _ := strings.Cut(stderr, "last line\n")
			if err := json.Unmarshal([]byte(problem), &envelope); err != nil || status != ExitError || stdout != "" {
				t.Fatalf("exit %d, stdout %q, stderr %q", status, stdout, stderr)
			}
			got := envelope.Error
			if got.Code != code || got.Message != "It broke." || got.Resource == nil || got.Resource.ID != "bld_1" || !strings.Contains(got.Hint, hint) {
				t.Errorf("error %+v", got)
			}
		})
	}
}

// TestImageHints checks what is said about an image that the platform refuses
// without a reason, about one that is no Pack, and about one that is in use.
func TestImageHints(t *testing.T) {
	const template, pack = "Set USER in the image, or pass --user.", "app.kibotos.pack.schema=v1"
	for args, want := range map[string]string{
		"template register --image " + testImage:               template,
		"template revision register base --image " + testImage: template,
		"pack register --image " + testImage:                   pack,
		"pack revision register tools --image " + testImage:    pack,
	} {
		h := newTestHarness(t, &http.Client{Transport: cliRoundTripFunc(func(*http.Request) (*http.Response, error) {
			w := httptest.NewRecorder()
			writeAPIError(w, http.StatusBadRequest, "invalid_request", "Check the Kibotos request parameters and body.", false)
			return w.Result(), nil
		})})
		h.env["KIBOTOS_API_KEY"] = "kb_test"
		code, _, stderr := h.run(append(strings.Fields(args), "--no-input")...)
		if code != ExitError {
			t.Errorf("%s: exit %d", args, code)
		}
		requireText(t, stderr, "Hint: Check that the image exists in the managed registry of the zone", want)
	}

	// A revision that is in use has another code for a template than for a Pack.
	for code, args := range map[string]string{"resource_in_use": "template revision delete base r1 --yes", "invalid_state": "pack revision delete tools r1 --yes"} {
		h := newTestHarness(t, &http.Client{Transport: cliRoundTripFunc(func(*http.Request) (*http.Response, error) {
			w := httptest.NewRecorder()
			writeAPIError(w, http.StatusConflict, code, "Still in use.", false)
			return w.Result(), nil
		})})
		h.env["KIBOTOS_API_KEY"] = "kb_test"
		_, _, stderr := h.run(append(strings.Fields(args), "--no-input")...)
		kind, _, _ := strings.Cut(args, " ")
		requireText(t, stderr, "Hint: Move or delete the tags that point to it with `kibo "+kind+" tag set`")
	}

	h := wave3Harness(t,
		expectedRequest{"POST", buildsURI, "", strings.Replace(buildJSON("preparing", ""), "template", "pack", 1)},
		buildStarted,
		expectedRequest{"GET", buildURI + "/logs?timeout=60", "", logJSON("", true)},
		expectedRequest{"GET", buildURI, "", strings.Replace(buildJSON("failed", `,"failure":{"code":"image_invalid","message":"No Pack.","retryable":false}`), "template", "pack", 1)})
	_, _, stderr := h.run("pack", "build", "--image", "python:3.12", "--display-name", "x")
	requireText(t, stderr, pack)
}

func TestBuildCommands(t *testing.T) {
	h := wave3Harness(t,
		expectedRequest{"GET", buildsURI + "?kind=template&status=failed&zone=z1", "", `{"data":[` + buildJSON("failed", `,"display_name":"App"`) + `],"next_page_token":null,"unavailable_zones":["z2"]}`},
		expectedRequest{"GET", buildURI, "", buildJSON("failed", `,"failure":{"code":"build_failed","message":"It broke.","retryable":false}`)},
		expectedRequest{"GET", buildURI + "/logs", "", logJSON("one\n", false)},
		expectedRequest{"GET", buildURI + "/logs?offset=4", "", `{"data":"","offset":4,"next_offset":4,"complete":false}`},
		expectedRequest{"POST", buildURI + "/cancel", "", buildJSON("canceled", "")})
	stdout, stderr := guidedResult(t, h, "", ExitOK, "build", "list", "--kind", "template", "--status", "failed", "--zone", "z1")
	requireText(t, stdout, "bld_1", "App", "failed", "z1")
	requireText(t, stderr, "their builds are not listed: z2")
	requireText(t, expectSuccess(t, h, "builds", "get", "bld_1"), "It broke. (build_failed)", "python:3.12")
	stdout, stderr = guidedResult(t, h, "", ExitOK, "build", "logs", "bld_1")
	if stdout != "one\n" {
		t.Fatalf("stdout %q, stderr %q", stdout, stderr)
	}
	requireText(t, stderr, "kibo build logs -f bld_1")
	if got := expectSuccess(t, h, "build", "cancel", "bld_1", "-q"); got != "bld_1\n" {
		t.Fatal(got)
	}

	list := `{"data":[` + buildJSON("building", `,"display_name":"App"`) + `,` + strings.ReplaceAll(buildJSON("succeeded", ""), "bld_1", "bld_2") + `],"next_page_token":null}`
	h = wave3Harness(t, expectedRequest{"GET", buildsURI, "", list}, expectedRequest{"POST", buildURI + "/cancel", "", buildJSON("canceled", "")})
	_, stderr = guidedResult(t, h, "\n", ExitOK, "build", "cancel")
	requireText(t, stderr, "bld_1", "App")
	rejectText(t, stderr, "bld_2")
}

// TestBuildUsageBeforeAuth checks that a mistake is reported without a request
// and that a secret on the command line is not repeated.
func TestBuildUsageBeforeAuth(t *testing.T) {
	dir := buildDir(t, "Containerfile", "empty/x")
	if err := os.WriteFile(filepath.Join(dir, "short"), []byte("s3c"), 0o600); err != nil {
		t.Fatal(err)
	}
	tar := filepath.Join(dir, "Containerfile")
	for _, tc := range []struct{ args, message string }{
		{"template build DIR/missing", "does not exist"},
		{"template build DIR/empty", "no Containerfile or Dockerfile"},
		{"template build DIR --file Other", "does not exist in"},
		{"template build DIR --image x", "cannot be combined with a path"},
		{"template build --image x --target y", "--target cannot be combined"},
		{"template build --image x --secret PATH", "--secret cannot be combined"},
		{"template build DIR --display-name=", "--display-name"},
		{"template build DIR --tag Stable", "--tag"},
		{"template build DIR --builder-vcpus 0", "--builder-vcpus"},
		{"template build DIR --builder-memory much", "builder-memory"},
		{"template build DIR --build-arg =x", "--build-arg needs a name"},
		{"template build DIR --build-arg MISSING", "MISSING"},
		{"template build DIR --secret MISSING", "MISSING is not set"},
		{"template build DIR --secret TOKEN=s3cr3t", "does not take the value itself"},
		{"template build DIR --secret id=TOKEN,value=s3cr3t", "unknown field"},
		{"template build DIR --secret id=TOKEN,env=A,src=B", "two sources"},
		{"template build DIR --secret id=TOKEN,src=DIR/short", "too short"},
		{"template build DIR --registry-login registry=ghcr.io,username=me,src=DIR/short", "too short"},
		{"template build DIR --secret id=TOKEN,src=" + filepath.Join(dir, "nothing"), "TOKEN"},
		{"template build DIR --secret id=TOKEN,src=TAR --secret id=TOKEN,src=TAR", "given twice"},
		{"template build DIR --registry-login ghcr.io:me:s3cr3t", "unknown field"},
		{"template build DIR --registry-login registry=ghcr.io,username=me,password=s3cr3t", "unknown field"},
		{"template build DIR --registry-login registry=ghcr.io,username=me", "needs a password"},
		{"template build DIR --registry-login username=me,env=TOKEN", "needs registry and username"},
		{"template build -", "--display-name"},
		{"template revision build --image x", "Template ID is required"},
		{"pack build DIR --add-user", "unknown flag"},
		{"pack revision build --image x", "ID is required"},
		{"build get", "build ID is required"},
		{"build logs -f", "build ID is required"},
		{"build cancel", "build ID is required"},
		{"build list --kind image", "--kind"},
		{"build list --status broken", "--status"},
		{"registry credential", "repository"},
		{"volume wait vol_1 --status attached", "no volume reports"},
	} {
		t.Run(tc.args, func(t *testing.T) {
			h := wave3Harness(t)
			h.env["KIBOTOS_API_KEY"] = ""
			args := strings.Fields(strings.NewReplacer("DIR", dir, "TAR", tar).Replace(tc.args))
			code, stdout, stderr := h.run(append(args, "--no-input", "--json")...)
			var envelope jsonErrorEnvelope
			if json.Unmarshal([]byte(stderr), &envelope) != nil || code != ExitUsage || stdout != "" || envelope.Error.Hint == "" {
				t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			if !strings.Contains(envelope.Error.Message, tc.message) {
				t.Errorf("message %q, want %q", envelope.Error.Message, tc.message)
			}
			rejectText(t, stderr, "s3c")
		})
	}
}

func TestBuildSecrets(t *testing.T) {
	dir := buildDir(t, "npmrc")
	env := map[string]string{"TOKEN": "first", "OTHER": "second"}
	app := &App{stdin: strings.NewReader("from stdin"), envLookup: func(key string) string { return env[key] }}
	flags := buildFlags{secrets: []string{"TOKEN", "id=b,env=OTHER", "id=c,src=" + filepath.Join(dir, "npmrc"), "id=d,src=-"}}
	got, err := flags.buildSecrets(app, &stdinUse{})
	want := map[string]string{"TOKEN": "first", "b": "second", "c": "npmrc", "d": "from stdin"}
	if err != nil || len(got) != len(want) {
		t.Fatal(got, err)
	}
	for id, value := range want {
		if got[id] != value {
			t.Errorf("%s = %q, want %q", id, got[id], value)
		}
	}
	app.stdin = strings.NewReader("once")
	flags = buildFlags{secrets: []string{"id=a,src=-", "id=b,src=-"}}
	if _, err := flags.buildSecrets(app, &stdinUse{}); err == nil || !strings.Contains(err.Error(), "stdin is already used") {
		t.Error(err)
	}
}

func TestFindContainerfile(t *testing.T) {
	both := buildDir(t, "Containerfile", "Dockerfile", "docker/app.Dockerfile", "sub/Dockerfile")
	outside := buildDir(t, "Dockerfile")
	for _, tc := range []struct{ dir, file, want, err string }{
		{both, "", "Containerfile", ""},
		{outside, "", "Dockerfile", ""},
		{both, "docker/app.Dockerfile", "docker/app.Dockerfile", ""},
		{both, "./docker/../Dockerfile", "Dockerfile", ""},
		{both, filepath.Join(both, "sub", "Dockerfile"), "sub/Dockerfile", ""},
		{both, filepath.Join(outside, "Dockerfile"), "", "is not inside"},
		{both, "docker", "", "does not exist"},
		{filepath.Join(both, "docker"), "", "", "no Containerfile or Dockerfile"},
	} {
		got, err := findContainerfile(tc.dir, tc.file)
		if got != tc.want || (err == nil) != (tc.err == "") || (err != nil && !strings.Contains(err.Error(), tc.err)) {
			t.Errorf("%q in %q: got %q, %v", tc.file, tc.dir, got, err)
		}
	}
}

func TestPackWrites(t *testing.T) {
	const uri = "/v1/packs/tools"
	const body = `{"display_name":"base","description":"base","repository":"org/base","digest":"` + manifestDigest + `"`
	h := wave3Harness(t,
		expectedRequest{"POST", "/v1/packs", body + `,"zone":"z1","tags":["stable"]}`, `{"id":"r1","pack_id":"tools"}`},
		expectedRequest{"POST", uri + "/revisions", `{"repository":"org/base","digest":"` + manifestDigest + `"}`, `{"id":"r2","pack_id":"tools"}`},
		expectedRequest{"PUT", uri + "/tags/stable", `{"revision":"r2","expected_revision":"r1"}`, `{"tag":"stable","revision":"r2"}`},
		expectedRequest{"DELETE", uri + "/tags/stable?expected_revision=r2", "", ""},
		expectedRequest{"DELETE", uri + "/revisions/r2", "", ""},
		expectedRequest{"DELETE", uri, "", ""})
	for _, tc := range []struct{ args, want string }{
		{"pack register --zone z1 --image " + testImage + " --tag stable -q", "tools\n"},
		{"pack revision register tools --image " + testImage + " -q", "r2\n"},
		{"pack tag set tools stable r2 --expected-revision r1 -q", "r2\n"},
		{"pack tag delete tools stable --expected-revision r2 --yes", "Deleted tag stable from Pack tools.\n"},
		{"pack revision delete tools r2 --yes", "Deleted revision r2 of Pack tools.\n"},
		{"pack delete tools --yes", "Deleted Pack tools.\n"},
	} {
		if got := expectSuccess(t, h, append(strings.Fields(tc.args), "--no-input")...); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.args, got, tc.want)
		}
	}
}

func TestParseKeys(t *testing.T) {
	for in, want := range map[string]string{
		"a": "a", "ctrl+c": "ctrl c", "ctrl+shift+F5": "ctrl shift F5", "+": "+", "plus": "+", "ctrl+plus": "ctrl +", "ctrl+Plus+a": "ctrl + a", "ctrl++": "ctrl +",
		"": "", "++": "", "+a": "", "a+": "", "ctrl++a": "", "ctrl+++": "",
	} {
		keys, err := parseKeys(in)
		if got := strings.Join(keys, " "); got != want || (err == nil) != (want != "") {
			t.Errorf("%q: %q, %v", in, got, err)
		}
	}
}
