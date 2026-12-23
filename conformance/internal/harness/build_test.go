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
	b := call[v1.Build](c, http.StatusAccepted, "POST", "/builds", template)
	c.refused(http.StatusConflict, "invalid_state", "POST", "/builds/"+b.ID+"/start", nil)
	call[v1.Build](c, http.StatusOK, "GET", "/builds/"+b.ID+"/wait?status=awaiting_source", nil)
	call[v1.Build](c, http.StatusAccepted, "POST", "/builds/"+b.ID+"/start", nil)
	failed := c.refused(http.StatusConflict, "unexpected_status", "GET", "/builds/"+b.ID+"/wait?status=succeeded", nil)
	if failure := failed.Details["build"].(object)["failure"].(object); failure["code"] != "source_invalid" {
		t.Errorf("a build without an archive: %v", failure)
	}
	c.refused(http.StatusConflict, "invalid_state", "POST", "/builds/"+b.ID+"/cancel", nil)
	c.refused(http.StatusConflict, "invalid_state", "POST", "/builds/"+b.ID+"/upload", nil)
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
