package kibotos

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	connect "connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	v1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/v1"
	"github.com/felinics/kibotos-sdk/sdks/go/rpc/kibotos/ctrl/v1/ctrlv1connect"
)

const (
	// sessionTimeout limits the request for a credential, retries included.
	sessionTimeout = 2 * time.Minute
	// maxRPCMessage leaves room for a screenshot of a large screen.
	maxRPCMessage = 64 << 20
)

// Session is the access to the inside of a workspace: its commands, files,
// services and desktop. It holds a credential for one run of the workspace,
// which lives for minutes, and gets another one before that expires.
//
// There are two kinds:
//
//   - [Workspace.Session] belongs to the workspace handle. It asks for a
//     credential when it is first used, and goes on with the new run after the
//     workspace was restarted. [Workspace.Command], [Workspace.Files] and the
//     other methods and fields of the handle use this session.
//   - [Workspace.OpenSession] returns a new one, which is independent of all
//     others. It ends with the run of the workspace it was opened for: after a
//     restart its calls fail with an error that matches
//     [ErrWorkspaceRestarted].
//
// A Session is safe for concurrent use.
type Session struct {
	// Files works with the files of the workspace.
	Files *Files
	// Desktop controls the desktop of a workspace with a desktop Pack.
	Desktop *Desktop
	// RPC holds the generated clients, for what this package has no method
	// for.
	RPC RPCClients

	client     *Client
	workspace  string // its ID
	generation int    // the only run the session is for, or 0

	mu sync.Mutex
	// A credential names the service it can connect to, so there is one for
	// each of them. The zero target is the one for everything else.
	entries map[v1.ServiceTarget]*grantEntry
}

// ServiceTarget is a service in a workspace, for [Session.Credential]: either a
// UnixPath, or a TCPPort on the loopback address of the TCPFamily, which is
// "ipv4" or "ipv6".
type ServiceTarget = v1.ServiceTarget

// SessionCredential is what a request into a workspace needs, see
// [Session.Credential]. When it is printed or encoded as JSON, the field
// Credential does not show its value.
type SessionCredential struct{ v1.WorkspaceSession }

func (c SessionCredential) redacted() v1.WorkspaceSession {
	c.Credential = "REDACTED"
	return c.WorkspaceSession
}

// Format implements [fmt.Formatter].
func (c SessionCredential) Format(state fmt.State, verb rune) {
	fmt.Fprintf(state, fmt.FormatString(state, verb), c.redacted())
}

// MarshalJSON implements [json.Marshaler].
func (c SessionCredential) MarshalJSON() ([]byte, error) { return json.Marshal(c.redacted()) }

// grant is a credential and what is needed to use it.
type grant struct {
	SessionCredential
	server    string // the address, ending with /
	renewAt   time.Time
	expiresAt time.Time // on the local clock

	transport connect.Transport
	processes ctrlv1connect.ProcessServiceClient
	files     ctrlv1connect.FilesystemServiceClient
	desktop   ctrlv1connect.DesktopServiceClient
}

type grantEntry struct {
	current *grant
	pending *grantRequest
}

// grantRequest is a request for a credential that several callers wait for.
type grantRequest struct {
	done  chan struct{}
	grant *grant // with an error as well, if the previous one is still good
	err   error
}

func newSession(client *Client, workspace string) *Session {
	s := &Session{client: client, workspace: workspace}
	s.Files = &Files{session: s}
	s.Desktop = &Desktop{session: s}
	s.RPC = newRPCClients(connect.NewClient(rpcTransport{s}))
	return s
}

// OpenSession opens a session of its own for the present run of the workspace.
// It does not change [Workspace.Session], which the methods of w use.
func (w *Workspace) OpenSession(ctx context.Context) (*Session, error) {
	s := newSession(w.client, w.id)
	g, err := s.grant(ctx, v1.ServiceTarget{}, false)
	if err != nil {
		return nil, err
	}
	s.generation = g.Generation
	return s, nil
}

// Credential returns the credential of the session, the address it is for and
// when it expires. It is a new one if the last is about to expire. Send it only
// to that address, and do not follow redirects; [Session.Do] takes care of
// both.
//
// To connect to a service in the workspace yourself, name it. Its credential is
// one of its own. [Session.DialContext] does not need it.
func (s *Session) Credential(ctx context.Context, service ...ServiceTarget) (*SessionCredential, error) {
	return s.credential(ctx, service, false)
}

// Renew replaces the credential now and returns the new one. There is no need
// to call it to keep the session alive.
func (s *Session) Renew(ctx context.Context, service ...ServiceTarget) (*SessionCredential, error) {
	return s.credential(ctx, service, true)
}

func (s *Session) credential(ctx context.Context, service []ServiceTarget, renew bool) (*SessionCredential, error) {
	var target ServiceTarget
	switch len(service) {
	case 0:
	case 1:
		target = service[0]
	default:
		return nil, errors.New("kibotos: a credential is for one service")
	}
	g, err := s.grant(ctx, target, renew)
	if err != nil {
		return nil, err
	}
	credential := g.SessionCredential
	return &credential, nil
}

// Do sends a request to the workspace with the credential of the session, for
// what this package has no method for. Give the URL without a host, such as
// "/v1/files?path=/etc/hosts"; one with another host than that of the
// credential is an error, and redirects are not followed.
//
// Like [http.Client.Do], it returns an answer of any status. When the workspace
// does not accept the credential, the request is sent once more with a new one,
// unless its body cannot be read again.
func (s *Session) Do(req *http.Request) (*http.Response, error) {
	for first := true; ; first = false {
		g, err := s.grant(req.Context(), v1.ServiceTarget{}, false)
		if err != nil {
			return nil, err
		}
		attempt := req.Clone(req.Context())
		if attempt.URL, err = g.address(req.URL); err != nil {
			return nil, err
		}
		attempt.Host = ""
		if !first && req.GetBody != nil {
			if attempt.Body, err = req.GetBody(); err != nil {
				return nil, err
			}
		}
		response, err := s.client.sendWith(attempt, g.Credential)
		if err != nil || !refused(response) {
			return response, err
		}
		s.drop(v1.ServiceTarget{}, g)
		if !first || req.Body != nil && req.Body != http.NoBody && req.GetBody == nil {
			return response, nil
		}
		response.Body.Close()
	}
}

// address completes the address of a request into the workspace.
func (g *grant) address(to *url.URL) (*url.URL, error) {
	server, err := url.Parse(g.server)
	if err != nil {
		return nil, err
	}
	address := *to
	if address.Scheme == "" && address.Host == "" && strings.HasPrefix(address.Path, "/") {
		address.Scheme, address.Host = server.Scheme, server.Host
	}
	if address.Scheme != server.Scheme || address.Host != server.Host {
		return nil, fmt.Errorf("kibotos: a request with the credential of the session must go to %s", server.Host)
	}
	return &address, nil
}

// refused reports whether an answer says that the workspace does not accept the
// credential. The body can still be read afterwards.
func refused(response *http.Response) bool {
	if response.StatusCode != http.StatusUnauthorized && response.StatusCode != http.StatusForbidden {
		return false
	}
	body, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	response.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(body), response.Body), response.Body}
	return sessionRejected(fileError(response, body))
}

// reset forgets all credentials, because they end with the run they belong to.
func (s *Session) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries = nil
}

// drop forgets a credential the workspace no longer accepts, unless somebody
// replaced it already.
func (s *Session) drop(target v1.ServiceTarget, rejected *grant) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if entry := s.entries[target]; entry != nil && entry.current == rejected {
		entry.current = nil
	}
}

// grant returns a valid credential, with renew a new one.
func (s *Session) grant(ctx context.Context, target v1.ServiceTarget, renew bool) (*grant, error) {
	if err := needID(s.workspace); err != nil {
		return nil, err
	}
	now := time.Now()
	s.mu.Lock()
	entry := s.entries[target]
	if !renew && entry != nil && entry.current != nil && now.Before(entry.current.renewAt) {
		defer s.mu.Unlock()
		return entry.current, nil
	}
	if entry == nil {
		for key, old := range s.entries {
			if old.pending == nil && (old.current == nil || now.After(old.current.expiresAt)) {
				delete(s.entries, key)
			}
		}
		if s.entries == nil {
			s.entries = make(map[v1.ServiceTarget]*grantEntry)
		}
		entry = &grantEntry{}
		s.entries[target] = entry
	}
	request := entry.pending
	if request == nil {
		request = &grantRequest{done: make(chan struct{})}
		entry.pending = request
		previous := entry.current
		// Others may wait for the same credential, so the request does not end
		// with the context of the caller that happened to come first.
		detached, cancel := context.WithTimeout(context.WithoutCancel(ctx), sessionTimeout)
		go func() {
			defer cancel()
			created, err := s.createGrant(detached, target, previous)
			if err != nil && previous != nil && time.Now().Before(previous.expiresAt) && !errors.Is(err, ErrWorkspaceRestarted) {
				created = previous // still good; the next call tries again
			}
			s.mu.Lock()
			request.grant, request.err = created, err
			entry.pending = nil
			if created != nil {
				entry.current = created
			}
			s.mu.Unlock()
			close(request.done)
		}()
	}
	s.mu.Unlock()
	select {
	case <-request.done:
		if request.grant == nil || renew && request.err != nil {
			return nil, request.err
		}
		return request.grant, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// createGrant asks for a credential, or for one that replaces previous.
func (s *Session) createGrant(ctx context.Context, target v1.ServiceTarget, previous *grant) (*grant, error) {
	body := v1.CreateWorkspaceSessionRequest{ExpectedGeneration: s.generation}
	if target != (v1.ServiceTarget{}) {
		body.ServiceTargets = []v1.ServiceTarget{target}
	}
	if s.generation != 0 {
		created, err := s.requestGrant(ctx, body)
		if apiErr := (*APIError)(nil); errors.As(err, &apiErr) && otherRun(apiErr) {
			ended := *apiErr
			ended.Code, ended.Message = codeWorkspaceRestarted, "the workspace was restarted, which ended this session; open a new one"
			return nil, &ended
		}
		return created, err
	}
	if previous == nil {
		return s.requestGrant(ctx, body)
	}
	body.ExpectedGeneration = previous.Generation
	created, err := s.requestGrant(ctx, body)
	if IsConflict(err) {
		// The workspace was restarted, so there is nothing to renew.
		body.ExpectedGeneration = 0
		return s.requestGrant(ctx, body)
	}
	return created, err
}

// otherRun reports whether a session was refused because the workspace is in
// another run than expected. The API answers with invalid_state, as it does
// when the workspace is stopped, but names the status of a running one.
func otherRun(err *APIError) bool {
	return err.Code == codeConflict || err.Code == codeInvalidState && err.Details["current_status"] == string(WorkspaceStatusAvailable)
}

func (s *Session) requestGrant(ctx context.Context, body v1.CreateWorkspaceSessionRequest) (*grant, error) {
	c := s.client
	req, err := v1.NewCreateWorkspaceSessionRequest(c.server, s.workspace, nil, body)
	if err != nil {
		return nil, fmt.Errorf("kibotos: build request: %w", err)
	}
	requested := time.Now()
	response, err := c.roundTrip(ctx, requestOptions{}, req)
	if err != nil {
		return nil, err
	}
	var data v1.WorkspaceSession
	if err := json.Unmarshal(response.body, &data); err != nil {
		return nil, errors.New("kibotos: decode session: invalid JSON") // the text could hold the credential
	}
	server, err := c.sessionServer(data.Endpoint)
	if err != nil {
		return nil, err
	}
	// The lifetime is what counts: the local clock may be wrong.
	issued := requested
	if date, err := http.ParseTime(response.header.Get("Date")); err == nil {
		issued = date
	}
	lifetime := data.ExpiresAt.Sub(issued)
	if data.Credential == "" || lifetime <= 0 {
		return nil, errors.New("kibotos: the API returned a session that cannot be used")
	}
	g := &grant{
		SessionCredential: SessionCredential{data}, server: server,
		renewAt: requested.Add(lifetime - min(lifetime/4, time.Minute)), expiresAt: requested.Add(lifetime),
		transport: connecthttp.NewTransport(&sessionDoer{c, data.Credential}, strings.TrimSuffix(server, "/"),
			connecthttp.WithReadMaxBytes(maxRPCMessage)),
	}
	clients := newRPCClients(connect.NewClient(g.transport))
	g.processes, g.files, g.desktop = clients.Processes, clients.Filesystem, clients.Desktop
	return g, nil
}

// sessionServer checks where a credential is going to be sent. Without TLS
// that is only acceptable where the API key travels without it as well.
func (c *Client) sessionServer(endpoint string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("kibotos: the API returned an invalid session endpoint")
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !strings.HasPrefix(c.server, "http://")) {
		return "", errors.New("kibotos: the API returned a session endpoint without HTTPS")
	}
	return strings.TrimRight(u.String(), "/") + "/", nil
}

// sessionDoer sends requests with a credential.
type sessionDoer struct {
	client     *Client
	credential string
}

func (d *sessionDoer) Do(req *http.Request) (*http.Response, error) {
	req.Header.Set("Authorization", "Bearer "+d.credential)
	req.Header.Set("User-Agent", d.client.userAgent)
	response, err := d.client.stream.Do(req)
	if answer, ok := req.Context().Value(rpcAnswerKey{}).(*rpcAnswer); ok && err == nil {
		header := response.Header.Get("Retry-After")
		answer.retryAfter.Store(&header)
	}
	return response, err
}

// withGrant calls the workspace. When the workspace does not accept the
// credential, nothing has happened yet, so the call is repeated once with a new
// one.
func (s *Session) withGrant(ctx context.Context, target v1.ServiceTarget, call func(*grant) error) error {
	for first := true; ; first = false {
		g, err := s.grant(ctx, target, false)
		if err != nil {
			return sessionError{err}
		}
		if err = call(g); !first || !sessionRejected(err) {
			return err
		}
		s.drop(target, g)
	}
}

// sessionError is a credential that could not be obtained. The request for it
// was already repeated.
type sessionError struct{ error }

func (e sessionError) Unwrap() error { return e.error }

func isSessionError(err error) bool {
	var sessionErr sessionError
	return errors.As(err, &sessionErr)
}

func sessionRejected(err error) bool {
	return matches(err, func(e *APIError) bool {
		return e.sessionCall && (e.Reason == reasonSessionExpired || e.Reason == reasonSessionRevoked || e.Status == http.StatusUnauthorized)
	})
}

// call is withGrant with retries. Each attempt has the timeout of the client.
// Without repeatable, it is only repeated when the first attempt cannot have
// had an effect.
func (s *Session) call(ctx context.Context, repeatable bool, call func(context.Context, *grant) error) error {
	return s.client.retry(ctx, func() error {
		return s.withGrant(ctx, v1.ServiceTarget{}, func(g *grant) error {
			attempt, answer := noteAnswer(ctx)
			if s.client.timeout > 0 {
				var cancel context.CancelFunc
				attempt, cancel = context.WithTimeout(attempt, s.client.timeout)
				defer cancel()
			}
			return answer.addTo(rpcError(ctx, call(attempt, g)))
		})
	}, func(err error) bool {
		return !isSessionError(err) && retryable(err) && (repeatable || !ambiguous(err))
	})
}
