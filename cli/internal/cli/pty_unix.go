//go:build unix

package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

const supportsPTY = true

// runPTY runs a command in a remote terminal that is connected to the local
// one. Ctrl-C and other control keys go to the remote side.
func (a *App) runPTY(ctx context.Context, command *kibotos.Command, input *os.File) error {
	fd := int(input.Fd())
	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)
	defer signal.Stop(resized)

	size, err := terminalSize(fd)
	if err != nil {
		return fmt.Errorf("read terminal size: %w", err)
	}
	command.Terminal = size
	process, err := command.Spawn(ctx)
	if err != nil {
		return err
	}
	defer process.Detach()
	ended := false
	defer func() {
		if !ended {
			stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			_ = process.Kill(stop)
		}
	}()
	state, err := term.MakeRaw(fd)
	if err != nil {
		return fmt.Errorf("set terminal raw mode: %w", err)
	}
	defer term.Restore(fd, state)

	ctx, cancel := context.WithCancelCause(ctx)
	inputDone, resizeDone := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(inputDone)
		if err := copyPTYInput(ctx, process, fd); err != nil && !errors.Is(err, os.ErrProcessDone) {
			cancel(err)
		}
	}()
	go func() {
		defer close(resizeDone)
		for {
			select {
			case <-ctx.Done():
				return
			case <-resized:
				if size, err := terminalSize(fd); err == nil {
					_ = process.Resize(ctx, size)
				}
			}
		}
	}()
	defer func() {
		cancel(nil)
		<-inputDone
		<-resizeDone
	}()

	for output, err := range process.Output(ctx) {
		if err != nil {
			if cause := context.Cause(ctx); cause != nil {
				return cause
			}
			return fmt.Errorf("the terminal was disconnected: %w", err)
		}
		if _, err := a.stdout.Write(output.Data); err != nil {
			return err
		}
	}
	exit, err := process.Wait(ctx)
	if err != nil {
		return err
	}
	ended = true
	return processResult(exit)
}

// terminalSize never returns zero: some terminals report no size.
func terminalSize(fd int) (kibotos.TerminalSize, error) {
	columns, rows, err := term.GetSize(fd)
	if err != nil {
		return kibotos.TerminalSize{}, err
	}
	if rows <= 0 || columns <= 0 {
		rows, columns = 24, 80
	}
	return kibotos.TerminalSize{Rows: rows, Columns: columns}, nil
}

func copyPTYInput(ctx context.Context, process *kibotos.Process, fd int) error {
	buffer := make([]byte, 4096)
	poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	for ctx.Err() == nil {
		// Poll keeps the terminal read interruptible without closing stdin.
		ready, err := unix.Poll(poll, 100)
		if errors.Is(err, unix.EINTR) || (err == nil && ready == 0) {
			continue
		}
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			break
		}
		count, err := unix.Read(fd, buffer)
		if errors.Is(err, unix.EINTR) || errors.Is(err, unix.EAGAIN) {
			continue
		}
		if err != nil {
			return err
		}
		data := buffer[:count]
		if count == 0 {
			data = []byte{4} // Ctrl-D ends the input of a terminal
		}
		if err := process.SendInput(ctx, data); err != nil || count == 0 {
			return err
		}
	}
	return nil
}
