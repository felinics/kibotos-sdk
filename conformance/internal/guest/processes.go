package guest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"slices"
	"sync"
	"time"

	"connectrpc.com/connect/v2"

	"github.com/felinics/kibotos-sdk/conformance/internal/control"
	ctrlv1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/rpc/kibotos/ctrl/v1"
)

const (
	firstPID   = 100
	maxWriters = 256
	maxInput   = 64 << 10 // of one SendInput

	stageStart = ctrlv1.FailureStage_FAILURE_STAGE_STARTING_PROCESS
	stageUse   = ctrlv1.FailureStage_FAILURE_STAGE_USING_PROCESS
	stageFlow  = ctrlv1.FailureStage_FAILURE_STAGE_STREAMING_PROCESS

	stdout   = ctrlv1.OutputStream_OUTPUT_STREAM_STDOUT
	stderr   = ctrlv1.OutputStream_OUTPUT_STREAM_STDERR
	terminal = ctrlv1.OutputStream_OUTPUT_STREAM_PTY
)

// Processes are the processes of one execution, ended ones included.
type Processes struct {
	ctx      context.Context
	files    *Files
	settings func() control.Settings
	mu       sync.Mutex
	list     []*Process
}

func newProcesses(ctx context.Context, files *Files, settings func() control.Settings) *Processes {
	return &Processes{ctx: ctx, files: files, settings: settings}
}

// Process is one process a client started.
type Process struct {
	ID    string
	PID   int32
	pty   bool
	files *Files
	env   map[string]string
	cwd   string
	as    account

	ctx    context.Context // ends when the process is killed
	kill   context.CancelFunc
	mu     sync.Mutex
	change chan struct{} // closed and replaced whenever something below changes

	channels []*channel
	replay   int
	reader   *Subscription
	exited   *ctrlv1.ProcessExitedEvent

	hasInput bool // stdin is a pipe or the terminal
	input    []byte
	closed   bool // no more input will come
	accepted uint64
	writers  []*ctrlv1.InputWriter // the most recent one last
	tty      tty
	rows     uint32
	columns  uint32

	ignoreTerm bool // trap '' TERM
	signal     int32
	reason     ctrlv1.ProcessTerminationReason
	interrupt  context.CancelFunc // ends the command an interactive shell runs
}

// channel is what a process wrote to one stream, as far as it is kept.
type channel struct {
	stream ctrlv1.OutputStream
	start  uint64 // offset of data[0]
	data   []byte
}

func (c *channel) end() uint64 { return c.start + uint64(len(c.data)) }

// Start runs a command of the fake guest.
func (p *Processes) Start(request *ctrlv1.StartRequest) (*Process, *Subscription, error) {
	as, err := identity(request.GetUser())
	if err != nil {
		return nil, nil, err
	}
	pipe, pty := request.GetPipe(), request.GetPty()
	switch {
	case len(request.GetArgv()) == 0 || request.GetArgv()[0] == "":
		return nil, nil, invalid("argv must name an executable")
	case pipe == nil && pty == nil:
		return nil, nil, invalid("a mode, pipe or pty, is required")
	case pty != nil && !validSize(pty.GetRows(), pty.GetColumns()):
		return nil, nil, invalid("rows and columns must be between 1 and 65535")
	}
	cwd := as.home
	if directory := request.GetWorkingDirectory(); directory != "" {
		if cwd, err = absolute(directory, as, true); err != nil {
			return nil, nil, err
		}
	}
	if !p.files.isDirectory(cwd, as) {
		return nil, nil, Fail(connect.CodeNotFound, stageStart, "the working directory "+cwd+" does not exist")
	}
	run := lookup(request.GetArgv(), p.files, cwd, as)
	if run == nil {
		return nil, nil, Fail(connect.CodeNotFound, stageStart, "executable "+request.GetArgv()[0]+" was not found")
	}
	random := make([]byte, 8)
	_, _ = rand.Read(random)
	ctx, kill := context.WithCancel(p.ctx)
	process := &Process{
		ID: hex.EncodeToString(random), files: p.files, cwd: cwd, as: as, ctx: ctx, kill: kill, change: make(chan struct{}),
		replay: p.settings().ReplayBytes, hasInput: pty != nil || pipe.GetStdin(), pty: pty != nil,
		env: map[string]string{"PATH": "/usr/local/bin:/usr/bin:/bin", "HOME": as.home, "USER": as.name, "LANG": "C.UTF-8"},
	}
	for name, value := range request.GetEnvironment() {
		process.env[name] = value
	}
	process.closed = !process.hasInput
	if pty != nil {
		process.rows, process.columns = pty.GetRows(), pty.GetColumns()
		process.channels = []*channel{{stream: terminal}}
		if process.env["TERM"] == "" {
			process.env["TERM"] = "xterm-256color"
		}
	} else {
		process.channels = []*channel{{stream: stdout}, {stream: stderr}}
	}
	p.mu.Lock()
	process.PID = firstPID + int32(len(p.list))
	p.list = append(p.list, process)
	p.mu.Unlock()
	subscription := &Subscription{process: process, next: make([]uint64, len(process.channels))}
	process.reader = subscription
	if timeout := request.GetTimeoutMillis(); timeout > 0 {
		time.AfterFunc(time.Duration(timeout)*time.Millisecond, func() {
			process.terminate(9, ctrlv1.ProcessTerminationReason_PROCESS_TERMINATION_REASON_TIMED_OUT)
		})
	}
	go process.run(run)
	return process, subscription, nil
}

// Find returns the process with an exec_id.
func (p *Processes) Find(id string) (*Process, error) {
	if !validID(id) {
		return nil, Fail(connect.CodeInvalidArgument, stageUse, "exec_id must be 16 lowercase hexadecimal digits")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, process := range p.list {
		if process.ID == id {
			return process, nil
		}
	}
	return nil, Fail(connect.CodeNotFound, stageUse, "process was not found")
}

// Lookup returns the process with a PID.
func (p *Processes) Lookup(pid int32) (*Process, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if index := int(pid) - firstPID; index >= 0 && index < len(p.list) {
		return p.list[index], nil
	}
	return nil, Fail(connect.CodeNotFound, stageUse, "process was not found")
}

func validSize(rows, columns uint32) bool {
	return rows >= 1 && rows <= 65535 && columns >= 1 && columns <= 65535
}

// notify wakes everyone who waits for a change. Process.mu is held.
func (p *Process) notify() {
	close(p.change)
	p.change = make(chan struct{})
}

// run executes the program and records how it ended.
func (p *Process) run(program program) {
	code := p.execute(program)
	p.mu.Lock()
	defer p.mu.Unlock()
	exited := &ctrlv1.ProcessExitedEvent{ExitCode: int32(code), TerminationReason: ctrlv1.ProcessTerminationReason_PROCESS_TERMINATION_REASON_EXITED}
	if p.ctx.Err() != nil {
		if p.signal == 0 { // the execution ended
			p.signal, p.reason = 9, ctrlv1.ProcessTerminationReason_PROCESS_TERMINATION_REASON_SIGNALED
		}
		exited.ExitCode, exited.Signal, exited.TerminationReason = -1, p.signal, p.reason
	}
	for _, channel := range p.channels {
		exited.Channels = append(exited.Channels, &ctrlv1.ProcessChannelResult{Channel: channel.stream, FinalOffset: channel.end()})
	}
	p.exited = exited
	p.kill()
	p.notify()
}

// terminate ends the process with a signal.
func (p *Process) terminate(signal int32, reason ctrlv1.ProcessTerminationReason) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.killWith(signal, reason)
}

func (p *Process) killWith(signal int32, reason ctrlv1.ProcessTerminationReason) {
	if p.exited == nil && p.signal == 0 {
		p.signal, p.reason = signal, reason
		p.kill()
	}
}

// Signal delivers SIGTERM or SIGKILL.
func (p *Process) Signal(signal ctrlv1.ProcessSignal) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	number := int32(0)
	switch signal {
	case ctrlv1.ProcessSignal_PROCESS_SIGNAL_SIGTERM:
		number = 15
	case ctrlv1.ProcessSignal_PROCESS_SIGNAL_SIGKILL:
		number = 9
	default:
		return invalid("signal must be SIGTERM or SIGKILL")
	}
	if err := p.running(); err != nil {
		return err
	}
	if number == 9 || !p.ignoreTerm {
		p.killWith(number, ctrlv1.ProcessTerminationReason_PROCESS_TERMINATION_REASON_SIGNALED)
	}
	return nil
}

func (p *Process) running() error {
	if p.exited != nil {
		return Fail(connect.CodeFailedPrecondition, stageUse, "process has exited")
	}
	return nil
}

func unsupported(message string) *Failure {
	return Fail(connect.CodeUnimplemented, stageUse, message)
}

// Resize changes the size of the terminal.
func (p *Process) Resize(rows, columns uint32) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !validSize(rows, columns) {
		return invalid("rows and columns must be between 1 and 65535")
	}
	if err := p.running(); err != nil {
		return err
	}
	if !p.pty {
		return unsupported("process has no terminal")
	}
	p.rows, p.columns = rows, columns
	p.notify()
	return nil
}

// CloseInput ends stdin. The process still reads what was sent before.
func (p *Process) CloseInput() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.running(); err != nil {
		return err
	}
	if p.pty || !p.hasInput {
		return unsupported("process has no stdin that can be closed")
	}
	p.closed = true
	p.notify()
	return nil
}

// Send adds input and skips what the process already accepted.
func (p *Process) Send(request *ctrlv1.SendInputRequest) (*ctrlv1.SendInputResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	data, writer := request.GetData(), request.GetWriter()
	refuse := func(failure *Failure) (*ctrlv1.SendInputResponse, error) {
		if request.InputOffset != nil {
			accepted := p.accepted
			failure.InputOffset = &accepted
		}
		return nil, failure
	}
	switch {
	case len(data) > maxInput:
		return nil, beyond("data has %d bytes, but one SendInput carries at most %d", len(data), maxInput)
	case writer != nil && request.InputOffset != nil:
		return nil, invalid("input_offset and writer exclude each other")
	case writer != nil && !validID(writer.GetId()):
		return nil, invalid("writer.id must be 16 lowercase hexadecimal digits")
	case p.exited != nil:
		return refuse(Fail(connect.CodeFailedPrecondition, stageUse, "process has exited"))
	case !p.hasInput:
		return nil, unsupported("process was started without stdin")
	}
	skip := uint64(0)
	var known *ctrlv1.InputWriter
	switch {
	case request.InputOffset != nil:
		if request.GetInputOffset() > p.accepted {
			return refuse(Fail(connect.CodeFailedPrecondition, stageUse, "input_offset is beyond what the process accepted"))
		}
		skip = p.accepted - request.GetInputOffset()
	case writer != nil:
		index := slices.IndexFunc(p.writers, func(w *ctrlv1.InputWriter) bool { return w.GetId() == writer.GetId() })
		if index < 0 {
			known = &ctrlv1.InputWriter{Id: writer.GetId()}
		} else {
			known = p.writers[index]
		}
		if writer.GetOffset() > known.GetOffset() {
			return nil, Fail(connect.CodeFailedPrecondition, stageUse, "writer.offset is beyond what the process accepted from the writer")
		}
		if index >= 0 {
			p.writers = slices.Delete(p.writers, index, index+1)
		} else if len(p.writers) == maxWriters {
			p.writers = p.writers[1:]
		}
		p.writers = append(p.writers, known)
		skip = known.GetOffset() - writer.GetOffset()
	}
	fresh := data[min(skip, uint64(len(data))):]
	if len(fresh) > 0 && p.closed {
		return refuse(Fail(connect.CodeFailedPrecondition, stageUse, "stdin is closed"))
	}
	p.accepted += uint64(len(fresh))
	if p.pty {
		p.typed(fresh)
	} else {
		p.input = append(p.input, fresh...)
	}
	p.notify()
	accepted := p.accepted
	response := &ctrlv1.SendInputResponse{AcceptedBytes: uint64(len(data)), InputOffset: &accepted}
	if known != nil {
		known.Offset += uint64(len(fresh))
		offset := known.Offset
		response.WriterOffset = &offset
	}
	return response, nil
}

func validID(id string) bool {
	return len(id) == 16 && !slices.ContainsFunc([]byte(id), func(c byte) bool { return (c < '0' || c > '9') && (c < 'a' || c > 'f') })
}

// Subscription is the one reader of a process's output.
type Subscription struct {
	process    *Process
	next       []uint64 // the next offset of each channel
	superseded bool
	turn       int
}

// Attach replaces the reader of the process.
func (p *Process) Attach(resume []*ctrlv1.ProcessChannelOffset) (*Subscription, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	subscription := &Subscription{process: p}
	listed := 0
	for _, channel := range p.channels {
		at := channel.end()
		for _, from := range resume {
			if from.GetChannel() != channel.stream {
				continue
			}
			if from.GetOffset() > channel.end() {
				return nil, invalid("resume_from is beyond what the process produced")
			}
			at = max(from.GetOffset(), channel.start)
			listed++
		}
		subscription.next = append(subscription.next, at)
	}
	if listed != len(resume) {
		return nil, invalid("resume_from names a channel twice or one the process does not have")
	}
	if p.reader != nil {
		p.reader.superseded = true
	}
	p.reader = subscription
	p.notify()
	return subscription, nil
}

// Attached is the first event of the subscription.
func (s *Subscription) Attached() *ctrlv1.ProcessAttachedEvent {
	p := s.process
	p.mu.Lock()
	defer p.mu.Unlock()
	accepted := p.accepted
	event := &ctrlv1.ProcessAttachedEvent{Pid: p.PID, Mode: ctrlv1.ProcessMode_PROCESS_MODE_PIPE, InputOffset: &accepted, ExecId: p.ID, InputWriters: true}
	if p.pty {
		event.Mode = ctrlv1.ProcessMode_PROCESS_MODE_PTY
	}
	for i, channel := range p.channels {
		start := s.next[i]
		event.Channels = append(event.Channels, &ctrlv1.ProcessChannelOffset{Channel: channel.stream, Offset: max(channel.end(), start), Start: &start})
	}
	return event
}

// maxEvent is the most output one event carries.
const maxEvent = 32 << 10

// Next returns the next output, or how the process exited once all output was
// returned. Both are nil when nothing happened for the time idle.
func (s *Subscription) Next(ctx context.Context, idle time.Duration) (*ctrlv1.ProcessOutputEvent, *ctrlv1.ProcessExitedEvent, error) {
	p := s.process
	timeout := time.NewTimer(idle)
	defer timeout.Stop()
	p.mu.Lock()
	defer p.mu.Unlock()
	for {
		if s.superseded {
			return nil, nil, Fail(connect.CodeAborted, stageFlow, "another Attach took over the output of the process")
		}
		// The channels take turns, so that one of them cannot hold the other.
		for range p.channels {
			i := s.turn % len(p.channels)
			s.turn++
			channel := p.channels[i]
			if s.next[i] < channel.end() {
				offset := s.next[i]
				data := channel.data[offset-channel.start:]
				data = slices.Clone(data[:min(len(data), maxEvent)])
				s.next[i] += uint64(len(data))
				if p.reader == s {
					p.trim(i)
				}
				p.notify() // a writer may wait for room
				return &ctrlv1.ProcessOutputEvent{Channel: channel.stream, Offset: offset, Data: data}, nil, nil
			}
		}
		if p.exited != nil {
			return nil, p.exited, nil
		}
		change := p.change
		p.mu.Unlock()
		var err error
		select {
		case <-change:
		case <-timeout.C:
			p.mu.Lock()
			return nil, nil, nil
		case <-ctx.Done():
			err = ctx.Err()
		}
		p.mu.Lock()
		if err != nil {
			return nil, nil, err
		}
	}
}

// Close ends the subscription. The process keeps running.
func (s *Subscription) Close() {
	p := s.process
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.reader == s {
		p.reader = nil
		for i := range p.channels {
			p.trim(i)
		}
		p.notify()
	}
}

// write adds output to a channel. It waits while the reader is far behind, and
// otherwise drops what is older than the replay buffer.
func (p *Process) write(ctx context.Context, index int, data []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	channel := p.channels[index]
	for len(data) > 0 {
		for p.reader != nil && channel.end()-p.reader.next[index] >= uint64(max(p.replay, maxEvent)) {
			change := p.change
			p.mu.Unlock()
			select {
			case <-change:
			case <-ctx.Done():
				p.mu.Lock()
				panic(ended{})
			}
			p.mu.Lock()
		}
		part := data[:min(len(data), maxEvent)]
		data = data[len(part):]
		p.produce(index, part)
	}
}

// produce adds output that fits and trims what nobody needs any more.
func (p *Process) produce(index int, data []byte) {
	channel := p.channels[index]
	channel.data = append(channel.data, data...)
	p.trim(index)
	p.notify()
}

// trim drops output beyond the replay buffer that the reader has received.
func (p *Process) trim(index int) {
	channel := p.channels[index]
	excess := len(channel.data) - p.replay
	if p.reader != nil {
		excess = min(excess, int(p.reader.next[index]-channel.start))
	}
	if excess > 0 {
		channel.data = slices.Clone(channel.data[excess:])
		channel.start += uint64(excess)
	}
}

func (f *Files) isDirectory(at string, as account) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	where, err := f.find(at, as, stageStart, true)
	return err == nil && where.node != nil && where.node.dir()
}
