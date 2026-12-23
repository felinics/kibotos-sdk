package kibotos

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
	"time"

	ctrlv1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/rpc/kibotos/ctrl/v1"
)

// Command is a command that runs in a workspace. It works like
// [os/exec.Cmd]; a Command cannot be reused either.
type Command struct {
	// Args holds the program and its arguments. No shell is involved: use
	// Command("sh", "-c", script) for one.
	Args []string
	// Dir is the working directory: an absolute path, or one relative to the
	// home directory of the account, which is the default.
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

	ws     *Workspace
	copied chan struct{} // closed when all output was written

	mu       sync.Mutex
	inputErr error // of reading or sending Stdin
	writeErr error // of Stdout or Stderr
}

// killTimeout limits the attempt to kill a command nobody waits for any more.
const killTimeout = 10 * time.Second

// stderrTail is how much of the standard error an [ExitError] keeps.
const stderrTail = 64 << 10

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
func (c *Command) Run(ctx context.Context) error {
	if err := c.Start(ctx); err != nil {
		return err
	}
	err := c.Wait(ctx)
	if ctx.Err() == nil || c.State != nil {
		return err
	}
	detached, cancel := context.WithTimeout(context.WithoutCancel(ctx), killTimeout)
	defer cancel()
	_ = c.Process.Kill(detached)
	c.Process.Detach()
	<-c.copied // Stdout and Stderr belong to the caller again
	return ctx.Err()
}

// Output runs the command and returns its standard output.
func (c *Command) Output(ctx context.Context) ([]byte, error) {
	if c.Stdout != nil {
		return nil, errors.New("kibotos: Command.Stdout is already set")
	}
	var stdout bytes.Buffer
	var stderr tail
	c.Stdout = &stdout
	captured := c.Stderr == nil && c.Terminal == TerminalSize{}
	if captured {
		c.Stderr = &stderr
	}
	err := c.Run(ctx)
	if exit := (*ExitError)(nil); captured && errors.As(err, &exit) {
		exit.Stderr = stderr
	}
	return stdout.Bytes(), err
}

// CombinedOutput runs the command and returns its standard output and standard
// error together.
func (c *Command) CombinedOutput(ctx context.Context) ([]byte, error) {
	if c.Stdout != nil || c.Stderr != nil {
		return nil, errors.New("kibotos: Command.Stdout or Command.Stderr is already set")
	}
	var output bytes.Buffer
	c.Stdout, c.Stderr = &output, &output
	err := c.Run(ctx)
	return output.Bytes(), err
}

// Start starts the command and returns. ctx limits only the start. Call
// [Command.Wait] afterwards.
//
// If Stdout or Stderr returns an error, the command is killed.
func (c *Command) Start(ctx context.Context) error {
	if err := c.start(ctx, c.Stdin != nil); err != nil {
		return err
	}
	c.copied = make(chan struct{})
	go c.copyOutput()
	if c.Stdin != nil {
		go c.copyInput()
	}
	return nil
}

func (c *Command) start(ctx context.Context, stdin bool) error {
	switch {
	case c.Process != nil:
		return errors.New("kibotos: the command was already started")
	case len(c.Args) == 0 || c.Args[0] == "":
		return errors.New("kibotos: Command.Args is empty")
	case c.Timeout < 0:
		return errors.New("kibotos: Command.Timeout is negative")
	}
	req := &ctrlv1.StartRequest{
		Argv: c.Args, WorkingDirectory: c.Dir, Environment: c.Env, User: c.User,
		TimeoutMillis: uint64((c.Timeout + time.Millisecond - 1) / time.Millisecond),
	}
	if c.Terminal == (TerminalSize{}) {
		req.Mode = &ctrlv1.StartRequest_Pipe{Pipe: &ctrlv1.ProcessPipeMode{Stdin: stdin}}
	} else {
		if c.Terminal.Rows <= 0 || c.Terminal.Columns <= 0 {
			return errors.New("kibotos: the size of a terminal must be positive")
		}
		req.Mode = &ctrlv1.StartRequest_Pty{Pty: &ctrlv1.ProcessPtyMode{Rows: uint32(c.Terminal.Rows), Columns: uint32(c.Terminal.Columns)}}
	}
	process, err := c.ws.startProcess(ctx, req)
	if err != nil {
		return err
	}
	c.Process = process
	return nil
}

// copyOutput hands out the output until the process or the connection ends.
func (c *Command) copyOutput() {
	defer close(c.copied)
	for output, err := range c.Process.Output(context.Background()) {
		if err != nil {
			return // Wait reports it
		}
		w := c.Stdout
		if output.Stream == StreamStderr {
			w = c.Stderr
		}
		if w == nil {
			continue
		}
		c.mu.Lock()
		failed := c.writeErr != nil
		c.mu.Unlock()
		if failed {
			continue
		}
		n, err := w.Write(output.Data)
		if err == nil && n < len(output.Data) {
			err = io.ErrShortWrite
		}
		if err != nil {
			c.mu.Lock()
			c.writeErr = err
			c.mu.Unlock()
			// Like the broken pipe of a local command.
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), killTimeout)
				defer cancel()
				_ = c.Process.Kill(ctx)
			}()
		}
	}
}

// copyInput sends the input until it or the process ends.
func (c *Command) copyInput() {
	ctx, cancel := c.Process.whileRunning(c.Process.life)
	defer cancel()
	buffer := make([]byte, 64<<10)
	for {
		n, err := c.Stdin.Read(buffer)
		if n > 0 {
			sendErr := c.Process.SendInput(ctx, buffer[:n])
			switch {
			case sendErr == nil:
			case ctx.Err() != nil, IsNotFound(sendErr), IsConflict(sendErr):
				err = io.EOF // the process ended or does not want more, like head
			default:
				err = sendErr
			}
		}
		if err == nil {
			continue
		}
		if err != io.EOF {
			c.mu.Lock()
			c.inputErr = err
			c.mu.Unlock()
		}
		if c.Terminal == (TerminalSize{}) {
			_ = c.Process.CloseStdin(ctx)
		}
		return
	}
}

// Wait waits for the end of a command that [Command.Start] started and until
// its output was written. The end of ctx ends the waiting, not the command. It
// does not wait for a Read of Stdin that is still blocked.
func (c *Command) Wait(ctx context.Context) error {
	if c.copied == nil {
		return errors.New("kibotos: the command was not started")
	}
	select {
	case <-c.copied:
	case <-ctx.Done():
		return ctx.Err()
	}
	state, err := c.Process.Wait(context.WithoutCancel(ctx))
	if err != nil {
		return err
	}
	c.State = state
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.writeErr != nil:
		return fmt.Errorf("kibotos: write the output of the command: %w", c.writeErr)
	case !state.Success():
		return &ExitError{ProcessState: state}
	case c.inputErr != nil:
		return fmt.Errorf("kibotos: copy the input of the command: %w", c.inputErr)
	case state.LostOutput > 0 && c.Terminal == TerminalSize{} && (c.Stdout != nil || c.Stderr != nil):
		return fmt.Errorf("kibotos: %d bytes of the output were lost because the connection was broken for too long", state.LostOutput)
	}
	return nil
}

// Spawn starts the command and leaves its input and output to the caller: use
// [Process.Output] and [Process.SendInput], and close the input with
// [Process.CloseStdin] if the command reads it. Stdin, Stdout and Stderr must
// not be set. ctx limits only the start.
func (c *Command) Spawn(ctx context.Context) (*Process, error) {
	if c.Stdin != nil || c.Stdout != nil || c.Stderr != nil {
		return nil, errors.New("kibotos: Spawn does not use Stdin, Stdout and Stderr")
	}
	if err := c.start(ctx, true); err != nil {
		return nil, err
	}
	return c.Process, nil
}

// tail keeps the last bytes that were written.
type tail []byte

func (t *tail) Write(p []byte) (int, error) {
	*t = append(*t, p...)
	if extra := len(*t) - stderrTail; extra > 0 {
		*t = slices.Delete(*t, 0, extra)
	}
	return len(p), nil
}
