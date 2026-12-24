package kibotos

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	connect "connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"connectrpc.com/connect/v2/connectproto"

	v1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/v1"
	ctrlv1 "github.com/felinics/kibotos-sdk/sdks/go/rpc/kibotos/ctrl/v1"
	"github.com/felinics/kibotos-sdk/sdks/go/rpc/kibotos/ctrl/v1/ctrlv1connect"
)

// fake is the least that the runtime of the SDK needs to talk to: the API
// that issues sessions, and a workspace whose failures a test can choose. The
// e2e suite covers how a real one behaves.
type fake struct {
	t      *testing.T
	server *httptest.Server
	mux    *http.ServeMux
	client *Client
	ws     *Workspace

	ctrlv1connect.UnimplementedProcessServiceHandler
	ctrlv1connect.UnimplementedFilesystemServiceHandler
	ctrlv1connect.UnimplementedDesktopServiceHandler

	mu         sync.Mutex
	generation int
	lifetime   time.Duration
	clock      time.Duration // how far the server is ahead
	maxBody    int
	stopped    bool
	reject     bool // no session is good enough
	issued     int
	requests   []v1.CreateWorkspaceSessionRequest
	valid      map[string]int // credential to generation
	onSession  func()

	files     *fakeFiles
	performed [][]*ctrlv1.DesktopAction // the actions of every request
	limits    []time.Duration           // how much time every request had
	processes map[string]*fakeProcess
	onStart   func(*ctrlv1.StartRequest) (*fakeProcess, error)
	onControl func(name string) error // before a control call takes effect
	afterCall func(name string) error // after it took effect
	calls     []string
	started   int
}

func newFake(t *testing.T, opts ...ClientOption) *fake {
	t.Helper()
	f := &fake{
		t: t, mux: http.NewServeMux(), generation: 1, lifetime: time.Hour,
		valid: map[string]int{}, processes: map[string]*fakeProcess{},
	}
	f.mux.HandleFunc("POST /v1/workspaces/{id}/sessions", f.createSession)
	rpc := connect.NewServer()
	ctrlv1connect.RegisterProcessServiceHandler(rpc, f)
	ctrlv1connect.RegisterFilesystemServiceHandler(rpc, f)
	ctrlv1connect.RegisterDesktopServiceHandler(rpc, f)
	connecthttp.Mount(f.mux, rpc)
	f.server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/kibotos.ctrl.v1.") && !f.authorized(r) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"code":"unauthenticated","message":"session is not valid"}`)
			return
		}
		f.mux.ServeHTTP(w, r)
	}))
	f.server.EnableHTTP2 = true
	f.server.Config.ErrorLog = nil
	f.server.StartTLS()
	t.Cleanup(func() {
		f.server.CloseClientConnections()
		f.server.Close()
	})
	opts = append([]ClientOption{
		WithBaseURL(f.server.URL), WithHTTPClient(f.server.Client()), WithRetryBackoff(time.Millisecond, 5*time.Millisecond),
	}, opts...)
	client, err := NewClient("sk_test", opts...)
	if err != nil {
		t.Fatal(err)
	}
	f.client, f.ws = client, client.Workspaces.Ref("ws_1")
	return f
}

func (f *fake) createSession(w http.ResponseWriter, r *http.Request) {
	var req v1.CreateWorkspaceSessionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		f.t.Errorf("session request: %v", err)
	}
	f.mu.Lock()
	hook := f.onSession
	f.mu.Unlock()
	if hook != nil {
		hook()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, req)
	if f.stopped {
		writeError(w, 409, "invalid_state", "workspace is stopped")
		return
	}
	if req.ExpectedGeneration != 0 && req.ExpectedGeneration != f.generation {
		// The API does not have a code of its own for this.
		writeJSON(w, 409, map[string]any{"error": map[string]any{
			"code": "invalid_state", "message": "The workspace state does not allow this operation.", "status": 409,
			"request_id": "req_1", "retryable": false, "details": map[string]any{"current_status": "available"},
		}})
		return
	}
	f.issued++
	credential := fmt.Sprintf("credential-%d", f.issued)
	f.valid[credential] = f.generation
	now := time.Now().Add(f.clock)
	w.Header().Set("Date", now.UTC().Format(http.TimeFormat))
	writeJSON(w, 201, v1.WorkspaceSession{
		ID: fmt.Sprintf("wss_%d", f.issued), Credential: credential, Endpoint: f.server.URL, Generation: f.generation,
		ExpiresAt: now.Add(f.lifetime), MaxRequestBodyBytes: f.maxBody, WorkspaceID: r.PathValue("id"),
	})
}

func (f *fake) authorized(r *http.Request) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	generation, ok := f.valid[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
	return ok && generation == f.generation && !f.stopped && !f.reject
}

// revoke ends all sessions.
func (f *fake) revoke() {
	f.mu.Lock()
	defer f.mu.Unlock()
	clear(f.valid)
}

// age makes the cached sessions due for renewal.
func (f *fake) age() {
	ageSession(f.ws.Session)
}

func ageSession(s *Session) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, entry := range s.entries {
		entry.current.renewAt = time.Now()
	}
}

// restart ends the present run of the workspace and begins another one.
func (f *fake) restart() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.generation++
}

func (f *fake) issuedSessions() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.issued
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{
		"code": code, "message": message, "status": status, "request_id": "req_1", "retryable": status >= 500, "details": map[string]any{},
	}})
}

// failure is an error with the detail a workspace sends.
func failure(code connect.Code, reason ctrlv1.FailureReason, retryable bool) error {
	return failureWith(code, &ctrlv1.ErrorDetail{Reason: reason, Retryable: retryable, Message: "it failed"})
}

func failureWith(code connect.Code, message *ctrlv1.ErrorDetail) error {
	detail, err := connectproto.NewErrorDetail(message)
	if err != nil {
		panic(err)
	}
	return connect.NewError(code, "it failed").WithDetail(detail)
}

// errBreak breaks the connection instead of answering.
var errBreak = fmt.Errorf("break the connection")

// fakeProcess is a process that a test controls.
type fakeProcess struct {
	id       string
	terminal bool
	writers  bool

	mu         sync.Mutex
	changed    chan struct{} // closed and replaced on every change
	output     map[ctrlv1.OutputStream][]byte
	order      []fakeChunk
	kept       map[ctrlv1.OutputStream]int // what came before is no longer kept
	exited     *ctrlv1.ProcessExitedEvent
	input      bytes.Buffer
	eof        bool
	writerSeen map[string]uint64
	size       *ctrlv1.ResizeRequest
	signals    []ctrlv1.ProcessSignal
	subscriber int
	breakAfter []int // for each subscription: events until the connection breaks
	attaches   []*ctrlv1.AttachRequest
}

type fakeChunk struct {
	channel    ctrlv1.OutputStream
	start, end int
}

const (
	stdout = ctrlv1.OutputStream_OUTPUT_STREAM_STDOUT
	stderr = ctrlv1.OutputStream_OUTPUT_STREAM_STDERR
	pty    = ctrlv1.OutputStream_OUTPUT_STREAM_PTY
)

func newFakeProcess() *fakeProcess {
	return &fakeProcess{
		writers: true, changed: make(chan struct{}), output: map[ctrlv1.OutputStream][]byte{},
		kept: map[ctrlv1.OutputStream]int{}, writerSeen: map[string]uint64{},
	}
}

func (p *fakeProcess) change(update func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	update()
	close(p.changed)
	p.changed = make(chan struct{})
}

func (p *fakeProcess) write(channel ctrlv1.OutputStream, text string) *fakeProcess {
	p.change(func() {
		start := len(p.output[channel])
		p.output[channel] = append(p.output[channel], text...)
		p.order = append(p.order, fakeChunk{channel, start, start + len(text)})
	})
	return p
}

func (p *fakeProcess) exit(code int32) *fakeProcess {
	return p.finish(&ctrlv1.ProcessExitedEvent{ExitCode: code, TerminationReason: ctrlv1.ProcessTerminationReason_PROCESS_TERMINATION_REASON_EXITED})
}

func (p *fakeProcess) finish(event *ctrlv1.ProcessExitedEvent) *fakeProcess {
	p.change(func() {
		if p.exited != nil {
			return
		}
		for _, channel := range p.channels() {
			event.Channels = append(event.Channels, &ctrlv1.ProcessChannelResult{Channel: channel, FinalOffset: uint64(len(p.output[channel]))})
		}
		p.exited = event
	})
	return p
}

func (p *fakeProcess) channels() []ctrlv1.OutputStream {
	if p.terminal {
		return []ctrlv1.OutputStream{pty}
	}
	return []ctrlv1.OutputStream{stdout, stderr}
}

func (p *fakeProcess) received() (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.input.String(), p.eof
}

type fakeSink struct {
	attached func(*ctrlv1.ProcessAttachedEvent) error
	output   func(*ctrlv1.ProcessOutputEvent) error
	exited   func(*ctrlv1.ProcessExitedEvent) error
}

// stream sends the process to a subscriber. from is nil for all output.
func (p *fakeProcess) stream(ctx context.Context, from map[ctrlv1.OutputStream]int, sink fakeSink) error {
	p.change(func() { p.subscriber++ })
	p.mu.Lock()
	me := p.subscriber
	limit := -1
	if len(p.breakAfter) > 0 {
		limit, p.breakAfter = p.breakAfter[0], p.breakAfter[1:]
	}
	attached := &ctrlv1.ProcessAttachedEvent{Pid: 42, ExecId: p.id, InputWriters: p.writers}
	position := map[ctrlv1.OutputStream]int{}
	for _, channel := range p.channels() {
		offset := len(p.output[channel])
		start := offset
		if from != nil {
			if wanted, ok := from[channel]; ok {
				start = max(wanted, p.kept[channel])
			}
		} else {
			start = 0
		}
		position[channel] = start
		begin := uint64(start)
		attached.Channels = append(attached.Channels, &ctrlv1.ProcessChannelOffset{Channel: channel, Offset: uint64(offset), Start: &begin})
	}
	p.mu.Unlock()
	if limit == 0 {
		return errBreak
	}
	if err := sink.attached(attached); err != nil {
		return err
	}
	next := 0
	for sent := 1; ; {
		p.mu.Lock()
		if p.subscriber != me {
			p.mu.Unlock()
			return failure(connect.CodeAborted, ctrlv1.FailureReason_FAILURE_REASON_CONFLICT, false)
		}
		var event *ctrlv1.ProcessOutputEvent
		for event == nil && next < len(p.order) {
			chunk := p.order[next]
			next++
			start := max(chunk.start, position[chunk.channel])
			if start < chunk.end {
				event = &ctrlv1.ProcessOutputEvent{Channel: chunk.channel, Offset: uint64(start), Data: p.output[chunk.channel][start:chunk.end]}
			}
		}
		exited, changed := p.exited, p.changed
		p.mu.Unlock()
		if sent == limit {
			return errBreak
		}
		switch {
		case event != nil:
			sent++
			if err := sink.output(event); err != nil {
				return err
			}
		case exited != nil:
			return sink.exited(exited)
		default:
			select {
			case <-changed:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
}

func breakable(err error) error {
	if err == errBreak {
		panic(http.ErrAbortHandler)
	}
	return err
}

func (f *fake) process(id string) (*fakeProcess, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p := f.processes[id]; p != nil {
		return p, nil
	}
	return nil, failure(connect.CodeNotFound, ctrlv1.FailureReason_FAILURE_REASON_NOT_FOUND, false)
}

// add registers a process under an ID.
func (f *fake) add(id string, p *fakeProcess) *fakeProcess {
	f.mu.Lock()
	defer f.mu.Unlock()
	p.id = id
	f.processes[id] = p
	return p
}

func (f *fake) Start(ctx context.Context, req *ctrlv1.StartRequest, stream ctrlv1connect.ProcessServiceStartServerStream) error {
	f.mu.Lock()
	f.started++
	id := fmt.Sprintf("exec-%d", f.started)
	f.mu.Unlock()
	p, err := f.onStart(req)
	if err != nil {
		return breakable(err)
	}
	p.terminal = req.GetPty() != nil
	f.add(id, p)
	return breakable(p.stream(ctx, nil, fakeSink{
		func(e *ctrlv1.ProcessAttachedEvent) error {
			return stream.Send(&ctrlv1.StartResponse{Event: &ctrlv1.StartResponse_Attached{Attached: e}})
		},
		func(e *ctrlv1.ProcessOutputEvent) error {
			return stream.Send(&ctrlv1.StartResponse{Event: &ctrlv1.StartResponse_Output{Output: e}})
		},
		func(e *ctrlv1.ProcessExitedEvent) error {
			return stream.Send(&ctrlv1.StartResponse{Event: &ctrlv1.StartResponse_Exited{Exited: e}})
		},
	}))
}

func (f *fake) Attach(ctx context.Context, req *ctrlv1.AttachRequest, stream ctrlv1connect.ProcessServiceAttachServerStream) error {
	p, err := f.process(req.ExecId)
	if err != nil {
		return err
	}
	p.mu.Lock()
	p.attaches = append(p.attaches, req)
	p.mu.Unlock()
	from := map[ctrlv1.OutputStream]int{}
	for _, channel := range req.ResumeFrom {
		from[channel.Channel] = int(channel.Offset)
	}
	return breakable(p.stream(ctx, from, fakeSink{
		func(e *ctrlv1.ProcessAttachedEvent) error {
			return stream.Send(&ctrlv1.AttachResponse{Event: &ctrlv1.AttachResponse_Attached{Attached: e}})
		},
		func(e *ctrlv1.ProcessOutputEvent) error {
			return stream.Send(&ctrlv1.AttachResponse{Event: &ctrlv1.AttachResponse_Output{Output: e}})
		},
		func(e *ctrlv1.ProcessExitedEvent) error {
			return stream.Send(&ctrlv1.AttachResponse{Event: &ctrlv1.AttachResponse_Exited{Exited: e}})
		},
	}))
}

// control runs a control call between the hooks of the test.
func (f *fake) control(name, id string, call func(*fakeProcess) error) error {
	f.mu.Lock()
	f.calls = append(f.calls, name)
	before, after := f.onControl, f.afterCall
	f.mu.Unlock()
	if before != nil {
		if err := before(name); err != nil {
			return breakable(err)
		}
	}
	p, err := f.process(id)
	if err != nil {
		return err
	}
	if err := call(p); err != nil {
		return err
	}
	if after != nil {
		return breakable(after(name))
	}
	return nil
}

func (f *fake) called(name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(slices.DeleteFunc(slices.Clone(f.calls), func(c string) bool { return c != name }))
}

func (f *fake) SendInput(ctx context.Context, req *ctrlv1.SendInputRequest) (*ctrlv1.SendInputResponse, error) {
	response := &ctrlv1.SendInputResponse{}
	err := f.control("SendInput", req.ExecId, func(p *fakeProcess) error {
		var err error
		p.change(func() {
			if p.exited != nil || p.eof {
				err = failure(connect.CodeFailedPrecondition, ctrlv1.FailureReason_FAILURE_REASON_CONFLICT, false)
				return
			}
			data := req.Data
			if len(data) > 64<<10 {
				f.t.Errorf("%d bytes of input at once", len(data))
			}
			if req.Writer != nil && p.writers {
				seen := p.writerSeen[req.Writer.Id]
				if req.Writer.Offset > seen {
					err = failure(connect.CodeFailedPrecondition, ctrlv1.FailureReason_FAILURE_REASON_CONFLICT, false)
					return
				}
				data = data[min(seen-req.Writer.Offset, uint64(len(data))):]
				seen += uint64(len(data))
				p.writerSeen[req.Writer.Id] = seen
				response.WriterOffset = &seen
			}
			p.input.Write(data)
		})
		return err
	})
	return response, err
}

func (f *fake) CloseStdin(ctx context.Context, req *ctrlv1.CloseStdinRequest) (*ctrlv1.CloseStdinResponse, error) {
	return &ctrlv1.CloseStdinResponse{}, f.control("CloseStdin", req.ExecId, func(p *fakeProcess) error {
		p.change(func() { p.eof = true })
		return nil
	})
}

func (f *fake) SendSignal(ctx context.Context, req *ctrlv1.SendSignalRequest) (*ctrlv1.SendSignalResponse, error) {
	return &ctrlv1.SendSignalResponse{}, f.control("SendSignal", req.ExecId, func(p *fakeProcess) error {
		p.change(func() { p.signals = append(p.signals, req.Signal) })
		if req.Signal == ctrlv1.ProcessSignal_PROCESS_SIGNAL_SIGKILL {
			p.finish(&ctrlv1.ProcessExitedEvent{Signal: 9, TerminationReason: ctrlv1.ProcessTerminationReason_PROCESS_TERMINATION_REASON_SIGNALED})
		}
		return nil
	})
}

func (f *fake) Resize(ctx context.Context, req *ctrlv1.ResizeRequest) (*ctrlv1.ResizeResponse, error) {
	return &ctrlv1.ResizeResponse{}, f.control("Resize", req.ExecId, func(p *fakeProcess) error {
		p.change(func() { p.size = req })
		return nil
	})
}

func (f *fake) Lookup(ctx context.Context, req *ctrlv1.LookupRequest) (*ctrlv1.LookupResponse, error) {
	if req.Pid != 42 {
		return nil, failure(connect.CodeNotFound, ctrlv1.FailureReason_FAILURE_REASON_NOT_FOUND, false)
	}
	return &ctrlv1.LookupResponse{ExecId: "exec-1"}, nil
}
