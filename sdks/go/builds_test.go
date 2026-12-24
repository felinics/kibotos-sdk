package kibotos

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	v1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/v1"
)

// fakeBuilds is the build API for one build.
type fakeBuilds struct {
	*fake
	files *fakeFiles

	mu        sync.Mutex
	created   v1.CreateBuildRequest
	started   []string // the bodies
	keys      []string // idempotency keys of the uploads
	build     Build
	log       string
	preparing int    // requests that are answered with 408
	origin    string // of the upload, instead of the server
	outcome   BuildStatus
	canceled  int
	grants    int
}

func newFakeBuilds(t *testing.T) *fakeBuilds {
	f := newFake(t)
	b := &fakeBuilds{fake: f, files: newFakeFiles(f), outcome: BuildStatusSucceeded, log: "step 1\nstep 2\n"}
	handle := func(pattern string, handler func(w http.ResponseWriter, r *http.Request)) {
		f.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer sk_test" {
				t.Errorf("%s %s without the API key", r.Method, r.URL)
			}
			b.mu.Lock()
			defer b.mu.Unlock()
			handler(w, r)
		})
	}
	handle("POST /v1/builds", func(w http.ResponseWriter, r *http.Request) {
		b.created = v1.CreateBuildRequest{}
		if err := json.NewDecoder(r.Body).Decode(&b.created); err != nil {
			t.Error(err)
		}
		b.build = Build{ID: "bld_1", Kind: b.created.Kind, Status: BuildStatusPreparing}
		writeJSON(w, 202, b.build)
	})
	handle("GET /v1/builds/bld_1", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, b.build) })
	handle("POST /v1/builds/bld_1/upload", func(w http.ResponseWriter, r *http.Request) {
		b.keys = append(b.keys, r.Header.Get("Idempotency-Key"))
		if b.preparing > 0 {
			b.preparing--
			writeError(w, 408, "wait_timeout", "the build is preparing")
			return
		}
		b.build.Status = BuildStatusAwaitingStart
		b.grants++
		credential := fmt.Sprintf("upload-%d", b.grants)
		f.mu.Lock()
		f.valid[credential] = f.generation
		f.mu.Unlock()
		origin := f.server.URL
		if b.origin != "" {
			origin = b.origin
		}
		writeJSON(w, 201, v1.BuildUpload{
			URL: origin + "/archives/a.tar", Credential: credential, ExpiresAt: time.Now().Add(time.Hour), MaxRequestBodyBytes: f.maxBody,
		})
	})
	handle("POST /v1/builds/bld_1/start", func(w http.ResponseWriter, r *http.Request) {
		if b.preparing > 0 {
			b.preparing--
			writeError(w, 408, "wait_timeout", "the build is preparing")
			return
		}
		body, _ := io.ReadAll(r.Body)
		b.started = append(b.started, string(body))
		b.end()
		writeJSON(w, 202, b.build)
	})
	handle("POST /v1/builds/bld_1/cancel", func(w http.ResponseWriter, r *http.Request) {
		b.canceled++
		b.build.Status = BuildStatusCanceled
		writeJSON(w, 200, b.build)
	})
	handle("GET /v1/builds/bld_1/wait", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case slices.Contains(r.URL.Query()["status"], string(b.build.Status)):
			writeJSON(w, 200, b.build)
		case b.build.Status == BuildStatusFailed:
			writeError(w, 409, "unexpected_status", "the build failed")
		default:
			writeError(w, 408, "wait_timeout", "not yet")
		}
	})
	handle("GET /v1/builds/bld_1/logs", func(w http.ResponseWriter, r *http.Request) {
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		end := min(offset+5, len(b.log)) // small parts
		writeJSON(w, 200, BuildLogs{Data: b.log[offset:end], Offset: offset, NextOffset: end, Complete: end == len(b.log) && b.build.EndedAt != nil})
	})
	handle("GET /v1/builds", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query(); got.Get("kind") != "pack" || got.Get("status") != "failed" {
			t.Errorf("query %v", got)
		}
		next := "2"
		if r.URL.Query().Get("page_token") == "2" {
			next = ""
		}
		writeJSON(w, 200, Page[Build]{Data: []Build{{ID: "bld_" + next}}, NextPageToken: &next})
	})
	return b
}

func (b *fakeBuilds) end() {
	b.build.Status = b.outcome
	switch b.outcome {
	case BuildStatusSucceeded:
		b.build.Result, b.build.EndedAt = &BuildResult{ID: "tpl_1", Revision: "rev_1"}, Ptr(time.Now())
	case BuildStatusFailed:
		b.build.Failure = &BuildFailure{Code: BuildFailureCodeBuildFailed, Message: "RUN false"}
		b.build.EndedAt = Ptr(time.Now())
	}
}

func TestBuildFromADirectory(t *testing.T) {
	b := newFakeBuilds(t)
	b.preparing = 2
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM scratch"), 0o600); err != nil {
		t.Fatal(err)
	}
	var log strings.Builder
	var created []string
	result, err := b.client.Templates.Build(t.Context(), BuildRequest{
		Dir: dir, DisplayName: "My app", Args: map[string]string{"A": "b"}, Resources: Resources{Vcpus: 4}, Tags: []string{"v1"},
		Log: &log, OnCreate: func(build *Build) { created = append(created, build.ID) },
	})
	if err != nil || result.ID != "tpl_1" || result.Revision != "rev_1" {
		t.Fatalf("Build = %+v, %v", result, err)
	}
	if log.String() != b.log || !slices.Equal(created, []string{"bld_1"}) || b.canceled != 0 {
		t.Errorf("log %q, created %v, canceled %d", log.String(), created, b.canceled)
	}
	want := CreateBuildRequest{
		Kind: BuildKindTemplate, DisplayName: "My app", BuilderResources: Resources{Vcpus: 4}, Tags: []string{"v1"},
		Source: CreateBuildSource{Type: BuildSourceTypeArchive, Containerfile: "Dockerfile", BuildArgs: map[string]string{"A": "b"}},
	}
	if got, want := fmt.Sprintf("%+v", b.created), fmt.Sprintf("%+v", want); got != want {
		t.Errorf("created with\n%s, want\n%s", got, want)
	}
	header, err := tar.NewReader(bytes.NewReader(b.files.files["a.tar"])).Next()
	if err != nil || header.Name != "Dockerfile" {
		t.Errorf("archive: %+v, %v", header, err)
	}
}

func TestBuildFromAnImage(t *testing.T) {
	b := newFakeBuilds(t)
	b.preparing = 2
	if _, err := b.client.Packs.Build(t.Context(), BuildRequest{
		Image: "python:3.12", Secrets: map[string]string{"token": "hunter22"},
		RegistryLogins: []RegistryLogin{{Registry: "ghcr.io", Username: "octocat", Password: "swordfish"}},
	}); err != nil {
		t.Fatal(err)
	}
	if want := `{"registry_logins":[{"password":"swordfish","registry":"ghcr.io","username":"octocat"}],"secrets":{"token":"hunter22"}}`; len(b.started) != 1 || b.started[0] != want {
		t.Errorf("started with %v", b.started)
	}
	if b.created.Kind != BuildKindPack || b.created.Source.Image != "python:3.12" || b.created.Source.Type != BuildSourceTypeImage || b.grants != 0 {
		t.Errorf("created with %+v, %d uploads", b.created, b.grants)
	}
}

func TestBuildThatFails(t *testing.T) {
	b := newFakeBuilds(t)
	b.outcome = BuildStatusFailed
	var log strings.Builder
	_, err := b.client.Templates.Build(t.Context(), BuildRequest{FS: fstest.MapFS{"Containerfile": {}}, Log: &log})
	var failed *BuildError
	if !errors.As(err, &failed) || failed.Build.Failure.Code != BuildFailureCodeBuildFailed || !strings.Contains(err.Error(), "RUN false") {
		t.Errorf("Build = %v", err)
	}
	if b.canceled != 0 || log.String() != b.log {
		t.Errorf("canceled %d, log %q", b.canceled, log.String())
	}
}

func TestBuildIsCanceled(t *testing.T) {
	b := newFakeBuilds(t)
	b.outcome = BuildStatusBuilding // for ever
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	if _, err := b.client.Templates.Build(ctx, BuildRequest{Image: "x"}); !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "bld_1") {
		t.Errorf("Build = %v", err)
	}
	if b.canceled != 1 {
		t.Errorf("canceled %d times", b.canceled)
	}

	broken := errors.New("disk is broken")
	source := io.MultiReader(strings.NewReader("x"), errReader{broken})
	if _, err := b.client.Templates.Build(t.Context(), BuildRequest{Archive: source}); !errors.Is(err, broken) || b.canceled != 2 {
		t.Errorf("Build = %v, canceled %d times", err, b.canceled)
	}
}

type errReader struct{ err error }

func (r errReader) Read([]byte) (int, error) { return 0, r.err }

func TestBuildNeedsOneSource(t *testing.T) {
	b := newFakeBuilds(t)
	for _, req := range []BuildRequest{{}, {Dir: ".", Image: "x"}, {FS: fstest.MapFS{}, Archive: strings.NewReader("")}} {
		if _, err := b.client.Templates.Build(t.Context(), req); err == nil {
			t.Errorf("%+v was accepted", req)
		}
	}
	for _, req := range []BuildRequest{{Dir: filepath.Join(t.TempDir(), "missing")}, {Dir: t.TempDir()}, {FS: fstest.MapFS{}}} {
		if _, err := b.client.Templates.Build(t.Context(), req); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Build(%+v) = %v", req, err)
		}
	}
	if b.build.ID != "" {
		t.Error("a build was created")
	}
}

func TestBuildUploadRenewsItsCredential(t *testing.T) {
	b := newFakeBuilds(t)
	b.maxBody = 1000
	b.files.fail = func(n int, _ *http.Request) (int64, int) {
		if n == 3 {
			b.revoke()
		}
		return -1, 0
	}
	content := randomBytes(5500)
	if err := b.client.Builds.Upload(t.Context(), "bld_1", unseekable{bytes.NewReader(content)}, WithIdempotencyKey("mine")); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b.files.files["a.tar"], content) || b.grants != 2 {
		t.Errorf("%d bytes arrived with %d credentials", len(b.files.files["a.tar"]), b.grants)
	}
	if b.keys[0] != "mine" || b.keys[1] == "mine" {
		t.Errorf("idempotency keys %v", b.keys)
	}
}

// A new credential must not go to the origin the old one was for.
func TestUploadCredentialStaysAtItsOrigin(t *testing.T) {
	b := newFakeBuilds(t)
	b.maxBody = 1000
	var mu sync.Mutex
	var elsewhere []string
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		elsewhere = append(elsewhere, r.Header.Get("Authorization"))
		w.WriteHeader(404)
	}))
	defer other.Close()
	b.files.fail = func(n int, r *http.Request) (int64, int) {
		if credential := r.Header.Get("Authorization"); credential != "Bearer upload-1" {
			t.Errorf("the first origin got %q", credential)
		}
		if n == 2 {
			b.mu.Lock()
			b.origin = other.URL
			b.mu.Unlock()
			b.revoke()
		}
		return -1, 0
	}
	client := b.server.Client()
	transport := client.Transport.(*http.Transport).Clone()
	transport.TLSClientConfig.InsecureSkipVerify = true // two test servers
	b.client.http.Transport, b.client.stream.Transport = transport, transport
	if err := b.client.Builds.Upload(t.Context(), "bld_1", bytes.NewReader(randomBytes(5000))); err == nil {
		t.Error("the upload went on at another origin")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(elsewhere) == 0 || slices.ContainsFunc(elsewhere, func(c string) bool { return c != "Bearer upload-2" }) {
		t.Errorf("the second origin got %v", elsewhere)
	}
}

func TestBuildUploadFollowsNoRedirect(t *testing.T) {
	b := newFakeBuilds(t)
	b.mux.HandleFunc("PUT /elsewhere", func(http.ResponseWriter, *http.Request) { t.Error("the redirect was followed") })
	b.mux.HandleFunc("PUT /redirect/archives/a.tar", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
	})
	b.origin = b.server.URL + "/redirect"
	err := b.client.Builds.Upload(t.Context(), "bld_1", strings.NewReader("x"))
	if err == nil || strings.Contains(err.Error(), "upload-") {
		t.Errorf("Upload = %v", err)
	}
	b.origin = "http://127.0.0.1:1"
	if err := b.client.Builds.Upload(t.Context(), "bld_1", strings.NewReader("x")); err == nil || !strings.Contains(err.Error(), "invalid address") {
		t.Errorf("an upload without HTTPS: %v", err)
	}
}

func TestBuildsIter(t *testing.T) {
	b := newFakeBuilds(t)
	var got []string
	for build, err := range b.client.Builds.Iter(t.Context(), ListBuildsRequest{Kind: BuildKindPack, Status: BuildStatusFailed}) {
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, build.ID)
	}
	if !slices.Equal(got, []string{"bld_2", "bld_"}) {
		t.Errorf("builds %v", got)
	}
}
