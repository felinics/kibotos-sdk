package cli

import (
	"context"
	"errors"
	"net"
	"os"
	"strings"
	"syscall"
	"testing"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
)

func TestParseWorkspacePortArgs(t *testing.T) {
	for _, tc := range []struct {
		name    string
		args    []string
		ref     string
		port    int
		wantErr string
	}{
		{"none", nil, "", 0, ""},
		{"lone port", []string{"8080"}, "", 8080, ""},
		{"lone workspace", []string{"dev"}, "dev", 0, ""},
		{"workspace and port", []string{"dev", "8080"}, "dev", 8080, ""},
		{"numeric workspace name", []string{"8080", "3000"}, "8080", 3000, ""},
		{"lone out-of-range port", []string{"70000"}, "", 0, "invalid port"},
		{"bad port", []string{"dev", "x"}, "", 0, "invalid port"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ref, port, err := parseWorkspacePortArgs(tc.args)
			if tc.wantErr != "" {
				var cliErr *CLIError
				if !errors.As(err, &cliErr) || cliErr.ExitCode != ExitUsage || !strings.Contains(cliErr.Message, tc.wantErr) {
					t.Fatalf("err = %v, want usage error containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil || ref != tc.ref || port != tc.port {
				t.Fatalf("got %q, %d, %v; want %q, %d", ref, port, err, tc.ref, tc.port)
			}
		})
	}
}

func TestLonePortArgument(t *testing.T) {
	t.Run("interactive open treats the lone integer as the port", func(t *testing.T) {
		h := wave3Harness(t,
			expectedRequest{"GET", workspaceListPath, "", availableWorkspaceList},
			expectedRequest{"GET", wave3Workspace + "/exposures", "", `{"data":[]}`},
			expectedRequest{"POST", wave3Workspace + "/exposures", `{"port":8080}`, `{"id":"exp_1","port":8080,"url":"https://p.example.test","status":"active"}`},
		)
		_, stderr := guidedResult(t, h, "\n", ExitOK, "open", "8080")
		requireText(t, stderr, "Select an available workspace:")
		rejectText(t, stderr, "Port (1-65535)")
	})
	for _, args := range [][]string{{"open", "8080"}, {"tunnel", "8080"}, {"exp", "create", "8080"}} {
		for _, flag := range []string{"--no-input", "--json"} {
			t.Run(strings.Join(args, " ")+" "+flag, func(t *testing.T) {
				h := wave3Harness(t)
				stdout, stderr := guidedResult(t, h, "", ExitUsage, append(append([]string{}, args...), flag)...)
				requireText(t, stderr, "before the port", "workspace ID or name is required")
				if stdout != "" {
					t.Fatalf("stdout = %q", stdout)
				}
			})
		}
	}
}

func TestTunnelListenDefaults(t *testing.T) {
	inUse := &net.OpError{Op: "listen", Net: "tcp", Err: syscall.EADDRINUSE}
	fake := func(inUseAddr string, calls *[]string, failure ...error) func(context.Context, string, string) (net.Listener, error) {
		return func(_ context.Context, _, addr string) (net.Listener, error) {
			*calls = append(*calls, addr)
			if addr == inUseAddr {
				if len(failure) > 0 {
					return nil, failure[0]
				}
				return nil, inUse
			}
			return newGuidedTunnelListener(), nil
		}
	}
	t.Run("default follows the remote port", func(t *testing.T) {
		var calls []string
		l, err := listenTunnel(context.Background(), fake("", &calls), "", kibotos.TunnelOptions{Port: 9090})
		if err != nil || l == nil || strings.Join(calls, ",") != "127.0.0.1:9090" {
			t.Fatalf("l=%v err=%v calls=%v", l, err, calls)
		}
		if _, ok := l.(*fallbackListener); ok {
			t.Fatal("unexpected fallback")
		}
	})
	t.Run("busy default falls back to a free port", func(t *testing.T) {
		var calls []string
		l, err := listenTunnel(context.Background(), fake("127.0.0.1:9090", &calls), "", kibotos.TunnelOptions{Port: 9090})
		if err != nil || strings.Join(calls, ",") != "127.0.0.1:9090,127.0.0.1:0" {
			t.Fatalf("err=%v calls=%v", err, calls)
		}
		if fb, ok := l.(*fallbackListener); !ok || fb.wantedPort != "9090" {
			t.Fatalf("listener = %#v", l)
		}
	})
	t.Run("permission errors fall back with their own notice", func(t *testing.T) {
		var calls []string
		eacces := &net.OpError{Op: "listen", Net: "tcp", Err: os.NewSyscallError("bind", syscall.EACCES)}
		l, err := listenTunnel(context.Background(), fake("127.0.0.1:22", &calls, eacces), "", kibotos.TunnelOptions{Port: 22})
		if err != nil || strings.Join(calls, ",") != "127.0.0.1:22,127.0.0.1:0" {
			t.Fatalf("err=%v calls=%v", err, calls)
		}
		fb, ok := l.(*fallbackListener)
		if !ok {
			t.Fatalf("listener = %#v", l)
		}
		want := "Cannot listen on 127.0.0.1:22 (bind: permission denied); listening on " + fb.Addr().String() + " instead."
		if got := fb.notice(); got != want {
			t.Fatalf("notice = %q, want %q", got, want)
		}
	})
	t.Run("busy default keeps the in-use notice", func(t *testing.T) {
		var calls []string
		l, err := listenTunnel(context.Background(), fake("127.0.0.1:9090", &calls), "", kibotos.TunnelOptions{Port: 9090})
		if err != nil {
			t.Fatal(err)
		}
		if got, want := l.(*fallbackListener).notice(), "Local port 9090 is in use; listening on "+l.Addr().String()+" instead."; got != want {
			t.Fatalf("notice = %q, want %q", got, want)
		}
	})
	t.Run("fallback failure reports the original error", func(t *testing.T) {
		_, err := listenTunnel(context.Background(), func(context.Context, string, string) (net.Listener, error) {
			return nil, errors.New("permission denied")
		}, "", kibotos.TunnelOptions{Port: 80})
		var cliErr *CLIError
		if !errors.As(err, &cliErr) || cliErr.Code != "listen_failed" || cliErr.ExitCode != ExitError || !strings.Contains(cliErr.Message, "127.0.0.1:80") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("explicit address never falls back", func(t *testing.T) {
		var calls []string
		_, err := listenTunnel(context.Background(), fake("127.0.0.1:18080", &calls), "127.0.0.1:18080", kibotos.TunnelOptions{Port: 8080})
		var cliErr *CLIError
		if !errors.As(err, &cliErr) || cliErr.Code != "listen_failed" || len(calls) != 1 ||
			cliErr.Message != "cannot listen on 127.0.0.1:18080: address already in use" ||
			cliErr.Hint != "Pass --listen 127.0.0.1:0 to use a free local port." {
			t.Fatalf("err = %#v, calls = %v", err, calls)
		}
	})
	t.Run("unix-path targets listen on a free port", func(t *testing.T) {
		var calls []string
		_, err := listenTunnel(context.Background(), fake("", &calls), "", kibotos.TunnelOptions{UnixPath: "/run/app.sock"})
		if err != nil || strings.Join(calls, ",") != "127.0.0.1:0" {
			t.Fatalf("err=%v calls=%v", err, calls)
		}
	})
	t.Run("busy explicit --listen exits 1 before any HTTP request", func(t *testing.T) {
		busy, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer busy.Close()
		addr := busy.Addr().String()
		h := wave3Harness(t)
		code, stdout, stderr := h.run("tunnel", "wks_test", "8080", "--listen", addr, "--json")
		if code != ExitError || stdout != "" {
			t.Fatalf("code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
		}
		requireText(t, stderr, `"code": "listen_failed"`, "cannot listen on "+addr+": address already in use")
	})
	t.Run("stopped workspace is rejected before tunneling", func(t *testing.T) {
		h := wave3Harness(t, expectedRequest{"GET", wave3Workspace, "", `{"id":"wks_test","status":"stopped"}`})
		h.listenTCP = func(context.Context, string, string) (net.Listener, error) { return newGuidedTunnelListener(), nil }
		code, _, stderr := h.run("tunnel", "wks_test", "8080", "--no-input")
		if code != ExitError {
			t.Fatalf("code = %d, stderr = %q", code, stderr)
		}
		requireText(t, stderr, "workspace wks_test must be available to open a tunnel (status: stopped)", "Start it with `kibo ws start wks_test`.")
	})
}

func TestPickWorkspaceEmptyHints(t *testing.T) {
	for _, tc := range []struct {
		name, list, hint string
	}{
		{"stopped workspaces exist", `{"data":[` + stoppedWorkspaceJSON + `]}`, "Start one with `kibo ws start <workspace>`, then try again."},
		{"no workspaces", `{"data":[]}`, "Create one with `kibo ws create`."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := wave3Harness(t, expectedRequest{"GET", workspaceListPath, "", tc.list})
			h.listenTCP = func(context.Context, string, string) (net.Listener, error) { return newGuidedTunnelListener(), nil }
			_, stderr := guidedResult(t, h, "", ExitError, "tunnel", "8080")
			requireText(t, stderr, "no available workspaces found", tc.hint)
		})
	}
}

func newGuidedTunnelListener() *guidedTunnelListener {
	return &guidedTunnelListener{conn: make(chan net.Conn), closed: make(chan struct{})}
}
