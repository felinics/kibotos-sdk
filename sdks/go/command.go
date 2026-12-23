package kibotos

import (
	"context"
	"io"
	"time"
)

// Command is a command that runs in a workspace. It works like
// [os/exec.Cmd]; a Command cannot be reused either.
type Command struct {
	// Args holds the program and its arguments. No shell is involved: use
	// Command("sh", "-c", script) for one.
	Args []string
	// Dir is the working directory. The default is the home directory.
	Dir string
	// Env adds variables to the environment.
	Env map[string]string
	// User is the account the command runs as: "root" or the account of the
	// template, which is the default.
	User string
	// Timeout kills the command after this time. Unlike the end of a context,
	// it also works when this program is gone.
	Timeout time.Duration
	// Terminal runs the command in a terminal of this size. Its output then
	// goes to Stdout.
	Terminal TerminalSize

	// Stdin is what the command reads. Without it the input is empty.
	Stdin io.Reader
	// Stdout receives the standard output. Without it the output is discarded.
	Stdout io.Writer
	// Stderr receives the standard error. It can be the same as Stdout.
	Stderr io.Writer

	// Process is the running process once the command was started.
	Process *Process
	// State describes the end of the process once the command was waited for.
	State *ProcessState

	ws *Workspace
}

// ExitError is a command that did not end with exit code 0.
type ExitError struct {
	*ProcessState
	// Stderr is the end of the standard error if [Command.Output] ran the
	// command and Command.Stderr was not set.
	Stderr []byte
}

// Error implements the error interface.
func (e *ExitError) Error() string { return e.ProcessState.String() }

// Command prepares a command. Nothing happens until one of its methods is
// called.
func (w *Workspace) Command(name string, args ...string) *Command {
	return &Command{ws: w, Args: append([]string{name}, args...)}
}

// Run starts the command and waits for its end. It returns an [*ExitError] if
// the command did not end with exit code 0. When ctx ends first, the command
// is killed.
func (c *Command) Run(ctx context.Context) error { panic(todo) }

// Output runs the command and returns its standard output.
func (c *Command) Output(ctx context.Context) ([]byte, error) { panic(todo) }

// CombinedOutput runs the command and returns its standard output and standard
// error together.
func (c *Command) CombinedOutput(ctx context.Context) ([]byte, error) { panic(todo) }

// Start starts the command and returns. ctx limits only the start. Call
// [Command.Wait] afterwards.
func (c *Command) Start(ctx context.Context) error { panic(todo) }

// Wait waits for the end of a command that [Command.Start] started and until
// its output was written. The end of ctx ends the waiting, not the command.
func (c *Command) Wait(ctx context.Context) error { panic(todo) }

// Spawn starts the command and leaves its input and output to the caller: use
// [Process.Output] and [Process.SendInput], and close the input with
// [Process.CloseStdin] if the command reads it. Stdin, Stdout and Stderr must
// not be set. ctx limits only the start.
func (c *Command) Spawn(ctx context.Context) (*Process, error) { panic(todo) }
