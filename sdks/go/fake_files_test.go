package kibotos

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	connect "connectrpc.com/connect/v2"

	ctrlv1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/rpc/kibotos/ctrl/v1"
	"github.com/felinics/kibotos-sdk/sdks/go/internal/gen/rpc/kibotos/ctrl/v1/ctrlv1connect"
)

// fakeFiles is the file API with failures a test can choose.
type fakeFiles struct {
	fake *fake

	mu       sync.Mutex
	files    map[string][]byte
	queries  []string
	uploads  map[string]*fakeUpload
	requests []string // method and Upload-Complete
	deleted  int

	// fail is called before a request takes effect. With an error, the request
	// ends after it took limit bytes.
	fail          func(n int, r *http.Request) (limit int64, status int)
	noUploads     bool
	readBreakEach int // a download breaks after so many bytes
	damage        bool
	events        chan *ctrlv1.WatchDirResponse
	watchErr      error
}

type fakeUpload struct {
	path       string
	createOnly bool
	data       []byte
	done       bool
}

func newFakeFiles(f *fake) *fakeFiles {
	s := &fakeFiles{fake: f, files: map[string][]byte{}, uploads: map[string]*fakeUpload{}, events: make(chan *ctrlv1.WatchDirResponse, 16)}
	f.files = s
	f.mux.HandleFunc("PUT /archives/{path}", s.guard(s.write)) // of a build
	f.mux.HandleFunc("POST /archives/{path}", s.guard(s.create))
	f.mux.HandleFunc("GET /v1/files", s.guard(s.read))
	f.mux.HandleFunc("PUT /v1/files", s.guard(s.write))
	f.mux.HandleFunc("POST /v1/files", s.guard(s.create))
	f.mux.HandleFunc("PATCH /v1/uploads/{id}", s.guard(s.patch))
	f.mux.HandleFunc("HEAD /v1/uploads/{id}", s.guard(s.head))
	f.mux.HandleFunc("DELETE /v1/uploads/{id}", s.guard(s.cancel))
	return s
}

func fileFailure(w http.ResponseWriter, status int, code, reason string, retryable bool) {
	writeJSON(w, status, map[string]any{"code": code, "detail": map[string]any{
		"reason": "FAILURE_REASON_" + reason, "stage": "FAILURE_STAGE_WRITING_FILE", "retryable": retryable, "message": "it failed",
	}})
}

func (s *fakeFiles) guard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.fake.authorized(r) {
			fileFailure(w, 401, "unauthenticated", "SESSION_EXPIRED", false)
			return
		}
		s.mu.Lock()
		s.requests = append(s.requests, strings.TrimSpace(r.Method+" "+r.Header.Get("Upload-Complete")))
		n, fail := len(s.requests), s.fail
		s.mu.Unlock()
		if strings.HasPrefix(r.URL.Path, "/v1/uploads/") && r.Header.Get("Upload-Draft-Interop-Version") != "11" {
			s.fake.t.Errorf("%s without the version of the protocol", r.Method)
		}
		if fail != nil {
			limit, status := fail(n, r)
			if status > 0 {
				fileFailure(w, status, "unavailable", "UNAVAILABLE", status == 503)
				return
			}
			if limit >= 0 {
				r.Body = io.NopCloser(io.MultiReader(io.LimitReader(r.Body, limit), breakReader{}))
			}
		}
		next(w, r)
	}
}

// breakReader stands for a connection that breaks.
type breakReader struct{}

func (breakReader) Read([]byte) (int, error) { return 0, errBreak }

func (s *fakeFiles) read(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	data, ok := s.files[r.URL.Query().Get("path")]
	breakAfter := s.readBreakEach
	s.mu.Unlock()
	if !ok {
		fileFailure(w, 404, "not_found", "NOT_FOUND", false)
		return
	}
	sum := sha256.Sum256(data)
	w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:8])+`"`)
	w.Header().Set("Content-Type", "application/octet-stream")
	if breakAfter > 0 {
		w = &breakingWriter{w, breakAfter}
	}
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
}

type breakingWriter struct {
	http.ResponseWriter
	left int
}

func (w *breakingWriter) Write(p []byte) (int, error) {
	n := min(w.left, len(p))
	w.ResponseWriter.Write(p[:n])
	if w.left -= n; w.left == 0 {
		w.ResponseWriter.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	}
	return n, nil
}

func (s *fakeFiles) result(w http.ResponseWriter, path string, data []byte) {
	if s.damage {
		data = append([]byte("x"), data...)
	}
	sum := sha256.Sum256(data)
	writeJSON(w, 200, map[string]any{"path": path, "size_bytes": len(data), "sha256": hex.EncodeToString(sum[:])})
}

func (s *fakeFiles) write(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(r.Body)
	if err != nil {
		panic(http.ErrAbortHandler)
	}
	if limit := s.fake.maxBody; limit > 0 && len(data) > limit {
		w.WriteHeader(413)
		return
	}
	query := r.URL.Query()
	if archive := r.PathValue("path"); archive != "" {
		query.Set("path", archive)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queries = append(s.queries, r.URL.RawQuery)
	if _, exists := s.files[query.Get("path")]; exists && query.Get("create_only") == "true" {
		fileFailure(w, 409, "already_exists", "CONFLICT", false)
		return
	}
	s.files[query.Get("path")] = data
	s.result(w, query.Get("path"), data)
}

func (s *fakeFiles) create(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.noUploads {
		fileFailure(w, 405, "unimplemented", "UNSUPPORTED", false)
		return
	}
	id := fmt.Sprintf("%016x", len(s.uploads)+1)
	s.uploads[id] = &fakeUpload{path: cmp.Or(r.PathValue("path"), r.URL.Query().Get("path")), createOnly: r.URL.Query().Get("create_only") == "true"}
	w.Header().Set("Location", "/v1/uploads/"+id)
	w.Header().Set("Upload-Offset", "0")
	w.WriteHeader(201)
}

func (s *fakeFiles) patch(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	u := s.uploads[r.PathValue("id")]
	s.mu.Unlock()
	if u == nil {
		fileFailure(w, 404, "not_found", "NOT_FOUND", false)
		return
	}
	offset, _ := strconv.Atoi(r.Header.Get("Upload-Offset"))
	s.mu.Lock()
	at := len(u.data)
	s.mu.Unlock()
	if offset != at {
		w.Header().Set("Upload-Offset", strconv.Itoa(at))
		fileFailure(w, 409, "aborted", "CONFLICT", false)
		return
	}
	data, err := io.ReadAll(r.Body)
	if limit := s.fake.maxBody; limit > 0 && len(data) > limit {
		w.WriteHeader(413)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	u.data = append(u.data, data...)
	if err != nil {
		panic(http.ErrAbortHandler)
	}
	if r.Header.Get("Upload-Complete") == "?0" {
		w.Header().Set("Upload-Offset", strconv.Itoa(len(u.data)))
		w.WriteHeader(204)
		return
	}
	if _, exists := s.files[u.path]; exists && u.createOnly && !u.done {
		fileFailure(w, 409, "already_exists", "CONFLICT", false)
		return
	}
	u.done = true
	s.files[u.path] = u.data
	s.result(w, u.path, u.data)
}

func (s *fakeFiles) head(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.uploads[r.PathValue("id")]
	if u == nil {
		w.WriteHeader(404)
		return
	}
	w.Header().Set("Upload-Offset", strconv.Itoa(len(u.data)))
	w.WriteHeader(204)
}

func (s *fakeFiles) cancel(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deleted++
	delete(s.uploads, r.PathValue("id"))
	w.WriteHeader(204)
}

func (f *fake) Stat(ctx context.Context, req *ctrlv1.StatRequest) (*ctrlv1.StatResponse, error) {
	switch req.Path {
	case "/dir":
		return &ctrlv1.StatResponse{Entry: &ctrlv1.EntryInfo{Path: "/dir", Name: "dir", Type: ctrlv1.EntryType_ENTRY_TYPE_DIRECTORY, Mode: 0o1777}}, nil
	case "/file":
		return &ctrlv1.StatResponse{Entry: &ctrlv1.EntryInfo{Path: "/file", Name: "file", Type: ctrlv1.EntryType_ENTRY_TYPE_FILE, Mode: 0o644, SizeBytes: 5, Uid: 1000}}, nil
	}
	return nil, failure(connect.CodeNotFound, ctrlv1.FailureReason_FAILURE_REASON_NOT_FOUND, false)
}

func (f *fake) MakeDir(ctx context.Context, req *ctrlv1.MakeDirRequest) (*ctrlv1.MakeDirResponse, error) {
	if req.Path == "/dir" || req.Path == "/file" {
		return nil, failure(connect.CodeAlreadyExists, ctrlv1.FailureReason_FAILURE_REASON_CONFLICT, false)
	}
	return &ctrlv1.MakeDirResponse{}, nil
}

func (f *fake) Remove(ctx context.Context, req *ctrlv1.RemoveRequest) (*ctrlv1.RemoveResponse, error) {
	f.mu.Lock()
	f.calls = append(f.calls, "Remove")
	f.mu.Unlock()
	panic(http.ErrAbortHandler)
}

func (f *fake) WatchDir(ctx context.Context, req *ctrlv1.WatchDirRequest, stream ctrlv1connect.FilesystemServiceWatchDirServerStream) error {
	if req.Path != "/dir" {
		return failure(connect.CodeNotFound, ctrlv1.FailureReason_FAILURE_REASON_NOT_FOUND, false)
	}
	if err := stream.Send(&ctrlv1.WatchDirResponse{Event: &ctrlv1.WatchDirResponse_Started{Started: &ctrlv1.WatchDirStartedEvent{}}}); err != nil {
		return err
	}
	for {
		select {
		case event, ok := <-f.files.events:
			if !ok {
				return f.files.watchErr
			}
			if err := stream.Send(event); err != nil {
				return err
			}
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (f *fake) Screenshot(context.Context, *ctrlv1.ScreenshotRequest) (*ctrlv1.ScreenshotResponse, error) {
	return &ctrlv1.ScreenshotResponse{Format: ctrlv1.ScreenshotFormat_SCREENSHOT_FORMAT_PNG, Width: 1280, Height: 800, Image: []byte("png")}, nil
}

func (f *fake) PerformActions(ctx context.Context, req *ctrlv1.PerformActionsRequest) (*ctrlv1.PerformActionsResponse, error) {
	f.mu.Lock()
	f.calls = append(f.calls, "PerformActions")
	f.performed = append(f.performed, req.Actions)
	limit := time.Duration(-1)
	if deadline, ok := ctx.Deadline(); ok {
		limit = time.Until(deadline)
	}
	f.limits = append(f.limits, limit)
	hook := f.onControl
	f.mu.Unlock()
	if hook != nil {
		if err := hook("PerformActions"); err != nil {
			return nil, err
		}
	}
	for _, action := range req.Actions {
		if wait := action.GetWait(); wait != nil {
			select {
			case <-time.After(time.Duration(wait.DurationMs) * time.Millisecond):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		if action.GetTypeText().GetText() == "break" {
			panic(http.ErrAbortHandler)
		}
	}
	return &ctrlv1.PerformActionsResponse{Pointer: &ctrlv1.ScreenPosition{X: 3, Y: 4}}, nil
}
