package kibotos

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"time"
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
}

// Attach connects to a process that was started before, also by another
// program. from holds the offsets to continue from, as [Process.Offsets]
// returns them; streams that are not in it begin with what the process writes
// from now on. A process has one reader: whoever was attached before gets an
// error.
func (w *Workspace) Attach(ctx context.Context, processID string, from map[Stream]int64) (*Process, error) {
	panic(todo)
}

// LookupProcess returns the ID of a process that [Command] started, given its
// process ID inside the workspace.
func (w *Workspace) LookupProcess(ctx context.Context, pid int) (string, error) { panic(todo) }

// Output returns the output of the process in the order it arrives, and ends
// when the process has ended and everything was read. Only one loop can run at
// a time; breaking out of it and starting another one continues where the
// first stopped. The end of ctx ends the loop, not the process.
func (p *Process) Output(ctx context.Context) iter.Seq2[Output, error] { panic(todo) }

// Wait waits until the process has ended. It discards output that no
// [Process.Output] loop reads. The end of ctx ends the waiting, not the
// process. A non-zero exit code is not an error.
func (p *Process) Wait(ctx context.Context) (*ProcessState, error) { panic(todo) }

// SendInput writes to the standard input or the terminal of the process. It
// blocks while the process does not read. A connection that breaks does not
// lose or repeat input.
func (p *Process) SendInput(ctx context.Context, data []byte) error { panic(todo) }

// CloseStdin ends the standard input. In a terminal send "\x04" instead.
func (p *Process) CloseStdin(ctx context.Context) error { panic(todo) }

// Resize changes the size of the terminal.
func (p *Process) Resize(ctx context.Context, size TerminalSize) error { panic(todo) }

// Signal sends [SIGTERM] or [SIGKILL] to the process and its children.
func (p *Process) Signal(ctx context.Context, signal Signal) error { panic(todo) }

// Kill sends [SIGKILL].
func (p *Process) Kill(ctx context.Context) error { return p.Signal(ctx, SIGKILL) }

// Offsets returns how much of every stream was read. [Workspace.Attach]
// continues from there.
func (p *Process) Offsets() map[Stream]int64 { panic(todo) }

// Detach ends the connection and leaves the process running.
func (p *Process) Detach() { panic(todo) }
