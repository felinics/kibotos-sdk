package dataplane

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect/v2"
	"github.com/coder/websocket"

	ctrlv1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/rpc/kibotos/ctrl/v1"
	"github.com/felinics/kibotos-sdk/conformance/internal/guest"
)

const (
	subprotocolPrefix = "kibotos-dp-credential."
	connecting        = ctrlv1.FailureStage_FAILURE_STAGE_CONNECTING_SERVICE
)

// offered returns the credential in Sec-WebSocket-Protocol and the
// subprotocol that carried it. Both are empty unless exactly one is offered.
func offered(r *http.Request) (credential, subprotocol string) {
	for _, value := range r.Header.Values("Sec-WebSocket-Protocol") {
		for name := range strings.SplitSeq(value, ",") {
			name = strings.TrimSpace(name)
			token, ok := strings.CutPrefix(name, subprotocolPrefix)
			if !ok {
				continue
			}
			if subprotocol != "" {
				return "", ""
			}
			credential, subprotocol = token, name
		}
	}
	return credential, subprotocol
}

// serveService answers the handshake of a service connection and relays it.
func (s *Server) serveService(e *exchange) {
	connection, subprotocol, err := s.handshake(e)
	if err != nil {
		s.record.Fail(e.operation)
		if e.Method != http.MethodGet {
			e.w.Header().Set("Allow", http.MethodGet)
			e.failWith(err, http.StatusMethodNotAllowed)
			return
		}
		if e.fault.Before() {
			e.failInjected()
			return
		}
		e.fail(err)
		return
	}
	defer func() { _ = connection.Close() }()
	options := &websocket.AcceptOptions{InsecureSkipVerify: true, CompressionMode: websocket.CompressionDisabled}
	if subprotocol != "" {
		options.Subprotocols = []string{subprotocol}
	}
	socket, err := websocket.Accept(e.w, e.Request, options)
	if err != nil { // Accept has answered in plain text
		e.violate("the handshake is not a WebSocket upgrade: " + err.Error())
		s.record.Fail(e.operation)
		e.status = http.StatusBadRequest
		return
	}
	e.status = http.StatusSwitchingProtocols
	s.record.Hit(e.operation)
	relay := &relay{exchange: e, socket: socket, guest: connection, limit: s.contracts.Service.MaxData}
	relay.run()
}

// handshake checks everything that has to hold before the upgrade and dials.
func (s *Server) handshake(e *exchange) (net *net.TCPConn, subprotocol string, err error) {
	if e.Method != http.MethodGet {
		e.violate("the handshake must use GET")
		return nil, "", guest.Fail(connect.CodeInvalidArgument, authorizing, "method not allowed")
	}
	if e.fault.Before() {
		return nil, "", injected(e.fault)
	}
	if len(e.Header.Values("Authorization")) > 0 {
		err = s.authorize(e, Services)
	} else {
		var token string
		token, subprotocol = offered(e.Request)
		err = s.admit(e, token, Services)
	}
	if err != nil {
		return nil, "", err
	}
	target, err := targetOf(e.URL.Query())
	if err != nil {
		e.violate(err.Error())
		return nil, "", badRequest(err.Error())
	}
	if !slices.Contains(e.session.Targets, target) {
		return nil, "", guest.Fail(connect.CodePermissionDenied, authorizing, "the session does not name the target "+target.String())
	}
	connection, err := s.services.Dial(target)
	switch {
	case err != nil:
		return nil, "", guest.Fail(connect.CodeUnavailable, connecting, err.Error())
	case connection == nil && target.Path != "":
		return nil, "", guest.Fail(connect.CodeNotFound, connecting, "the socket "+target.Path+" does not exist")
	case connection == nil:
		return nil, "", guest.Fail(connect.CodeUnavailable, connecting, "connection to "+target.String()+" was refused")
	}
	return connection, subprotocol, nil
}

// targetOf reads the target from the query of a handshake.
func targetOf(query url.Values) (guest.Target, error) {
	for name, values := range query {
		if name != "tcp_family" && name != "tcp_port" && name != "unix_path" {
			return guest.Target{}, errors.New("query parameter " + strconv.Quote(name) + " is not part of the contract")
		}
		if len(values) > 1 {
			return guest.Target{}, errors.New(name + " is given more than once")
		}
	}
	port := 0
	if text := query.Get("tcp_port"); text != "" {
		value, err := strconv.ParseUint(text, 10, 16)
		if err != nil {
			return guest.Target{}, errors.New("tcp_port must be a number from 1 to 65535")
		}
		port = int(value)
	}
	return guest.NewTarget(query.Get("tcp_family"), port, query.Get("unix_path"))
}

// relay carries bytes between a WebSocket and a service of the guest.
type relay struct {
	exchange *exchange
	socket   *websocket.Conn
	guest    *net.TCPConn
	limit    int

	writing  sync.Mutex
	written  atomic.Int64 // when something was last written, in Unix nanoseconds
	bytes    int64        // of application data sent
	messages int
}

// closing is the close frame that ends a connection.
type closing struct {
	code   websocket.StatusCode
	reason string
	gone   bool // the peer has left, or a fault drops the connection
}

func closeWith(status websocket.StatusCode, code connect.Code, message string) *closing {
	return &closing{code: status, reason: code.String() + ": " + message}
}

func (r *relay) run() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Twice the limit is read, so that a message slightly too large is refused
	// by the rules of the contract and only a far larger one by the WebSocket
	// implementation.
	r.socket.SetReadLimit(int64(2*r.limit + 1))
	r.written.Store(time.Now().UnixNano())
	ends := make(chan *closing, 3)
	go func() { ends <- r.receive(ctx) }()
	go func() { ends <- r.send(ctx) }()
	go r.ping(ctx)
	var end *closing
	for open := 2; open > 0 && end == nil; {
		select {
		case end = <-ends:
			open--
		case <-r.exchange.session.revoked.Done():
			end = closeWith(websocket.StatusPolicyViolation, connect.CodePermissionDenied, "data-plane target is no longer active")
		}
	}
	switch {
	case end == nil:
		_ = r.socket.Close(websocket.StatusNormalClosure, "")
	case end.gone:
		_ = r.socket.CloseNow()
	default:
		_ = r.socket.Close(end.code, cut(end.reason, r.exchange.server.contracts.Service.MaxReason))
	}
}

// cut shortens a close reason on a character boundary.
func cut(reason string, limit int) string {
	if len(reason) <= limit {
		return reason
	}
	for limit > 0 && !utf8.RuneStart(reason[limit]) {
		limit--
	}
	return reason[:limit]
}

// broken ends the connection because the client broke the frame protocol.
func (r *relay) broken(message string) *closing {
	r.exchange.violate(message)
	return closeWith(websocket.StatusInvalidFramePayloadData, connect.CodeInvalidArgument, message)
}

// receive hands what the client sends to the service. It returns nil after
// HalfClose, but keeps watching for messages that must not follow it.
func (r *relay) receive(ctx context.Context) *closing {
	server := r.exchange.server
	opcodes := server.contracts.Service.Opcodes
	for {
		kind, message, err := r.socket.Read(ctx)
		if err != nil {
			return &closing{gone: true}
		}
		switch {
		case kind != websocket.MessageBinary:
			return r.broken("the client sent a text message")
		case len(message) == 0:
			return r.broken("the client sent an empty message")
		}
		payload := message[1:]
		switch message[0] {
		case opcodes["data"]:
			if len(payload) == 0 {
				return r.broken("the client sent Data without a payload")
			}
			if len(payload) > r.limit {
				r.exchange.violate("the client sent Data with more than " + strconv.Itoa(r.limit) + " bytes")
				return closeWith(websocket.StatusPolicyViolation, connect.CodeResourceExhausted, "service message size budget exhausted")
			}
			server.record.Hit("receiveData")
			if _, err := r.guest.Write(payload); err != nil {
				return closeWith(websocket.StatusGoingAway, connect.CodeUnavailable, "the service closed the connection")
			}
		case opcodes["halfClose"]:
			if len(payload) > 0 {
				return r.broken("the client sent HalfClose with a payload")
			}
			server.record.Hit("receiveHalfClose")
			_ = r.guest.CloseWrite()
			go r.afterHalfClose(ctx)
			return nil
		case opcodes["eof"]:
			return r.broken("the client sent EOF")
		default:
			return r.broken("the client sent a message with an unknown opcode")
		}
	}
}

// afterHalfClose reads on, which also answers pings and the close frame.
func (r *relay) afterHalfClose(ctx context.Context) {
	if _, _, err := r.socket.Read(ctx); err == nil {
		end := r.broken("the client sent a message after HalfClose")
		_ = r.socket.Close(end.code, end.reason)
	}
	_ = r.guest.Close()
}

// send hands what the service writes to the client and returns nil after EOF.
func (r *relay) send(ctx context.Context) *closing {
	server := r.exchange.server
	opcodes := server.contracts.Service.Opcodes
	buffer := make([]byte, 1+r.limit)
	buffer[0] = opcodes["data"]
	if end := r.fault(); end != nil {
		return end
	}
	for {
		n, err := r.guest.Read(buffer[1:])
		if n > 0 {
			if fault := r.exchange.fault; fault != nil && fault.BreakAfterBytes != nil {
				n = int(min(int64(n), *fault.BreakAfterBytes-r.bytes))
			}
			if err := r.write(ctx, buffer[:1+n]); err != nil {
				return &closing{gone: true}
			}
			r.bytes += int64(n)
			r.messages++
			server.record.Hit("sendData")
			if end := r.fault(); end != nil {
				return end
			}
		}
		if errors.Is(err, io.EOF) {
			if err := r.write(ctx, []byte{opcodes["eof"]}); err != nil {
				return &closing{gone: true}
			}
			server.record.Hit("sendEof")
			return nil
		}
		if err != nil {
			return closeWith(websocket.StatusGoingAway, connect.CodeUnavailable, "guest data plane is unavailable")
		}
	}
}

func (r *relay) write(ctx context.Context, message []byte) error {
	r.writing.Lock()
	defer r.writing.Unlock()
	defer func() { r.written.Store(time.Now().UnixNano()) }()
	return r.socket.Write(ctx, websocket.MessageBinary, message)
}

// fault returns how an injected fault ends the connection at this point.
func (r *relay) fault() *closing {
	fault := r.exchange.fault
	switch {
	case fault == nil:
		return nil
	case fault.BreakAfterBytes != nil && r.bytes < *fault.BreakAfterBytes:
		return nil
	case fault.BreakAfterMessages != nil && r.messages < *fault.BreakAfterMessages:
		return nil
	case fault.CloseCode != 0:
		return &closing{code: websocket.StatusCode(fault.CloseCode), reason: fault.CloseReason}
	case fault.BreakAfterBytes != nil || fault.BreakAfterMessages != nil || fault.Disconnect:
		return &closing{gone: true}
	}
	return nil
}

// ping keeps an idle connection open. A missing pong does not matter.
func (r *relay) ping(ctx context.Context) {
	for {
		idle := r.exchange.server.control.Settings().Ping()
		wait := time.Until(time.Unix(0, r.written.Load()).Add(idle))
		if wait <= 0 {
			limited, cancel := context.WithTimeout(ctx, idle)
			_ = r.socket.Ping(limited)
			cancel()
			r.written.Store(time.Now().UnixNano())
			continue
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return
		}
	}
}
