package kibotos

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/net/nettest"

	v1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/v1"
)

// serve answers service connections with handle. It returns when the service
// has ended its direction; the close frame follows once the client did too.
func (f *fake) serve(handle func(target string, conn net.Conn)) {
	f.mux.HandleFunc("GET /v1/service", func(w http.ResponseWriter, r *http.Request) {
		if !f.authorized(r) {
			fileFailure(w, 401, "unauthenticated", "SESSION_EXPIRED", false)
			return
		}
		query := r.URL.Query()
		target := query.Get("tcp_family") + ":" + query.Get("tcp_port") + query.Get("unix_path")
		if strings.HasSuffix(target, ":1") {
			fileFailure(w, 503, "unavailable", "UNAVAILABLE", false)
			return
		}
		socket, err := websocket.Accept(w, r, nil)
		if err != nil {
			f.t.Error(err)
			return
		}
		defer socket.CloseNow()
		socket.SetReadLimit(1 << 20)
		inside, service := tcpPair(f.t)
		go func() {
			handle(target, service)
		}()
		defer inside.Close()
		up := make(chan error, 1)
		go func() {
			for {
				_, message, err := socket.Read(context.Background())
				if err != nil {
					up <- err
					return
				}
				switch {
				case message[0] == 0 && len(message) > 1 && len(message) <= 32769:
					if _, err := inside.Write(message[1:]); err != nil {
						up <- err
						return
					}
				case len(message) == 1 && message[0] == 1:
					inside.CloseWrite()
					up <- nil
					return
				default:
					f.t.Errorf("invalid message of %d bytes", len(message))
				}
			}
		}()
		buffer := make([]byte, 32769)
		for {
			n, err := inside.Read(buffer[1:])
			if n > 0 {
				buffer[0] = 0
				if err := socket.Write(context.Background(), websocket.MessageBinary, buffer[:1+n]); err != nil {
					return
				}
			}
			if err == io.EOF {
				break
			}
			if err != nil {
				socket.Close(websocket.StatusGoingAway, "unavailable: guest data plane is unavailable")
				return
			}
		}
		socket.Write(context.Background(), websocket.MessageBinary, []byte{2})
		if err := <-up; err == nil {
			socket.Close(websocket.StatusNormalClosure, "")
		}
	})
}

func tcpPair(t testing.TB) (*net.TCPConn, *net.TCPConn) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	a, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	b, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	return a.(*net.TCPConn), b.(*net.TCPConn)
}

func echoService(_ string, conn net.Conn) {
	io.Copy(conn, conn)
	conn.Close()
}

func TestConnBehavesLikeANetConn(t *testing.T) {
	f := newFake(t)
	services := make(chan net.Conn, 1)
	f.serve(func(_ string, conn net.Conn) { services <- conn })
	nettest.TestConn(t, func() (c1, c2 net.Conn, stop func(), err error) {
		c1, err = f.ws.DialContext(t.Context(), "tcp", "127.0.0.1:5432")
		if err != nil {
			return nil, nil, nil, err
		}
		c2 = <-services
		return c1, c2, func() { c1.Close(); c2.Close() }, nil
	})
}

func TestConnHalfClose(t *testing.T) {
	f := newFake(t)
	f.serve(func(_ string, conn net.Conn) {
		data, _ := io.ReadAll(conn) // answers only after the end of the question
		fmt.Fprintf(conn, "%d bytes", len(data))
		conn.Close()
	})
	ctx, cancel := context.WithCancel(t.Context())
	conn, err := f.ws.DialContext(ctx, "tcp", "localhost:80")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	cancel() // limits only the connecting
	question := randomBytes(3 << 20)
	if n, err := conn.Write(question); n != len(question) || err != nil {
		t.Fatalf("Write = %d, %v", n, err)
	}
	if err := conn.(interface{ CloseWrite() error }).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	if answer, err := io.ReadAll(conn); err != nil || string(answer) != "3145728 bytes" {
		t.Errorf("answer %q, %v", answer, err)
	}
	if _, err := conn.Write([]byte("more")); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("Write after CloseWrite = %v", err)
	}
	if conn.RemoteAddr().String() != "127.0.0.1:80" || conn.RemoteAddr().Network() != "tcp" {
		t.Errorf("RemoteAddr = %v", conn.RemoteAddr())
	}
}

func TestConnReadsOnAfterTheServiceEnded(t *testing.T) {
	f := newFake(t)
	received := make(chan string, 1)
	f.serve(func(_ string, conn net.Conn) {
		io.WriteString(conn, "bye")
		conn.(*net.TCPConn).CloseWrite()
		data, _ := io.ReadAll(conn)
		received <- string(data)
	})
	conn, err := f.ws.DialContext(t.Context(), "unix", "/run/x.sock")
	if err != nil {
		t.Fatal(err)
	}
	if data, err := io.ReadAll(conn); err != nil || string(data) != "bye" {
		t.Errorf("read %q, %v", data, err)
	}
	if _, err := conn.Write([]byte("one more thing")); err != nil {
		t.Error(err)
	}
	if err := conn.Close(); err != nil {
		t.Error(err)
	}
	if got := <-received; got != "one more thing" {
		t.Errorf("the service received %q", got)
	}
	if _, err := conn.Read(make([]byte, 1)); !errors.Is(err, net.ErrClosed) {
		t.Errorf("Read = %v", err)
	}
	if err := conn.Close(); !errors.Is(err, net.ErrClosed) {
		t.Errorf("second Close = %v", err)
	}
}

func TestConnFailures(t *testing.T) {
	f := newFake(t)
	f.mux.HandleFunc("GET /v1/service", func(w http.ResponseWriter, r *http.Request) {
		socket, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		socket.Write(t.Context(), websocket.MessageBinary, []byte("\x00abc"))
		switch r.URL.Query().Get("tcp_port") {
		case "1001":
			socket.Close(websocket.StatusGoingAway, "unavailable: guest data plane is unavailable")
		case "1008":
			socket.Close(websocket.StatusPolicyViolation, "permission_denied: data-plane target is no longer active")
		case "1009":
			socket.Close(websocket.StatusMessageTooBig, "read limited at 1 bytes")
		default:
			socket.CloseNow()
		}
	})
	for port, check := range map[string]func(error) bool{
		"1001": IsRetryable, "1008": IsPermissionDenied, "1009": func(err error) bool { return HasCode(err, "unknown") }, "1": IsConnectionError,
	} {
		conn, err := f.ws.DialContext(t.Context(), "tcp", "127.0.0.1:"+port)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(conn)
		if string(data) != "abc" || !check(err) {
			t.Errorf("%s: read %q, %v", port, data, err)
		}
		if _, err := conn.Write([]byte("x")); err == nil {
			t.Errorf("%s: Write works", port)
		}
		conn.Close()
	}
}

func TestDialErrors(t *testing.T) {
	f := newFake(t)
	f.serve(echoService)
	for _, address := range [][2]string{
		{"tcp", "example.com:80"}, {"tcp", "10.0.0.1:80"}, {"tcp", "127.0.0.1"}, {"tcp", "127.0.0.1:99999"},
		{"tcp4", "[::1]:80"}, {"tcp6", "127.0.0.1:80"}, {"udp", "127.0.0.1:53"}, {"unix", "relative.sock"},
	} {
		if _, err := f.ws.DialContext(t.Context(), address[0], address[1]); err == nil {
			t.Errorf("%v was accepted", address)
		}
	}
	if n := f.issuedSessions(); n != 0 {
		t.Errorf("%d sessions for invalid addresses", n)
	}
	_, err := f.ws.DialContext(t.Context(), "tcp", "127.0.0.1:1")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "unavailable" || !strings.Contains(err.Error(), "127.0.0.1:1") {
		t.Errorf("error = %v", err)
	}
}

func TestDialTargets(t *testing.T) {
	f := newFake(t)
	f.serve(func(target string, conn net.Conn) { io.WriteString(conn, target); conn.Close() })
	for address, want := range map[[2]string]string{
		{"tcp", "127.0.0.1:80"}: "ipv4:80", {"tcp", "localhost:81"}: "ipv4:81", {"tcp", "workspace:82"}: "ipv4:82",
		{"tcp6", "localhost:83"}: "ipv6:83", {"tcp", "[::1]:84"}: "ipv6:84", {"tcp4", "localhost:https"}: "ipv4:443",
		{"unix", "/run/a b.sock"}: ":/run/a b.sock",
	} {
		conn, err := f.ws.DialContext(t.Context(), address[0], address[1])
		if err != nil {
			t.Errorf("%v: %v", address, err)
			continue
		}
		if got, err := io.ReadAll(conn); err != nil || string(got) != want {
			t.Errorf("%v reached %q, %v; want %q", address, got, err, want)
		}
		conn.Close()
	}
	target := v1.ServiceTarget{TCPFamily: v1.LoopbackAddressFamilyIpv4, TCPPort: 80}
	f.revoke()
	if conn, err := f.ws.DialContext(t.Context(), "tcp", "127.0.0.1:80"); err != nil {
		t.Errorf("after the session was revoked: %v", err)
	} else {
		conn.Close()
	}
	if last := f.requests[len(f.requests)-1]; len(last.ServiceTargets) != 1 || last.ServiceTargets[0] != target {
		t.Errorf("last session request: %+v", last)
	}
}

func TestConnSlowReader(t *testing.T) {
	f := newFake(t)
	content := randomBytes(4 << 20)
	f.serve(func(_ string, conn net.Conn) { conn.Write(content); conn.Close() })
	conn, err := f.ws.DialContext(t.Context(), "tcp", "127.0.0.1:80")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	time.Sleep(50 * time.Millisecond)
	in := conn.(*serviceConn).in
	in.mu.Lock()
	buffered := len(in.buffer)
	in.mu.Unlock()
	if buffered > connBuffer {
		t.Errorf("%d bytes are buffered", buffered)
	}
	if got, err := io.ReadAll(conn); err != nil || !bytes.Equal(got, content) {
		t.Errorf("read %d bytes, %v", len(got), err)
	}
}

func webServer(t *testing.T, f *fake) {
	inside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		fmt.Fprintf(w, "%s %s %s", r.Method, r.URL.Path, body)
	}))
	t.Cleanup(inside.Close)
	f.serve(func(_ string, conn net.Conn) {
		to, err := net.Dial("tcp", inside.Listener.Addr().String())
		if err != nil {
			t.Error(err)
			return
		}
		bridge(conn, to)
		conn.Close()
		to.Close()
	})
}

func TestHTTPThroughDialContext(t *testing.T) {
	f := newFake(t)
	webServer(t, f)
	client := &http.Client{Transport: &http.Transport{DialContext: f.ws.DialContext}}
	defer client.CloseIdleConnections()
	for range 3 {
		response, err := client.Post("http://workspace:8080/path", "text/plain", strings.NewReader("body"))
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(response.Body)
		response.Body.Close()
		if err != nil || string(body) != "POST /path body" {
			t.Errorf("answer %q, %v", body, err)
		}
	}
}

func TestForwardPort(t *testing.T) {
	f := newFake(t)
	webServer(t, f)
	forward, err := f.ws.ForwardPort(t.Context(), 8080, "")
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: &http.Transport{}}
	response, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/hello", forward.LocalPort()))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if string(body) != "GET /hello " || forward.Err() != nil || forward.Addr().String() != fmt.Sprintf("127.0.0.1:%d", forward.LocalPort()) {
		t.Errorf("answer %q, %v", body, forward.Err())
	}
	closed := make(chan error, 1)
	go func() { closed <- forward.Close() }() // also with an idle connection
	select {
	case err := <-closed:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Close hangs")
	}
	if _, err := net.Dial("tcp", forward.Addr().String()); err == nil {
		t.Error("the port is still open")
	}

	failing, err := f.ws.ForwardPort(t.Context(), 1, "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer failing.Close()
	conn, err := net.Dial("tcp", failing.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bufio.NewReader(conn).ReadByte(); err == nil || failing.Err() == nil {
		t.Errorf("read %v, Err %v", err, failing.Err())
	}
	if _, err := f.ws.ForwardPort(t.Context(), 0, ""); err == nil {
		t.Error("port 0 was accepted")
	}
}
