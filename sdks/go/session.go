package kibotos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	connect "connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	"github.com/felinics/kibotos-sdk/sdks/go/internal/gen/rpc/kibotos/ctrl/v1/ctrlv1connect"
	v1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/v1"
)

// Every call into a workspace needs a session: a short-lived credential for
// one run of the workspace, valid at one address. A handle keeps one session
// for files, processes and the desktop, and one for every service it connects
// to.

const (
	// sessionTimeout limits the request for a session, retries included.
	sessionTimeout = 2 * time.Minute
	// maxRPCMessage leaves room for a screenshot of a large screen.
	maxRPCMessage = 64 << 20
)

type session struct {
	server     string // the address, ending with /
	credential string
	generation int
	maxBody    int64 // the largest request body, or 0
	renewAt    time.Time
	expiresAt  time.Time

	processes ctrlv1connect.ProcessServiceClient
	files     ctrlv1connect.FilesystemServiceClient
	desktop   ctrlv1connect.DesktopServiceClient
}

// sessions caches the sessions of one workspace. The zero value is empty.
type sessions struct {
	mu      sync.Mutex
	entries map[v1.ServiceTarget]*sessionEntry
}

type sessionEntry struct {
	current *session
	pending *sessionRequest
}

// sessionRequest is a request for a session that several callers wait for.
type sessionRequest struct {
	done    chan struct{}
	session *session
	err     error
}

// reset forgets all sessions, because they end with the run they belong to.
func (s *sessions) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries = nil
}

// drop forgets a session the workspace no longer accepts, unless somebody
// replaced it already.
func (s *sessions) drop(target v1.ServiceTarget, rejected *session) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if entry := s.entries[target]; entry != nil && entry.current == rejected {
		entry.current = nil
	}
}

// session returns a valid session. The zero target is the one for files,
// processes and the desktop.
func (w *Workspace) session(ctx context.Context, target v1.ServiceTarget) (*session, error) {
	if err := needID(w.id); err != nil {
		return nil, err
	}
	now := time.Now()
	s := &w.sessions
	s.mu.Lock()
	entry := s.entries[target]
	if entry != nil && entry.current != nil && now.Before(entry.current.renewAt) {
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
			s.entries = make(map[v1.ServiceTarget]*sessionEntry)
		}
		entry = &sessionEntry{}
		s.entries[target] = entry
	}
	request := entry.pending
	if request == nil {
		request = &sessionRequest{done: make(chan struct{})}
		entry.pending = request
		previous := entry.current
		// Others may wait for the same session, so the request does not end
		// with the context of the caller that happened to come first.
		detached, cancel := context.WithTimeout(context.WithoutCancel(ctx), sessionTimeout)
		go func() {
			defer cancel()
			created, err := w.createSession(detached, target, previous)
			if err != nil && previous != nil && time.Now().Before(previous.expiresAt) {
				created, err = previous, nil // still good; the next call tries again
			}
			s.mu.Lock()
			request.session, request.err = created, err
			entry.pending = nil
			if err == nil {
				entry.current = created
			}
			s.mu.Unlock()
			close(request.done)
		}()
	}
	s.mu.Unlock()
	select {
	case <-request.done:
		return request.session, request.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// createSession asks for a session, or renews previous.
func (w *Workspace) createSession(ctx context.Context, target v1.ServiceTarget, previous *session) (*session, error) {
	var body v1.CreateWorkspaceSessionRequest
	if target != (v1.ServiceTarget{}) {
		body.ServiceTargets = []v1.ServiceTarget{target}
	}
	if previous != nil {
		body.ExpectedGeneration = previous.generation
	}
	created, err := w.requestSession(ctx, body)
	if previous != nil && IsConflict(err) {
		// The workspace was restarted, so there is nothing to renew.
		body.ExpectedGeneration = 0
		return w.requestSession(ctx, body)
	}
	return created, err
}

func (w *Workspace) requestSession(ctx context.Context, body v1.CreateWorkspaceSessionRequest) (*session, error) {
	c := w.client
	req, err := v1.NewCreateWorkspaceSessionRequest(c.server, w.id, nil, body)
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
	s := &session{
		server: server, credential: data.Credential, generation: data.Generation, maxBody: int64(data.MaxRequestBodyBytes),
		renewAt: requested.Add(lifetime - min(lifetime/4, time.Minute)), expiresAt: requested.Add(lifetime),
	}
	rpc := connect.NewClient(connecthttp.NewTransport(&sessionDoer{c, s.credential}, strings.TrimSuffix(server, "/"),
		connecthttp.WithReadMaxBytes(maxRPCMessage)))
	s.processes = ctrlv1connect.NewProcessServiceClient(rpc)
	s.files = ctrlv1connect.NewFilesystemServiceClient(rpc)
	s.desktop = ctrlv1connect.NewDesktopServiceClient(rpc)
	return s, nil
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

// sessionDoer sends requests with the credential of a session.
type sessionDoer struct {
	client     *Client
	credential string
}

func (d *sessionDoer) Do(req *http.Request) (*http.Response, error) {
	req.Header.Set("Authorization", "Bearer "+d.credential)
	req.Header.Set("User-Agent", d.client.userAgent)
	return d.client.stream.Do(req)
}

// withSession calls the workspace. When the workspace does not accept the
// session, nothing has happened yet, so the call is repeated once with a new
// one.
func (w *Workspace) withSession(ctx context.Context, target v1.ServiceTarget, call func(*session) error) error {
	for first := true; ; first = false {
		s, err := w.session(ctx, target)
		if err != nil {
			return sessionError{err}
		}
		if err = call(s); !first || !sessionRejected(err) {
			return err
		}
		w.sessions.drop(target, s)
	}
}

// sessionError is a session that could not be obtained. The request for it was
// already repeated.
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

// call is withSession with retries. Each attempt has the timeout of the
// client. Without repeatable, it is only repeated when the first attempt
// cannot have had an effect.
func (w *Workspace) call(ctx context.Context, repeatable bool, call func(context.Context, *session) error) error {
	return w.callFor(ctx, 0, repeatable, call)
}

// callFor is call for something that takes some time by itself. That time is an
// estimate, so a deadline of the caller counts instead of the limit, also when
// it is later.
func (w *Workspace) callFor(ctx context.Context, takes time.Duration, repeatable bool, call func(context.Context, *session) error) error {
	return w.client.retry(ctx, func() error {
		return w.withSession(ctx, v1.ServiceTarget{}, func(s *session) error {
			attempt, cancel := ctx, context.CancelFunc(func() {})
			if _, limited := ctx.Deadline(); w.client.timeout > 0 && (takes == 0 || !limited) {
				attempt, cancel = context.WithTimeout(ctx, w.client.timeout+takes)
			}
			defer cancel()
			return rpcError(ctx, call(attempt, s))
		})
	}, func(err error) bool {
		return !isSessionError(err) && retryable(err) && (repeatable || !ambiguous(err))
	})
}
