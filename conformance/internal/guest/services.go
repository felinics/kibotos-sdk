package guest

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
)

// LargeSize is how much the large service sends.
const LargeSize = 4 << 20

// Services are the servers every fake workspace has. They listen on the
// loopback interface of the host under ports of their own, and Dial maps the
// target a client names to them.
type Services struct {
	listeners map[string]net.Listener // by service name
}

// targets are the services a guest offers, by TCP port and Unix socket.
var targets = map[string]string{
	"7": "echo", "/run/echo.sock": "echo",
	"8080": "http", "/run/http.sock": "http",
	"9000": "greeter", "/run/greeter.sock": "greeter",
	"9001": "digest", "/run/digest.sock": "digest",
	"9002": "large", "/run/large.sock": "large",
}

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

// Dial connects to the service behind a target. It returns nil when nothing
// listens there.
func (s *Services) Dial(target Target) (*net.TCPConn, error) {
	key := target.Path
	if key == "" {
		key = strconv.Itoa(target.Port)
	}
	listener := s.listeners[targets[key]]
	if listener == nil {
		return nil, nil
	}
	connection, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		return nil, err
	}
	return connection.(*net.TCPConn), nil
}
