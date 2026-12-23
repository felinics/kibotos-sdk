package kibotos

import (
	"context"
	"errors"
	"io"
	"net"
	"strconv"
	"sync"
)

// PortForward forwards a local port to a port of a workspace.
type PortForward struct {
	listener net.Listener
	cancel   context.CancelFunc
	running  sync.WaitGroup

	mu  sync.Mutex
	err error
}

// ForwardPort listens on localAddress, such as "127.0.0.1:8080", and forwards
// every connection to a TCP port of the workspace. An empty address picks a
// free port on 127.0.0.1. The forwarding ends with ctx or
// [PortForward.Close].
func (w *Workspace) ForwardPort(ctx context.Context, port int, localAddress string) (*PortForward, error) {
	target := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	if _, _, _, err := parseTarget("tcp", target); err != nil || port == 0 {
		return nil, errors.New("kibotos: the port must be between 1 and 65535")
	}
	if localAddress == "" {
		localAddress = "127.0.0.1:0"
	}
	listener, err := new(net.ListenConfig).Listen(ctx, "tcp", localAddress)
	if err != nil {
		return nil, err
	}
	f := &PortForward{listener: listener}
	ctx, f.cancel = context.WithCancel(ctx)
	context.AfterFunc(ctx, func() { listener.Close() })
	f.running.Go(func() {
		for {
			local, err := listener.Accept()
			if err != nil {
				if ctx.Err() == nil {
					f.setErr(err)
				}
				return
			}
			f.running.Go(func() {
				defer local.Close()
				remote, err := w.DialContext(ctx, "tcp", target)
				if err != nil {
					if ctx.Err() == nil {
						f.setErr(err)
					}
					return
				}
				f.setErr(nil)
				defer remote.Close()
				defer context.AfterFunc(ctx, func() {
					local.Close()
					remote.Close()
				})()
				bridge(local, remote)
			})
		}
	})
	return f, nil
}

// bridge copies in both directions until both have ended.
func bridge(a, b net.Conn) {
	var wg sync.WaitGroup
	for _, pair := range [][2]net.Conn{{a, b}, {b, a}} {
		wg.Go(func() {
			from, to := pair[0], pair[1]
			_, err := io.Copy(to, from)
			if half, ok := to.(interface{ CloseWrite() error }); ok && err == nil {
				err = half.CloseWrite()
			}
			if err != nil {
				a.Close()
				b.Close()
			}
		})
	}
	wg.Wait()
}

func (f *PortForward) setErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

// Addr returns the local address.
func (f *PortForward) Addr() net.Addr { return f.listener.Addr() }

// LocalPort returns the local port.
func (f *PortForward) LocalPort() int {
	if addr, ok := f.listener.Addr().(*net.TCPAddr); ok {
		return addr.Port
	}
	return 0
}

// Err returns why the latest connection to the workspace failed, or nil if it
// did not.
func (f *PortForward) Err() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}

// Close stops listening and closes all connections.
func (f *PortForward) Close() error {
	f.cancel()
	f.running.Wait()
	return nil
}
