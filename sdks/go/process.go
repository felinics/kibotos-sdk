package kibotos

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"iter"
	"maps"
	"net/http"
	"os"
	"sync"
	"time"

	ctrlv1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/rpc/kibotos/ctrl/v1"
	v1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/v1"
)

// Stream is an output of a process.
type Stream string

// The outputs of a process. A process in a terminal has only
// [StreamTerminal].
const (
	StreamStdout   Stream = "stdout"
	StreamStderr   Stream = "stderr"
	StreamTerminal Stream = "terminal"
)

// Signal is the number of a Linux signal.
type Signal int

// The signals [Process.Signal] can send. To interrupt a program in a terminal
// send it "\x03" with [Process.SendInput].
const (
	SIGKILL Signal = 9
	SIGTERM Signal = 15
)

// String returns the name of the signal.
func (s Signal) String() string {
	if name := signalNames[s]; name != "" {
		return name
	}
	return fmt.Sprintf("signal %d", int(s))
}

var signalNames = map[Signal]string{
	1: "SIGHUP", 2: "SIGINT", 3: "SIGQUIT", 4: "SIGILL", 5: "SIGTRAP", 6: "SIGABRT", 7: "SIGBUS", 8: "SIGFPE",
	9: "SIGKILL", 10: "SIGUSR1", 11: "SIGSEGV", 12: "SIGUSR2", 13: "SIGPIPE", 14: "SIGALRM", 15: "SIGTERM",
	16: "SIGSTKFLT", 17: "SIGCHLD", 18: "SIGCONT", 19: "SIGSTOP", 20: "SIGTSTP", 21: "SIGTTIN", 22: "SIGTTOU",
	23: "SIGURG", 24: "SIGXCPU", 25: "SIGXFSZ", 26: "SIGVTALRM", 27: "SIGPROF", 28: "SIGWINCH", 29: "SIGIO",
	30: "SIGPWR", 31: "SIGSYS",
}

// TerminationReason tells how a process ended.
type TerminationReason string

// How a process ended.
const (
	// TerminationReasonExited is a process that ended by itself.
	TerminationReasonExited TerminationReason = "exited"
	// TerminationReasonSignaled is a process that a signal ended.
	TerminationReasonSignaled TerminationReason = "signaled"
	// TerminationReasonTimedOut is a process that ran into its timeout.
	TerminationReasonTimedOut TerminationReason = "timed_out"
	// TerminationReasonMemorySaturated is a process that was ended because the
	// workspace was short of memory.
	TerminationReasonMemorySaturated TerminationReason = "memory_saturated"
	// TerminationReasonOutOfMemory is a process that was killed because memory
	// ran out.
	TerminationReasonOutOfMemory TerminationReason = "out_of_memory"
)

// ErrWorkspaceRestarted is the error of a process whose workspace was stopped
// or started again. The process is gone.
var ErrWorkspaceRestarted = errors.New("kibotos: the workspace was restarted, the process is gone")

// Output is a piece of the output of a process.
type Output struct {
	// Stream is where the process wrote it.
	Stream Stream
	// Data is what it wrote.
	Data []byte
	// Offset is the position of Data in the stream.
	Offset int64
	// Lost is the number of bytes missing before Data. They were written while
	// nobody was attached and are no longer kept.
	Lost int64
}

// TerminalSize is the size of a terminal in characters.
type TerminalSize struct {
	// Rows is the number of lines.
	Rows int
	// Columns is the number of characters in a line.
	Columns int
}

// ProcessState describes a process that ended.
type ProcessState struct {
	// ExitCode is the exit code, or -1 if a signal ended the process.
	ExitCode int
	// Signal is the signal that ended the process, or 0.
	Signal Signal
	// TerminationReason tells how the process ended.
	TerminationReason TerminationReason
	// Duration is the time between the start and the end as seen from here. It
	// is zero for a process that [Workspace.Attach] found.
	Duration time.Duration
	// LostOutput is the number of bytes of output that nobody received,
	// because the connection was broken for too long.
	LostOutput int64
}

// Success reports whether the process ended with exit code 0.
func (s *ProcessState) Success() bool { return s.ExitCode == 0 && s.Signal == 0 }

// String describes the state like "exit status 1".
func (s *ProcessState) String() string {
	switch {
	case s.TerminationReason == TerminationReasonTimedOut:
		return "timed out"
	case s.TerminationReason == TerminationReasonOutOfMemory, s.TerminationReason == TerminationReasonMemorySaturated:
		return "killed: out of memory"
	case s.Signal != 0:
		return "signal: " + s.Signal.String()
	}
	return fmt.Sprintf("exit status %d", s.ExitCode)
}

// Process is a process in a workspace. [Command.Spawn] and [Workspace.Attach]
// return one, and [Command.Start] sets [Command.Process].
//
// A connection that breaks is restored without losing output, as long as the
// workspace still keeps it. Somebody has to read the output with
// [Process.Output] or [Process.Wait]: a process that writes much more stops
// until it is read. End with [Process.Wait] or [Process.Detach].
type Process struct {
	// ID names the process. Pass it to [Workspace.Attach].
	ID string
	// PID is the process ID inside the workspace.
	PID int

	ws         *Workspace
	generation int       // the run of the workspace the process belongs to
	started    time.Time // zero for a process found by Attach

	life   context.Context // ends with the connection
	detach context.CancelCauseFunc
	ended  context.Context // ends with the process
	end    context.CancelFunc
	done   chan struct{} // closed when state and err are set

	outputs chan Output   // closed together with done
	reading chan struct{} // holds a token while somebody reads outputs

	position map[Stream]int64 // what arrived; only for the goroutine in run
	lost     int64            // likewise

	mu      sync.Mutex
	offsets map[Stream]int64 // what was read

	input processInput

	state *ProcessState
	err   error
}

// processInput numbers the input, so that a part that is sent again is not
// written twice.
type processInput struct {
	turn   chan struct{} // holds a token while somebody sends
	writer bool          // the workspace counts for every writer
	id     string
	offset *uint64
}

// resumeWindow is how long a broken connection to a process is given to come
// back. A process can run for hours, so this is longer than for a request.
var resumeWindow = 2 * time.Minute

// inputChunk is the largest part of the input sent at once.
const inputChunk = 256 << 10

var errDetached = errors.New("kibotos: detached from the process")

// processEvent is an answer of both Start and Attach.
type processEvent interface {
	GetAttached() *ctrlv1.ProcessAttachedEvent
	GetOutput() *ctrlv1.ProcessOutputEvent
	GetExited() *ctrlv1.ProcessExitedEvent
}

type processStream struct {
	receive func() (processEvent, error)
	close   func()
}

// openProcess opens a stream of a process and waits for its first event. The
// stream lives until life ends or it is closed; ctx limits only the opening.
func (w *Workspace) openProcess(ctx, life context.Context, open func(context.Context, *session) (processStream, error)) (processStream, *ctrlv1.ProcessAttachedEvent, error) {
	var stream processStream
	var attached *ctrlv1.ProcessAttachedEvent
	err := w.withSession(ctx, v1.ServiceTarget{}, func(s *session) error {
		streamCtx, cancel := context.WithCancelCause(life)
		stop := context.AfterFunc(ctx, func() { cancel(ctx.Err()) })
		var timer *time.Timer
		if w.client.timeout > 0 {
			timer = time.AfterFunc(w.client.timeout, func() { cancel(context.DeadlineExceeded) })
		}
		err := func() (err error) {
			if stream, err = open(streamCtx, s); err != nil {
				return err
			}
			for attached == nil {
				event, err := stream.receive()
				if err != nil {
					return err
				}
				if event.GetExited() != nil || event.GetOutput() != nil {
					return &ConnectionError{Err: errors.New("the process stream has no beginning")}
				}
				attached = event.GetAttached()
			}
			return nil
		}()
		inTime := stop() && (timer == nil || timer.Stop())
		if err == nil && inTime {
			end := stream.close
			stream.close = func() {
				cancel(nil)
				end()
			}
			return nil
		}
		cause := context.Cause(streamCtx)
		cancel(nil)
		if stream.close != nil {
			stream.close()
			stream = processStream{}
		}
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.Is(cause, context.DeadlineExceeded):
			return &ConnectionError{Err: cause}
		}
		return rpcError(ctx, err)
	})
	return stream, attached, err
}

func (w *Workspace) startProcess(ctx context.Context, req *ctrlv1.StartRequest) (*Process, error) {
	p := w.newProcess(ctx)
	p.started = time.Now()
	var stream processStream
	var attached *ctrlv1.ProcessAttachedEvent
	err := w.client.retry(ctx, func() error {
		var err error
		stream, attached, err = w.openProcess(ctx, p.life, func(ctx context.Context, s *session) (processStream, error) {
			p.generation = s.generation
			started, err := s.processes.Start(ctx, req)
			if err != nil {
				return processStream{}, err
			}
			return processStream{func() (processEvent, error) { return started.Receive() }, func() { started.Close() }}, nil
		})
		return err
	}, func(err error) bool {
		// A second attempt must not start a second process.
		return !isSessionError(err) && retryable(err) && !ambiguous(err)
	})
	if err != nil {
		if attached != nil {
			// The process runs, but the caller will never know about it.
			go p.abandon(attached.ExecId)
		}
		p.detach(err)
		return nil, err
	}
	p.begin(attached.ExecId, nil, attached)
	go p.run(stream)
	return p, nil
}

// abandon kills a process nobody can use.
func (p *Process) abandon(id string) {
	p.ID = id
	ctx, cancel := context.WithTimeout(context.Background(), killTimeout)
	defer cancel()
	_ = p.Kill(ctx)
}

// Attach connects to a process that was started before, also by another
// program. from holds the offsets to continue from, as [Process.Offsets]
// returns them; streams that are not in it begin with what the process writes
// from now on. A process has one reader: whoever was attached before gets an
// error.
func (w *Workspace) Attach(ctx context.Context, processID string, from map[Stream]int64) (*Process, error) {
	if processID == "" {
		return nil, errors.New("kibotos: the process ID is empty")
	}
	for stream, offset := range from {
		if channelOf(stream) == 0 || offset < 0 {
			return nil, fmt.Errorf("kibotos: invalid offset %d of stream %q", offset, stream)
		}
	}
	p := w.newProcess(ctx)
	p.ID, p.position = processID, maps.Clone(from)
	var stream processStream
	var attached *ctrlv1.ProcessAttachedEvent
	err := w.client.retry(ctx, func() error {
		var err error
		stream, attached, err = p.open(ctx)
		return err
	}, func(err error) bool { return !isSessionError(err) && retryable(err) })
	if err != nil {
		p.detach(err)
		return nil, err
	}
	p.begin(processID, from, attached)
	go p.run(stream)
	return p, nil
}

// open attaches to the process at the current position.
func (p *Process) open(ctx context.Context) (processStream, *ctrlv1.ProcessAttachedEvent, error) {
	return p.ws.openProcess(ctx, p.life, func(ctx context.Context, s *session) (processStream, error) {
		if p.generation == 0 {
			p.generation = s.generation
		}
		if p.generation != s.generation {
			return processStream{}, ErrWorkspaceRestarted
		}
		req := &ctrlv1.AttachRequest{ExecId: p.ID}
		for stream, offset := range p.position {
			req.ResumeFrom = append(req.ResumeFrom, &ctrlv1.ProcessChannelOffset{Channel: channelOf(stream), Offset: uint64(offset)})
		}
		attached, err := s.processes.Attach(ctx, req)
		if err != nil {
			return processStream{}, err
		}
		return processStream{func() (processEvent, error) { return attached.Receive() }, func() { attached.Close() }}, nil
	})
}

func (w *Workspace) newProcess(ctx context.Context) *Process {
	p := &Process{
		ws: w, done: make(chan struct{}),
		outputs: make(chan Output), reading: make(chan struct{}, 1),
		input: processInput{turn: make(chan struct{}, 1)},
	}
	p.life, p.detach = context.WithCancelCause(context.WithoutCancel(ctx))
	p.ended, p.end = context.WithCancel(context.Background())
	return p
}

// begin takes over what the first event says.
func (p *Process) begin(id string, from map[Stream]int64, attached *ctrlv1.ProcessAttachedEvent) {
	p.ID, p.PID = id, int(attached.Pid)
	p.position = make(map[Stream]int64)
	for _, channel := range attached.Channels {
		start := channel.Offset
		if channel.Start != nil {
			start = *channel.Start
		}
		p.position[streamOf(channel.Channel)] = int64(start)
	}
	maps.Copy(p.position, from) // a gap shows when the first output arrives
	p.offsets = maps.Clone(p.position)
	p.input.writer = attached.InputWriters
	if attached.InputWriters {
		p.input.restart()
	} else {
		p.input.offset = attached.InputOffset
	}
}

// run receives events until the process or the connection has ended.
func (p *Process) run(stream processStream) {
	var state *ProcessState
	var err error
	broken := brokenConnection{}
	for state == nil && err == nil {
		var event processEvent
		if event, err = stream.receive(); err != nil {
			stream.close()
			if stream, err = p.resume(&broken, err); err != nil {
				break
			}
			continue
		}
		if event.GetAttached() == nil {
			broken = brokenConnection{} // the connection works
		}
		if output := event.GetOutput(); output != nil {
			err = p.deliver(output)
		}
		if exited := event.GetExited(); exited != nil {
			state = p.exit(exited)
		}
	}
	if stream.close != nil {
		stream.close()
	}
	if state != nil {
		p.state = state
		p.end()
	} else {
		p.err = err
	}
	p.detach(nil)
	close(p.done)
	close(p.outputs)
}

func (p *Process) deliver(event *ctrlv1.ProcessOutputEvent) error {
	stream := streamOf(event.Channel)
	offset, data := int64(event.Offset), event.Data
	expected, known := p.position[stream]
	if known && offset < expected {
		data = data[min(expected-offset, int64(len(data))):]
		offset = expected
	}
	if len(data) == 0 {
		return nil
	}
	output := Output{Stream: stream, Data: data, Offset: offset}
	if known {
		output.Lost = offset - expected
		p.lost += output.Lost
	}
	p.position[stream] = offset + int64(len(data))
	select {
	case p.outputs <- output:
		return nil
	case <-p.life.Done():
		return context.Cause(p.life)
	}
}

func (p *Process) exit(event *ctrlv1.ProcessExitedEvent) *ProcessState {
	for _, channel := range event.Channels {
		if position, ok := p.position[streamOf(channel.Channel)]; ok && int64(channel.FinalOffset) > position {
			p.lost += int64(channel.FinalOffset) - position
		}
	}
	state := &ProcessState{ExitCode: int(event.ExitCode), Signal: Signal(event.Signal), LostOutput: p.lost}
	switch event.TerminationReason {
	case ctrlv1.ProcessTerminationReason_PROCESS_TERMINATION_REASON_EXITED:
		state.TerminationReason = TerminationReasonExited
	case ctrlv1.ProcessTerminationReason_PROCESS_TERMINATION_REASON_TIMED_OUT:
		state.TerminationReason = TerminationReasonTimedOut
	case ctrlv1.ProcessTerminationReason_PROCESS_TERMINATION_REASON_MEMORY_SATURATED:
		state.TerminationReason = TerminationReasonMemorySaturated
	case ctrlv1.ProcessTerminationReason_PROCESS_TERMINATION_REASON_OUT_OF_MEMORY:
		state.TerminationReason = TerminationReasonOutOfMemory
	default:
		// Also for a reason that is newer than this SDK.
		state.TerminationReason = TerminationReasonSignaled
	}
	if state.Signal != 0 || state.TerminationReason != TerminationReasonExited {
		state.ExitCode = -1
	}
	if !p.started.IsZero() {
		state.Duration = time.Since(p.started)
	}
	return state
}

// brokenConnection counts what was tried since the connection worked last.
type brokenConnection struct {
	attempts int
	since    time.Time
}

// resume opens a new stream after the old one broke with err.
func (p *Process) resume(broken *brokenConnection, err error) (processStream, error) {
	if errors.Is(err, io.EOF) {
		// The stream ended although the process did not.
		err = &ConnectionError{Err: io.ErrUnexpectedEOF}
	} else {
		err = rpcError(p.life, err)
	}
	c := p.ws.client
	if broken.since.IsZero() {
		broken.since = time.Now()
	}
	for {
		if p.life.Err() != nil {
			return processStream{}, context.Cause(p.life)
		}
		if isSessionError(err) && IsConflict(err) {
			// A workspace that does not run has no sessions.
			err = fmt.Errorf("%w (%w)", ErrWorkspaceRestarted, err)
		}
		if !resumable(err) || p.ID == "" || c.maxRetries == 0 || time.Since(broken.since) > resumeWindow {
			return processStream{}, err
		}
		if broken.attempts > 0 {
			if c.pause(p.life, min(broken.attempts-1, 16), err) != nil {
				continue // detached
			}
		}
		broken.attempts++
		stream, _, openErr := p.open(p.life)
		if openErr == nil {
			return stream, nil
		}
		err = openErr
	}
}

// resumable reports whether attaching again can help. It would not when the
// process is gone, and it would do harm when somebody else attached.
func resumable(err error) bool {
	if errors.Is(err, ErrWorkspaceRestarted) || matches(err, func(e *APIError) bool {
		return e.Status == http.StatusConflict || e.Status == codeStatus("canceled")
	}) {
		return false
	}
	return sessionRejected(err) || retryable(err)
}

// LookupProcess returns the ID of a process that [Command] started, given its
// process ID inside the workspace.
func (w *Workspace) LookupProcess(ctx context.Context, pid int) (string, error) {
	var id string
	err := w.call(ctx, true, func(ctx context.Context, s *session) error {
		response, err := s.processes.Lookup(ctx, &ctrlv1.LookupRequest{Pid: int32(pid)})
		id = response.GetExecId()
		return err
	})
	return id, err
}

// Output returns the output of the process in the order it arrives, and ends
// when the process has ended and everything was read. Only one loop can run at
// a time; breaking out of it and starting another one continues where the
// first stopped. The end of ctx ends the loop, not the process.
func (p *Process) Output(ctx context.Context) iter.Seq2[Output, error] {
	return func(yield func(Output, error) bool) {
		select {
		case p.reading <- struct{}{}:
			defer func() { <-p.reading }()
		default:
			yield(Output{}, errors.New("kibotos: the output of the process is already being read"))
			return
		}
		for {
			output, more, err := p.next(ctx)
			if err != nil {
				yield(Output{}, err)
				return
			}
			if !more || !yield(output, nil) {
				return
			}
		}
	}
}

// next returns the next output, or false at the end. The caller holds the
// token for reading.
func (p *Process) next(ctx context.Context) (Output, bool, error) {
	select {
	case output, ok := <-p.outputs:
		if !ok {
			return Output{}, false, p.err
		}
		p.mu.Lock()
		p.offsets[output.Stream] = output.Offset + int64(len(output.Data))
		p.mu.Unlock()
		return output, true, nil
	case <-ctx.Done():
		return Output{}, false, ctx.Err()
	}
}

// Wait waits until the process has ended. It discards output that no
// [Process.Output] loop reads. The end of ctx ends the waiting, not the
// process. A non-zero exit code is not an error.
func (p *Process) Wait(ctx context.Context) (*ProcessState, error) {
	select {
	case p.reading <- struct{}{}:
		defer func() { <-p.reading }()
		for {
			if _, more, err := p.next(ctx); err != nil {
				return nil, err
			} else if !more {
				return p.state, nil
			}
		}
	case <-p.done:
		return p.state, p.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// SendInput writes to the standard input or the terminal of the process. It
// blocks while the process does not read. A connection that breaks does not
// lose or repeat input. After the end of the process the error matches
// [os.ErrProcessDone].
func (p *Process) SendInput(ctx context.Context, data []byte) error {
	ctx, cancel := p.whileRunning(ctx)
	defer cancel()
	select {
	case p.input.turn <- struct{}{}:
		defer func() { <-p.input.turn }()
	case <-ctx.Done():
		return context.Cause(ctx)
	}
	for len(data) > 0 {
		chunk := data[:min(len(data), inputChunk)]
		if err := p.sendChunk(ctx, chunk); err != nil {
			// How much arrived is unknown, so the numbers are of no use for
			// what comes next.
			p.input.restart()
			if ctx.Err() != nil {
				return context.Cause(ctx)
			}
			return err
		}
		data = data[len(chunk):]
	}
	return nil
}

func (p *Process) sendChunk(ctx context.Context, data []byte) error {
	in := &p.input
	req := &ctrlv1.SendInputRequest{ExecId: p.ID, Data: data}
	switch {
	case in.writer:
		req.Writer = &ctrlv1.InputWriter{Id: in.id, Offset: *in.offset}
	case in.offset != nil:
		req.InputOffset = in.offset
	}
	repeatable := in.offset != nil
	var response *ctrlv1.SendInputResponse
	err := p.ws.client.retry(ctx, func() error {
		// No timeout: the process may take its time to read.
		return p.control(ctx, func(s *session) (err error) {
			response, err = s.processes.SendInput(ctx, req)
			return err
		})
	}, func(err error) bool {
		return !isSessionError(err) && retryable(err) && (repeatable || !ambiguous(err))
	})
	if err != nil {
		return err
	}
	if in.offset != nil {
		next := *in.offset + uint64(len(data))
		in.offset = &next
	}
	if in.writer && response.WriterOffset == nil {
		in.writer, in.offset = false, nil // the workspace does not count after all
	}
	return nil
}

// restart begins a new sequence of input.
func (in *processInput) restart() {
	in.offset = nil
	if in.writer {
		var id [8]byte
		rand.Read(id[:]) // never fails
		in.id, in.offset = hex.EncodeToString(id[:]), new(uint64)
	}
}

// whileRunning returns a context that also ends with the process.
func (p *Process) whileRunning(ctx context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancelCause(ctx)
	stop := context.AfterFunc(p.ended, func() { cancel(os.ErrProcessDone) })
	return ctx, func() {
		stop()
		cancel(nil)
	}
}

// control calls the workspace the process runs in.
func (p *Process) control(ctx context.Context, call func(*session) error) error {
	return p.ws.withSession(ctx, v1.ServiceTarget{}, func(s *session) error {
		if p.generation != 0 && p.generation != s.generation {
			return ErrWorkspaceRestarted
		}
		return rpcError(ctx, call(s))
	})
}

// request is control for a call that answers at once.
func (p *Process) request(ctx context.Context, repeatable bool, call func(context.Context, *session) error) error {
	if p.ended.Err() != nil {
		return os.ErrProcessDone
	}
	return p.ws.call(ctx, repeatable, func(ctx context.Context, s *session) error {
		if p.generation != 0 && p.generation != s.generation {
			return ErrWorkspaceRestarted
		}
		return call(ctx, s)
	})
}

// CloseStdin ends the standard input. In a terminal send "\x04" instead.
func (p *Process) CloseStdin(ctx context.Context) error {
	return p.request(ctx, true, func(ctx context.Context, s *session) error {
		_, err := s.processes.CloseStdin(ctx, &ctrlv1.CloseStdinRequest{ExecId: p.ID})
		return err
	})
}

// Resize changes the size of the terminal.
func (p *Process) Resize(ctx context.Context, size TerminalSize) error {
	if size.Rows <= 0 || size.Columns <= 0 {
		return errors.New("kibotos: the size of a terminal must be positive")
	}
	return p.request(ctx, true, func(ctx context.Context, s *session) error {
		_, err := s.processes.Resize(ctx, &ctrlv1.ResizeRequest{ExecId: p.ID, Rows: uint32(size.Rows), Columns: uint32(size.Columns)})
		return err
	})
}

// Signal sends [SIGTERM] or [SIGKILL] to the process and its children. After
// the end of the process the error matches [os.ErrProcessDone].
func (p *Process) Signal(ctx context.Context, signal Signal) error {
	req := &ctrlv1.SendSignalRequest{ExecId: p.ID}
	switch signal {
	case SIGTERM:
		req.Signal = ctrlv1.ProcessSignal_PROCESS_SIGNAL_SIGTERM
	case SIGKILL:
		req.Signal = ctrlv1.ProcessSignal_PROCESS_SIGNAL_SIGKILL
	default:
		return fmt.Errorf("kibotos: cannot send %s, only SIGTERM and SIGKILL", signal)
	}
	// Some programs give up their work at the second SIGTERM.
	return p.request(ctx, signal == SIGKILL, func(ctx context.Context, s *session) error {
		_, err := s.processes.SendSignal(ctx, req)
		return err
	})
}

// Kill sends [SIGKILL].
func (p *Process) Kill(ctx context.Context) error { return p.Signal(ctx, SIGKILL) }

// Offsets returns how much of every stream was read. [Workspace.Attach]
// continues from there.
func (p *Process) Offsets() map[Stream]int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return maps.Clone(p.offsets)
}

// Detach ends the connection and leaves the process running.
func (p *Process) Detach() { p.detach(errDetached) }

func streamOf(channel ctrlv1.OutputStream) Stream {
	switch channel {
	case ctrlv1.OutputStream_OUTPUT_STREAM_STDOUT:
		return StreamStdout
	case ctrlv1.OutputStream_OUTPUT_STREAM_STDERR:
		return StreamStderr
	case ctrlv1.OutputStream_OUTPUT_STREAM_PTY:
		return StreamTerminal
	}
	return Stream(channel.String()) // newer than this SDK
}

func channelOf(stream Stream) ctrlv1.OutputStream {
	switch stream {
	case StreamStdout:
		return ctrlv1.OutputStream_OUTPUT_STREAM_STDOUT
	case StreamStderr:
		return ctrlv1.OutputStream_OUTPUT_STREAM_STDERR
	case StreamTerminal:
		return ctrlv1.OutputStream_OUTPUT_STREAM_PTY
	}
	return ctrlv1.OutputStream_OUTPUT_STREAM_UNSPECIFIED
}
