package harness

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/coder/websocket"

	ctrlv1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/rpc/kibotos/ctrl/v1"
	v1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/v1"
)

func (c *client) dial(session v1.WorkspaceSession, query string) *websocket.Conn {
	c.t.Helper()
	url := "ws" + strings.TrimPrefix(session.Endpoint, "http") + "/v1/service?" + query
	socket, _, err := websocket.Dial(context10(c.t), url, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + session.Credential}}})
	if err != nil {
		c.t.Fatal(err)
	}
	socket.SetReadLimit(1 << 20)
	return socket
}

// drain reads until the close frame. It returns the application data, whether
// EOF came, and how the connection was closed.
func drain(t *testing.T, socket *websocket.Conn) (data []byte, eof bool, end websocket.CloseError) {
	t.Helper()
	for {
		_, message, err := socket.Read(context10(t))
		if err != nil {
			if errors.As(err, &end) {
				return data, eof, end
			}
			t.Fatalf("no close frame: %v", err)
		}
		switch message[0] {
		case 0:
			data = append(data, message[1:]...)
		case 2:
			eof = true
		}
	}
}

func TestHalfClose(t *testing.T) {
	c := start(t)
	ctx := context10(t)
	target := object{"unix_path": "/run/kibotos/services/digest.sock"}
	session := c.session(c.workspace(object{}).ID, target, object{"tcp_family": "ipv6", "tcp_port": 9000}, object{"tcp_family": "ipv4", "tcp_port": 9002})

	// The service answers only once the client has ended its direction.
	socket := c.dial(session, "unix_path=/run/kibotos/services/digest.sock")
	_ = socket.Write(ctx, websocket.MessageBinary, append([]byte{0}, bytes.Repeat([]byte("a"), 1000)...))
	_ = socket.Write(ctx, websocket.MessageBinary, []byte{1})
	data, eof, end := drain(t, socket)
	if !strings.HasPrefix(string(data), "1000 ") || !eof || end.Code != websocket.StatusNormalClosure {
		t.Errorf("got %q, EOF %v, close %v", data, eof, end)
	}

	// The service ends its direction first; the connection stays open until the
	// client has ended its own.
	socket = c.dial(session, "tcp_family=ipv6&tcp_port=9000")
	for _, want := range []string{"\x00hello from the greeter\n", "\x02"} {
		if _, message, err := socket.Read(ctx); err != nil || string(message) != want {
			t.Fatalf("got %q, %v; want %q", message, err, want)
		}
	}
	_ = socket.Write(ctx, websocket.MessageBinary, []byte("\x00still sending"))
	_ = socket.Write(ctx, websocket.MessageBinary, []byte{1})
	if _, _, end = drain(t, socket); end.Code != websocket.StatusNormalClosure {
		t.Errorf("close %v", end)
	}

	socket = c.dial(session, "tcp_family=ipv4&tcp_port=9002")
	_ = socket.Write(ctx, websocket.MessageBinary, []byte{1})
	if data, eof, end = drain(t, socket); len(data) != 4<<20 || !eof || end.Code != websocket.StatusNormalClosure {
		t.Errorf("got %d bytes, EOF %v, close %v", len(data), eof, end)
	}
}

func TestFrameRules(t *testing.T) {
	c := start(t)
	session := c.session(c.workspace(object{}).ID, object{"tcp_family": "ipv4", "tcp_port": 7})
	for _, test := range []struct {
		name    string
		kind    websocket.MessageType
		message []byte
		code    websocket.StatusCode
		reason  string
	}{
		{"text", websocket.MessageText, []byte("hi"), 1007, "invalid_argument"},
		{"empty", websocket.MessageBinary, nil, 1007, "invalid_argument"},
		{"data without payload", websocket.MessageBinary, []byte{0}, 1007, "invalid_argument"},
		{"half close with payload", websocket.MessageBinary, []byte{1, 1}, 1007, "invalid_argument"},
		{"end of the node", websocket.MessageBinary, []byte{2}, 1007, "invalid_argument"},
		{"unknown opcode", websocket.MessageBinary, []byte{9}, 1007, "invalid_argument"},
		{"too large", websocket.MessageBinary, make([]byte, 32770), 1008, "resource_exhausted"},
		{"far too large", websocket.MessageBinary, make([]byte, 1<<20), 1009, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			socket := c.dial(session, "tcp_family=ipv4&tcp_port=7")
			_ = socket.Write(context10(t), test.kind, test.message)
			_, _, end := drain(t, socket)
			if end.Code != test.code || !strings.Contains(end.Reason, test.reason) {
				t.Errorf("close %v, want %d %s", end, test.code, test.reason)
			}
		})
	}
	if c.violations("") == 0 {
		t.Error("the report has no violations")
	}
	socket := c.dial(session, "tcp_family=ipv4&tcp_port=7")
	c.steer("POST", "/sessions/revoke", object{})
	if _, _, end := drain(t, socket); end.Code != 1008 || !strings.Contains(end.Reason, "permission_denied: data-plane target is no longer active") {
		t.Errorf("close after revocation: %v", end)
	}
}

func TestHandshake(t *testing.T) {
	c := start(t)
	c.violates = true
	session := c.session(c.workspace(object{}).ID,
		object{"tcp_family": "ipv4", "tcp_port": 7}, object{"tcp_family": "ipv4", "tcp_port": 1}, object{"unix_path": "/run/kibotos/services/none.sock"})
	url := session.Endpoint + "/v1/service?"
	for query, status := range map[string]int{
		"tcp_family=ipv4&tcp_port=1":                  http.StatusServiceUnavailable,
		"unix_path=/run/kibotos/services/none.sock":   http.StatusNotFound,
		"tcp_family=ipv4&tcp_port=8080":               http.StatusForbidden,
		"tcp_family=ipv4":                             http.StatusBadRequest,
		"tcp_family=ipv4&tcp_port=7&unix_path=/run/x": http.StatusBadRequest,
		"tcp_family=ipv4&tcp_port=7&tcp_port=7":       http.StatusBadRequest,
	} {
		c.send(status, "GET", url+query, session.Credential, nil, nil)
	}
	c.send(http.StatusUnauthorized, "GET", url+"tcp_family=ipv4&tcp_port=7", "wrong", nil, nil)
	if got := c.send(http.StatusMethodNotAllowed, "POST", url+"tcp_family=ipv4&tcp_port=7", session.Credential, nil, nil); got.Header.Get("Allow") != "GET" {
		t.Error("405 without Allow")
	}
	// A browser sends the credential as a subprotocol.
	offered := "kibotos-dp-credential." + session.Credential
	socket, _, err := websocket.Dial(context10(t), "ws"+strings.TrimPrefix(url, "http")+"tcp_family=ipv4&tcp_port=7", &websocket.DialOptions{Subprotocols: []string{offered}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = socket.CloseNow() }()
	if socket.Subprotocol() != offered {
		t.Errorf("subprotocol %q", socket.Subprotocol())
	}
}

// TestSocketRules checks where the platform connects to Unix sockets.
func TestSocketRules(t *testing.T) {
	c := start(t)
	w := c.workspace(object{})
	const directory = "/run/kibotos/services"
	rpc := connectTo(c.session(w.ID))
	for path, kind := range map[string]ctrlv1.EntryType{directory: ctrlv1.EntryType_ENTRY_TYPE_DIRECTORY, directory + "/echo.sock": ctrlv1.EntryType_ENTRY_TYPE_OTHER} {
		got, err := rpc.Stat(context10(t), &ctrlv1.StatRequest{Path: path})
		entry := got.GetEntry()
		if err != nil || entry.GetType() != kind || entry.GetUid() != 0 || entry.GetGid() != 0 || kind == ctrlv1.EntryType_ENTRY_TYPE_OTHER && entry.GetMode() != 0o600 {
			t.Errorf("stat %s: %v, %v", path, got, err)
		}
	}
	links := pipe(false, "sh", "-c", "ln -s echo.sock link.sock && ln -s . folder && echo x > file.sock")
	links.User, links.WorkingDirectory = "root", directory
	if got := run(t, rpc, links); got.exited.GetExitCode() != 0 {
		t.Fatalf("links: %+v", got)
	}
	for path, want := range map[string]struct {
		status  int
		message string
	}{
		"/run/echo.sock":                {403, "unix service path is outside the managed directory"},
		"/tmp/app.sock":                 {403, "unix service path is outside the managed directory"},
		directory:                       {403, "unix service path is outside the managed directory"},
		directory + "-more/echo.sock":   {403, "unix service path is outside the managed directory"},
		directory + "/link.sock":        {403, "symbolic link"},
		directory + "/folder/echo.sock": {403, "symbolic link"},
		directory + "/file.sock":        {403, "not a socket"},
		directory + "/none.sock":        {404, "does not exist"},
	} {
		session := c.session(w.ID, object{"unix_path": path}) // the session itself is granted
		got := c.send(want.status, "GET", session.Endpoint+"/v1/service?unix_path="+path, session.Credential, nil, nil)
		if !strings.Contains(string(got.body), want.message) || want.status == 403 && !strings.Contains(string(got.body), `"permission_denied"`) {
			t.Errorf("%s: %s", path, got.body)
		}
	}
	for _, name := range []string{"echo", "http", "greeter", "digest", "large"} {
		path := directory + "/" + name + ".sock"
		_ = c.dial(c.session(w.ID, object{"unix_path": path}), "unix_path="+path).CloseNow()
	}
}

func TestHTTPServiceEchoesLargeBodies(t *testing.T) {
	c := start(t)
	socket := c.dial(c.session(c.workspace(object{}).ID, object{"tcp_family": "ipv4", "tcp_port": 8080}), "tcp_family=ipv4&tcp_port=8080")
	want := strings.Repeat("0123456789", 10_000)
	request := fmt.Sprintf("POST /echo HTTP/1.1\r\nHost: workspace\r\nContent-Length: %d\r\n\r\n%s", len(want), want)
	for part := range slices.Chunk([]byte(request), 32768) {
		if err := socket.Write(context10(t), websocket.MessageBinary, append([]byte{0}, part...)); err != nil {
			t.Fatal(err)
		}
	}
	_ = socket.Write(context10(t), websocket.MessageBinary, []byte{1})
	data, _, _ := drain(t, socket)
	response, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(data)), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if got, err := io.ReadAll(response.Body); err != nil || string(got) != want {
		t.Errorf("got %d of %d bytes back, %v", len(got), len(want), err)
	}
}
