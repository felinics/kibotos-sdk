package kibotos

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	connect "connectrpc.com/connect/v2"

	ctrlv1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/rpc/kibotos/ctrl/v1"
)

func randomBytes(n int) []byte {
	out := make([]byte, n)
	rand.NewChaCha8([32]byte{1}).Read(out)
	return out
}

// unseekable hides that a reader can be read again.
type unseekable struct{ io.Reader }

func TestWriteAndReadFile(t *testing.T) {
	f := newFake(t)
	s := newFakeFiles(f)
	files := f.ws.Files.As("root")
	if err := files.WriteFile(t.Context(), "/app/a b.txt", []byte("hello"), 0o644|fs.ModeSetuid); err != nil {
		t.Fatal(err)
	}
	if want := "mode=4644&path=%2Fapp%2Fa%20b.txt&user=root"; s.queries[0] != want && s.queries[0] != strings.ReplaceAll(want, "%20", "+") {
		t.Errorf("query = %s", s.queries[0])
	}
	if data, err := files.ReadFile(t.Context(), "/app/a b.txt"); err != nil || string(data) != "hello" {
		t.Errorf("ReadFile = %q, %v", data, err)
	}
	if err := files.WriteFile(t.Context(), "/empty", nil, 0o600); err != nil {
		t.Error(err)
	}
	if data, err := files.ReadFile(t.Context(), "/empty"); err != nil || len(data) != 0 {
		t.Errorf("ReadFile = %q, %v", data, err)
	}
	if _, err := files.ReadFile(t.Context(), "/missing"); !errors.Is(err, fs.ErrNotExist) || !IsNotFound(err) {
		t.Errorf("ReadFile = %v", err)
	}
	if err := files.WriteFile(t.Context(), "/empty", nil, 0o600, WithCreateOnly()); !errors.Is(err, fs.ErrExist) {
		t.Errorf("WriteFile = %v", err)
	}
}

func TestOpenRange(t *testing.T) {
	f := newFake(t)
	s := newFakeFiles(f)
	s.files["/f"] = []byte("0123456789")
	s.files["/empty"] = nil
	if file, err := f.ws.Files.OpenRange(t.Context(), "/empty", 0, 0); err != nil || file.TotalSize != 0 || file.ETag == "" {
		t.Errorf("OpenRange of an empty file = %+v, %v", file, err)
	}
	etag := ""
	for _, tt := range []struct {
		offset, length int64
		want           string
	}{{0, -1, "0123456789"}, {3, -1, "3456789"}, {3, 4, "3456"}, {8, 100, "89"}, {0, 1, "0"}, {0, 0, ""}, {5, 0, ""}} {
		file, err := f.ws.Files.OpenRange(t.Context(), "/f", tt.offset, tt.length)
		if err != nil {
			t.Fatal(err)
		}
		if err := iotest.TestReader(file, []byte(tt.want)); err != nil || file.Size != int64(len(tt.want)) {
			t.Errorf("OpenRange(%d, %d): size %d, %v", tt.offset, tt.length, file.Size, err)
		}
		if etag == "" {
			etag = file.ETag
		}
		if file.TotalSize != 10 || file.ETag != etag || etag == "" {
			t.Errorf("OpenRange(%d, %d): total size %d, ETag %q", tt.offset, tt.length, file.TotalSize, file.ETag)
		}
		file.Close()
	}
	if _, err := f.ws.Files.OpenRange(t.Context(), "/f", 10, -1); err == nil {
		t.Error("a range behind the end was opened")
	}
}

func TestRelativePathsStayAsTheyAre(t *testing.T) {
	f := newFake(t)
	s := newFakeFiles(f)
	if err := f.ws.Files.WriteFile(t.Context(), "notes/../a.txt", []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.files["notes/../a.txt"]; !ok {
		t.Errorf("files: %v", s.files)
	}
	if data, err := f.ws.Files.ReadFile(t.Context(), "notes/../a.txt"); err != nil || string(data) != "x" {
		t.Errorf("ReadFile = %q, %v", data, err)
	}
	var dir string
	f.onStart = func(req *ctrlv1.StartRequest) (*fakeProcess, error) {
		dir = req.WorkingDirectory
		return newFakeProcess().exit(0), nil
	}
	cmd := f.ws.Command("true")
	cmd.Dir = "project"
	if err := cmd.Run(t.Context()); err != nil || dir != "project" {
		t.Errorf("Run = %v in %q", err, dir)
	}
}

func TestDownloadContinues(t *testing.T) {
	f := newFake(t)
	s := newFakeFiles(f)
	s.files["/big"] = randomBytes(1 << 20)
	s.readBreakEach = 100_000
	data, err := f.ws.Files.ReadFile(t.Context(), "/big")
	if err != nil || !bytes.Equal(data, s.files["/big"]) {
		t.Errorf("%d bytes, %v", len(data), err)
	}
	if n := len(s.requests); n != 11 {
		t.Errorf("%d requests, want 11", n)
	}
}

func TestDownloadOfAChangedFile(t *testing.T) {
	f := newFake(t)
	s := newFakeFiles(f)
	s.files["/f"] = randomBytes(300_000)
	s.readBreakEach = 100_000
	file, err := f.ws.Files.Open(t.Context(), "/f")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	s.mu.Lock()
	s.files["/f"] = []byte("something else")
	s.mu.Unlock()
	if _, err := io.ReadAll(file); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Errorf("error = %v", err)
	}
}

func TestUploadSmallFiles(t *testing.T) {
	f := newFake(t)
	f.maxBody = 1000
	s := newFakeFiles(f)
	path := filepath.Join(t.TempDir(), "f")
	content := randomBytes(1000)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	for name, r := range map[string]io.Reader{"/file": file, "/reader": unseekable{bytes.NewReader(content[:999])}} {
		if err := f.ws.Files.Upload(t.Context(), name, r); err != nil {
			t.Error(err)
		}
	}
	if !bytes.Equal(s.files["/file"], content) || !bytes.Equal(s.files["/reader"], content[:999]) {
		t.Error("the content is different")
	}
	if !slices.Equal(s.requests, []string{"PUT", "PUT"}) {
		t.Errorf("requests: %v", s.requests)
	}
}

func TestUploadStartsWhereTheReaderIs(t *testing.T) {
	f := newFake(t)
	s := newFakeFiles(f)
	r := strings.NewReader("skip this")
	r.Seek(5, io.SeekStart)
	s.fail = func(n int, _ *http.Request) (int64, int) {
		if n == 1 {
			return 2, 0
		}
		return -1, 0
	}
	if err := f.ws.Files.Upload(t.Context(), "/f", r); err != nil || string(s.files["/f"]) != "this" {
		t.Errorf("Upload = %v, content %q", err, s.files["/f"])
	}
}

func TestUploadInParts(t *testing.T) {
	content := randomBytes(1<<20 + 17)
	for name, r := range map[string]func() io.Reader{
		"seekable":   func() io.Reader { return bytes.NewReader(content) },
		"unseekable": func() io.Reader { return unseekable{bytes.NewReader(content)} },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.maxBody = 100_000
			s := newFakeFiles(f)
			// Break every other part somewhere in the middle, lose some
			// answers, and refuse some requests.
			s.fail = func(n int, r *http.Request) (int64, int) {
				switch {
				case r.Method == "PATCH" && n%4 == 1:
					return int64(n) * 1000, 0
				case n%7 == 0:
					return -1, 503
				}
				return -1, 0
			}
			if err := f.ws.Files.Upload(t.Context(), "/big", r()); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(s.files["/big"], content) {
				t.Error("the content is different")
			}
			if s.requests[0] != "POST ?0" || slices.Contains(s.requests, "PUT") || !slices.Contains(s.requests, "HEAD") || s.deleted != 0 {
				t.Errorf("requests: %v", s.requests)
			}
		})
	}
}

func TestUploadSurvivesARevokedSession(t *testing.T) {
	f := newFake(t)
	f.maxBody = 1000
	s := newFakeFiles(f)
	s.fail = func(n int, _ *http.Request) (int64, int) {
		if n == 3 {
			f.revoke()
		}
		return -1, 0
	}
	content := randomBytes(5500)
	if err := f.ws.Files.Upload(t.Context(), "/f", bytes.NewReader(content)); err != nil || !bytes.Equal(s.files["/f"], content) {
		t.Errorf("Upload = %v", err)
	}
	if n := f.issuedSessions(); n != 2 {
		t.Errorf("%d sessions", n)
	}
}

func TestUploadOfABrokenSource(t *testing.T) {
	broken := errors.New("disk is broken")
	f := newFake(t)
	f.maxBody = 1000
	s := newFakeFiles(f)
	source := io.MultiReader(bytes.NewReader(randomBytes(2500)), iotest.ErrReader(broken))
	if err := f.ws.Files.Upload(t.Context(), "/f", source); !errors.Is(err, broken) {
		t.Errorf("Upload = %v", err)
	}
	if s.deleted != 1 || len(s.files) != 0 {
		t.Errorf("%d uploads canceled, files %v", s.deleted, s.files)
	}
}

func TestUploadOfAShrinkingFile(t *testing.T) {
	f := newFake(t)
	newFakeFiles(f)
	path := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(path, randomBytes(100_000), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	source := &shrinking{file}
	if err := f.ws.Files.Upload(t.Context(), "/f", source); !errors.Is(err, errUploadShrunk) {
		t.Errorf("Upload = %v", err)
	}
}

type shrinking struct{ *os.File }

func (s *shrinking) Read(p []byte) (int, error) {
	n, err := s.File.Read(p[:min(len(p), 1000)])
	s.File.Truncate(5000)
	os.Truncate(s.Name(), 5000)
	return n, err
}

func TestUploadWithoutPartsSupport(t *testing.T) {
	content := randomBytes(uploadPart + 1000)
	f := newFake(t)
	s := newFakeFiles(f)
	s.noUploads = true
	if err := f.ws.Files.Upload(t.Context(), "/f", unseekable{bytes.NewReader(content)}); err != nil || !bytes.Equal(s.files["/f"], content) {
		t.Errorf("Upload = %v", err)
	}
	f.maxBody = 1000
	f.revoke()
	if err := f.ws.Files.Upload(t.Context(), "/g", bytes.NewReader(content)); err != nil {
		// The first call may still use the limit of the old session.
		t.Logf("Upload = %v", err)
	}
	f.ws.sessions.reset()
	if err := f.ws.Files.Upload(t.Context(), "/g", bytes.NewReader(content)); !IsCapabilityUnavailable(err) && !isUploadUnsupported(err) {
		t.Errorf("Upload = %v", err)
	}
}

func TestUploadChecksWhatArrived(t *testing.T) {
	f := newFake(t)
	s := newFakeFiles(f)
	s.damage = true
	if err := f.ws.Files.Upload(t.Context(), "/f", strings.NewReader("abc")); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Errorf("Upload = %v", err)
	}
}

func TestCreateOnlyIsNotRepeated(t *testing.T) {
	f := newFake(t)
	s := newFakeFiles(f)
	s.fail = func(int, *http.Request) (int64, int) { return 0, 0 }
	if err := f.ws.Files.WriteFile(t.Context(), "/f", []byte("abc"), 0o600, WithCreateOnly()); !IsConnectionError(err) {
		t.Errorf("WriteFile = %v", err)
	}
	if len(s.requests) != 1 {
		t.Errorf("requests: %v", s.requests)
	}
}

func TestUploadCanceled(t *testing.T) {
	f := newFake(t)
	f.maxBody = 1000
	s := newFakeFiles(f)
	ctx, cancel := context.WithCancel(t.Context())
	s.fail = func(n int, _ *http.Request) (int64, int) {
		if n == 3 {
			cancel()
			return 10, 0
		}
		return -1, 0
	}
	if err := f.ws.Files.Upload(ctx, "/f", bytes.NewReader(randomBytes(5000))); !errors.Is(err, context.Canceled) {
		t.Errorf("Upload = %v", err)
	}
	if s.deleted != 1 {
		t.Error("the upload was not canceled")
	}
}

func TestStatAndMkdirAll(t *testing.T) {
	f := newFake(t)
	info, err := f.ws.Files.Stat(t.Context(), "/dir")
	if err != nil || !info.IsDir() || info.Mode != 0o777|fs.ModeSticky || info.Name != "dir" {
		t.Errorf("Stat = %+v, %v", info, err)
	}
	for path, ok := range map[string]bool{"/new": true, "/dir": true, "/file": false} {
		if err := f.ws.Files.MkdirAll(t.Context(), path, 0o755); (err == nil) != ok {
			t.Errorf("MkdirAll(%s) = %v", path, err)
		}
	}
	if err := f.ws.Files.Remove(t.Context(), "/file"); !IsConnectionError(err) || f.called("Remove") != 1 {
		t.Errorf("Remove = %v after %d calls", err, f.called("Remove"))
	}
	for _, depth := range []int{0, 65} {
		if _, err := f.ws.Files.ReadTree(t.Context(), "/dir", depth); err == nil || !strings.Contains(err.Error(), "between 1 and 64") {
			t.Errorf("ReadTree with depth %d: %v", depth, err)
		}
	}
}

func TestWatch(t *testing.T) {
	f := newFake(t)
	s := newFakeFiles(f)
	event := func(kind ctrlv1.FilesystemEventType, path string, entry *ctrlv1.EntryInfo) {
		s.events <- &ctrlv1.WatchDirResponse{Event: &ctrlv1.WatchDirResponse_Filesystem{Filesystem: &ctrlv1.FilesystemEvent{Type: kind, Path: path, Entry: entry}}}
	}
	watch := f.ws.Files.Watch(t.Context(), "/dir")
	event(ctrlv1.FilesystemEventType_FILESYSTEM_EVENT_TYPE_CREATE, "/dir/a", &ctrlv1.EntryInfo{Name: "a", Type: ctrlv1.EntryType_ENTRY_TYPE_FILE})
	s.events <- &ctrlv1.WatchDirResponse{Event: &ctrlv1.WatchDirResponse_Heartbeat{Heartbeat: &ctrlv1.WatchDirHeartbeatEvent{}}}
	event(ctrlv1.FilesystemEventType_FILESYSTEM_EVENT_TYPE_REMOVE, "/dir/a", nil)
	s.watchErr = failure(connect.CodeResourceExhausted, ctrlv1.FailureReason_FAILURE_REASON_RESOURCE_EXHAUSTED, false)
	close(s.events)
	var got []FileEvent
	var last error
	for event, err := range watch {
		if err != nil {
			last = err
			break
		}
		got = append(got, event)
	}
	if len(got) != 2 || got[0].Type != FileEventCreate || got[0].Entry == nil || got[0].Entry.Name != "a" ||
		got[1].Type != FileEventRemove || got[1].Path != "/dir/a" || got[1].Entry != nil {
		t.Errorf("events: %+v", got)
	}
	if !IsResourceExhausted(last) {
		t.Errorf("the watch ended with %v", last)
	}
	for _, err := range f.ws.Files.Watch(t.Context(), "/missing") {
		if !IsNotFound(err) {
			t.Errorf("Watch = %v", err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	s.events = make(chan *ctrlv1.WatchDirResponse)
	watch = f.ws.Files.Watch(ctx, "/dir")
	cancel()
	for _, err := range watch {
		if err != context.Canceled {
			t.Errorf("Watch = %v", err)
		}
	}
}
