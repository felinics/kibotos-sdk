package harness

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	ctrlv1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/rpc/kibotos/ctrl/v1"
	v1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/v1"
)

func TestFiles(t *testing.T) {
	c := start(t)
	session := c.session(c.workspace(object{}).ID)
	url := session.Endpoint + "/v1/files?path=dir/a.txt"
	token := session.Credential
	written := c.send(http.StatusOK, "PUT", url+"&mode=0644", token, nil, strings.NewReader("0123456789"))
	if !strings.Contains(string(written.body), `"path":"/home/user/dir/a.txt"`) || written.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("written: %s %v", written.body, written.Header)
	}
	whole := c.send(http.StatusOK, "GET", url, token, nil, nil)
	for _, test := range []struct {
		header http.Header
		status int
		body   string
		rng    string
	}{
		{http.Header{"Range": {"bytes=2-4"}}, 206, "234", "bytes 2-4/10"},
		{http.Header{"Range": {"bytes=7-"}}, 206, "789", "bytes 7-9/10"},
		{http.Header{"Range": {"bytes=-3"}}, 206, "789", "bytes 7-9/10"},
		{http.Header{"Range": {"bytes=8-99"}}, 206, "89", "bytes 8-9/10"},
		{http.Header{"Range": {"bytes=2-4"}, "If-Range": {whole.Header.Get("ETag")}}, 206, "234", "bytes 2-4/10"},
		{http.Header{"Range": {"bytes=2-4"}, "If-Range": {`"other"`}}, 200, "0123456789", ""},
		{http.Header{"Range": {"bytes=10-"}}, 416, "", "bytes */10"},
		{http.Header{"Range": {"bytes=0-1,3-4"}}, 400, "", ""},
	} {
		got := c.send(test.status, "GET", url, token, test.header, nil)
		if test.body != "" && string(got.body) != test.body || got.Header.Get("Content-Range") != test.rng {
			t.Errorf("%v: %q, Content-Range %q", test.header, got.body, got.Header.Get("Content-Range"))
		}
	}
	c.send(http.StatusConflict, "PUT", url+"&create_only=true", token, nil, strings.NewReader("x"))
	c.send(http.StatusNotFound, "GET", session.Endpoint+"/v1/files?path=none", token, nil, nil)
	c.send(http.StatusForbidden, "PUT", session.Endpoint+"/v1/files?path=/etc/x", token, nil, strings.NewReader("x"))
	c.send(http.StatusOK, "PUT", session.Endpoint+"/v1/files?path=/etc/x&user=root", token, nil, strings.NewReader("x"))
	c.send(http.StatusBadRequest, "GET", session.Endpoint+"/v1/files?path=/etc", token, nil, nil)

	c.steer("PATCH", "/settings", object{"disk_bytes": 1000})
	full := c.send(http.StatusRequestEntityTooLarge, "PUT", url, token, nil, bytes.NewReader(make([]byte, 2000)))
	if !strings.Contains(string(full.body), "FAILURE_REASON_STORAGE_FULL") {
		t.Errorf("full disk: %s", full.body)
	}

	c.steer("POST", "/sessions/expire", nil)
	if got := c.send(http.StatusUnauthorized, "GET", url, token, nil, nil); !strings.Contains(string(got.body), "FAILURE_REASON_SESSION_EXPIRED") {
		t.Errorf("expired: %s", got.body)
	}
}

func TestBodyLimit(t *testing.T) {
	c := start(t)
	c.steer("PATCH", "/settings", object{"max_request_body_bytes": 1000})
	session := c.session(c.workspace(object{}).ID)
	if session.MaxRequestBodyBytes != 1000 {
		t.Errorf("max_request_body_bytes %d", session.MaxRequestBodyBytes)
	}
	url := session.Endpoint + "/v1/files?path=a"
	for name, body := range map[string]io.Reader{"known length": bytes.NewReader(make([]byte, 1001)), "chunked": io.MultiReader(bytes.NewReader(make([]byte, 5000)))} {
		got := c.send(http.StatusRequestEntityTooLarge, "PUT", url, session.Credential, nil, body)
		if got.Header.Get("Content-Type") != "text/html" {
			t.Errorf("%s: %s", name, got.body)
		}
	}
	if c.violations("max_request_body_bytes") != 2 {
		t.Errorf("violations %+v", c.report().Violations)
	}
}

// upload is a client of the resumable upload.
type upload struct {
	*client
	session  v1.WorkspaceSession
	location string
}

func (u *upload) header(fields ...string) http.Header {
	header := http.Header{"Upload-Draft-Interop-Version": {"11"}}
	for i := 0; i < len(fields); i += 2 {
		header.Set(fields[i], fields[i+1])
	}
	return header
}

func (u *upload) create(status int, path string, body string, fields ...string) *answer {
	u.t.Helper()
	got := u.send(status, "POST", u.session.Endpoint+"/v1/files?path="+path, u.session.Credential, u.header(fields...), strings.NewReader(body))
	u.location = u.session.Endpoint + got.Header.Get("Location")
	return got
}

func (u *upload) patch(status int, offset, complete, body string, fields ...string) *answer {
	u.t.Helper()
	header := u.header(append(fields, "Upload-Offset", offset, "Upload-Complete", complete, "Content-Type", "application/partial-upload")...)
	return u.send(status, "PATCH", u.location, u.session.Credential, header, strings.NewReader(body))
}

func (u *upload) offset() string {
	u.t.Helper()
	return u.send(http.StatusNoContent, "HEAD", u.location, u.session.Credential, u.header(), nil).Header.Get("Upload-Offset")
}

func (a *answer) state(t *testing.T, complete, offset string) {
	t.Helper()
	if a.Header.Get("Upload-Complete") != complete || a.Header.Get("Upload-Offset") != offset {
		t.Errorf("status %d: Upload-Complete %q, Upload-Offset %q; want %q, %q", a.StatusCode, a.Header.Get("Upload-Complete"), a.Header.Get("Upload-Offset"), complete, offset)
	}
}

func TestResumableUpload(t *testing.T) {
	c := start(t)
	u := &upload{client: c, session: c.session(c.workspace(object{}).ID)}
	created := u.create(http.StatusCreated, "big.bin", "abc", "Upload-Complete", "?0", "Upload-Length", "10")
	created.state(t, "?0", "3")
	if created.Header.Get("Upload-Limit") != "max-age=3600" {
		t.Errorf("Upload-Limit %q", created.Header.Get("Upload-Limit"))
	}
	u.patch(http.StatusNoContent, "3", "?0", "def").state(t, "?0", "6")
	// Nothing is at the path before the upload is complete.
	c.send(http.StatusNotFound, "GET", u.session.Endpoint+"/v1/files?path=big.bin", u.session.Credential, nil, nil)

	wrong := u.patch(http.StatusConflict, "3", "?0", "xxx")
	wrong.state(t, "?0", "6")
	if !strings.Contains(string(wrong.body), `"aborted"`) {
		t.Errorf("offset mismatch: %s", wrong.body)
	}

	// A part that breaks off keeps the bytes that arrived.
	c.steer("POST", "/faults", object{"operation": "appendUpload", "break_request_after_bytes": 2})
	header := u.header("Upload-Offset", "6", "Upload-Complete", "?1", "Content-Type", "application/partial-upload")
	if _, err := c.do("PATCH", u.location, u.session.Credential, header, strings.NewReader("ghij")); err == nil {
		t.Fatal("the connection was not broken")
	}
	if got := u.offset(); got != "8" {
		t.Fatalf("offset %s after the break, want 8", got)
	}
	done := u.patch(http.StatusOK, "8", "?1", "ij")
	done.state(t, "?1", "")
	digest := sha256.Sum256([]byte("abcdefghij"))
	var result struct {
		Path   string
		SHA256 string
	}
	_ = json.Unmarshal(done.body, &result)
	if result.SHA256 != hex.EncodeToString(digest[:]) || result.Path != "/home/user/big.bin" {
		t.Errorf("result %s", done.body)
	}
	if again := u.patch(http.StatusOK, "10", "?1", ""); string(again.body) != string(done.body) {
		t.Errorf("replay %s", again.body)
	}
	u.patch(http.StatusBadRequest, "10", "?0", "")
	if got := c.send(http.StatusOK, "GET", u.session.Endpoint+"/v1/files?path=big.bin", u.session.Credential, nil, nil); string(got.body) != "abcdefghij" {
		t.Errorf("content %q", got.body)
	}

	// Content past the recorded length ends the upload.
	u.create(http.StatusCreated, "b", "", "Upload-Complete", "?0", "Upload-Length", "2")
	u.patch(http.StatusBadRequest, "0", "?0", "abc").state(t, "?0", "")
	u.patch(http.StatusNotFound, "0", "?0", "a")

	// create_only is checked at the start and at the end.
	u.create(http.StatusCreated, "c&create_only=1", "", "Upload-Complete", "?0")
	c.send(http.StatusOK, "PUT", u.session.Endpoint+"/v1/files?path=c", u.session.Credential, nil, strings.NewReader("mine"))
	u.patch(http.StatusConflict, "0", "?1", "theirs").state(t, "?1", "")
	u.patch(http.StatusNotFound, "0", "?1", "")
	u.create(http.StatusConflict, "c&create_only=1", "", "Upload-Complete", "?0").state(t, "?0", "")

	// A whole file in the creation, and the end of all uploads with the execution.
	u.create(http.StatusOK, "d", "whole", "Upload-Complete", "?1").state(t, "?1", "")
	u.create(http.StatusCreated, "e", "x", "Upload-Complete", "?0")
	c.steer("POST", "/workspaces/"+u.session.WorkspaceID+"/restart", nil)
	u.session = c.session(u.session.WorkspaceID)
	u.patch(http.StatusNotFound, "1", "?0", "y")

	if n := len(c.report().Violations); n != 0 {
		t.Errorf("%d violations: %+v", n, c.report().Violations)
	}
	u.create(http.StatusBadRequest, "f", "")
	u.create(http.StatusBadRequest, "f", "", "Upload-Complete", "yes")
	u.create(http.StatusUnsupportedMediaType, "f", "", "Upload-Complete", "?0", "Content-Encoding", "gzip")
	if c.violations("Upload-Complete") < 2 || c.violations("Content-Encoding") != 1 {
		t.Errorf("violations %+v", c.report().Violations)
	}
}

func TestFilesystem(t *testing.T) {
	c := start(t)
	ctx := context10(t)
	session := c.session(c.workspace(object{}).ID)
	rpc := connectTo(session)
	watch, err := rpc.WatchDir(ctx, &ctrlv1.WatchDirRequest{Path: "/workspace", IncludeEntry: true})
	if err != nil {
		t.Fatal(err)
	}
	if first, err := watch.Receive(); err != nil || first.GetStarted() == nil {
		t.Fatalf("first event %v, %v", first, err)
	}
	c.send(http.StatusOK, "PUT", session.Endpoint+"/v1/files?path=/workspace/a", session.Credential, nil, strings.NewReader("x"))
	if _, err := rpc.Move(ctx, &ctrlv1.MoveRequest{Source: "/workspace/a", Destination: "/workspace/b"}); err != nil {
		t.Fatal(err)
	}
	if _, err := rpc.Remove(ctx, &ctrlv1.RemoveRequest{Path: "/workspace/b"}); err != nil {
		t.Fatal(err)
	}
	var seen []string
	for len(seen) < 5 {
		event, err := watch.Receive()
		if err != nil {
			t.Fatal(err)
		}
		if change := event.GetFilesystem(); change != nil {
			seen = append(seen, strings.TrimPrefix(change.GetType().String(), "FILESYSTEM_EVENT_TYPE_")+" "+change.GetPath())
			if gone := change.GetEntry() == nil; !gone && change.GetEntry().GetPath() != change.GetPath() {
				t.Errorf("entry %v", change.GetEntry())
			}
		}
	}
	if got := strings.Join(seen, ", "); got != "CREATE /workspace/a, WRITE /workspace/a, RENAME /workspace/a, CREATE /workspace/b, REMOVE /workspace/b" {
		t.Errorf("events: %s", got)
	}
	_, err = rpc.Stat(ctx, &ctrlv1.StatRequest{Path: "/workspace/none"})
	wantFailure(t, err, "not_found", "FAILURE_REASON_NOT_FOUND")
	_, err = rpc.ListDir(ctx, &ctrlv1.ListDirRequest{Path: "/workspace"})
	wantFailure(t, err, "invalid_argument", "FAILURE_REASON_INVALID_REQUEST")
	_, _ = rpc.MakeDir(ctx, &ctrlv1.MakeDirRequest{Path: "/workspace/d"})
	_, err = rpc.MakeDir(ctx, &ctrlv1.MakeDirRequest{Path: "/workspace/d"})
	wantFailure(t, err, "already_exists", "FAILURE_REASON_CONFLICT")
	link, err := rpc.Stat(ctx, &ctrlv1.StatRequest{Path: "link"})
	if err != nil || link.GetEntry().GetSymlinkTarget() != "/etc/hostname" {
		t.Errorf("link %v, %v", link, err)
	}
	// Revoking the session ends the stream.
	c.steer("POST", "/sessions/revoke", object{"workspace_id": session.WorkspaceID})
	for err == nil {
		_, err = watch.Receive()
	}
	wantFailure(t, err, "permission_denied", "FAILURE_REASON_SESSION_REVOKED")
}
