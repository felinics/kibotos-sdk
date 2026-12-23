package kibotos

import (
	"bytes"
	"context"
	"errors"
	"io"
	"maps"
	"net/http"
	"os"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	connect "connectrpc.com/connect/v2"

	ctrlv1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/rpc/kibotos/ctrl/v1"
)

// runs makes every start return the process.
func (f *fake) runs(p *fakeProcess) *fakeProcess {
	f.onStart = func(*ctrlv1.StartRequest) (*fakeProcess, error) { return p, nil }
	return p
}

func TestCommandOutput(t *testing.T) {
	f := newFake(t)
	var got *ctrlv1.StartRequest
	f.onStart = func(req *ctrlv1.StartRequest) (*fakeProcess, error) {
		got = req
		return newFakeProcess().write(stdout, "Python ").write(stderr, "warning\n").write(stdout, "3.12\n").exit(0), nil
	}
	cmd := f.ws.Command("python3", "--version")
	cmd.Dir, cmd.User, cmd.Timeout = "/app", "root", 1500*time.Microsecond
	cmd.Env = map[string]string{"MODE": "test"}
	out, err := cmd.Output(t.Context())
	if err != nil || string(out) != "Python 3.12\n" {
		t.Fatalf("Output = %q, %v", out, err)
	}
	if strings.Join(got.Argv, " ") != "python3 --version" || got.WorkingDirectory != "/app" || got.User != "root" ||
		got.TimeoutMillis != 2 || !maps.Equal(got.Environment, cmd.Env) || got.GetPipe() == nil || got.GetPipe().Stdin {
		t.Errorf("start request: %v", got)
	}
	if s := cmd.State; s == nil || !s.Success() || s.Duration <= 0 || s.TerminationReason != TerminationReasonExited {
		t.Errorf("State = %+v", s)
	}
	if cmd.Process.ID != "exec-1" || cmd.Process.PID != 42 {
		t.Errorf("Process = %q, %d", cmd.Process.ID, cmd.Process.PID)
	}
	if err := cmd.Run(t.Context()); err == nil {
		t.Error("a command could be run twice")
	}
}

func TestCommandExitError(t *testing.T) {
	f := newFake(t)
	f.runs(newFakeProcess().write(stdout, "partial").write(stderr, "it broke\n").exit(3))
	out, err := f.ws.Command("false").Output(t.Context())
	var exit *ExitError
	if !errors.As(err, &exit) || exit.ExitCode != 3 || string(exit.Stderr) != "it broke\n" || err.Error() != "exit status 3" {
		t.Errorf("error = %v, %+v", err, exit)
	}
	if string(out) != "partial" {
		t.Errorf("output = %q", out)
	}
}

func TestCommandTermination(t *testing.T) {
	const prefix = "PROCESS_TERMINATION_REASON_"
	for reason, want := range map[string]struct {
		reason TerminationReason
		text   string
	}{
		"SIGNALED":         {TerminationReasonSignaled, "signal: SIGSEGV"},
		"TIMED_OUT":        {TerminationReasonTimedOut, "timed out"},
		"OUT_OF_MEMORY":    {TerminationReasonOutOfMemory, "killed: out of memory"},
		"MEMORY_SATURATED": {TerminationReasonMemorySaturated, "killed: out of memory"},
		"NEW":              {TerminationReasonSignaled, "signal: SIGSEGV"},
	} {
		f := newFake(t)
		number, ok := ctrlv1.ProcessTerminationReason_value[prefix+reason]
		if !ok {
			number = 99
		}
		f.runs(newFakeProcess().finish(&ctrlv1.ProcessExitedEvent{Signal: 11, TerminationReason: ctrlv1.ProcessTerminationReason(number)}))
		err := f.ws.Command("x").Run(t.Context())
		var exit *ExitError
		if !errors.As(err, &exit) || exit.TerminationReason != want.reason || exit.ExitCode != -1 || exit.Signal != 11 || err.Error() != want.text {
			t.Errorf("%s: %v, %+v", reason, err, exit)
		}
	}
}

func TestCombinedOutput(t *testing.T) {
	f := newFake(t)
	f.runs(newFakeProcess().write(stdout, "a").write(stderr, "b").write(stdout, "c").exit(0))
	out, err := f.ws.Command("x").CombinedOutput(t.Context())
	if err != nil || string(out) != "abc" {
		t.Errorf("CombinedOutput = %q, %v", out, err)
	}
}

// echo makes the process write its input to its output until the input ends.
func echo(p *fakeProcess) {
	go func() {
		written := 0
		for {
			p.mu.Lock()
			changed := p.changed
			data, eof := p.input.String(), p.eof
			p.mu.Unlock()
			if len(data) > written {
				p.write(stdout, data[written:])
				written = len(data)
			} else if eof {
				p.exit(0)
				return
			}
			<-changed
		}
	}()
}

func TestCommandStdin(t *testing.T) {
	f := newFake(t)
	echo(f.runs(newFakeProcess()))
	input := strings.Repeat("0123456789abcdef", 20_000)
	cmd := f.ws.Command("cat")
	cmd.Stdin = iotest.HalfReader(strings.NewReader(input))
	out, err := cmd.Output(t.Context())
	if err != nil || string(out) != input {
		t.Errorf("%d bytes came back of %d, %v", len(out), len(input), err)
	}
}

func TestCommandStdinThatIsNotWanted(t *testing.T) {
	f := newFake(t)
	p := f.runs(newFakeProcess())
	p.eof = true // like head after the first line
	time.AfterFunc(20*time.Millisecond, func() { p.write(stdout, "done").exit(0) })
	cmd := f.ws.Command("head")
	reader, writer := io.Pipe()
	defer writer.Close()
	cmd.Stdin = reader
	go writer.Write([]byte("more"))
	if out, err := cmd.Output(t.Context()); err != nil || string(out) != "done" {
		t.Errorf("Output = %q, %v", out, err)
	}
}

func TestCommandStdinReadError(t *testing.T) {
	f := newFake(t)
	echo(f.runs(newFakeProcess()))
	broken := errors.New("disk is broken")
	cmd := f.ws.Command("cat")
	cmd.Stdin = io.MultiReader(strings.NewReader("abc"), iotest.ErrReader(broken))
	if out, err := cmd.Output(t.Context()); !errors.Is(err, broken) || string(out) != "abc" {
		t.Errorf("Output = %q, %v", out, err)
	}
}

func TestCommandWriteErrorKills(t *testing.T) {
	f := newFake(t)
	p := f.runs(newFakeProcess().write(stdout, "x"))
	cmd := f.ws.Command("yes")
	reader, writer := io.Pipe()
	reader.Close()
	cmd.Stdout = writer
	if err := cmd.Run(t.Context()); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("Run = %v", err)
	}
	if len(p.signals) != 1 || p.signals[0] != ctrlv1.ProcessSignal_PROCESS_SIGNAL_SIGKILL {
		t.Errorf("signals: %v", p.signals)
	}
}

func TestRunKillsWhenTheContextEnds(t *testing.T) {
	f := newFake(t)
	p := f.runs(newFakeProcess().write(stdout, "x"))
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	out, err := f.ws.Command("sleep", "inf").Output(ctx)
	if !errors.Is(err, context.DeadlineExceeded) || string(out) != "x" {
		t.Errorf("Output = %q, %v", out, err)
	}
	if len(p.signals) != 1 {
		t.Errorf("signals: %v", p.signals)
	}
}

func TestCommandWaitDoesNotKill(t *testing.T) {
	f := newFake(t)
	p := f.runs(newFakeProcess())
	cmd := f.ws.Command("sleep", "1")
	if err := cmd.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if err := cmd.Wait(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Wait = %v", err)
	}
	p.exit(0)
	if err := cmd.Wait(t.Context()); err != nil {
		t.Errorf("Wait = %v", err)
	}
	if len(p.signals) != 0 {
		t.Errorf("signals: %v", p.signals)
	}
}

func TestStartContextLimitsOnlyTheStart(t *testing.T) {
	f := newFake(t)
	p := f.runs(newFakeProcess())
	ctx, cancel := context.WithCancel(t.Context())
	var out bytes.Buffer
	cmd := f.ws.Command("x")
	cmd.Stdout = &out
	if err := cmd.Start(ctx); err != nil {
		t.Fatal(err)
	}
	cancel()
	time.Sleep(10 * time.Millisecond)
	p.write(stdout, "still here").exit(0)
	if err := cmd.Wait(t.Context()); err != nil || out.String() != "still here" {
		t.Errorf("Wait = %v, output %q", err, out.String())
	}
}

func TestTerminal(t *testing.T) {
	f := newFake(t)
	p := f.runs(newFakeProcess())
	cmd := f.ws.Command("bash")
	cmd.Terminal = TerminalSize{Rows: 24, Columns: 80}
	process, err := cmd.Spawn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := process.Resize(t.Context(), TerminalSize{Rows: 50, Columns: 120}); err != nil || p.size.Rows != 50 || p.size.Columns != 120 {
		t.Errorf("Resize: %v, %v", err, p.size)
	}
	if err := process.SendInput(t.Context(), []byte("exit\n")); err != nil {
		t.Error(err)
	}
	p.write(pty, "$ exit\r\n").exit(0)
	var got string
	for output, err := range process.Output(t.Context()) {
		if err != nil {
			t.Fatal(err)
		}
		if output.Stream != StreamTerminal {
			t.Errorf("stream %q", output.Stream)
		}
		got += string(output.Data)
	}
	if got != "$ exit\r\n" {
		t.Errorf("output %q", got)
	}
	if state, err := process.Wait(t.Context()); err != nil || !state.Success() {
		t.Errorf("Wait = %v, %v", state, err)
	}
}

func TestOutputResumesAfterBrokenConnections(t *testing.T) {
	f := newFake(t)
	p := newFakeProcess()
	var want strings.Builder
	for range 30 {
		p.write(stdout, "0123456789").write(stderr, "e")
		want.WriteString("0123456789")
	}
	p.exit(0)
	p.breakAfter = []int{5, 1, 0, 0, 8, 1, 1, 20}
	f.runs(p)
	var out, errOut bytes.Buffer
	cmd := f.ws.Command("x")
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if out.String() != want.String() || errOut.String() != strings.Repeat("e", 30) {
		t.Errorf("got %q and %q", out.String(), errOut.String())
	}
	if len(p.attaches) != 8 || cmd.State.LostOutput != 0 {
		t.Errorf("%d attaches, %d bytes lost", len(p.attaches), cmd.State.LostOutput)
	}
}

func TestLostOutput(t *testing.T) {
	f := newFake(t)
	p := newFakeProcess().write(stdout, "abc")
	p.breakAfter = []int{2}
	f.runs(p)
	process, err := f.ws.Command("x").Spawn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var got []Output
	for output, err := range process.Output(t.Context()) {
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, output)
		if len(got) == 1 {
			p.write(stdout, "defgh").write(stdout, "ij").exit(0)
			p.change(func() { p.kept[stdout] = 6 })
			f.server.CloseClientConnections()
		}
	}
	if len(got) < 2 || got[1].Lost != 3 || got[1].Offset != 6 || string(got[1].Data) != "gh" {
		t.Errorf("output: %+v", got)
	}
	state, err := process.Wait(t.Context())
	if err != nil || state.LostOutput != 3 {
		t.Errorf("Wait = %+v, %v", state, err)
	}
}

func TestLostOutputFailsACommand(t *testing.T) {
	f := newFake(t)
	p := newFakeProcess().write(stdout, "abcdef").exit(0)
	p.exited.Channels[0].FinalOffset = 10
	f.runs(p)
	_, err := f.ws.Command("x").Output(t.Context())
	if err == nil || !strings.Contains(err.Error(), "4 bytes") {
		t.Errorf("error = %v", err)
	}
}

func TestOutputSurvivesRevokedSession(t *testing.T) {
	f := newFake(t)
	p := f.runs(newFakeProcess().write(stdout, "a"))
	process, err := f.ws.Command("x").Spawn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	f.revoke()
	f.server.CloseClientConnections()
	p.write(stdout, "b").exit(0)
	var got string
	for output, err := range process.Output(t.Context()) {
		if err != nil {
			t.Fatal(err)
		}
		got += string(output.Data)
	}
	if got != "ab" {
		t.Errorf("output %q", got)
	}
}

func TestProcessEndsWithItsWorkspace(t *testing.T) {
	for name, change := range map[string]func(*fake){
		"restarted": func(f *fake) { f.generation++ },
		"stopped":   func(f *fake) { f.stopped = true },
	} {
		f := newFake(t)
		f.runs(newFakeProcess())
		process, err := f.ws.Command("x").Spawn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		f.mu.Lock()
		change(f)
		f.mu.Unlock()
		f.server.CloseClientConnections()
		if _, err := process.Wait(t.Context()); !errors.Is(err, ErrWorkspaceRestarted) {
			t.Errorf("%s: Wait = %v", name, err)
		}
		if err := process.Kill(t.Context()); err == nil {
			t.Errorf("%s: Kill reached a process of another run", name)
		}
	}
}

func TestResumeGivesUp(t *testing.T) {
	f := newFake(t)
	f.client.resumeWindow = 50 * time.Millisecond
	p := newFakeProcess()
	p.breakAfter = []int{1}
	f.runs(p)
	process, err := f.ws.Command("x").Spawn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	p.change(func() { p.breakAfter = make([]int, 10_000) })
	if _, err := process.Wait(t.Context()); !IsConnectionError(err) {
		t.Errorf("Wait = %v", err)
	}
}

func TestResumeStopsWhenSomebodyElseAttaches(t *testing.T) {
	f := newFake(t)
	p := f.runs(newFakeProcess().write(stdout, "abc"))
	first, err := f.ws.Command("x").Spawn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.ws.Attach(t.Context(), first.ID, map[Stream]int64{StreamStdout: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.Wait(t.Context()); !IsConflict(err) {
		t.Errorf("first: Wait = %v", err)
	}
	p.exit(0)
	var got string
	for output, err := range second.Output(t.Context()) {
		if err != nil {
			t.Fatal(err)
		}
		got += string(output.Data)
	}
	if got != "bc" {
		t.Errorf("second got %q", got)
	}
	if state, err := second.Wait(t.Context()); err != nil || state.Duration != 0 {
		t.Errorf("second: Wait = %+v, %v", state, err)
	}
}

func TestAttachStartsLive(t *testing.T) {
	f := newFake(t)
	p := f.add("exec-9", newFakeProcess().write(stdout, "old"))
	process, err := f.ws.Attach(t.Context(), "exec-9", nil)
	if err != nil {
		t.Fatal(err)
	}
	p.write(stdout, "new").exit(0)
	for output, err := range process.Output(t.Context()) {
		if err != nil || string(output.Data) != "new" || output.Offset != 3 || output.Lost != 0 {
			t.Errorf("output %+v, %v", output, err)
		}
	}
	if _, err := f.ws.Attach(t.Context(), "exec-404", nil); !IsNotFound(err) {
		t.Errorf("Attach = %v", err)
	}
	if _, err := f.ws.Attach(t.Context(), "exec-9", map[Stream]int64{"nonsense": 1}); err == nil {
		t.Error("Attach accepts an unknown stream")
	}
}

func TestInputIsNotRepeated(t *testing.T) {
	f := newFake(t)
	p := f.runs(newFakeProcess())
	process, err := f.ws.Command("x").Spawn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	f.afterCall = func(string) error {
		if n++; n%2 == 1 {
			return errBreak // the input arrived, the answer does not
		}
		return nil
	}
	for _, part := range []string{"one ", "two ", "three"} {
		if err := process.SendInput(t.Context(), []byte(part)); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := p.received(); got != "one two three" || f.called("SendInput") != 6 {
		t.Errorf("the process received %q in %d calls", got, f.called("SendInput"))
	}
}

// The fake refuses more than 64 KiB at once, as a workspace does.
func TestLargeInputIsSplit(t *testing.T) {
	content := string(randomBytes(300_000))
	f := newFake(t)
	p := f.runs(newFakeProcess())
	process, err := f.ws.Command("x").Spawn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	f.afterCall = func(string) error {
		if n++; n%3 == 0 {
			return errBreak
		}
		return nil
	}
	if err := process.SendInput(t.Context(), []byte(content)); err != nil {
		t.Fatal(err)
	}
	if got, _ := p.received(); got != content {
		t.Errorf("the process received %d bytes, which are not the %d that were sent", len(got), len(content))
	}

	f = newFake(t)
	p = f.runs(newFakeProcess())
	cmd := f.ws.Command("cat")
	cmd.Stdin = strings.NewReader(content)
	if err := cmd.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	for eof := false; !eof; time.Sleep(time.Millisecond) {
		_, eof = p.received()
	}
	p.exit(0)
	if err := cmd.Wait(t.Context()); err != nil {
		t.Error(err)
	}
	if got, _ := p.received(); got != content {
		t.Errorf("Stdin: the process received %d bytes, which are not the %d that were sent", len(got), len(content))
	}
}

func TestInputAfterACanceledSend(t *testing.T) {
	f := newFake(t)
	p := f.runs(newFakeProcess())
	process, err := f.ws.Command("x").Spawn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	arrived := make(chan struct{})
	f.afterCall = func(string) error {
		close(arrived)
		<-ctx.Done()
		return errBreak
	}
	go func() { <-arrived; cancel() }()
	if err := process.SendInput(ctx, []byte("one ")); !errors.Is(err, context.Canceled) {
		t.Fatalf("SendInput = %v", err)
	}
	f.mu.Lock()
	f.afterCall = nil
	f.mu.Unlock()
	if err := process.SendInput(t.Context(), []byte("two")); err != nil {
		t.Fatal(err)
	}
	if got, _ := p.received(); got != "one two" {
		t.Errorf("the process received %q", got)
	}
}

func TestInputWithoutPositionsIsNotRetried(t *testing.T) {
	f := newFake(t)
	p := newFakeProcess()
	p.writers = false
	f.runs(p)
	process, err := f.ws.Command("x").Spawn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	f.afterCall = func(string) error { return errBreak }
	if err := process.SendInput(t.Context(), []byte("x")); !IsConnectionError(err) {
		t.Errorf("SendInput = %v", err)
	}
	if got, _ := p.received(); got != "x" {
		t.Errorf("the process received %q", got)
	}
}

func TestInputEndsWithTheProcess(t *testing.T) {
	f := newFake(t)
	p := f.runs(newFakeProcess())
	process, err := f.ws.Command("x").Spawn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	f.onControl = func(string) error { <-release; return nil } // a process that never reads
	time.AfterFunc(20*time.Millisecond, func() { p.exit(0) })
	go process.Wait(context.Background())
	if err := process.SendInput(t.Context(), []byte("x")); !errors.Is(err, os.ErrProcessDone) {
		t.Errorf("SendInput = %v", err)
	}
	if err := process.Signal(t.Context(), SIGTERM); !errors.Is(err, os.ErrProcessDone) {
		t.Errorf("Signal = %v", err)
	}
}

func TestStartIsNotRepeated(t *testing.T) {
	f := newFake(t)
	f.onStart = func(*ctrlv1.StartRequest) (*fakeProcess, error) { return nil, errBreak }
	if err := f.ws.Command("x").Run(t.Context()); !IsConnectionError(err) {
		t.Errorf("Run = %v", err)
	}
	if f.started != 1 {
		t.Errorf("%d starts, want 1", f.started)
	}
	f.onStart = func(*ctrlv1.StartRequest) (*fakeProcess, error) {
		return nil, failure(connect.CodeNotFound, ctrlv1.FailureReason_FAILURE_REASON_NOT_FOUND, false)
	}
	if err := f.ws.Command("no-such-program").Run(t.Context()); !IsNotFound(err) {
		t.Errorf("Run = %v", err)
	}
}

func TestStartTimeout(t *testing.T) {
	f := newFake(t, WithTimeout(50*time.Millisecond))
	hang := make(chan struct{})
	t.Cleanup(func() { close(hang) })
	f.onStart = func(*ctrlv1.StartRequest) (*fakeProcess, error) { <-hang; return nil, errBreak }
	err := f.ws.Command("x").Start(t.Context())
	if !IsConnectionError(err) || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Start = %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if err := f.ws.Command("x").Start(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Start = %v", err)
	}
}

func TestOutputLoops(t *testing.T) {
	f := newFake(t)
	f.runs(newFakeProcess().write(stdout, "a").write(stdout, "b").write(stdout, "c").exit(0))
	process, err := f.ws.Command("x").Spawn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for output, err := range process.Output(t.Context()) {
		if err != nil || string(output.Data) != "a" {
			t.Fatalf("output %+v, %v", output, err)
		}
		for _, err := range process.Output(t.Context()) {
			if err == nil {
				t.Error("two loops can run at the same time")
			}
		}
		break
	}
	if got := process.Offsets(); got[StreamStdout] != 1 || got[StreamStderr] != 0 {
		t.Errorf("Offsets = %v", got)
	}
	var rest string
	for output := range process.Output(t.Context()) {
		rest += string(output.Data)
	}
	if rest != "bc" {
		t.Errorf("rest = %q", rest)
	}
}

func TestDetach(t *testing.T) {
	f := newFake(t)
	p := f.runs(newFakeProcess())
	process, err := f.ws.Command("x").Spawn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	process.Detach()
	if _, err := process.Wait(t.Context()); err != errDetached {
		t.Errorf("Wait = %v", err)
	}
	if err := process.Signal(t.Context(), SIGTERM); err != nil || len(p.signals) != 1 {
		t.Errorf("Signal = %v, signals %v", err, p.signals)
	}
	if err := process.Signal(t.Context(), 2); err == nil {
		t.Error("SIGINT was accepted")
	}
}

func TestRetriesOfControlCalls(t *testing.T) {
	f := newFake(t)
	p := f.runs(newFakeProcess())
	process, err := f.ws.Command("x").Spawn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	failures := 2
	f.onControl = func(name string) error {
		if failures > 0 {
			failures--
			return failure(connect.CodeUnavailable, ctrlv1.FailureReason_FAILURE_REASON_UNAVAILABLE, true)
		}
		return nil
	}
	if err := process.CloseStdin(t.Context()); err != nil || !p.eof {
		t.Errorf("CloseStdin = %v", err)
	}
	failures = 1
	if err := process.Signal(t.Context(), SIGTERM); !IsRetryable(err) {
		t.Errorf("Signal = %v", err)
	}
	if n := f.called("SendSignal"); n != 1 {
		t.Errorf("SIGTERM was sent %d times", n)
	}
	var apiErr *APIError
	failures = 1
	if errors.As(process.Signal(t.Context(), SIGTERM), &apiErr); apiErr.Status != http.StatusServiceUnavailable ||
		apiErr.Code != "unavailable" || apiErr.Reason != "FAILURE_REASON_UNAVAILABLE" || apiErr.Message != "it failed" {
		t.Errorf("error = %+v", apiErr)
	}
}
