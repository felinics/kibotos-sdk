package kibotos

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	v1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/v1"
)

func lookup(t *testing.T, f *fake) {
	t.Helper()
	if id, err := f.ws.LookupProcess(t.Context(), 42); err != nil || id != "exec-1" {
		t.Fatalf("LookupProcess = %q, %v", id, err)
	}
}

func TestSessionIsSharedByConcurrentCalls(t *testing.T) {
	f := newFake(t)
	f.onSession = func() { time.Sleep(20 * time.Millisecond) }
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() { lookup(t, f) })
	}
	wg.Wait()
	if n := f.issuedSessions(); n != 1 {
		t.Errorf("issued %d sessions, want 1", n)
	}
}

func TestSessionIsRenewedBeforeItExpires(t *testing.T) {
	f := newFake(t)
	lookup(t, f)
	f.age()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { lookup(t, f) })
	}
	wg.Wait()
	if n := f.issuedSessions(); n != 2 {
		t.Errorf("issued %d sessions, want 2", n)
	}
	if got := f.requests[1].ExpectedGeneration; got != 1 {
		t.Errorf("renewal expected generation %d, want 1", got)
	}
}

func TestSessionRenewalAfterRestart(t *testing.T) {
	f := newFake(t)
	lookup(t, f)
	f.mu.Lock()
	f.generation = 2
	f.mu.Unlock()
	f.age()
	lookup(t, f)
	if got := len(f.requests); got != 3 {
		t.Errorf("%d session requests, want 3: the first, a renewal that conflicts, a new one", got)
	}
}

func TestSessionLivesOnWhenRenewalFails(t *testing.T) {
	f := newFake(t, WithMaxRetries(0))
	lookup(t, f)
	f.age()
	f.onSession = func() { panic(http.ErrAbortHandler) }
	lookup(t, f)
	f.onSession = nil
	lookup(t, f)
	if n := f.issuedSessions(); n != 2 {
		t.Errorf("issued %d sessions, want 2", n)
	}
}

func TestSessionIgnoresLocalClock(t *testing.T) {
	for _, clock := range []time.Duration{-24 * time.Hour, 24 * time.Hour} {
		f := newFake(t)
		f.clock = clock
		lookup(t, f)
		lookup(t, f)
		if n := f.issuedSessions(); n != 1 {
			t.Errorf("clock %v: issued %d sessions, want 1", clock, n)
		}
	}
}

func TestRevokedSessionIsReplacedOnce(t *testing.T) {
	f := newFake(t, WithMaxRetries(0))
	lookup(t, f)
	f.revoke()
	lookup(t, f)
	if n := f.issuedSessions(); n != 2 {
		t.Errorf("issued %d sessions, want 2", n)
	}
}

func TestRejectedSessionsDoNotLoop(t *testing.T) {
	f := newFake(t)
	f.reject = true
	_, err := f.ws.LookupProcess(t.Context(), 42)
	if !IsUnauthenticated(err) {
		t.Errorf("error is %v", err)
	}
	if n := f.issuedSessions(); n != 2 {
		t.Errorf("issued %d sessions, want 2", n)
	}
}

func TestSessionRequestSurvivesTheFirstCaller(t *testing.T) {
	f := newFake(t)
	entered, release := make(chan struct{}), make(chan struct{})
	f.onSession = func() { close(entered); <-release }
	ctx, cancel := context.WithCancel(t.Context())
	first := make(chan error, 1)
	go func() {
		_, err := f.ws.LookupProcess(ctx, 42)
		first <- err
	}()
	<-entered
	second := make(chan error, 1)
	go func() {
		_, err := f.ws.LookupProcess(t.Context(), 42)
		second <- err
	}()
	cancel()
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Errorf("first caller got %v", err)
	}
	close(release)
	if err := <-second; err != nil {
		t.Errorf("second caller got %v", err)
	}
	if n := f.issuedSessions(); n != 1 {
		t.Errorf("issued %d sessions, want 1", n)
	}
}

func TestSessionPerServiceTarget(t *testing.T) {
	f := newFake(t)
	target := v1.ServiceTarget{TCPFamily: v1.LoopbackAddressFamilyIpv4, TCPPort: 5432}
	for range 2 {
		for _, key := range []v1.ServiceTarget{{}, target} {
			if _, err := f.ws.session(t.Context(), key); err != nil {
				t.Fatal(err)
			}
		}
	}
	if len(f.requests) != 2 || len(f.requests[0].ServiceTargets) != 0 || len(f.requests[1].ServiceTargets) != 1 || f.requests[1].ServiceTargets[0] != target {
		t.Errorf("session requests: %+v", f.requests)
	}
}

func TestSessionServer(t *testing.T) {
	https, _ := NewClient("key", WithBaseURL("https://api.example.com"))
	plain, _ := NewClient("key", WithBaseURL("http://127.0.0.1:1"))
	for _, tt := range []struct {
		client   *Client
		endpoint string
		want     string
	}{
		{https, "https://node.example.com", "https://node.example.com/"},
		{https, "https://node.example.com:8443/", "https://node.example.com:8443/"},
		{https, "http://node.example.com", ""},
		{https, "https://user@node.example.com", ""},
		{https, "ftp://node.example.com", ""},
		{https, "", ""},
		{plain, "http://127.0.0.1:2", "http://127.0.0.1:2/"},
	} {
		got, err := tt.client.sessionServer(tt.endpoint)
		if got != tt.want || (err == nil) != (tt.want != "") {
			t.Errorf("sessionServer(%q) = %q, %v; want %q", tt.endpoint, got, err, tt.want)
		}
	}
}

func TestErrorsDoNotHoldTheCredential(t *testing.T) {
	f := newFake(t, WithMaxRetries(0))
	lookup(t, f)
	f.server.CloseClientConnections()
	f.server.Close()
	_, err := f.ws.LookupProcess(t.Context(), 42)
	if err == nil || strings.Contains(err.Error(), "credential-") || strings.Contains(err.Error(), "sk_test") {
		t.Errorf("error is %v", err)
	}
	if !IsConnectionError(err) {
		t.Errorf("%v is not a connection error", err)
	}
}
