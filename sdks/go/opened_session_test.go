package kibotos

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	connect "connectrpc.com/connect/v2"

	ctrlv1 "github.com/felinics/kibotos-sdk/sdks/go/rpc/kibotos/ctrl/v1"
)

func openSession(t *testing.T, f *fake) *Session {
	t.Helper()
	s, err := f.ws.OpenSession(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func credentialOf(t *testing.T, s *Session) *SessionCredential {
	t.Helper()
	credential, err := s.Credential(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return credential
}

func TestOpenedSessionIsIndependent(t *testing.T) {
	f := newFake(t)
	newFakeFiles(f)
	lookup(t, f)
	first, second := openSession(t, f), openSession(t, f)
	if n := f.issuedSessions(); n != 3 {
		t.Fatalf("issued %d credentials, want one for each session", n)
	}
	seen := map[string]bool{}
	for _, s := range []*Session{f.ws.Session, first, second} {
		seen[credentialOf(t, s).Credential] = true
	}
	if len(seen) != 3 || f.ws.Files != f.ws.Session.Files || first.Files == f.ws.Files {
		t.Errorf("the sessions share something: %d credentials", len(seen))
	}
	// Whoever makes the call supplies the credential.
	f.mu.Lock()
	delete(f.valid, "credential-2")
	f.mu.Unlock()
	lookup(t, f)
	if _, err := second.LookupProcess(t.Context(), 42); err != nil {
		t.Error(err)
	}
	if n := f.issuedSessions(); n != 3 {
		t.Errorf("a call used the credential of the first opened session, %d were issued", n)
	}
	if _, err := first.LookupProcess(t.Context(), 42); err != nil || f.issuedSessions() != 4 {
		t.Errorf("LookupProcess = %v after %d credentials", err, f.issuedSessions())
	}
}

func TestSessionsAcrossARestart(t *testing.T) {
	f := newFake(t)
	newFakeFiles(f)
	f.onStart = func(*ctrlv1.StartRequest) (*fakeProcess, error) { return newFakeProcess(), nil }
	lookup(t, f)
	opened, aged, idle := openSession(t, f), openSession(t, f), openSession(t, f)
	process, err := opened.Command("sleep", "60").Spawn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	f.restart()
	ageSession(aged)

	lookup(t, f) // goes on with the new run
	if generation := credentialOf(t, f.ws.Session).Generation; generation != 2 {
		t.Errorf("the session of the workspace is at generation %d", generation)
	}
	for name, call := range map[string]func() error{
		"RPC":     func() error { _, err := opened.LookupProcess(t.Context(), 42); return err },
		"file":    func() error { _, err := opened.Files.ReadFile(t.Context(), "f"); return err },
		"desktop": func() error { return opened.Desktop.Click(t.Context(), 1, 1) },
		"generated": func() error {
			_, err := opened.RPC.Processes.Lookup(t.Context(), &ctrlv1.LookupRequest{Pid: 42})
			return err
		},
		"Do": func() error {
			req, _ := http.NewRequest("GET", "/v1/files?path=f", nil)
			_, err := opened.Do(req)
			return err
		},
		"connection": func() error { _, err := idle.DialContext(t.Context(), "tcp", "127.0.0.1:80"); return err },
		"renewal":    func() error { _, err := aged.Credential(t.Context()); return err },
		"Renew":      func() error { _, err := idle.Renew(t.Context()); return err },
		"process":    func() error { return process.Kill(t.Context()) },
	} {
		err := call()
		if !errors.Is(err, ErrWorkspaceRestarted) || !IsConflict(err) || !HasCode(err, "workspace_restarted") || !strings.Contains(err.Error(), "open a new one") {
			t.Errorf("%s: %v", name, err)
		}
	}
	f.server.CloseClientConnections()
	if _, err := process.Wait(t.Context()); !errors.Is(err, ErrWorkspaceRestarted) {
		t.Errorf("Wait = %v", err)
	}
	if again := openSession(t, f); credentialOf(t, again).Generation != 2 {
		t.Error("a new session is not for the new run")
	}
}

func TestOpenSessionFails(t *testing.T) {
	f := newFake(t)
	f.stopped = true
	if s, err := f.ws.OpenSession(t.Context()); s != nil || !IsInvalidState(err) || errors.Is(err, ErrWorkspaceRestarted) {
		t.Errorf("OpenSession = %v, %v", s, err)
	}
	if n := len(f.requests); n != 1 {
		t.Errorf("%d requests, want 1", n)
	}
}

func TestOpenedSessionRenewsByItself(t *testing.T) {
	f := newFake(t)
	s := openSession(t, f)
	first := credentialOf(t, s)
	if again := credentialOf(t, s); again.Credential != first.Credential {
		t.Error("a fresh credential was replaced")
	}
	ageSession(s)
	second := credentialOf(t, s)
	f.revoke()
	if _, err := s.LookupProcess(t.Context(), 42); err != nil {
		t.Fatal(err)
	}
	third, err := s.Renew(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if first.Credential != "credential-1" || second.Credential != "credential-2" || third.Credential != "credential-4" {
		t.Errorf("credentials %q, %q, %q", first.Credential, second.Credential, third.Credential)
	}
	if current := credentialOf(t, s); current.Credential != third.Credential {
		t.Error("Renew did not replace the credential")
	}
	for i, req := range f.requests[1:] {
		if req.ExpectedGeneration != 1 {
			t.Errorf("renewal %d expected generation %d", i+1, req.ExpectedGeneration)
		}
	}
}

// Renew reports its failure, although the old credential is still good.
func TestRenewFails(t *testing.T) {
	f := newFake(t, WithMaxRetries(0))
	s := openSession(t, f)
	f.onSession = func() { panic(http.ErrAbortHandler) }
	if _, err := s.Renew(t.Context()); !IsConnectionError(err) {
		t.Errorf("Renew = %v", err)
	}
	if _, err := s.LookupProcess(t.Context(), 42); err != nil {
		t.Errorf("the old credential is gone: %v", err)
	}
}

func TestCredentialFields(t *testing.T) {
	f := newFake(t)
	f.maxBody = 1000
	want := ServiceTarget{TCPFamily: "ipv6", TCPPort: 5432}
	credential, err := f.ws.Session.Credential(t.Context(), want)
	if err != nil {
		t.Fatal(err)
	}
	if targets := f.requests[0].ServiceTargets; len(targets) != 1 || targets[0] != want {
		t.Errorf("the credential is for %+v", targets)
	}
	if credential.ID != "wss_1" || credential.Endpoint != f.server.URL || credential.Generation != 1 || credential.MaxRequestBodyBytes != 1000 || credential.ExpiresAt.IsZero() {
		t.Errorf("credential %+v", credential)
	}
	if general := credentialOf(t, f.ws.Session); general.Credential == credential.Credential {
		t.Error("the credential for the service is the one for everything else")
	}
	renewed, err := f.ws.Session.Renew(t.Context(), want)
	if err != nil || renewed.Credential == credential.Credential || len(f.requests[2].ServiceTargets) != 1 {
		t.Errorf("Renew = %+v, %v", renewed, err)
	}
	if again, err := f.ws.Session.Credential(t.Context(), want); err != nil || again.Credential != renewed.Credential {
		t.Errorf("Credential after Renew = %+v, %v", again, err)
	}
	if _, err := f.ws.Session.Credential(t.Context(), want, want); err == nil {
		t.Error("a credential for two services is no error")
	}
}

func TestCredentialIsNotPrinted(t *testing.T) {
	f := newFake(t)
	s := openSession(t, f)
	credential := credentialOf(t, s)
	for _, value := range []any{s, s.RPC, f.ws, credential, *credential, struct{ C *SessionCredential }{credential}, []SessionCredential{*credential}} {
		for _, format := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
			if text := fmt.Sprintf(format, value); strings.Contains(text, "credential-") || strings.Contains(text, fmt.Sprintf("%x", "credential-")) {
				t.Errorf("%T with %s: %s", value, format, text)
			}
		}
		text, err := json.Marshal(value)
		if err != nil || strings.Contains(string(text), "credential-") {
			t.Errorf("%T as JSON: %s, %v", value, text, err)
		}
	}
	if text := fmt.Sprintf("%+v", credential); !strings.Contains(text, "wss_1") || !strings.Contains(text, "REDACTED") {
		t.Errorf("the credential prints as %s", text)
	}
}

func TestDo(t *testing.T) {
	f := newFake(t, WithUserAgent("agent/1"))
	var elsewhere atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere.Add(1) }))
	defer other.Close()
	f.mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
		if !f.authorized(r) {
			fileFailure(w, 403, "permission_denied", "SESSION_REVOKED", false)
			return
		}
		body, _ := io.ReadAll(r.Body)
		w.WriteHeader(http.StatusTeapot)
		fmt.Fprintf(w, "%s %s %s", r.Method, r.UserAgent(), body)
	})
	f.mux.HandleFunc("/redirect", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL, http.StatusFound) })
	f.mux.HandleFunc("/forbidden", func(w http.ResponseWriter, r *http.Request) {
		fileFailure(w, 403, "permission_denied", "PERMISSION_DENIED", false)
	})
	do := func(method, address string, body io.Reader) (int, string, error) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, address, body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer of-the-caller")
		response, err := f.ws.Session.Do(req)
		if err != nil {
			return 0, "", err
		}
		defer response.Body.Close()
		if got := req.Header.Get("Authorization"); got != "Bearer of-the-caller" {
			t.Errorf("the request of the caller was changed: %q", got)
		}
		text, err := io.ReadAll(response.Body)
		return response.StatusCode, string(text), err
	}

	for _, address := range []string{"/echo", f.server.URL + "/echo"} {
		if status, text, err := do("POST", address, strings.NewReader("hello")); err != nil || status != http.StatusTeapot || text != "POST agent/1 hello" {
			t.Errorf("%s: %d %q, %v", address, status, text, err)
		}
	}
	// A refused credential is replaced, and the body is sent again.
	f.revoke()
	if status, text, err := do("POST", "/echo", strings.NewReader("again")); err != nil || status != http.StatusTeapot || text != "POST agent/1 again" {
		t.Errorf("after a refusal: %d %q, %v", status, text, err)
	}
	// Without a way to read the body again, the caller gets the refusal, and
	// the next request works.
	f.revoke()
	if status, text, err := do("POST", "/echo", io.MultiReader(strings.NewReader("once"))); err != nil || status != http.StatusForbidden || !strings.Contains(text, "SESSION_REVOKED") {
		t.Errorf("a body that is read once: %d %q, %v", status, text, err)
	}
	if status, _, err := do("POST", "/echo", io.MultiReader(strings.NewReader("once"))); err != nil || status != http.StatusTeapot {
		t.Errorf("the request after it: %d, %v", status, err)
	}
	issued := f.issuedSessions()
	if status, text, err := do("GET", "/forbidden", nil); err != nil || status != http.StatusForbidden || !strings.Contains(text, "PERMISSION_DENIED") || f.issuedSessions() != issued {
		t.Errorf("an ordinary refusal: %d %q, %v", status, text, err)
	}

	if status, _, err := do("GET", "/redirect", nil); err != nil || status != http.StatusFound {
		t.Errorf("a redirect: %d, %v", status, err)
	}
	for _, address := range []string{other.URL, other.URL + "/echo", "http" + strings.TrimPrefix(f.server.URL, "https") + "/echo", "//example.com/echo", "echo"} {
		if _, _, err := do("GET", address, nil); err == nil || !strings.Contains(err.Error(), "must go to") {
			t.Errorf("%s: %v", address, err)
		}
	}
	if n := elsewhere.Load(); n != 0 {
		t.Errorf("another server got %d requests", n)
	}
}

func TestGeneratedClients(t *testing.T) {
	f := newFake(t)
	newFakeFiles(f)
	f.onStart = func(*ctrlv1.StartRequest) (*fakeProcess, error) {
		return newFakeProcess().write(stdout, "hi").exit(3), nil
	}
	rpc, ctx := openSession(t, f).RPC, t.Context()
	for _, refuse := range []bool{false, true} {
		if refuse {
			f.revoke()
		}
		response, err := rpc.Processes.Lookup(ctx, &ctrlv1.LookupRequest{Pid: 42})
		if err != nil || response.ExecId != "exec-1" {
			t.Fatalf("Lookup = %v, %v", response, err)
		}
		if refuse {
			f.revoke()
		}
		stream, err := rpc.Processes.Start(ctx, &ctrlv1.StartRequest{Argv: []string{"x"}})
		if err != nil {
			t.Fatal(err)
		}
		output, code := "", int32(0)
		for {
			event, err := stream.Receive()
			if err == io.EOF {
				break
			} else if err != nil {
				t.Fatal(err)
			}
			output += string(event.GetOutput().GetData())
			code += event.GetExited().GetExitCode()
		}
		if stream.Close(); output != "hi" || code != 3 {
			t.Errorf("Start: output %q, exit code %d", output, code)
		}
	}
	// Errors are those of this package, and nothing else is repeated.
	_, err := rpc.Processes.Lookup(ctx, &ctrlv1.LookupRequest{Pid: 1})
	if apiErr := (*APIError)(nil); !errors.As(err, &apiErr) || !IsNotFound(err) || apiErr.Reason != "FAILURE_REASON_NOT_FOUND" {
		t.Errorf("Lookup of a missing process: %v", err)
	}
	f.onControl = func(string) error {
		return failure(connect.CodeUnavailable, ctrlv1.FailureReason_FAILURE_REASON_UNSPECIFIED, true)
	}
	if _, err := rpc.Processes.SendInput(ctx, &ctrlv1.SendInputRequest{ExecId: "exec-1"}); !IsRetryable(err) || f.called("SendInput") != 1 {
		t.Errorf("SendInput = %v after %d calls", err, f.called("SendInput"))
	}
	f.reject = true
	issued := f.issuedSessions()
	if _, err := rpc.Processes.Lookup(ctx, &ctrlv1.LookupRequest{Pid: 42}); !IsUnauthenticated(err) || f.issuedSessions() != issued+1 {
		t.Errorf("Lookup = %v after %d more credentials", err, f.issuedSessions()-issued)
	}
	f.stopped = true
	if _, err := rpc.Processes.Lookup(ctx, &ctrlv1.LookupRequest{Pid: 42}); !IsInvalidState(err) {
		t.Errorf("Lookup in a stopped workspace: %v", err)
	}
	if _, err := rpc.Processes.Start(ctx, &ctrlv1.StartRequest{}); !IsInvalidState(err) {
		t.Errorf("Start in a stopped workspace: %v", err)
	}
}
