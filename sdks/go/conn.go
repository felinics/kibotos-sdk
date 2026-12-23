package kibotos

import (
	"context"
	"net"
)

// DialContext connects to a service inside the workspace. It has the signature
// that [net/http.Transport] and many database drivers expect.
//
// The network is "tcp", "tcp4", "tcp6" or "unix". A TCP service is reached on
// the loopback addresses 127.0.0.1, [::1] or localhost; the host name
// "workspace" means the same as localhost. For "unix" the address is an
// absolute path.
//
// The connection has a CloseWrite method like [net.TCPConn]. ctx limits only
// the connecting.
func (w *Workspace) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	panic(todo)
}
