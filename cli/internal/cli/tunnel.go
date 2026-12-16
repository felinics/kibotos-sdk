package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"syscall"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"
)

func (a *App) newTunnelCmd(listenTCP func(context.Context, string, string) (net.Listener, error)) *cobra.Command {
	var target kibotos.TunnelOptions
	var listen string
	cmd := &cobra.Command{
		Use:     "tunnel [workspace] [port]",
		Short:   "Forward a local TCP listener to a workspace TCP port or Unix socket",
		Example: "  kibo tunnel\n  kibo tunnel wks_123 8080\n  kibo tunnel wks_123 --unix-path /run/app.sock",
		Args:    cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref, port, err := parseWorkspacePortArgs(args)
			if err != nil {
				return err
			}
			unixPath := cmd.Flags().Changed("unix-path")
			if unixPath && (!strings.HasPrefix(target.UnixPath, "/") || strings.ContainsRune(target.UnixPath, 0)) {
				return usageError("--unix-path must be an absolute guest path")
			}
			if unixPath && port != 0 {
				return usageError("a positional port conflicts with --unix-path")
			}
			target.Port = port
			if target.Family != "" && (unixPath || (target.Family != "ipv4" && target.Family != "ipv6")) {
				return usageError("--family requires a TCP target and must be ipv4 or ipv6")
			}
			if cmd.Flags().Changed("listen") {
				_, localPort, err := net.SplitHostPort(listen)
				if err != nil {
					return usageError("invalid --listen address %q: expected host:port", listen)
				}
				if _, err := net.LookupPort("tcp", localPort); err != nil {
					return usageError("invalid --listen port %q", localPort)
				}
			}
			missingPort := usageErrorWithHint(portHint("kibo tunnel wks_123 8080", ", or pass --unix-path <path>"), "workspace port is required")
			if err := a.requireWorkspaceAndPort("tunnel", ref, port, !unixPath, missingPort); err != nil {
				return err
			}
			ctx := cmd.Context()
			var listener net.Listener
			defer func() {
				if listener != nil {
					_ = listener.Close()
				}
			}()
			// With the target known up front, bind before any auth or HTTP.
			if target.Port != 0 || unixPath {
				if listener, err = listenTunnel(ctx, listenTCP, listen, target); err != nil {
					return err
				}
			}
			client, id, ws, err := a.resolveCommandWorkspace(withStartHint(ctx), ref, isAvailableWorkspace, "no available workspaces found", "Select an available workspace:")
			if err != nil {
				return err
			}
			if ws == nil {
				if ws, err = client.Workspaces.Get(ctx, id); err != nil {
					return err
				}
			}
			if ws.Status != kibotos.WorkspaceStatusAvailable {
				return &CLIError{
					ExitCode: ExitError,
					Code:     "invalid_state",
					Message:  fmt.Sprintf("workspace %s must be available to open a tunnel (status: %s)", id, ws.Status),
					Hint:     fmt.Sprintf("Start it with `kibo ws start %s`.", id),
				}
			}
			if target.Port == 0 && !unixPath {
				raw, err := a.prompter().Input("Guest port to forward (1-65535)", "8080", validatePort)
				if err != nil {
					return err
				}
				target.Port, _ = strconv.Atoi(raw)
				if listener, err = listenTunnel(ctx, listenTCP, listen, target); err != nil {
					return err
				}
			}
			p := a.printer()
			if fb, ok := listener.(*fallbackListener); ok {
				p.Warnf("%s", fb.notice())
			}
			if p.IsJSON() {
				if err := p.JSON(map[string]any{"workspace_id": id, "listen": listener.Addr().String()}); err != nil {
					return err
				}
			} else if p.IsQuiet() {
				if err := p.ID(listener.Addr().String()); err != nil {
					return err
				}
			} else if _, err := fmt.Fprintln(p.Out, "Listening on", listener.Addr()); err != nil {
				return err
			}
			return serveTunnel(ctx, listener, func(ctx context.Context) (*kibotos.BinarySocket, error) {
				return client.Workspaces.DialTunnel(ctx, id, target)
			}, func(err error) {
				_, detail := classifyError(err, hintContext{})
				if p.IsJSON() {
					p.ErrorJSON(jsonErrorEnvelope{Error: detail})
				} else {
					_, _ = fmt.Fprintln(p.Err, "Tunnel connection:", err)
				}
			})
		},
	}
	cmd.Flags().StringVar(&target.UnixPath, "unix-path", "", "Absolute path to a guest Unix stream socket")
	cmd.Flags().StringVar(&target.Family, "family", "", "Guest loopback family (ipv4 or ipv6)")
	cmd.Flags().StringVar(&listen, "listen", "", "Local TCP address to listen on (default 127.0.0.1:<port>, or a free port when taken)")
	return cmd
}

// fallbackListener marks a listener bound to a free port because the default
// local port could not be bound.
type fallbackListener struct {
	net.Listener
	wantedPort string
	cause      error
}

// notice explains the fallback: a taken port is named as such, any other bind
// error gives its short reason.
func (f *fallbackListener) notice() string {
	if errors.Is(f.cause, syscall.EADDRINUSE) {
		return fmt.Sprintf("Local port %s is in use; listening on %s instead.", f.wantedPort, f.Addr())
	}
	return fmt.Sprintf("Cannot listen on %s (%s); listening on %s instead.",
		net.JoinHostPort("127.0.0.1", f.wantedPort), listenReason(f.cause), f.Addr())
}

// listenTunnel binds the local tunnel listener. An empty explicit address
// means 127.0.0.1:<remote port>, falling back to a free port only when that
// default cannot be bound (taken, or not permitted such as a port below 1024);
// Unix-socket targets bind a free port directly. An explicit address never
// falls back.
func listenTunnel(ctx context.Context, listenTCP func(context.Context, string, string) (net.Listener, error), explicit string, target kibotos.TunnelOptions) (net.Listener, error) {
	if explicit != "" {
		l, err := listenTCP(ctx, "tcp", explicit)
		if err != nil {
			return nil, listenFailed(explicit, err)
		}
		return l, nil
	}
	if target.Port == 0 {
		l, err := listenTCP(ctx, "tcp", "127.0.0.1:0")
		if err != nil {
			return nil, listenFailed("127.0.0.1:0", err)
		}
		return l, nil
	}
	wanted := strconv.Itoa(target.Port)
	addr := net.JoinHostPort("127.0.0.1", wanted)
	l, bindErr := listenTCP(ctx, "tcp", addr)
	if bindErr == nil {
		return l, nil
	}
	l, err := listenTCP(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, listenFailed(addr, bindErr)
	}
	return &fallbackListener{Listener: l, wantedPort: wanted, cause: bindErr}, nil
}

// listenReason is a short, human reason for a bind error.
func listenReason(err error) string {
	if errors.Is(err, syscall.EADDRINUSE) {
		return "address already in use"
	}
	if opErr := (*net.OpError)(nil); errors.As(err, &opErr) && opErr.Err != nil {
		return opErr.Err.Error()
	}
	return err.Error()
}

func listenFailed(addr string, err error) error {
	reason := listenReason(err)
	return &CLIError{
		ExitCode: ExitError,
		Code:     "listen_failed",
		Message:  fmt.Sprintf("cannot listen on %s: %s", addr, reason),
		Hint:     "Pass --listen 127.0.0.1:0 to use a free local port.",
	}
}

func serveTunnel(ctx context.Context, listener net.Listener, dial func(context.Context) (*kibotos.BinarySocket, error), report func(error)) error {
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(ctx, func() { _ = listener.Close() })
	defer stop()
	var workers sync.WaitGroup
	var errorsMu sync.Mutex
	defer func() { cancel(); workers.Wait() }()
	for {
		conn, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		workers.Add(1)
		go func() {
			defer workers.Done()
			defer conn.Close()
			socket, err := dial(ctx)
			if err == nil {
				err = bridgeTunnel(ctx, conn, socket)
			}
			if err != nil && ctx.Err() == nil {
				errorsMu.Lock()
				report(err)
				errorsMu.Unlock()
			}
		}()
	}
}

func bridgeTunnel(ctx context.Context, conn net.Conn, socket *kibotos.BinarySocket) error {
	defer socket.CloseNow()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	outgoing := make(chan error, 1)
	go func() {
		outgoing <- forwardTunnelInput(ctx, conn, socket)
		cancel()
	}()

	var remoteErr error
	for {
		data, err := socket.Read(ctx)
		if err != nil {
			remoteErr = err
			break
		}
		if _, err := conn.Write(data); err != nil {
			remoteErr = err
			break
		}
	}
	cancel()
	_ = conn.Close()
	localErr := <-outgoing
	if tunnelConnectionError(remoteErr) {
		return remoteErr
	}
	if tunnelConnectionError(localErr) {
		return localErr
	}
	return nil
}

func forwardTunnelInput(ctx context.Context, conn net.Conn, socket *kibotos.BinarySocket) error {
	buf := make([]byte, 32<<10)
	for {
		n, err := conn.Read(buf)
		if n > 0 {
			if writeErr := socket.Write(ctx, buf[:n]); writeErr != nil {
				return writeErr
			}
		}
		if errors.Is(err, io.EOF) {
			// A normal WebSocket close signals EOF to the guest.
			return socket.Close()
		}
		if err != nil {
			return err
		}
	}
}

func tunnelConnectionError(err error) bool {
	return err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, context.Canceled) &&
		!errors.Is(err, net.ErrClosed) && !errors.Is(err, io.ErrClosedPipe)
}
