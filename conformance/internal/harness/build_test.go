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
	"time"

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

// build runs a build from an archive to its end.
func (c *client) build(request object, containerfile string) v1.Build {
	c.t.Helper()
	if request["source"] == nil {
		request["source"] = object{"type": "archive"}
	}
	b := call[v1.Build](c, http.StatusAccepted, "POST", "/builds", request)
	path := "/builds/" + b.ID
	call[v1.Build](c, http.StatusOK, "GET", path+"/wait?status=awaiting_source", nil)
	upload := call[v1.BuildUpload](c, http.StatusCreated, "POST", path+"/upload", nil)
	c.send(http.StatusOK, "PUT", upload.URL, upload.Credential, nil, bytes.NewReader(archive(c.t, containerfile)))
	call[v1.Build](c, http.StatusAccepted, "POST", path+"/start", nil)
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
		"kind": "template", "display_name": "App", "description": "Runs the app", "tags": []string{"beta"}, "secrets": object{"TOKEN": "hunter22"},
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
`)
	if b.Status != "succeeded" || b.Result == nil || b.Failure != nil {
		t.Fatalf("build: %+v, failure %+v", b, b.Failure)
	}
	if bases := b.Result.BaseImages; len(bases) != 1 || bases[0].Reference != "debian:13" {
		t.Errorf("base images %+v", bases)
	}
	log := c.follow(b.ID)
	if !strings.Contains(log, "building the base") || !strings.Contains(log, "***") || strings.Contains(log, "hunter22") {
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
		"FROM debian\n":                    "image_invalid", // it runs as root
		"":                                 "build_failed",
	} {
		b := c.build(object{"kind": template["kind"], "display_name": "App", "description": "Runs the app"}, containerfile)
		if b.Status != "failed" || b.Failure == nil || string(b.Failure.Code) != code || b.Result != nil {
			t.Errorf("%q: %s, %+v", containerfile, b.Status, b.Failure)
		}
		eventually(t, "the deletion of the workspace", func() bool {
			got, _ := c.do("GET", c.APIURL+"/workspaces/"+*b.WorkspaceID, c.APIKey, nil, nil)
			return got.StatusCode == http.StatusNotFound
		})
	}
	template["source"] = object{"type": "archive"}
	c.steer("PATCH", "/settings", object{"transition_ms": 1000}) // so that the build is still preparing
	b := call[v1.Build](c, http.StatusAccepted, "POST", "/builds", template)
	c.refused(http.StatusConflict, "invalid_state", "POST", "/builds/"+b.ID+"/start", nil)
	c.steer("PATCH", "/settings", object{"transition_ms": 30})
	call[v1.Build](c, http.StatusOK, "GET", "/builds/"+b.ID+"/wait?status=awaiting_source", nil)
	call[v1.Build](c, http.StatusAccepted, "POST", "/builds/"+b.ID+"/start", nil)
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
		noUser   = `The image cannot be published: its User is %, but commands in a Workspace need an account other than root; name one with USER, or set add_user to true.`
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
		{object{"kind": "template", "add_user": true}, "FROM debian\n", ""},
		{object{"kind": "template"}, "FROM scratch\nCOPY src /\n", strings.Replace(noUser, "%", `""`, 1)},
		{object{"kind": "template", "user": "app"}, "FROM debian\nUSER root\n", strings.Replace(noUser, "%", `"root"`, 1)},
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
	c.refused(http.StatusBadRequest, "invalid_request", "POST", "/builds", object{
		"kind": "template", "display_name": "A", "description": "A", "user": "root", "source": object{"type": "archive"},
	})
}

// TestBuildFailsWhilePreparing makes builds fail before they take an archive.
func TestBuildFailsWhilePreparing(t *testing.T) {
	c := start(t)
	request := object{"kind": "pack", "display_name": "A", "description": "A", "source": object{"type": "archive"}}
	c.steer("POST", "/builds/fail", nil)
	c.steer("POST", "/builds/fail", object{"code": "quota_exceeded", "message": "Too many workspaces.", "retryable": false})
	for _, want := range []v1.BuildFailure{
		{Code: "capacity_unavailable", Message: "The zone has no capacity for the build.", Retryable: true},
		{Code: "quota_exceeded", Message: "Too many workspaces."},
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
		if b.Status != "failed" || b.Failure == nil || *b.Failure != want || b.EndedAt == nil || b.StartedAt != nil || b.WorkspaceID != nil {
			t.Errorf("build %+v, failure %+v", b, b.Failure)
		}
		c.refused(http.StatusConflict, "invalid_state", "POST", path+"/start", nil)
		c.refused(http.StatusConflict, "unexpected_status", "GET", path+"/wait?status=succeeded", nil)
		if log := c.follow(b.ID); !strings.Contains(log, want.Message) {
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
	request := object{"kind": "pack", "display_name": "Tools", "description": "Some tools", "source": object{"type": "image", "image": "ghcr.io/acme/tools:1"},
		"registry_logins": []object{{"registry": "ghcr.io", "username": "octocat", "password": "first"}}}
	b := call[v1.Build](c, http.StatusAccepted, "POST", "/builds", request, "Idempotency-Key", "one")
	request["registry_logins"] = []object{{"registry": "ghcr.io", "username": "octocat", "password": "second"}}
	if same := call[v1.Build](c, http.StatusAccepted, "POST", "/builds", request, "Idempotency-Key", "one"); same.ID != b.ID {
		t.Error("another password made another build")
	}
	c.refused(http.StatusConflict, "unexpected_status", "GET", "/builds/"+b.ID+"/wait?status=awaiting_source", nil)
	b = call[v1.Build](c, http.StatusOK, "GET", "/builds/"+b.ID+"/wait?status=succeeded", nil)
	if b.StartDeadlineAt != nil {
		t.Error("a build from an image has a deadline to start")
	}
	pack := call[v1.Pack](c, http.StatusOK, "GET", "/packs/"+b.Result.ID, nil)
	if pack.DefaultRevision != b.Result.Revision {
		t.Errorf("pack %+v", pack)
	}
}

func TestCancelBuild(t *testing.T) {
	c := start(t)
	b := call[v1.Build](c, http.StatusAccepted, "POST", "/builds", object{"kind": "pack", "display_name": "A", "description": "A", "source": object{"type": "archive"}})
	path := "/builds/" + b.ID
	call[any](c, http.StatusOK, "GET", path+"/wait?status=awaiting_source", nil)
	upload := call[v1.BuildUpload](c, http.StatusCreated, "POST", path+"/upload", nil)
	for range 2 {
		if canceled := call[v1.Build](c, http.StatusOK, "POST", path+"/cancel", nil); canceled.Status != "canceled" || canceled.EndedAt == nil || canceled.Failure != nil {
			t.Errorf("canceled build %+v", canceled)
		}
	}
	c.send(http.StatusForbidden, "PUT", upload.URL, upload.Credential, nil, strings.NewReader("late"))
	c.refused(http.StatusConflict, "unexpected_status", "GET", path+"/wait?status=succeeded", nil)
	if logs := call[v1.BuildLogs](c, http.StatusOK, "GET", path+"/logs", nil); !logs.Complete {
		t.Errorf("logs %+v", logs)
	}

	// Registering can no longer be canceled.
	c.steer("PATCH", "/settings", object{"transition_ms": 500})
	b = call[v1.Build](c, http.StatusAccepted, "POST", "/builds", object{"kind": "pack", "display_name": "A", "description": "A", "source": object{"type": "image", "image": "a"}})
	call[any](c, http.StatusOK, "GET", "/builds/"+b.ID+"/wait?status=registering", nil)
	c.refused(http.StatusConflict, "invalid_state", "POST", "/builds/"+b.ID+"/cancel", nil)
}

func TestBuildDeadline(t *testing.T) {
	c := start(t)
	// Preparing takes longer than the deadline, which does not count it.
	c.steer("PATCH", "/settings", object{"build_start_seconds": 1, "transition_ms": 800})
	b := call[v1.Build](c, http.StatusAccepted, "POST", "/builds", object{"kind": "pack", "display_name": "A", "description": "A", "source": object{"type": "archive"}})
	time.Sleep(1200 * time.Millisecond) // the workspace is there, but not ready
	preparing := call[v1.Build](c, http.StatusOK, "GET", "/builds/"+b.ID, nil)
	if preparing.Status != "preparing" || preparing.WorkspaceID != nil || preparing.StartDeadlineAt == nil {
		t.Errorf("a build that is preparing: %+v", preparing)
	}
	waiting := call[v1.Build](c, http.StatusOK, "GET", "/builds/"+b.ID+"/wait?status=awaiting_source", nil)
	if waiting.WorkspaceID == nil || waiting.StartDeadlineAt == nil || !waiting.StartDeadlineAt.After(*b.StartDeadlineAt) {
		t.Errorf("a build that waits for its archive: %+v", waiting)
	}
	ended := call[v1.Build](c, http.StatusOK, "GET", "/builds/"+b.ID+"/wait?status=failed&status=canceled", nil)
	if ended.Failure == nil || ended.Failure.Code != "source_timeout" || ended.StartedAt != nil {
		t.Errorf("a build nobody started: %+v, failure %+v", ended, ended.Failure)
	}
}

func TestBuildLogIsTrimmed(t *testing.T) {
	c := start(t)
	c.steer("PATCH", "/settings", object{"build_log_bytes": 1000})
	b := c.build(object{"kind": "pack", "display_name": "A", "description": "A"}, packfile+"RUN seq 2000\n")
	logs := call[v1.BuildLogs](c, http.StatusOK, "GET", "/builds/"+b.ID+"/logs?offset=0", nil)
	if logs.Offset == 0 || len(logs.Data) > 1000 || logs.NextOffset != logs.Offset+len(logs.Data) || !logs.Complete {
		t.Errorf("logs from %d to %d with %d bytes", logs.Offset, logs.NextOffset, len(logs.Data))
	}
	c.refused(http.StatusBadRequest, "invalid_request", "GET", "/builds/"+b.ID+"/logs?offset="+strconv.Itoa(logs.NextOffset+1), nil)
}

// TestResumableBuildUpload sends an archive that is larger than one request
// may be.
func TestResumableBuildUpload(t *testing.T) {
	c := start(t)
	c.steer("PATCH", "/settings", object{"max_request_body_bytes": 100})
	b := call[v1.Build](c, http.StatusAccepted, "POST", "/builds", object{"kind": "pack", "display_name": "A", "description": "A", "source": object{"type": "archive"}})
	path := "/builds/" + b.ID
	call[any](c, http.StatusOK, "GET", path+"/wait?status=awaiting_source", nil)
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
