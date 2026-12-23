package kibotos

import (
	"context"
	"net"
)

// PortForward forwards a local port to a port of a workspace.
type PortForward struct{ listener net.Listener }

// ForwardPort listens on localAddress, such as "127.0.0.1:8080", and forwards
// every connection to a TCP port of the workspace. An empty address picks a
// free port on 127.0.0.1. The forwarding ends with ctx or
// [PortForward.Close].
func (w *Workspace) ForwardPort(ctx context.Context, port int, localAddress string) (*PortForward, error) {
	panic(todo)
}

// Addr returns the local address.
func (f *PortForward) Addr() net.Addr { return f.listener.Addr() }

// LocalPort returns the local port.
func (f *PortForward) LocalPort() int { panic(todo) }

// Err returns why the latest connection to the workspace failed, or nil if it
// did not.
func (f *PortForward) Err() error { panic(todo) }

// Close stops listening and closes all connections.
func (f *PortForward) Close() error { panic(todo) }
