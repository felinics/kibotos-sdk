package kibotos

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/felinics/kibotos-sdk/sdks/go/internal/gen/service"
	v1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/v1"
)

const (
	// connBuffer is how much a connection holds in each direction.
	connBuffer = 256 << 10
	// flushTimeout is how long Close waits for data that was written.
	flushTimeout = time.Second
	// lingerTimeout is how long a closed connection waits for the service to
	// end as well, and lingerBytes how much it still accepts from it.
	lingerTimeout = 5 * time.Second
	lingerBytes   = 1 << 20
)

// DialContext connects to a service inside the workspace. It has the signature
// that [net/http.Transport] and many database drivers expect.
//
// The network is "tcp", "tcp4", "tcp6" or "unix". A TCP service is reached on
// the loopback addresses 127.0.0.1 and [::1]; the host names "localhost" and
// "workspace" mean 127.0.0.1, or [::1] with "tcp6".
//
// For "unix" the address is an absolute path. Only sockets of the platform can
// be reached: those below /run/kibotos/services that belong to root:root and
// have the mode 0600, such as the one of the desktop. For any other path the
// error matches [IsPermissionDenied]. Let your own programs listen on a TCP
// port.
//
// The connection has a CloseWrite method like [net.TCPConn]. ctx limits only
// the connecting.
func (w *Workspace) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	target, local, remote, err := parseTarget(network, address)
	if err != nil {
		return nil, &net.OpError{Op: "dial", Net: network, Err: err}
	}
	var conn *serviceConn
	err = w.client.retry(ctx, func() error {
		return w.withSession(ctx, target, func(s *session) error {
			attempt, cancel := ctx, context.CancelFunc(func() {})
			if w.client.timeout > 0 {
				attempt, cancel = context.WithTimeout(ctx, w.client.timeout)
			}
			defer cancel()
			socket, err := w.client.openService(attempt, s, target)
			if err != nil {
				return err
			}
			conn = newServiceConn(socket, local, remote)
			return nil
		})
	}, func(err error) bool { return !isSessionError(err) && retryable(err) })
	if err != nil {
		return nil, &net.OpError{Op: "dial", Net: network, Addr: remote, Err: err}
	}
	return conn, nil
}

func parseTarget(network, address string) (target v1.ServiceTarget, local, remote net.Addr, err error) {
	switch network {
	case "unix":
		if !strings.HasPrefix(address, "/") {
			return target, nil, nil, fmt.Errorf("kibotos: the path of the socket must be absolute: %q", address)
		}
		target.UnixPath = address
		return target, &net.UnixAddr{Net: network}, &net.UnixAddr{Net: network, Name: address}, nil
	case "tcp", "tcp4", "tcp6":
	default:
		return target, nil, nil, net.UnknownNetworkError(network)
	}
	host, service, err := net.SplitHostPort(address)
	if err != nil {
		return target, nil, nil, err
	}
	port, err := net.LookupPort(network, service)
	if err != nil {
		return target, nil, nil, err
	}
	ip := net.IPv4(127, 0, 0, 1)
	target.TCPFamily, target.TCPPort = v1.LoopbackAddressFamilyIpv4, port
	switch strings.ToLower(host) {
	case "localhost", "workspace":
		if network == "tcp6" {
			ip = net.IPv6loopback
		}
	default:
		ip = net.ParseIP(host)
		is4 := ip.Equal(net.IPv4(127, 0, 0, 1))
		if !is4 && !ip.Equal(net.IPv6loopback) || is4 && network == "tcp6" || !is4 && network == "tcp4" {
			return target, nil, nil, fmt.Errorf("kibotos: a workspace is reached on 127.0.0.1, [::1] or localhost, not on %q with %s", host, network)
		}
	}
	if ip.To4() == nil {
		target.TCPFamily = v1.LoopbackAddressFamilyIpv6
	}
	return target, &net.TCPAddr{IP: ip}, &net.TCPAddr{IP: ip, Port: port}, nil
}

// openService opens the WebSocket that carries a connection.
func (c *Client) openService(ctx context.Context, s *session, target v1.ServiceTarget) (*websocket.Conn, error) {
	query := url.Values{}
	if target.UnixPath != "" {
		query.Set(service.ParameterUnixPath, target.UnixPath)
	} else {
		query.Set(service.ParameterTCPFamily, string(target.TCPFamily))
		query.Set(service.ParameterTCPPort, strconv.Itoa(target.TCPPort))
	}
	address := strings.TrimSuffix(s.server, "/") + service.Path + "?" + query.Encode()
	socket, response, err := websocket.Dial(ctx, address, &websocket.DialOptions{
		HTTPClient: c.stream,
		HTTPHeader: http.Header{"Authorization": {"Bearer " + s.credential}, "User-Agent": {c.userAgent}},
	})
	if err == nil {
		socket.SetReadLimit(1 + service.MaxDataPayloadBytes)
		return socket, nil
	}
	if response == nil || response.StatusCode == http.StatusSwitchingProtocols {
		return nil, connectionError(ctx, err)
	}
	// The library keeps the beginning of the body.
	body, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	return nil, fileError(response, body)
}

// serviceConn is a connection to a service in a workspace. One goroutine
// receives and one sends, because a deadline of a WebSocket operation would
// end the whole connection.
type serviceConn struct {
	socket        *websocket.Conn
	local, remote net.Addr
	in, out       *connStream
	received      chan struct{} // closed when nothing can arrive any more
	sent          chan struct{} // closed when nothing is sent any more
	cancel        context.CancelFunc
	closing       sync.Once
}

func newServiceConn(socket *websocket.Conn, local, remote net.Addr) *serviceConn {
	ctx, cancel := context.WithCancel(context.Background())
	c := &serviceConn{
		socket: socket, local: local, remote: remote, in: newConnStream(), out: newConnStream(),
		received: make(chan struct{}), sent: make(chan struct{}), cancel: cancel,
	}
	go c.receive(ctx)
	go c.send(ctx)
	return c
}

// receive takes messages until the connection has ended.
func (c *serviceConn) receive(ctx context.Context) {
	defer close(c.received)
	extra := 0
	for {
		kind, message, err := c.socket.Read(ctx)
		if err == nil && (kind != websocket.MessageBinary || len(message) == 0) {
			err = errors.New("the workspace sent a message that is not binary")
		}
		if err != nil {
			err = serviceError(err)
			c.in.finish(err)
			if err == io.EOF {
				err = io.ErrClosedPipe
			}
			c.out.fail(err)
			c.cancel()
			c.socket.CloseNow()
			return
		}
		switch message[0] {
		case service.OpcodeData:
			if _, err := c.in.write(message[1:], false); err != nil {
				// Closed on this side. Like the kernel, be patient with what
				// was on its way, but not with a service that goes on.
				if extra += len(message); extra > lingerBytes {
					c.cancel()
				}
			}
		case service.OpcodeEOF:
			c.in.finish(io.EOF)
		}
	}
}

// send sends what was written until the connection has ended.
func (c *serviceConn) send(ctx context.Context) {
	defer close(c.sent)
	message := make([]byte, 1+service.MaxDataPayloadBytes)
	for {
		n, err := c.out.read(message[1:], false)
		if err == nil {
			message[0] = service.OpcodeData
			err = c.socket.Write(ctx, websocket.MessageBinary, message[:1+n])
		} else if err == io.EOF {
			_ = c.socket.Write(ctx, websocket.MessageBinary, []byte{service.OpcodeHalfClose})
		}
		if err != nil {
			return // receive learns the reason
		}
	}
}

// serviceError explains the end of a connection. Only the close code 1000 is
// a success.
func serviceError(err error) error {
	var closed websocket.CloseError
	if !errors.As(err, &closed) {
		return &ConnectionError{Err: err}
	}
	if closed.Code == websocket.StatusNormalClosure {
		return io.EOF
	}
	code, message, _ := strings.Cut(closed.Reason, ": ")
	if strings.ContainsAny(code, " .") || code == "" {
		code, message = "unknown", closed.Reason
	}
	return workspaceFailure{code: code, message: message}.err()
}

// Read implements [net.Conn].
func (c *serviceConn) Read(p []byte) (int, error) {
	n, err := c.in.read(p, true)
	return n, c.opError("read", err)
}

// Write implements [net.Conn].
func (c *serviceConn) Write(p []byte) (int, error) {
	n, err := c.out.write(p, true)
	return n, c.opError("write", err)
}

func (c *serviceConn) opError(op string, err error) error {
	if err == nil || err == io.EOF {
		return err
	}
	return &net.OpError{Op: op, Net: c.remote.Network(), Source: c.local, Addr: c.remote, Err: err}
}

// CloseWrite tells the service that nothing more follows. Reading goes on.
func (c *serviceConn) CloseWrite() error {
	c.out.finish(io.EOF)
	return nil
}

// Close implements [net.Conn].
func (c *serviceConn) Close() error {
	err := net.ErrClosed
	c.closing.Do(func() {
		err = nil
		c.in.fail(net.ErrClosed)
		c.out.close()
		give := time.NewTimer(lingerTimeout)
		go func() {
			defer give.Stop()
			select {
			case <-c.received:
			case <-give.C:
				c.cancel()
			}
		}()
		flush := time.NewTimer(flushTimeout)
		defer flush.Stop()
		select {
		case <-c.sent:
		case <-flush.C:
		}
	})
	return c.opError("close", err)
}

// LocalAddr implements [net.Conn].
func (c *serviceConn) LocalAddr() net.Addr { return c.local }

// RemoteAddr implements [net.Conn]. It is the address inside the workspace.
func (c *serviceConn) RemoteAddr() net.Addr { return c.remote }

// SetDeadline implements [net.Conn].
func (c *serviceConn) SetDeadline(t time.Time) error {
	return errors.Join(c.SetReadDeadline(t), c.SetWriteDeadline(t))
}

// SetReadDeadline implements [net.Conn].
func (c *serviceConn) SetReadDeadline(t time.Time) error {
	return c.opError("set", c.in.setDeadline(t))
}

// SetWriteDeadline implements [net.Conn].
func (c *serviceConn) SetWriteDeadline(t time.Time) error {
	return c.opError("set", c.out.setDeadline(t))
}

// connStream is one direction of a connection: a bounded buffer whose user on
// this side has a deadline. For the incoming direction that is the reader, for
// the outgoing one the writer.
type connStream struct {
	mu       sync.Mutex
	changed  chan struct{} // closed and replaced on every change
	buffer   []byte
	end      error // what the reader gets after the buffer
	failure  error // what everybody gets now
	closed   bool  // the writer gets net.ErrClosed, the reader the rest
	deadline time.Time
	timer    *time.Timer
}

func newConnStream() *connStream { return &connStream{changed: make(chan struct{})} }

func (s *connStream) update(change func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change()
	s.announce()
}

func (s *connStream) fail(err error) {
	s.update(func() {
		if s.failure == nil {
			s.failure = err
		}
	})
}

func (s *connStream) finish(err error) {
	s.update(func() {
		if s.end == nil {
			s.end = err
		}
	})
}

func (s *connStream) close() {
	s.update(func() {
		s.closed, s.deadline = true, time.Time{}
		if s.end == nil {
			s.end = io.EOF
		}
	})
}

func (s *connStream) setDeadline(t time.Time) error {
	s.mu.Lock()
	closed := s.closed || s.failure == net.ErrClosed
	s.mu.Unlock()
	if closed {
		return net.ErrClosed
	}
	s.update(func() {
		s.deadline = t
		if s.timer != nil {
			s.timer.Stop()
			s.timer = nil
		}
		if !t.IsZero() {
			s.timer = time.AfterFunc(time.Until(t), func() { s.update(func() {}) })
		}
	})
	return nil
}

// expired must be called with the lock held.
func (s *connStream) expired() bool {
	return !s.deadline.IsZero() && !time.Now().Before(s.deadline)
}

// read returns what is in the buffer or waits for it. Only the user of the
// connection has a deadline.
func (s *connStream) read(p []byte, user bool) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for {
		switch {
		case s.failure != nil:
			return 0, s.failure
		case user && s.expired():
			return 0, os.ErrDeadlineExceeded
		case len(p) == 0:
			return 0, nil
		case len(s.buffer) > 0:
			n := copy(p, s.buffer)
			if s.buffer = s.buffer[n:]; len(s.buffer) == 0 {
				s.buffer = nil
			}
			s.announce()
			return n, nil
		case s.end != nil:
			return 0, s.end
		}
		s.wait()
	}
}

// write puts p into the buffer and waits for room if necessary.
func (s *connStream) write(p []byte, user bool) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for written := 0; ; {
		switch {
		case s.closed:
			return written, net.ErrClosed
		case s.failure != nil:
			return written, s.failure
		case s.end != nil:
			return written, io.ErrClosedPipe
		case user && s.expired():
			return written, os.ErrDeadlineExceeded
		}
		if room := min(connBuffer-len(s.buffer), len(p)-written); room > 0 {
			s.buffer = append(s.buffer, p[written:written+room]...)
			written += room
			s.announce()
		}
		if written == len(p) {
			return written, nil
		}
		s.wait()
	}
}

// announce wakes everybody up. The lock is held.
func (s *connStream) announce() {
	close(s.changed)
	s.changed = make(chan struct{})
}

// wait gives up the lock until something has changed.
func (s *connStream) wait() {
	changed := s.changed
	s.mu.Unlock()
	<-changed
	s.mu.Lock()
}
