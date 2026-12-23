//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
)

func TestCommand(t *testing.T) {
	t.Parallel()
	ctx, ws := t.Context(), shared(t)

	cmd := ws.Command("sh", "-c", "echo $MODE; pwd; echo problem >&2")
	cmd.Dir, cmd.Env = "/tmp", map[string]string{"MODE": "test"}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	need(t, cmd.Run(ctx))
	check(t, stdout.String() == "test\n/tmp\n" && stderr.String() == "problem\n", "output %q, %q", &stdout, &stderr)
	check(t, cmd.State.Success() && cmd.State.String() == "exit status 0", "state %+v", cmd.State)

	out, err := ws.Command("sh", "-c", "echo out; echo err >&2").CombinedOutput(ctx)
	check(t, err == nil && strings.Contains(string(out), "out\n") && strings.Contains(string(out), "err\n"), "CombinedOutput = %q, %v", out, err)

	_, err = ws.Command("sh", "-c", "echo why >&2; exit 3").Output(ctx)
	var exit *kibotos.ExitError
	if !errors.As(err, &exit) || exit.ExitCode != 3 || string(exit.Stderr) != "why\n" {
		t.Errorf("Output = %v", err)
	}
	_, err = ws.Command("/does/not/exist").Output(ctx)
	check(t, err != nil && !errors.As(err, &exit), "a missing program: %v", err)

	root := ws.Command("id", "-u")
	root.User = "root"
	out, err = root.Output(ctx)
	check(t, err == nil && string(out) == "0\n", "root is %q, %v", out, err)
}

func TestCommandInput(t *testing.T) {
	t.Parallel()
	ctx, ws := t.Context(), shared(t)
	content := strings.Repeat("0123456789abcdef", 20_000) // more than one request takes
	cmd := ws.Command("cat")
	cmd.Stdin = strings.NewReader(content)
	out, err := cmd.Output(ctx)
	check(t, err == nil && string(out) == content, "cat returned %d of %d bytes, %v", len(out), len(content), err)

	head := ws.Command("head", "-c", "3") // ends before it has read everything
	head.Stdin = strings.NewReader(content)
	out, err = head.Output(ctx)
	check(t, err == nil && string(out) == "012", "head returned %q, %v", out, err)
}

func TestCommandEnds(t *testing.T) {
	t.Parallel()
	ctx, ws := t.Context(), shared(t)
	var exit *kibotos.ExitError

	slow := ws.Command("sleep", "60")
	slow.Timeout = time.Second
	err := slow.Run(ctx)
	check(t, errors.As(err, &exit) && exit.TerminationReason == kibotos.TerminationReasonTimedOut, "with a timeout: %v", err)

	canceled := ws.Command("sleep", "60")
	need(t, canceled.Start(ctx))
	short, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	err = ws.Command("sleep", "60").Run(short)
	check(t, errors.Is(err, context.DeadlineExceeded), "with a deadline: %v", err)

	need(t, canceled.Process.Signal(ctx, kibotos.SIGTERM))
	err = canceled.Wait(ctx)
	check(t, errors.As(err, &exit) && exit.Signal == kibotos.SIGTERM && exit.ExitCode == -1, "after SIGTERM: %v", err)
	check(t, strings.Contains(err.Error(), "SIGTERM") && exit.Signal.String() == "SIGTERM", "the error is %v", err)

	process, err := ws.Command("sh", "-c", "trap '' TERM; echo ready; sleep 60").Spawn(ctx)
	need(t, err)
	defer process.Detach()
	for output, err := range process.Output(ctx) {
		need(t, err)
		if strings.Contains(string(output.Data), "ready") {
			break
		}
	}
	need(t, process.Kill(ctx))
	state, err := process.Wait(ctx)
	check(t, err == nil && state.Signal == kibotos.SIGKILL, "after Kill: %+v, %v", state, err)
	check(t, errors.Is(process.Signal(ctx, kibotos.SIGTERM), os.ErrProcessDone), "a signal after the end")
}

func TestTerminal(t *testing.T) {
	t.Parallel()
	ctx, ws := t.Context(), shared(t)
	cmd := ws.Command("sh")
	cmd.Terminal = kibotos.TerminalSize{Rows: 24, Columns: 80}
	process, err := cmd.Spawn(ctx)
	need(t, err)
	defer process.Detach()
	var screen strings.Builder
	expect := func(send, want string) {
		t.Helper()
		need(t, process.SendInput(ctx, []byte(send)))
		limited, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		for output, err := range process.Output(limited) {
			if err != nil {
				t.Fatalf("no %q on the screen %q: %v", want, &screen, err)
			}
			check(t, output.Stream == kibotos.StreamTerminal, "output of %s", output.Stream)
			screen.Write(output.Data)
			if strings.Contains(screen.String(), want) {
				return
			}
		}
	}
	expect("stty size\n", "24 80")
	need(t, process.Resize(ctx, kibotos.TerminalSize{Rows: 40, Columns: 100}))
	expect("stty size\n", "40 100")
	need(t, process.SendInput(ctx, []byte("exit 4\n")))
	state, err := process.Wait(ctx)
	check(t, err == nil && state.ExitCode == 4, "the shell ended with %+v, %v", state, err)
}

func TestProcessAttach(t *testing.T) {
	t.Parallel()
	ctx, ws := t.Context(), shared(t)
	first, err := ws.Command("cat").Spawn(ctx)
	need(t, err)
	need(t, first.SendInput(ctx, []byte("one\n")))
	read := func(process *kibotos.Process, want string) {
		t.Helper()
		limited, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		got := ""
		for output, err := range process.Output(limited) {
			need(t, err)
			if got += string(output.Data); len(got) >= len(want) {
				break
			}
		}
		check(t, got == want, "read %q, want %q", got, want)
	}
	read(first, "one\n")
	offsets := first.Offsets()
	check(t, offsets[kibotos.StreamStdout] == 4, "offsets %v", offsets)
	id, err := ws.LookupProcess(ctx, first.PID)
	check(t, err == nil && id == first.ID, "LookupProcess = %q, %v, want %q", id, err, first.ID)
	first.Detach()

	second, err := ws.Attach(ctx, first.ID, offsets)
	need(t, err)
	need(t, second.SendInput(ctx, []byte("two\n")))
	read(second, "two\n")

	// The next reader takes over and can start at the beginning.
	third, err := ws.Attach(ctx, first.ID, map[kibotos.Stream]int64{kibotos.StreamStdout: 0})
	need(t, err)
	read(third, "one\ntwo\n")
	_, err = second.Wait(ctx)
	check(t, err != nil, "the reader before did not notice")
	need(t, third.CloseStdin(ctx))
	state, err := third.Wait(ctx)
	check(t, err == nil && state.Success(), "the end: %+v, %v", state, err)

	_, err = ws.LookupProcess(ctx, 1<<22-1)
	check(t, kibotos.IsNotFound(err), "a missing process: %v", err)
}
