package guest

import (
	"errors"
	"path"
	"strconv"
	"strings"
)

// Target is a TCP loopback port or a Unix stream socket.
type Target struct {
	Family string // ipv4 or ipv6 of a TCP target
	Port   int
	Path   string // of a Unix socket
}

// NewTarget applies the rules both the session request and the handshake have
// for a target: a family with a port, or a path alone.
func NewTarget(family string, port int, socket string) (Target, error) {
	target := Target{Family: family, Port: port, Path: socket}
	if socket != "" {
		switch {
		case family != "" || port != 0:
			return target, errors.New("a target is either a TCP port or a Unix socket")
		case len(socket) < 2 || len(socket) > 107 || !path.IsAbs(socket) || path.Clean(socket) != socket || strings.ContainsAny(socket, "\x00*?[]"):
			return target, errors.New("unix_path must be a canonical absolute path of at most 107 bytes")
		}
		return target, nil
	}
	if family != "ipv4" && family != "ipv6" || port < 1 || port > 65535 {
		return target, errors.New("a TCP target needs tcp_family ipv4 or ipv6 and tcp_port 1 to 65535")
	}
	return target, nil
}

func (t Target) String() string {
	if t.Path != "" {
		return "unix:" + t.Path
	}
	if t.Family == "ipv6" {
		return "[::1]:" + strconv.Itoa(t.Port)
	}
	return "127.0.0.1:" + strconv.Itoa(t.Port)
}
