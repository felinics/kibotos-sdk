// Package dataplane is the data plane of the fake deployment: the file
// endpoints, the Connect services and the service WebSocket. Each of them has
// a file of its own.
package dataplane

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"

	"github.com/felinics/kibotos-sdk/conformance/internal/contract"
	"github.com/felinics/kibotos-sdk/conformance/internal/control"
	ctrlv1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/rpc/kibotos/ctrl/v1"
	"github.com/felinics/kibotos-sdk/conformance/internal/guest"
	"github.com/felinics/kibotos-sdk/conformance/internal/record"
)

// The scopes of a session, as v1 names them.
const (
	FilesRead  = "files:read"
	FilesWrite = "files:write"
	Processes  = "processes:execute"
	Desktop    = "desktop:control"
	Services   = "services:connect"
)

const (
	authorizing = ctrlv1.FailureStage_FAILURE_STAGE_AUTHORIZING_DATA_PLANE
	validating  = ctrlv1.FailureStage_FAILURE_STAGE_VALIDATING
	writing     = ctrlv1.FailureStage_FAILURE_STAGE_WRITING_FILE
)

// Server is the data plane.
type Server struct {
	// Endpoint is the origin sessions name. It is set before the first request.
	Endpoint string

	contracts *contract.Contracts
	control   *control.Control
	record    *record.Recorder
	services  *guest.Services
	apiKey    string
	rpc       http.Handler
	files     map[string]fileHandler // by operation

	mu       sync.Mutex
	sessions map[string]*Session // by credential
}

// Grant is what a session permits.
type Grant struct {
	WorkspaceID string
	Guest       *guest.Guest
	Scopes      []string
	Targets     []guest.Target
	Lifetime    time.Duration
}

// Session is the permission to use one execution of one workspace.
type Session struct {
	Grant
	Credential string
	ExpiresAt  time.Time
	execution  *guest.Execution
	revoked    context.Context
	revoke     context.CancelFunc
}

// New returns the data plane described by the contracts.
func New(contracts *contract.Contracts, apiKey string, ctl *control.Control, rec *record.Recorder, services *guest.Services) (*Server, error) {
	s := &Server{contracts: contracts, control: ctl, record: rec, services: services, apiKey: apiKey, sessions: map[string]*Session{}}
	s.files = s.fileOperations()
	for _, operation := range contracts.Files.Operations {
		if s.files[operation.ID] == nil {
			return nil, fmt.Errorf("contracts/dataplane/openapi.yaml has the operation %s, which the conformance server does not implement; add it to conformance/internal/dataplane", operation.ID)
		}
		rec.Declare(contract.Files, operation.ID)
		rec.DeclareParameters(operation.ID, operation.Parameters)
	}
	rpc, err := s.newRPC()
	if err != nil {
		return nil, err
	}
	s.rpc = rpc
	rec.Declare(contract.RPC, contracts.Methods...)
	rec.Declare(contract.Service, contracts.Service.Name)
	rec.Declare(contract.Service, contracts.Service.Operations...)
	return s, nil
}

// Issue makes a session for the current execution of a workspace.
func (s *Server) Issue(grant Grant) *Session {
	random := make([]byte, 48)
	_, _ = rand.Read(random)
	revoked, revoke := context.WithCancel(context.Background())
	session := &Session{
		Grant: grant, Credential: "dps_" + base64.RawURLEncoding.EncodeToString(random), ExpiresAt: time.Now().UTC().Add(grant.Lifetime),
		execution: grant.Guest.Execution(), revoked: revoked, revoke: revoke,
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions[session.Credential] = session
	return session
}

// Issued reports whether a token is the credential of a session.
func (s *Server) Issued(token string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessions[token] != nil
}

// each calls do for the sessions of a workspace, or for all of them, and
// returns how many there are.
func (s *Server) each(workspaceID string, do func(*Session)) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for _, session := range s.sessions {
		if workspaceID == "" || session.WorkspaceID == workspaceID {
			do(session)
			count++
		}
	}
	return count
}

// Revoke ends sessions and what runs over them.
func (s *Server) Revoke(workspaceID string) int {
	return s.each(workspaceID, func(session *Session) { session.revoke() })
}

// Expire makes credentials expire now. What runs over them goes on.
func (s *Server) Expire(workspaceID string) int {
	return s.each(workspaceID, func(session *Session) { session.ExpiresAt = time.Now().Add(-time.Second) })
}

// exchange is one request to the data plane.
type exchange struct {
	*http.Request
	w         http.ResponseWriter
	server    *Server
	contract  string
	operation string
	requestID string
	fault     *control.Fault
	session   *Session // once authorize succeeded
	status    int
	aborted   bool // the answer was cut on purpose
}

// violate records a mistake of the client.
func (e *exchange) violate(message string) { e.blame("client", message) }

func (e *exchange) blame(side, message string) {
	e.server.record.Violate(record.Violation{Contract: e.contract, Operation: e.operation, Side: side, Message: message, RequestID: e.requestID})
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	random := make([]byte, 8)
	_, _ = rand.Read(random)
	e := &exchange{w: w, Request: r, server: s, requestID: fmt.Sprintf("dpr_%x", random)}
	serve := s.route(e)
	presented, kind := s.presented(r)
	entry := &record.Request{
		Time: time.Now(), Contract: e.contract, Operation: e.operation, Method: r.Method, URL: r.URL.String(),
		RequestID: e.requestID, Authorization: kind, Headers: record.Headers(r.Header),
	}
	if presented != nil {
		entry.WorkspaceID = presented.WorkspaceID
	}
	s.record.Request(entry)
	defer func() { s.record.Update(func() { entry.Status = e.status }) }()
	if serve == nil {
		e.violate(fmt.Sprintf("%s %s is not part of the data plane contracts", r.Method, r.URL.Path))
		e.fail(guest.Fail(connect.CodeNotFound, validating, "the data plane has no such endpoint"))
		return
	}
	e.fault = s.control.Take(e.operation, entry.WorkspaceID)
	e.w, e.Request = e.fault.Wrap(w, r)
	e.fault.Delay(r)
	if e.fault.Before() {
		s.record.Fail(e.operation)
		if e.fault.Disconnect {
			control.Drop()
		}
		if e.rawFault() {
			return
		}
	}
	if limit := s.control.Settings().MaxRequestBodyBytes; limit > 0 && r.Body != http.NoBody {
		if r.ContentLength > limit {
			s.record.Fail(e.operation)
			e.tooLarge()
			return
		}
		clone := *e.Request
		clone.Body = &limitedBody{ReadCloser: e.Request.Body, left: limit}
		e.Request = &clone
	}
	serve(e)
}

// route finds the operation of a request.
func (s *Server) route(e *exchange) func(*exchange) {
	path := e.URL.Path
	if path == s.contracts.Service.Path {
		e.contract, e.operation = contract.Service, s.contracts.Service.Name
		return s.serveService
	}
	if service, method, ok := strings.Cut(strings.TrimPrefix(path, rpcPrefix), "/"); ok && strings.HasPrefix(path, rpcPrefix) {
		e.contract, e.operation = contract.RPC, service+"/"+method
		if slices.Contains(s.contracts.Methods, e.operation) {
			return s.serveRPC
		}
		return nil
	}
	e.contract = contract.Files
	return s.routeFile(e)
}

// presented looks at the credential of a request without judging it.
func (s *Server) presented(r *http.Request) (*Session, string) {
	token := bearer(r.Header.Get("Authorization"))
	if token == "" {
		token, _ = offered(r)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.sessions[token] != nil:
		return s.sessions[token], "session"
	case token == s.apiKey:
		return nil, "api_key"
	case token == "" && r.Header.Get("Authorization") == "":
		return nil, "none"
	}
	return nil, "other"
}

// bearer returns the token of an Authorization header, or nothing.
func bearer(value string) string {
	scheme, token, ok := strings.Cut(value, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" || strings.ContainsAny(token, " \t") {
		return ""
	}
	return token
}

// authorize checks the credential of a request and then its scope.
func (s *Server) authorize(e *exchange, scope string) error {
	values := e.Header.Values("Authorization")
	token := ""
	if len(values) == 1 {
		token = bearer(values[0])
	}
	return s.admit(e, token, scope)
}

func (s *Server) admit(e *exchange, token, scope string) error {
	if token != "" && token == s.apiKey {
		e.violate("the API key was sent to the data plane")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	session := s.sessions[token]
	switch {
	case session == nil:
		return guest.Fail(connect.CodeUnauthenticated, authorizing, "a valid data plane credential is required")
	case time.Now().After(session.ExpiresAt):
		failure := guest.Fail(connect.CodeUnauthenticated, authorizing, "the data plane session has expired")
		failure.Reason = ctrlv1.FailureReason_FAILURE_REASON_SESSION_EXPIRED
		return failure
	case !slices.Contains(session.Scopes, scope):
		return guest.Fail(connect.CodePermissionDenied, authorizing, "the session does not have the scope "+scope)
	case session.over():
		return revoked()
	}
	e.session = session
	return nil
}

// over reports whether the execution the session belongs to has ended or the
// session was revoked.
func (s *Session) over() bool { return s.revoked.Err() != nil || s.execution == nil }

func revoked() *guest.Failure {
	failure := guest.Fail(connect.CodePermissionDenied, authorizing, "data-plane target is no longer active")
	failure.Reason = ctrlv1.FailureReason_FAILURE_REASON_SESSION_REVOKED
	return failure
}

// errTooLarge is what a body without a declared length reports once it passes
// the limit.
var errTooLarge = errors.New("the request body is larger than max_request_body_bytes")

type limitedBody struct {
	io.ReadCloser
	left int64
}

func (b *limitedBody) Read(data []byte) (int, error) {
	n, err := b.ReadCloser.Read(data)
	if b.left -= int64(n); b.left < 0 {
		return 0, errTooLarge
	}
	return n, err
}
