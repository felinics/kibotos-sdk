package guest

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"

	"connectrpc.com/connect/v2"

	ctrlv1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/rpc/kibotos/ctrl/v1"
)

const stageConnect = ctrlv1.FailureStage_FAILURE_STAGE_CONNECTING_SERVICE

// LargeSize is how much the large service sends.
const LargeSize = 4 << 20

// Services are the servers every fake workspace has. They listen on the
// loopback interface of the host under ports of their own, and Dial maps the
// target a client names to them.
type Services struct {
	listeners map[string]net.Listener // by service name
}

// ports are the services a guest offers, by TCP port. Each one also has a Unix
// socket with its name.
var ports = map[int]string{7: "echo", 8080: "http", 9000: "greeter", 9001: "digest", 9002: "large"}

// socketDirectory is the only place where the platform connects to Unix
// sockets. It and the sockets belong to root.
const socketDirectory = "/run/kibotos/services"

// Greeting is what the greeter sends before it ends its direction.
const Greeting = "hello from the greeter\n"

// NewServices starts the services.
func NewServices() (*Services, error) {
	services := &Services{listeners: map[string]net.Listener{}}
	for name, serve := range map[string]func(*net.TCPConn){
		// echo sends back what it reads and ends when the client does.
		"echo": func(c *net.TCPConn) { _, _ = io.Copy(c, c) },
		// greeter speaks first, ends its direction and then only reads.
		"greeter": func(c *net.TCPConn) {
			_, _ = io.WriteString(c, Greeting)
			_ = c.CloseWrite()
			_, _ = io.Copy(io.Discard, c)
		},
		// digest answers once the client ended its direction.
		"digest": func(c *net.TCPConn) {
			hash := sha256.New()
			size, _ := io.Copy(hash, c)
			_, _ = fmt.Fprintf(c, "%d %x\n", size, hash.Sum(nil))
		},
		// large sends more than one message can carry, without being asked.
		"large": func(c *net.TCPConn) {
			block := make([]byte, 64<<10)
			for i := range block {
				block[i] = byte(i % 251)
			}
			for sent := 0; sent < LargeSize; sent += len(block) {
				if _, err := c.Write(block); err != nil {
					return
				}
			}
		},
	} {
		listener, err := services.listen(name)
		if err != nil {
			return nil, err
		}
		go func() {
			for {
				connection, err := listener.Accept()
				if err != nil {
					return
				}
				go func() {
					defer func() { _ = connection.Close() }()
					serve(connection.(*net.TCPConn))
				}()
			}
		}()
	}
	listener, err := services.listen("http")
	if err != nil {
		return nil, err
	}
	go func() { _ = http.Serve(listener, page()) }()
	return services, nil
}

// page is the HTTP server on port 8080.
func page() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "hello from port 8080\n") })
	mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
		// All of it first: net/http drops the rest of a body once the answer
		// has begun.
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", r.Header.Get("Content-Type"))
		_, _ = w.Write(body)
	})
	mux.HandleFunc("GET /bytes/{count}", func(w http.ResponseWriter, r *http.Request) {
		count, err := strconv.ParseInt(r.PathValue("count"), 10, 32)
		if err != nil {
			http.Error(w, "count must be a number", http.StatusBadRequest)
			return
		}
		_, _ = io.CopyN(w, zeros{}, count)
	})
	return mux
}

func (s *Services) listen(name string) (net.Listener, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err == nil {
		s.listeners[name] = listener
	}
	return listener, err
}

// Dial connects to the service behind a target of a guest with these files.
func (s *Services) Dial(files *Files, target Target) (*net.TCPConn, error) {
	name := ports[target.Port]
	if target.Path != "" {
		var err error
		if name, err = files.listening(target.Path); err != nil {
			return nil, err
		}
	}
	listener := s.listeners[name]
	if listener == nil {
		return nil, Fail(connect.CodeUnavailable, stageConnect, "connection to "+target.String()+" was refused")
	}
	connection, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		return nil, Fail(connect.CodeUnavailable, stageConnect, err.Error())
	}
	return connection.(*net.TCPConn), nil
}

// listening returns the service that listens on a Unix socket.
func (f *Files) listening(at string) (string, error) {
	refused := func(message string) (string, error) {
		return "", Fail(connect.CodePermissionDenied, stageConnect, message)
	}
	if !strings.HasPrefix(at, socketDirectory+"/") {
		return refused("unix service path is outside the managed directory")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	where, err := f.find(at, account{}, stageConnect, false)
	switch {
	case err != nil:
		return "", err
	case where.path != at || where.node != nil && where.node.link != "":
		return refused("unix service path has a symbolic link")
	case where.node == nil:
		return "", Fail(connect.CodeNotFound, stageConnect, "the socket "+at+" does not exist")
	case where.node.service == "":
		return refused("unix service target is not a socket")
	}
	return where.node.service, nil
}
