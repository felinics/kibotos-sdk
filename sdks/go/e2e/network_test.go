//go:build e2e

package e2e

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
)

// services are what the tests connect to. The conformance server has them;
// elsewhere this program runs in the workspace.
const services = `
import hashlib, http.server, os, socket, socketserver, threading

def serve(handler, port):
    class Handler(socketserver.BaseRequestHandler):
        def handle(self):
            handler(self.request)
    class TCP(socketserver.ThreadingTCPServer):
        allow_reuse_address = True
        daemon_threads = True
    threading.Thread(target=TCP(("127.0.0.1", port), Handler).serve_forever).start()

# The platform connects only to sockets of root in this directory. Whether
# root may create one there is up to the deployment.
def serve_unix(handler, path):
    class Handler(socketserver.BaseRequestHandler):
        def handle(self):
            handler(self.request)
    class Unix(socketserver.ThreadingUnixStreamServer):
        daemon_threads = True
    try:
        os.makedirs(os.path.dirname(path), exist_ok=True)
        os.umask(0o177)
        threading.Thread(target=Unix(path, Handler).serve_forever).start()
    except OSError as e:
        with open("/root/unix-socket-error", "w") as f:
            f.write(str(e))

def echo(s):
    while data := s.recv(65536):
        s.sendall(data)

def greeter(s):
    s.sendall(b"hello from the greeter\n")
    s.shutdown(socket.SHUT_WR)
    while s.recv(65536):
        pass

def digest(s):
    size, sum = 0, hashlib.sha256()
    while data := s.recv(65536):
        size += len(data)
        sum.update(data)
    s.sendall(f"{size} {sum.hexdigest()}\n".encode())

def large(s):
    s.sendall((bytes(i % 251 for i in range(65536))) * 64)

class Web(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    def do_POST(self):
        body = self.rfile.read(int(self.headers["Content-Length"]))
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)
    def log_message(self, *args):
        pass

serve(echo, 7)
serve(greeter, 9000)
serve(large, 9002)
serve_unix(digest, "/run/kibotos/services/digest.sock")
threading.Thread(target=http.server.ThreadingHTTPServer(("0.0.0.0", 8080), Web).serve_forever).start()
serve(digest, 9001) # the last one, the tests wait for it
`

var startServices sync.Once

// withServices returns the shared workspace once its services listen.
func withServices(t *testing.T) *kibotos.Workspace {
	t.Helper()
	ws := shared(t)
	startServices.Do(func() {
		ctx := context.Background()
		if conn, err := ws.DialContext(ctx, "tcp", "127.0.0.1:9001"); err == nil {
			conn.Close()
			return
		}
		need(t, ws.Files.As("root").WriteFile(ctx, "/root/services.py", []byte(services), 0o600))
		cmd := ws.Command("python3", "/root/services.py")
		cmd.User = "root"
		process, err := cmd.Spawn(ctx)
		need(t, err)
		process.Detach()
		eventually(t, "the start of the services", func() bool {
			conn, err := ws.DialContext(ctx, "tcp", "127.0.0.1:9001")
			if err == nil {
				conn.Close()
			}
			return err == nil
		})
	})
	return ws
}

func TestDialContext(t *testing.T) {
	t.Parallel()
	ctx, ws := t.Context(), withServices(t)
	question := make([]byte, 3<<20)
	rand.Read(question)
	ask := func(t *testing.T, network, address string) {
		t.Helper()
		conn, err := ws.DialContext(ctx, network, address)
		need(t, err)
		_, err = conn.Write(question)
		need(t, err)
		need(t, conn.(interface{ CloseWrite() error }).CloseWrite())
		answer, err := io.ReadAll(conn)
		want := fmt.Sprintf("%d %x\n", len(question), sha256.Sum256(question))
		check(t, err == nil && string(answer) == want, "%s answered %q, %v", address, answer, err)
		need(t, conn.Close())
	}
	ask(t, "tcp", "127.0.0.1:9001")
	ask(t, "tcp4", "localhost:9001")
	t.Run("unix", func(t *testing.T) {
		_, err := ws.DialContext(ctx, "unix", "/tmp/digest.sock")
		check(t, kibotos.IsPermissionDenied(err), "a socket of nobody: %v", err)
		if controlURL == "" {
			reason, err := ws.Files.As("root").ReadFile(ctx, "/root/unix-socket-error")
			if err == nil {
				t.Skipf("SKIP: root cannot create a socket in the directory of the platform: %s", reason)
			}
			check(t, kibotos.IsNotFound(err), "the reason: %v", err)
		}
		ask(t, "unix", "/run/kibotos/services/digest.sock")
	})

	greeter, err := ws.DialContext(ctx, "tcp", "127.0.0.1:9000")
	need(t, err)
	greeting, err := io.ReadAll(greeter)
	check(t, err == nil && string(greeting) == "hello from the greeter\n", "greeting %q, %v", greeting, err)
	_, err = greeter.Write([]byte("still open"))
	need(t, err)
	need(t, greeter.Close())

	large, err := ws.DialContext(ctx, "tcp", "127.0.0.1:9002")
	need(t, err)
	n, err := io.Copy(io.Discard, large)
	check(t, err == nil && n == 4<<20, "read %d bytes, %v", n, err)
	need(t, large.Close())

	echo, err := ws.DialContext(ctx, "tcp", "127.0.0.1:7")
	need(t, err)
	defer echo.Close()
	need(t, echo.SetReadDeadline(time.Now().Add(50*time.Millisecond)))
	_, err = echo.Read(make([]byte, 1))
	var timeout net.Error
	check(t, err != nil && asNetError(err, &timeout) && timeout.Timeout(), "a read without data: %v", err)
	need(t, echo.SetReadDeadline(time.Time{}))
	need(t, echo.SetWriteDeadline(time.Now().Add(time.Minute)))
	need(t, echo.SetDeadline(time.Now().Add(time.Minute)))
	check(t, echo.RemoteAddr().String() == "127.0.0.1:7" && echo.LocalAddr().Network() == "tcp", "addresses %v and %v", echo.LocalAddr(), echo.RemoteAddr())
	_, err = echo.Write([]byte("ping"))
	need(t, err)
	reply := make([]byte, 4)
	_, err = io.ReadFull(echo, reply)
	check(t, err == nil && string(reply) == "ping", "echo %q, %v", reply, err)

	_, err = ws.DialContext(ctx, "tcp", "127.0.0.1:9")
	check(t, err != nil, "connected to a port without a service")
}

func asNetError(err error, target *net.Error) bool {
	e, ok := err.(net.Error)
	*target = e
	return ok
}

func TestHTTPClient(t *testing.T) {
	t.Parallel()
	ws := withServices(t)
	hc := &http.Client{Transport: &http.Transport{DialContext: ws.DialContext}}
	defer hc.CloseIdleConnections()
	post(t, hc, "http://workspace:8080/echo")

	forward, err := ws.ForwardPort(t.Context(), 8080, "")
	need(t, err)
	check(t, forward.LocalPort() > 0 && strings.HasPrefix(forward.Addr().String(), "127.0.0.1:"), "address %v", forward.Addr())
	local := &http.Client{Transport: &http.Transport{}}
	defer local.CloseIdleConnections()
	post(t, local, "http://"+forward.Addr().String()+"/echo")
	need(t, forward.Err())
	need(t, forward.Close())
}

func post(t *testing.T, hc *http.Client, address string) {
	t.Helper()
	body := strings.Repeat("0123456789", 100_000)
	response, err := hc.Post(address, "text/plain", strings.NewReader(body))
	need(t, err)
	defer response.Body.Close()
	got, err := io.ReadAll(response.Body)
	check(t, err == nil && response.StatusCode == 200 && string(got) == body, "%s answered %d with %d bytes, %v", address, response.StatusCode, len(got), err)
}

func TestExposures(t *testing.T) {
	t.Parallel()
	ctx, ws := t.Context(), withServices(t)
	var created []string
	for range 3 {
		exposure, err := ws.Expose(ctx, 8080, 10*time.Minute)
		lacking(t, "exposures", err)
		cleanup(t, func(ctx context.Context) error {
			_, err := client.Exposures.Revoke(ctx, ws.ID, exposure.ID)
			return err
		})
		created = append(created, exposure.ID)
	}
	exposure, err := client.Exposures.Get(ctx, ws.ID, created[0])
	need(t, err)
	check(t, exposure.Port == 8080 && exposure.Status == kibotos.ExposureStatusActive && time.Until(exposure.ExpiresAt) < 11*time.Minute, "exposure %+v", exposure)
	if address, err := url.Parse(exposure.URL); err == nil && strings.HasSuffix(address.Host, ".example.com") {
		t.Log("SKIP: the address of the exposure is an example, so it is not requested")
	} else {
		eventually(t, "an answer of the exposure", func() bool {
			response, err := http.Post(exposure.URL+"/echo", "text/plain", strings.NewReader("x"))
			if err == nil {
				response.Body.Close()
			}
			return err == nil && response.StatusCode == 200
		})
	}
	all, err := ws.Exposures(ctx)
	need(t, err)
	got := ids(t, client.Exposures.Iter(ctx, ws.ID, kibotos.ListExposuresRequest{Limit: 1}), func(e kibotos.Exposure) string { return e.ID })
	for _, id := range created {
		check(t, slices.Contains(got, id) && slices.ContainsFunc(all, func(e kibotos.Exposure) bool { return e.ID == id }), "%s is not in the lists", id)
	}
	revoked, err := client.Exposures.Revoke(ctx, ws.ID, created[0])
	need(t, err)
	check(t, revoked.Status == kibotos.ExposureStatusRevoked && revoked.RevokedAt != nil, "revoked %+v", revoked)
	page, err := client.Exposures.List(ctx, ws.ID, kibotos.ListExposuresRequest{IncludeRevoked: true, Limit: 100})
	need(t, err)
	check(t, len(page.Data) > 0, "page %+v", page)
}

// No traffic goes to these addresses. The platform refuses reserved ranges for
// a proxy, so it has a name of a domain for examples.
func TestNetworkPolicy(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	egress, err := client.Egresses.Create(ctx, kibotos.CreateEgressRequest{
		Name: t.Name(), Labels: labels, Protocol: kibotos.EgressProtocolSocks5, UDPEnabled: true, Zone: shared(t).Zone,
		Socks5: kibotos.EgressSocks5Input{Address: "proxy.example.com:1080", Username: "user", Password: "password"},
	})
	lacking(t, "egresses", err)
	cleanup(t, func(ctx context.Context) error { return client.Egresses.Delete(ctx, egress.ID) })
	resolver, err := client.Resolvers.Create(ctx, kibotos.CreateResolverRequest{
		Name: t.Name(), Labels: labels, Protocol: kibotos.ResolverProtocolUDP, UDP: kibotos.ResolverAddress{Address: "1.1.1.1:53"}, Zone: shared(t).Zone,
	})
	lacking(t, "resolvers", err)
	cleanup(t, func(ctx context.Context) error { return client.Resolvers.Delete(ctx, resolver.ID) })

	ws := newWorkspace(t, func(req *kibotos.CreateWorkspaceRequest) {
		req.Zone, req.Network = shared(t).Zone, kibotos.NetworkPolicy{Mode: kibotos.NetworkModeDenyAll}
	})
	check(t, ws.Network.Mode == kibotos.NetworkModeDenyAll, "network %+v", ws.Network)
	need(t, ws.SetNetwork(ctx, kibotos.SetNetworkRequest{
		Mode: kibotos.NetworkModePublicInternet, Deny: []string{"198.51.100.0/24"},
		Egresses:  []kibotos.NetworkEgressRule{{EgressID: egress.ID, Destinations: []string{"10.0.0.0/8"}}},
		Resolvers: []kibotos.NetworkResolverRule{{ResolverID: resolver.ID, Path: kibotos.NetworkResolverPath{Type: kibotos.ResolverPathTypeDirect}}},
	}))
	check(t, len(ws.Network.Egresses) == 1 && len(ws.Network.Resolvers) == 1 && ws.Network.Deny[0] == "198.51.100.0/24", "network %+v", ws.Network)
	need(t, ws.SetNetwork(ctx, kibotos.SetNetworkRequest{Mode: kibotos.NetworkModePublicInternet}))

	egress, err = client.Egresses.Update(ctx, egress.ID, kibotos.UpdateEgressRequest{Name: kibotos.Some("renamed"), Labels: map[string]*string{"x": kibotos.Ptr("y")}})
	need(t, err)
	check(t, egress.Name != nil && *egress.Name == "renamed" && egress.Labels["x"] == "y", "updated %+v", egress)
	_, err = client.Egresses.Replace(ctx, egress.ID, kibotos.ReplaceEgressRequest{
		Protocol:    kibotos.EgressProtocolShadowsocks,
		Shadowsocks: kibotos.EgressShadowsocksInput{Address: "proxy.example.com:8388", Method: kibotos.ShadowsocksMethodAES256GCM, Password: key},
	})
	need(t, err)
	egress, err = client.Egresses.Get(ctx, egress.ID)
	need(t, err)
	check(t, egress.Protocol == kibotos.EgressProtocolShadowsocks && egress.Shadowsocks != nil && egress.Socks5 == nil, "replaced %+v", egress)

	resolver, err = client.Resolvers.Update(ctx, resolver.ID, kibotos.UpdateResolverRequest{Name: kibotos.Null[string]()})
	need(t, err)
	check(t, resolver.Name == nil, "updated %+v", resolver)
	_, err = client.Resolvers.Replace(ctx, resolver.ID, kibotos.ReplaceResolverRequest{
		Protocol: kibotos.ResolverProtocolHTTPS, HTTPS: kibotos.ResolverHTTPS{URL: "https://dns.example.com/dns-query"},
	})
	need(t, err)
	resolver, err = client.Resolvers.Get(ctx, resolver.ID)
	need(t, err)
	check(t, resolver.Protocol == kibotos.ResolverProtocolHTTPS && resolver.HTTPS != nil, "replaced %+v", resolver)

	got := ids(t, client.Egresses.Iter(ctx, kibotos.ListEgressesRequest{Labels: labels}), func(e kibotos.Egress) string { return e.ID })
	check(t, slices.Contains(got, egress.ID), "egresses %v", got)
	got = ids(t, client.Resolvers.Iter(ctx, kibotos.ListResolversRequest{Labels: labels}), func(r kibotos.Resolver) string { return r.ID })
	check(t, slices.Contains(got, resolver.ID), "resolvers %v", got)
	egresses, err := client.Egresses.List(ctx, kibotos.ListEgressesRequest{Labels: labels, Limit: 1})
	check(t, err == nil && len(egresses.Data) == 1, "egresses %+v, %v", egresses, err)
	resolvers, err := client.Resolvers.List(ctx, kibotos.ListResolversRequest{Labels: labels, Limit: 1})
	check(t, err == nil && len(resolvers.Data) == 1, "resolvers %+v, %v", resolvers, err)
	for _, err := range client.Egresses.Pages(ctx, kibotos.ListEgressesRequest{Labels: labels}) {
		need(t, err)
	}
	for _, err := range client.Resolvers.Pages(ctx, kibotos.ListResolversRequest{Labels: labels}) {
		need(t, err)
	}
}
