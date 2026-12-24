package harness

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	v1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/v1"
)

// packfile is the least a Pack is built from.
const packfile = "FROM scratch\nLABEL app.kibotos.pack.schema=v1 app.kibotos.pack.mount=tools\n"

func archive(t *testing.T, containerfile string) []byte {
	t.Helper()
	var out bytes.Buffer
	zipped := gzip.NewWriter(&out)
	files := tar.NewWriter(zipped)
	for name, content := range map[string]string{"Containerfile": containerfile, "src/main.py": "print('hi')\n"} {
		if err := files.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Size: int64(len(content)), Mode: 0o644}); err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(files, content)
	}
	_ = files.Close()
	_ = zipped.Close()
	return out.Bytes()
}

// build runs a build from an archive to its end. start is what it is started
// with.
func (c *client) build(request object, containerfile string, start ...object) v1.Build {
	c.t.Helper()
	var body any
	if len(start) > 0 {
		body = start[0]
	}
	if request["source"] == nil {
		request["source"] = object{"type": "archive"}
	}
	b := call[v1.Build](c, http.StatusAccepted, "POST", "/builds", request)
	path := "/builds/" + b.ID
	call[v1.Build](c, http.StatusOK, "GET", path+"/wait?status=awaiting_start", nil)
	upload := call[v1.BuildUpload](c, http.StatusCreated, "POST", path+"/upload", nil)
	c.send(http.StatusOK, "PUT", upload.URL, upload.Credential, nil, bytes.NewReader(archive(c.t, containerfile)))
	if started := call[v1.Build](c, http.StatusAccepted, "POST", path+"/start", body); started.StartedAt == nil || started.StartDeadlineAt != nil {
		c.t.Errorf("a build that was started: %+v", started)
	}
	call[v1.Build](c, http.StatusOK, "GET", path+"/wait?status=succeeded&status=failed", nil)
	return call[v1.Build](c, http.StatusOK, "GET", path, nil)
}

// follow reads the whole log in the way the contract describes.
func (c *client) follow(id string) string {
	c.t.Helper()
	text, query := "", ""
	for {
		part := call[v1.BuildLogs](c, http.StatusOK, "GET", "/builds/"+id+"/logs?timeout=10"+query, nil)
		if text += part.Data; part.Complete {
			return text
		}
		query = "&offset=" + strconv.Itoa(part.NextOffset)
	}
}

func TestBuildFromArchive(t *testing.T) {
	c := start(t)
	b := c.build(object{
		"kind": "template", "display_name": "App", "description": "Runs the app", "tags": []string{"beta"},
		"source": object{"type": "archive", "build_args": object{"VERSION": "13"}, "target": "final"},
	}, `ARG VERSION=12
FROM debian:$VERSION AS base
RUN echo building \
    the base
FROM base AS final
RUN --mount=type=secret,id=TOKEN cat /run/secrets/TOKEN
RUN apt-get install -y something
USER app
FROM base AS unused
RUN false
`, object{"secrets": object{"TOKEN": "hunter22"}})
	if b.Status != "succeeded" || b.Result == nil || b.Failure != nil {
		t.Fatalf("build: %+v, failure %+v", b, b.Failure)
	}
	log := c.follow(b.ID)
	if !strings.Contains(log, "building the base") || !strings.Contains(log, "\n********\n") || strings.Contains(log, "hunter22") {
		t.Errorf("log: %s", log)
	}
	template := call[v1.Template](c, http.StatusOK, "GET", "/templates/"+b.Result.ID, nil)
	if template.DisplayName != "App" || template.Tags["latest"] != b.Result.Revision || template.Tags["beta"] != b.Result.Revision {
		t.Errorf("template %+v", template)
	}
	c.workspace(object{"template": object{"id": template.ID}})

	again := c.build(object{"kind": "template", "revision_of": template.ID, "tags": []string{"latest"}}, "FROM debian:13\nUSER app\n")
	revision := call[v1.TemplateRevision](c, http.StatusOK, "GET", "/templates/"+template.ID+"/revisions/"+again.Result.Revision, nil)
	if again.Result.ID != template.ID || revision.ID == b.Result.Revision {
		t.Errorf("second build %+v", again.Result)
	}
	if entries := string(c.steer("GET", "/builds/"+b.ID+"/content", nil)); !strings.Contains(entries, "src/main.py") {
		t.Errorf("content: %s", entries)
	}
}

// TestOrdinaryContainerfile builds what a real project looks like. COPY and
// commands the fake shell does not have do nothing.
func TestOrdinaryContainerfile(t *testing.T) {
	c := start(t)
	b := c.build(object{"kind": "template", "display_name": "App", "description": "Runs the app"}, `# syntax=docker/dockerfile:1
FROM node:24 AS build
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci
COPY . .
RUN npm run build

FROM python:3.13-slim
ENV PYTHONUNBUFFERED=1
RUN apt-get update && apt-get install -y --no-install-recommends curl \
    && rm -rf /var/lib/apt/lists/*
RUN useradd --create-home app
WORKDIR /app
COPY --from=build --chown=app:app /app/dist ./static
COPY ["requirements.txt", "./"]
RUN pip install --no-cache-dir -r requirements.txt
ADD src ./src
USER app
EXPOSE 8000
CMD ["python", "src/main.py"]
`)
	if b.Status != "succeeded" {
		t.Fatalf("build: %s, failure %+v, log %s", b.Status, b.Failure, c.follow(b.ID))
	}
	if log := c.follow(b.ID); !strings.Contains(log, "COPY --from=build --chown=app:app /app/dist ./static") {
		t.Errorf("log: %s", log)
	}
}

func TestBuildFailures(t *testing.T) {
	c := start(t)
	template := object{"kind": "template", "display_name": "App", "description": "Runs the app"}
	for containerfile, code := range map[string]string{
		"FROM debian\nRUN false\n":         "build_failed",
		"FROM debian\nRUN echo hi; exit 3": "build_failed",
		"FROM scratch\n":                   "image_invalid", // it runs as root and has no accounts
		"":                                 "build_failed",
	} {
		b := c.build(object{"kind": template["kind"], "display_name": "App", "description": "Runs the app"}, containerfile)
		if b.Status != "failed" || b.Failure == nil || string(b.Failure.Code) != code || b.Result != nil {
			t.Errorf("%q: %s, %+v", containerfile, b.Status, b.Failure)
		}
		eventually(t, "the deletion of the workspace", func() bool {
			got, _ := c.do("GET", c.APIURL+"/workspaces/"+b.WorkspaceID, c.APIKey, nil, nil)
			return got.StatusCode == http.StatusNotFound
		})
	}
	template["source"] = object{"type": "archive"}
	b := call[v1.Build](c, http.StatusAccepted, "POST", "/builds", template)
	call[v1.Build](c, http.StatusAccepted, "POST", "/builds/"+b.ID+"/start", nil) // waits until it is prepared
	failed := c.refused(http.StatusConflict, "unexpected_status", "GET", "/builds/"+b.ID+"/wait?status=succeeded", nil)
	if failure := failed.Details["build"].(object)["failure"].(object); failure["code"] != "source_invalid" {
		t.Errorf("a build without an archive: %v", failure)
	}
	c.refused(http.StatusConflict, "invalid_state", "POST", "/builds/"+b.ID+"/cancel", nil)
	c.refused(http.StatusConflict, "invalid_state", "POST", "/builds/"+b.ID+"/upload", nil)
}

// TestImageRules builds images that can and cannot become a Pack or template.
func TestImageRules(t *testing.T) {
	c := start(t)
	const (
		noSchema = `The image cannot be published: platform x86_64: app.kibotos.pack.schema is "", a Pack image needs "v1".`
		noMount  = `The image cannot be published: app.kibotos.pack.mount "" must be 1 to 63 of [a-z0-9-], not starting or ending with -.`
		noFiles  = `The image cannot be published: it has no regular file /etc/passwd to add an account to.`
	)
	for _, test := range []struct {
		request             object
		containerfile, want string
	}{
		{object{"kind": "pack"}, packfile, ""},
		{object{"kind": "pack"}, "FROM scratch\nCOPY src /\nLABEL app.kibotos.pack.schema=\"v1\" \\\n  'app.kibotos.pack.mount'='tools' \\\n  org.opencontainers.image.title=\"Some tools\"\n", ""},
		{object{"kind": "pack"}, "ARG NAME=tools\n" + "FROM scratch AS base\nLABEL app.kibotos.pack.schema=v1\nFROM base\nLABEL app.kibotos.pack.mount=$NAME\n", ""},
		{object{"kind": "pack"}, "FROM scratch\nCOPY src /\n", noSchema},
		{object{"kind": "pack"}, "FROM debian\n", noSchema},
		{object{"kind": "pack"}, "FROM scratch AS base\nLABEL app.kibotos.pack.schema=v1\nFROM scratch\nCOPY --from=base / /\n", noSchema},
		{object{"kind": "pack"}, "FROM scratch\nLABEL app.kibotos.pack.schema=v1\n", noMount},
		{object{"kind": "template"}, "FROM scratch\nUSER app\n", ""},
		{object{"kind": "template"}, "FROM debian\n", ""},
		{object{"kind": "template", "user": "app"}, "FROM debian\nUSER root\n", ""},
		{object{"kind": "template"}, "FROM scratch\nLABEL a=b\n", noFiles},
		{object{"kind": "template"}, "FROM debian AS build\nFROM scratch\nCOPY --from=build / /\n", ""},
		{object{"kind": "template"}, "COPY src /\nFROM scratch\n", "The Containerfile must start with FROM."},
		{object{"kind": "template"}, "ARG A=1\n", "The Containerfile has no FROM."},
	} {
		test.request["display_name"], test.request["description"] = "A", "A"
		b := c.build(test.request, test.containerfile)
		got := ""
		if b.Failure != nil {
			got = b.Failure.Message
		}
		if got != test.want || (b.Status == "succeeded") != (test.want == "") || strings.HasPrefix(got, "The image") && b.Failure.Code != "image_invalid" {
			t.Errorf("%v from %q: %s, %+v", test.request, test.containerfile, b.Status, b.Failure)
		}
	}
	for name, wrong := range map[string]string{"user": "root", "display_name": "A\nB", "description": " A"} {
		request := object{"kind": "template", "display_name": "A", "description": "A", "source": object{"type": "archive"}}
		request[name] = wrong
		c.refused(http.StatusBadRequest, "invalid_request", "POST", "/builds", request)
	}
}

// TestBuildFailsWhilePreparing makes builds fail before they take an archive.
func TestBuildFailsWhilePreparing(t *testing.T) {
	c := start(t)
	request := object{"kind": "pack", "display_name": "A", "description": "A", "source": object{"type": "archive"}}
	c.steer("POST", "/builds/fail", nil)
	c.steer("POST", "/builds/fail", object{"code": "platform_error", "message": "Something broke.", "retryable": false})
	for _, want := range []v1.BuildFailure{
		{Code: "capacity_unavailable", Message: "The zone has no capacity for the build.", Retryable: true},
		{Code: "platform_error", Message: "Something broke."},
	} {
		b := call[v1.Build](c, http.StatusAccepted, "POST", "/builds", request)
		path := "/builds/" + b.ID
		if b.Status != "preparing" {
			t.Errorf("a new build is %s", b.Status)
		}
		// The upload waits for the end of preparing, as after a create.
		problem := c.refused(http.StatusConflict, "invalid_state", "POST", path+"/upload", nil)
		if problem.Message != "The build no longer takes an archive." || problem.Details["current_status"] != "failed" {
			t.Errorf("upload: %+v", problem)
		}
		b = call[v1.Build](c, http.StatusOK, "GET", path, nil)
		if b.Status != "failed" || b.Failure == nil || *b.Failure != want || b.EndedAt == nil || b.StartedAt != nil || b.StartDeadlineAt != nil || b.WorkspaceID == "" {
			t.Errorf("build %+v, failure %+v", b, b.Failure)
		}
		c.refused(http.StatusConflict, "invalid_state", "POST", path+"/start", nil)
		c.refused(http.StatusConflict, "unexpected_status", "GET", path+"/wait?status=succeeded", nil)
		if log := c.follow(b.ID); log != "" { // nothing was built
			t.Errorf("log %q", log)
		}
	}
	if b := c.build(object{"kind": "pack", "display_name": "A", "description": "A"}, packfile); b.Status != "succeeded" {
		t.Errorf("the build after them: %s", b.Status)
	}
	c.steer("POST", "/builds/fail", nil)
	c.steer("POST", "/reset", nil)
	if b := c.build(object{"kind": "pack", "display_name": "A", "description": "A"}, packfile); b.Status != "succeeded" {
		t.Errorf("a build after a reset: %s", b.Status)
	}
}

func TestBuildFromImage(t *testing.T) {
	c := start(t)
	request := object{"kind": "pack", "display_name": "Tools", "description": "Some tools", "source": object{"type": "image", "image": "ghcr.io/acme/tools:1"}}
	b := call[v1.Build](c, http.StatusAccepted, "POST", "/builds", request, "Idempotency-Key", "one")
	path := "/builds/" + b.ID
	if b = call[v1.Build](c, http.StatusOK, "GET", path+"/wait?status=awaiting_start", nil); b.StartDeadlineAt == nil {
		t.Error("a build that waits has no deadline to start")
	}
	c.refused(http.StatusConflict, "invalid_state", "POST", path+"/upload", nil)
	call[v1.Build](c, http.StatusAccepted, "POST", path+"/start", object{
		"registry_logins": []object{{"registry": "ghcr.io", "username": "octocat", "password": "secret"}},
	})
	b = call[v1.Build](c, http.StatusOK, "GET", path+"/wait?status=succeeded", nil)
	if again := call[v1.Build](c, http.StatusAccepted, "POST", path+"/start", object{"secrets": object{"other": "secret"}}); again.Status != "succeeded" {
		t.Errorf("a build that is started again is %s", again.Status)
	}
	// The key answers with the build as it is now.
	if same := call[v1.Build](c, http.StatusAccepted, "POST", "/builds", request, "Idempotency-Key", "one"); same.ID != b.ID || same.Status != "succeeded" {
		t.Errorf("the same request again: %+v", same)
	}
	request["display_name"] = "Other tools"
	c.refused(http.StatusConflict, "idempotency_key_reused", "POST", "/builds", request, "Idempotency-Key", "one")
	pack := call[v1.Pack](c, http.StatusOK, "GET", "/packs/"+b.Result.ID, nil)
	if pack.DefaultRevision != b.Result.Revision {
		t.Errorf("pack %+v", pack)
	}
}

func TestCancelBuild(t *testing.T) {
	c := start(t)
	b := call[v1.Build](c, http.StatusAccepted, "POST", "/builds", object{"kind": "pack", "display_name": "A", "description": "A", "source": object{"type": "archive"}})
	path := "/builds/" + b.ID
	call[any](c, http.StatusOK, "GET", path+"/wait?status=awaiting_start", nil)
	upload := call[v1.BuildUpload](c, http.StatusCreated, "POST", path+"/upload", nil)
	for range 2 {
		if canceled := call[v1.Build](c, http.StatusOK, "POST", path+"/cancel", nil); canceled.Status != "canceled" || canceled.EndedAt == nil || canceled.Failure != nil {
			t.Errorf("canceled build %+v", canceled)
		}
	}
	c.refused(http.StatusConflict, "invalid_state", "POST", path+"/start", nil)
	c.send(http.StatusForbidden, "PUT", upload.URL, upload.Credential, nil, strings.NewReader("late"))
	c.refused(http.StatusConflict, "unexpected_status", "GET", path+"/wait?status=succeeded", nil)
	if logs := call[v1.BuildLogs](c, http.StatusOK, "GET", path+"/logs", nil); !logs.Complete {
		t.Errorf("logs %+v", logs)
	}

	// Registering can no longer be canceled.
	c.steer("PATCH", "/settings", object{"transition_ms": 500})
	b = call[v1.Build](c, http.StatusAccepted, "POST", "/builds", object{"kind": "pack", "display_name": "A", "description": "A", "source": object{"type": "image", "image": "a"}})
	call[any](c, http.StatusAccepted, "POST", "/builds/"+b.ID+"/start", nil)
	call[any](c, http.StatusOK, "GET", "/builds/"+b.ID+"/wait?status=registering", nil)
	c.refused(http.StatusConflict, "invalid_state", "POST", "/builds/"+b.ID+"/cancel", nil)
}

func TestBuildDeadline(t *testing.T) {
	c := start(t)
	c.steer("PATCH", "/settings", object{"build_start_seconds": 0.5})
	b := call[v1.Build](c, http.StatusAccepted, "POST", "/builds", object{"kind": "pack", "display_name": "A", "description": "A", "source": object{"type": "archive"}})
	ended := call[v1.Build](c, http.StatusOK, "GET", "/builds/"+b.ID+"/wait?status=failed&status=canceled", nil)
	if ended.Failure == nil || ended.Failure.Code != "start_timeout" || ended.StartedAt != nil || ended.StartDeadlineAt != nil || ended.EndedAt.Before(*b.StartDeadlineAt) {
		t.Errorf("a build nobody started: %+v, failure %+v", ended, ended.Failure)
	}
}

// TestBuildWorkspace ends the workspace of a build, which ends the build.
func TestBuildWorkspace(t *testing.T) {
	c := start(t)
	for method, path := range map[string]string{"POST": "/stop", "DELETE": ""} {
		b := call[v1.Build](c, http.StatusAccepted, "POST", "/builds", object{"kind": "pack", "display_name": "A", "description": "A", "source": object{"type": "archive"}})
		call[any](c, http.StatusOK, "GET", "/builds/"+b.ID+"/wait?status=awaiting_start", nil)
		if w := call[v1.Workspace](c, http.StatusOK, "GET", "/workspaces/"+b.WorkspaceID, nil); w.Status != "available" || *w.Name != "Pack build" {
			t.Errorf("the workspace of a build: %+v", w)
		}
		call[any](c, http.StatusAccepted, method, "/workspaces/"+b.WorkspaceID+path, nil)
		b = call[v1.Build](c, http.StatusOK, "GET", "/builds/"+b.ID, nil)
		if want := (v1.BuildFailure{Code: "platform_error", Message: "The workspace of the build was stopped or deleted.", Retryable: true}); b.Failure == nil || *b.Failure != want {
			t.Errorf("%s: %s, %+v", method, b.Status, b.Failure)
		}
	}
}

func TestBuildLogIsTrimmed(t *testing.T) {
	c := start(t)
	c.steer("PATCH", "/settings", object{"build_log_bytes": 1000})
	b := c.build(object{"kind": "pack", "display_name": "A", "description": "A"}, packfile+"RUN seq 2000\n")
	logs := call[v1.BuildLogs](c, http.StatusOK, "GET", "/builds/"+b.ID+"/logs?offset=0", nil)
	if logs.Offset == 0 || len(logs.Data) > 1000 || logs.NextOffset != logs.Offset+len(logs.Data) || !logs.Complete || !strings.HasPrefix(logs.Data, "18") {
		t.Errorf("logs from %d to %d: %q", logs.Offset, logs.NextOffset, logs.Data)
	}
	beyond := call[v1.BuildLogs](c, http.StatusOK, "GET", "/builds/"+b.ID+"/logs?offset="+strconv.Itoa(logs.NextOffset+1), nil)
	if beyond.Data != "" || beyond.Offset != logs.NextOffset+1 || !beyond.Complete {
		t.Errorf("logs beyond the end: %+v", beyond)
	}
}

// TestBuildSecrets starts builds with secrets the platform refuses, and with
// one that has two lines.
func TestBuildSecrets(t *testing.T) {
	c := start(t)
	b := call[v1.Build](c, http.StatusAccepted, "POST", "/builds", object{"kind": "pack", "display_name": "A", "description": "A", "source": object{"type": "archive"}})
	for _, body := range []object{
		{"secrets": object{"short": "abc"}},
		{"secrets": object{"blank": "a     "}},
		{"secrets": object{"lines": "abc\ndef\n"}},
		{"secrets": object{"large": strings.Repeat("a", 64<<10+1)}},
	} {
		c.refused(http.StatusBadRequest, "invalid_request", "POST", "/builds/"+b.ID+"/start", body)
	}
	b = c.build(object{"kind": "pack", "display_name": "A", "description": "A"}, packfile+"RUN echo first line, second\n",
		object{"secrets": object{"key": "first line\nsecond\nabc\n"}})
	if log := c.follow(b.ID); !strings.HasSuffix(log, "echo **********, ******\n**********, ******\n") {
		t.Errorf("log: %s", log)
	}
}

// TestResumableBuildUpload sends an archive that is larger than one request
// may be.
func TestResumableBuildUpload(t *testing.T) {
	c := start(t)
	c.steer("PATCH", "/settings", object{"max_request_body_bytes": 100})
	b := call[v1.Build](c, http.StatusAccepted, "POST", "/builds", object{"kind": "pack", "display_name": "A", "description": "A", "source": object{"type": "archive"}})
	path := "/builds/" + b.ID
	call[any](c, http.StatusOK, "GET", path+"/wait?status=awaiting_start", nil)
	target := call[v1.BuildUpload](c, http.StatusCreated, "POST", path+"/upload", nil)
	content := string(archive(t, packfile))
	if target.MaxRequestBodyBytes != 100 || len(content) <= 100 {
		t.Fatalf("limit %d, archive of %d bytes", target.MaxRequestBodyBytes, len(content))
	}
	endpoint, _, _ := strings.Cut(target.URL, "/v1/files")
	u := &upload{client: c, session: v1.WorkspaceSession{Endpoint: endpoint, Credential: target.Credential}}
	created := c.send(http.StatusCreated, "POST", target.URL, target.Credential, u.header("Upload-Complete", "?0"), nil)
	u.location = endpoint + created.Header.Get("Location")
	for offset := 0; offset < len(content); offset += 100 {
		part, complete, status := content[offset:min(offset+100, len(content))], "?0", http.StatusNoContent
		if offset+100 >= len(content) {
			complete, status = "?1", http.StatusOK
		}
		u.patch(status, strconv.Itoa(offset), complete, part)
	}
	call[any](c, http.StatusAccepted, "POST", path+"/start", nil)
	call[any](c, http.StatusOK, "GET", path+"/wait?status=succeeded", nil)
	if n := len(c.report().Violations); n != 0 {
		t.Errorf("%d violations: %+v", n, c.report().Violations)
	}
}
