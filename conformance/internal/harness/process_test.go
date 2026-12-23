package harness

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"connectrpc.com/connect/v2/connectproto"

	ctrlv1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/rpc/kibotos/ctrl/v1"
)

func failureDetail(err error) *ctrlv1.ErrorDetail {
	var failure *connect.Error
	if errors.As(err, &failure) {
		for _, detail := range failure.Details() {
			if message, err := connectproto.UnmarshalErrorDetail(detail); err == nil {
				if detail, ok := message.(*ctrlv1.ErrorDetail); ok {
					return detail
				}
			}
		}
	}
	return nil
}

func wantFailure(t *testing.T, err error, code, reason string) {
	t.Helper()
	if connect.CodeOf(err).String() != code || failureDetail(err).GetReason().String() != reason {
		t.Errorf("got %v with detail %v, want %s and %s", err, failureDetail(err), code, reason)
	}
}

// output is what a stream of a process delivered.
type output struct {
	attached *ctrlv1.ProcessAttachedEvent
	text     map[ctrlv1.OutputStream]string
	exited   *ctrlv1.ProcessExitedEvent
	unknown  int
}

type processEvent interface {
	GetAttached() *ctrlv1.ProcessAttachedEvent
	GetOutput() *ctrlv1.ProcessOutputEvent
	GetExited() *ctrlv1.ProcessExitedEvent
	GetHeartbeat() *ctrlv1.ProcessHeartbeatEvent
}

// read collects events until done holds, the process exits or the stream ends.
func read[E processEvent](receive func() (E, error), done func(*output) bool) (*output, error) {
	got := &output{text: map[ctrlv1.OutputStream]string{}}
	for {
		event, err := receive()
		if err != nil {
			return got, err
		}
		switch {
		case event.GetAttached() != nil:
			got.attached = event.GetAttached()
		case event.GetOutput() != nil:
			got.text[event.GetOutput().GetChannel()] += string(event.GetOutput().GetData())
		case event.GetExited() != nil:
			got.exited = event.GetExited()
			return got, nil
		case event.GetHeartbeat() == nil:
			got.unknown++
		}
		if done != nil && done(got) {
			return got, nil
		}
	}
}

const (
	stdout   = ctrlv1.OutputStream_OUTPUT_STREAM_STDOUT
	stderr   = ctrlv1.OutputStream_OUTPUT_STREAM_STDERR
	terminal = ctrlv1.OutputStream_OUTPUT_STREAM_PTY
)

func pipe(stdin bool, argv ...string) *ctrlv1.StartRequest {
	return &ctrlv1.StartRequest{Argv: argv, Mode: &ctrlv1.StartRequest_Pipe{Pipe: &ctrlv1.ProcessPipeMode{Stdin: stdin}}}
}

func run(t *testing.T, rpc services, request *ctrlv1.StartRequest) *output {
	t.Helper()
	stream, err := rpc.Start(context10(t), request)
	if err != nil {
		t.Fatal(err)
	}
	got, err := read(stream.Receive, nil)
	if err != nil {
		t.Fatalf("%v: %v", request.GetArgv(), err)
	}
	return got
}

func TestCommands(t *testing.T) {
	c := start(t)
	session := c.session(c.workspace(object{}).ID)
	for name, rpc := range map[string]services{"json": connectTo(session, connecthttp.WithProtoJSON()), "binary": connectTo(session)} {
		t.Run(name, func(t *testing.T) {
			for _, test := range []struct {
				argv     []string
				out, err string
				code     int32
			}{
				{[]string{"echo", "a", "b  c"}, "a b  c\n", "", 0},
				{[]string{"printf", `%s-%s\n`, "a", "b"}, "a-b\n", "", 0},
				{[]string{"false"}, "", "", 1},
				{[]string{"pwd"}, "/home/user\n", "", 0},
				{[]string{"id", "-un"}, "user\n", "", 0},
				{[]string{"sh", "-c", "echo out; echo err >&2; exit 3"}, "out\n", "err\n", 3},
				{[]string{"bash", "-c", `X="a b"; echo "$X" '$X' ${X}; false || echo $?`}, "a b $X a b\n1\n", "", 0},
				{[]string{"sh", "-c", "echo one > f; echo two >> f; cat f | wc -l; cat < f; nope"}, "2\none\ntwo\n", "sh: nope: not found\n", 127},
				{[]string{"seq", "3"}, "1\n2\n3\n", "", 0},
				{[]string{"sh", "-c", "cat /etc/hostname 2>&1 && true"}, "conformance\n", "", 0},
				{[]string{"sh", "-c", "head -c 100000 /dev/zero | wc -c"}, "100000\n", "", 0},
			} {
				got := run(t, rpc, pipe(false, test.argv...))
				if got.text[stdout] != test.out || got.text[stderr] != test.err || got.exited.GetExitCode() != test.code {
					t.Errorf("%q: stdout %q, stderr %q, exit code %d", test.argv, got.text[stdout], got.text[stderr], got.exited.GetExitCode())
				}
			}
			request := pipe(false, "sh", "-c", "echo $NAME; pwd; id -u")
			request.Environment, request.WorkingDirectory, request.User = map[string]string{"NAME": "value"}, "/tmp", "root"
			if got := run(t, rpc, request); got.text[stdout] != "value\n/tmp\n0\n" {
				t.Errorf("stdout %q", got.text[stdout])
			}
			_, err := startError(t, rpc, pipe(false, "nope"))
			wantFailure(t, err, "not_found", "FAILURE_REASON_NOT_FOUND")
			if failureDetail(err).GetStage() != ctrlv1.FailureStage_FAILURE_STAGE_STARTING_PROCESS {
				t.Errorf("stage %v", failureDetail(err).GetStage())
			}
		})
	}
}

func startError(t *testing.T, rpc services, request *ctrlv1.StartRequest) (*output, error) {
	t.Helper()
	stream, err := rpc.Start(context10(t), request)
	if err != nil {
		return nil, err
	}
	return read(stream.Receive, nil)
}

func TestHowProcessesEnd(t *testing.T) {
	c := start(t)
	rpc := connectTo(c.session(c.workspace(object{}).ID))
	ctx := context10(t)
	request := pipe(false, "sleep", "60")
	request.TimeoutMillis = 50
	if got := run(t, rpc, request).exited; got.GetTerminationReason() != ctrlv1.ProcessTerminationReason_PROCESS_TERMINATION_REASON_TIMED_OUT || got.GetSignal() != 9 {
		t.Errorf("timeout: %v", got)
	}
	for script, signals := range map[string][]ctrlv1.ProcessSignal{
		"sleep 60":                           {ctrlv1.ProcessSignal_PROCESS_SIGNAL_SIGTERM},
		"trap '' TERM; echo ready; sleep 60": {ctrlv1.ProcessSignal_PROCESS_SIGNAL_SIGTERM, ctrlv1.ProcessSignal_PROCESS_SIGNAL_SIGKILL},
	} {
		stream, err := rpc.Start(ctx, pipe(false, "sh", "-c", script))
		if err != nil {
			t.Fatal(err)
		}
		got, err := read(stream.Receive, func(got *output) bool { return !strings.Contains(script, "ready") || got.text[stdout] != "" })
		if err != nil {
			t.Fatal(err)
		}
		for i, signal := range signals {
			if i > 0 {
				time.Sleep(20 * time.Millisecond) // the first signal must have no effect
			}
			if _, err := rpc.SendSignal(ctx, &ctrlv1.SendSignalRequest{ExecId: got.attached.GetExecId(), Signal: signal}); err != nil {
				t.Fatal(err)
			}
		}
		end, err := read(stream.Receive, nil)
		want := map[int]int32{1: 15, 2: 9}[len(signals)]
		if err != nil || end.exited.GetSignal() != want || end.exited.GetExitCode() != -1 || end.exited.GetTerminationReason() != ctrlv1.ProcessTerminationReason_PROCESS_TERMINATION_REASON_SIGNALED {
			t.Errorf("%s: %v, %v", script, end.exited, err)
		}
		_, err = rpc.SendSignal(ctx, &ctrlv1.SendSignalRequest{ExecId: got.attached.GetExecId(), Signal: signals[0]})
		wantFailure(t, err, "failed_precondition", "FAILURE_REASON_CONFLICT")
	}
	// Stopping the workspace ends the stream, not with an exit.
	stream, err := rpc.Start(ctx, pipe(false, "sleep", "60"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := read(stream.Receive, func(got *output) bool { return got.attached != nil }); err != nil {
		t.Fatal(err)
	}
	c.steer("POST", "/sessions/revoke", nil)
	_, err = read(stream.Receive, nil)
	wantFailure(t, err, "permission_denied", "FAILURE_REASON_SESSION_REVOKED")
}

func TestInputOffsets(t *testing.T) {
	c := start(t)
	rpc := connectTo(c.session(c.workspace(object{}).ID))
	ctx := context10(t)
	stream, err := rpc.Start(ctx, pipe(true, "cat"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := read(stream.Receive, func(got *output) bool { return got.attached != nil })
	if err != nil {
		t.Fatal(err)
	}
	id := got.attached.GetExecId()
	at := func(offset uint64) *uint64 { return &offset }
	send := func(request *ctrlv1.SendInputRequest) *ctrlv1.SendInputResponse {
		t.Helper()
		request.ExecId = id
		response, err := rpc.SendInput(ctx, request)
		if err != nil {
			t.Fatal(err)
		}
		return response
	}
	send(&ctrlv1.SendInputRequest{Data: []byte("abc"), InputOffset: at(0)})
	if again := send(&ctrlv1.SendInputRequest{Data: []byte("abcd"), InputOffset: at(0)}); again.GetAcceptedBytes() != 4 || again.GetInputOffset() != 4 {
		t.Errorf("resent input: %v", again)
	}
	_, err = rpc.SendInput(ctx, &ctrlv1.SendInputRequest{ExecId: id, Data: []byte("x"), InputOffset: at(9)})
	wantFailure(t, err, "failed_precondition", "FAILURE_REASON_CONFLICT")
	if failureDetail(err).GetInputOffset() != 4 {
		t.Errorf("detail %v", failureDetail(err))
	}
	for _, writer := range []string{"00000000000000aa", "00000000000000bb"} {
		for range 2 { // the second one is a retry
			response := send(&ctrlv1.SendInputRequest{Data: []byte(writer[14:]), Writer: &ctrlv1.InputWriter{Id: writer}})
			if response.GetWriterOffset() != 2 {
				t.Errorf("writer %s: %v", writer, response)
			}
		}
	}
	_, err = rpc.SendInput(ctx, &ctrlv1.SendInputRequest{ExecId: id, InputOffset: at(0), Writer: &ctrlv1.InputWriter{Id: "00000000000000aa"}})
	wantFailure(t, err, "invalid_argument", "FAILURE_REASON_INVALID_REQUEST")
	if _, err := rpc.CloseStdin(ctx, &ctrlv1.CloseStdinRequest{ExecId: id}); err != nil {
		t.Fatal(err)
	}
	end, err := read(stream.Receive, nil)
	if err != nil || end.text[stdout] != "abcdaabb" {
		t.Errorf("cat wrote %q, %v", end.text[stdout], err)
	}
}

func TestAttachResumes(t *testing.T) {
	c := start(t)
	c.steer("PATCH", "/settings", object{"heartbeat_ms": 20})
	rpc := connectTo(c.session(c.workspace(object{}).ID))
	ctx := context10(t)
	// The connection breaks after three messages; the process goes on.
	c.steer("POST", "/faults", object{"operation": "ProcessService/Start", "break_after_messages": 3})
	stream, err := rpc.Start(ctx, pipe(false, "sh", "-c", "seq 100; sleep 0.1; seq 101 200"))
	if err != nil {
		t.Fatal(err)
	}
	before, err := read(stream.Receive, nil)
	if err == nil || before.attached == nil {
		t.Fatalf("the stream was not broken: %+v, %v", before, err)
	}
	id := before.attached.GetExecId()
	offset := uint64(len(before.text[stdout]))
	resume := func(offset uint64) *ctrlv1.AttachRequest {
		return &ctrlv1.AttachRequest{ExecId: id, ResumeFrom: []*ctrlv1.ProcessChannelOffset{{Channel: stdout, Offset: offset}}}
	}
	attached, err := rpc.Attach(ctx, resume(offset))
	if err != nil {
		t.Fatal(err)
	}
	after, err := read(attached.Receive, nil)
	if err != nil {
		t.Fatal(err)
	}
	var want strings.Builder
	for i := 1; i <= 200; i++ {
		want.WriteString(strconv.Itoa(i) + "\n")
	}
	if got := before.text[stdout] + after.text[stdout]; got != want.String() {
		t.Errorf("the parts give %d bytes, want %d", len(got), want.Len())
	}
	if start := after.attached.GetChannels()[0].GetStart(); start != offset {
		t.Errorf("start %d, want %d", start, offset)
	}
	if final := after.exited.GetChannels()[0].GetFinalOffset(); final != uint64(want.Len()) {
		t.Errorf("final_offset %d", final)
	}

	// Only the end of the output is kept, which shows as a gap.
	c.steer("PATCH", "/settings", object{"replay_bytes": 100})
	stream, err = rpc.Start(ctx, pipe(false, "head", "-c", "100000", "/dev/zero"))
	if err != nil {
		t.Fatal(err)
	}
	first, err := read(stream.Receive, nil)
	if err != nil {
		t.Fatal(err)
	}
	id = first.attached.GetExecId()
	attached, err = rpc.Attach(ctx, resume(0))
	if err != nil {
		t.Fatal(err)
	}
	late, err := read(attached.Receive, nil)
	if err != nil || late.attached.GetChannels()[0].GetStart() != 99900 || len(late.text[stdout]) != 100 {
		t.Errorf("late attach: %v, %d bytes, %v", late.attached, len(late.text[stdout]), err)
	}
	attached, err = rpc.Attach(ctx, resume(100001))
	if err == nil {
		_, err = read(attached.Receive, nil)
	}
	wantFailure(t, err, "invalid_argument", "FAILURE_REASON_INVALID_REQUEST")
}

func TestAttachTakesOver(t *testing.T) {
	c := start(t)
	rpc := connectTo(c.session(c.workspace(object{}).ID))
	ctx := context10(t)
	stream, err := rpc.Start(ctx, pipe(true, "cat"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := read(stream.Receive, func(got *output) bool { return got.attached != nil })
	if err != nil {
		t.Fatal(err)
	}
	attached, err := rpc.Attach(ctx, &ctrlv1.AttachRequest{ExecId: got.attached.GetExecId()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := read(attached.Receive, func(got *output) bool { return got.attached != nil }); err != nil {
		t.Fatal(err)
	}
	_, err = read(stream.Receive, nil)
	wantFailure(t, err, "aborted", "FAILURE_REASON_CONFLICT")
	found, err := rpc.Lookup(ctx, &ctrlv1.LookupRequest{Pid: got.attached.GetPid()})
	if err != nil || found.GetExecId() != got.attached.GetExecId() {
		t.Errorf("lookup %v, %v", found, err)
	}
}

func TestTerminal(t *testing.T) {
	c := start(t)
	rpc := connectTo(c.session(c.workspace(object{}).ID))
	ctx := context10(t)
	stream, err := rpc.Start(ctx, &ctrlv1.StartRequest{Argv: []string{"bash"}, Mode: &ctrlv1.StartRequest_Pty{Pty: &ctrlv1.ProcessPtyMode{Rows: 24, Columns: 80}}})
	if err != nil {
		t.Fatal(err)
	}
	all, id := "", ""
	until := func(text string) {
		t.Helper()
		got, err := read(stream.Receive, func(got *output) bool {
			if got.attached != nil {
				id = got.attached.GetExecId()
			}
			return strings.HasSuffix(all+got.text[terminal], text)
		})
		if all += got.text[terminal]; err != nil {
			t.Fatalf("%v after %q", err, all)
		}
	}
	typed := func(text string) {
		t.Helper()
		if _, err := rpc.SendInput(ctx, &ctrlv1.SendInputRequest{ExecId: id, Data: []byte(text)}); err != nil {
			t.Fatal(err)
		}
	}
	until("$ ")
	typed("echo hx\x7fi\r")
	until("echo hx\b \bi\r\nhi\r\n$ ")
	if _, err := rpc.Resize(ctx, &ctrlv1.ResizeRequest{ExecId: id, Rows: 40, Columns: 120}); err != nil {
		t.Fatal(err)
	}
	typed("stty size\r")
	until("40 120\r\n$ ")
	typed("sleep 60\r")
	until("sleep 60\r\n")
	typed("\x03")
	until("^C\r\n$ ")
	typed("echo $?\r")
	until("130\r\n$ ")
	_, err = rpc.CloseStdin(ctx, &ctrlv1.CloseStdinRequest{ExecId: id})
	wantFailure(t, err, "unimplemented", "FAILURE_REASON_UNSUPPORTED")
	typed("exit 7\r")
	end, err := read(stream.Receive, nil)
	if err != nil || end.exited.GetExitCode() != 7 {
		t.Errorf("end %v, %v", end.exited, err)
	}
}

func TestStrictRPC(t *testing.T) {
	c := start(t)
	session := c.session(c.workspace(object{}).ID)
	url := session.Endpoint + "/kibotos.ctrl.v1.FilesystemService/Stat"
	header := http.Header{"Content-Type": {"application/json"}, "Connect-Protocol-Version": {"1"}}
	c.send(http.StatusBadRequest, "POST", url, session.Credential, header, strings.NewReader(`{"path":"/tmp","usr":"root"}`))
	if c.violations("usr") != 1 {
		t.Errorf("violations %+v", c.report().Violations)
	}
	c.send(http.StatusOK, "POST", url, session.Credential, header, strings.NewReader(`{"path":"/tmp"}`))
	c.steer("POST", "/faults", object{"operation": "FilesystemService/Stat", "code": "unavailable", "retryable": true})
	_, err := connectTo(session).Stat(context10(t), &ctrlv1.StatRequest{Path: "/tmp"})
	wantFailure(t, err, "unavailable", "FAILURE_REASON_UNAVAILABLE")
	c.steer("POST", "/faults", object{"operation": "FilesystemService/Stat", "status": 502, "raw_body": "<html></html>"})
	c.send(http.StatusBadGateway, "POST", url, session.Credential, header, strings.NewReader(`{"path":"/tmp"}`))
}

func TestFutureRPC(t *testing.T) {
	c := start(t)
	c.steer("PATCH", "/settings", object{"future": true})
	session := c.session(c.workspace(object{}).ID)
	rpc := connectTo(session)
	if got := run(t, rpc, pipe(false, "echo", "hi")); got.unknown != 1 || got.text[stdout] != "hi\n" {
		t.Errorf("binary: %+v", got)
	}
	request := pipe(false, "sleep", "60")
	request.TimeoutMillis = 10
	run(t, rpc, request)
	header := http.Header{"Content-Type": {"application/json"}}
	got := c.send(http.StatusOK, "POST", session.Endpoint+"/kibotos.ctrl.v1.FilesystemService/Stat", session.Credential, header, strings.NewReader(`{"path":"/dev/null"}`))
	var answer struct{ Entry object }
	if err := json.Unmarshal(got.body, &answer); err != nil || answer.Entry["type"] != "VALUE_FROM_THE_FUTURE" || answer.Entry["fieldFromTheFuture"] == nil {
		t.Errorf("json: %s", got.body)
	}
}

func TestDesktop(t *testing.T) {
	c := start(t)
	w := c.workspace(object{})
	rpc := connectTo(c.session(w.ID))
	ctx := context10(t)
	move := &ctrlv1.DesktopAction{Action: &ctrlv1.DesktopAction_MovePointer{MovePointer: &ctrlv1.MovePointer{Position: &ctrlv1.ScreenPosition{X: 10, Y: 20}}}}
	text := &ctrlv1.DesktopAction{Action: &ctrlv1.DesktopAction_TypeText{TypeText: &ctrlv1.TypeText{Text: "héllo"}}}
	got, err := rpc.PerformActions(ctx, &ctrlv1.PerformActionsRequest{Actions: []*ctrlv1.DesktopAction{move, text}})
	if err != nil || got.GetPointer().GetX() != 10 || got.GetPointer().GetY() != 20 {
		t.Errorf("pointer %v, %v", got, err)
	}
	// Nothing is performed when one of the actions is not valid.
	bad := &ctrlv1.DesktopAction{Action: &ctrlv1.DesktopAction_PressKeys{PressKeys: &ctrlv1.PressKeys{Keys: []string{"Control"}}}}
	_, err = rpc.PerformActions(ctx, &ctrlv1.PerformActionsRequest{Actions: []*ctrlv1.DesktopAction{move, bad}})
	wantFailure(t, err, "invalid_argument", "FAILURE_REASON_INVALID_REQUEST")
	var actions []struct{ Action object }
	if err := json.Unmarshal(c.steer("GET", "/workspaces/"+w.ID+"/desktop/actions", nil), &actions); err != nil || len(actions) != 2 || actions[1].Action["typeText"] == nil {
		t.Errorf("actions %v, %v", actions, err)
	}
	shot, err := rpc.Screenshot(ctx, &ctrlv1.ScreenshotRequest{})
	if err != nil || !strings.HasPrefix(string(shot.GetImage()), "\x89PNG") {
		t.Errorf("screenshot %v", err)
	}
}
