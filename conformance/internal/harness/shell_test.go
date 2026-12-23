package harness

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"

	ctrlv1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/rpc/kibotos/ctrl/v1"
)

// loginShell starts bash, or sh in an image without it, as a client that opens
// a shell does.
var loginShell = []string{"/bin/sh", "-lc", "if command -v bash >/dev/null 2>&1; then exec bash -l; else exec sh -l; fi"}

func TestShellSyntax(t *testing.T) {
	c := start(t)
	rpc := connectTo(c.session(c.workspace(object{}).ID))
	for _, test := range []struct {
		script   string
		out, err string
		code     int32
	}{
		{"if true; then echo yes; else echo no; fi", "yes\n", "", 0},
		{"if false; then echo yes; else echo no; fi", "no\n", "", 0},
		{"if false; then echo yes; fi; echo $?", "0\n", "", 0},
		{"if false; then echo 1; elif echo two && true; then echo 2; else echo 3; fi", "two\n2\n", "", 0},
		{"if true; then if false; then echo a; else echo b; fi fi && echo c", "b\nc\n", "", 0},
		{"if true\nthen\n  echo a\n  false\nfi", "a\n", "", 1},
		{"if true; then echo a; echo b >&2; fi > f 2>/dev/null; cat f", "a\n", "", 0},
		{"echo 'a\nb' | if true; then cat; fi | wc -l", "2\n", "", 0},
		{"if true; then exit 4; fi; echo no", "", "", 4},
		{"echo if then fi; echo a 'fi'", "if then fi\na fi\n", "", 0},
		{"if true; then echo a", "", "sh: syntax error: unexpected end\n", 2},
		{"echo a; fi", "", "sh: syntax error: \"fi\" unexpected\n", 2},
		{"if true; then echo a; fi echo b", "", "sh: syntax error: \"echo\" unexpected\n", 2},
		{"echo a &&", "", "sh: syntax error: unexpected end\n", 2},
		{"echo a >", "", "sh: syntax error: unexpected end\n", 2},

		{"command -v bash; command -v echo; command -v /bin/sh", "/usr/bin/bash\necho\n/bin/sh\n", "", 0},
		{"command -v nope || echo $?; command echo hi", "1\nhi\n", "", 0},
		{"echo a >/dev/null; echo b >/dev/null 2>&1; nope 2>/dev/null; cat < /dev/null", "", "", 0},
		{"nope > f 2>&1; cat f", "sh: nope: not found\n", "", 0},

		{"exec echo a; echo b", "a\n", "", 0},
		{"exec sh -c 'exit 5'; echo b", "", "", 5},
		{"exec nope; echo b", "", "sh: nope: not found\n", 127},
		{"sh -c 'exec false'; echo $?", "1\n", "", 0},
		{"sh -c 'exec echo a > f'; cat f", "a\n", "", 0},
	} {
		got := run(t, rpc, pipe(false, "sh", "-c", test.script))
		if got.text[stdout] != test.out || got.text[stderr] != test.err || got.exited.GetExitCode() != test.code {
			t.Errorf("%q: stdout %q, stderr %q, exit code %d", test.script, got.text[stdout], got.text[stderr], got.exited.GetExitCode())
		}
	}
}

func TestLoginShellWithoutTerminal(t *testing.T) {
	c := start(t)
	rpc := connectTo(c.session(c.workspace(object{}).ID))
	if got := run(t, rpc, pipe(false, loginShell...)); got.text[stdout]+got.text[stderr] != "" || got.exited.GetExitCode() != 0 {
		t.Errorf("without stdin: %+v", got)
	}
	ctx := context10(t)
	for _, test := range []struct {
		input, out string
		code       int32
	}{
		{"echo a; cd /tmp\npwd\nif true; then echo b; fi\nfalse\n", "a\n/tmp\nb\n", 1},
		{"echo a\nexit 6\necho b\n", "a\n", 6},
	} {
		stream, err := rpc.Start(ctx, pipe(true, loginShell...))
		if err != nil {
			t.Fatal(err)
		}
		got, err := read(stream.Receive, func(got *output) bool { return got.attached != nil })
		if err != nil {
			t.Fatal(err)
		}
		id := got.attached.GetExecId()
		if _, err := rpc.SendInput(ctx, &ctrlv1.SendInputRequest{ExecId: id, Data: []byte(test.input)}); err != nil {
			t.Fatal(err)
		}
		// The shell may have ended already.
		if _, err := rpc.CloseStdin(ctx, &ctrlv1.CloseStdinRequest{ExecId: id}); err != nil && connect.CodeOf(err) != connect.CodeFailedPrecondition {
			t.Fatal(err)
		}
		end, err := read(stream.Receive, nil)
		if err != nil || end.text[stdout] != test.out || end.exited.GetExitCode() != test.code {
			t.Errorf("%q: stdout %q, %v, %v", test.input, end.text[stdout], end.exited, err)
		}
	}
}

// console is a client with a terminal.
type console struct {
	t    *testing.T
	ctx  context.Context
	rpc  services
	id   string
	read func(func(*output) bool) (*output, error)
	all  string
}

func openConsole(t *testing.T, rpc services, argv ...string) *console {
	t.Helper()
	ctx := context10(t)
	stream, err := rpc.Start(ctx, &ctrlv1.StartRequest{Argv: argv, Mode: &ctrlv1.StartRequest_Pty{Pty: &ctrlv1.ProcessPtyMode{Rows: 24, Columns: 80}}})
	if err != nil {
		t.Fatal(err)
	}
	return &console{t: t, ctx: ctx, rpc: rpc, read: func(done func(*output) bool) (*output, error) { return read(stream.Receive, done) }}
}

// until waits for output that ends in text.
func (c *console) until(text string) {
	c.t.Helper()
	got, err := c.read(func(got *output) bool {
		if got.attached != nil {
			c.id = got.attached.GetExecId()
		}
		return strings.HasSuffix(c.all+got.text[terminal], text)
	})
	if c.all += got.text[terminal]; err != nil || got.exited != nil {
		c.t.Fatalf("%v, exited %v after %q, want %q", err, got.exited, c.all, text)
	}
}

func (c *console) typed(text string) {
	c.t.Helper()
	if _, err := c.rpc.SendInput(c.ctx, &ctrlv1.SendInputRequest{ExecId: c.id, Data: []byte(text)}); err != nil {
		c.t.Fatal(err)
	}
}

func (c *console) resize(rows, columns uint32) {
	c.t.Helper()
	if _, err := c.rpc.Resize(c.ctx, &ctrlv1.ResizeRequest{ExecId: c.id, Rows: rows, Columns: columns}); err != nil {
		c.t.Fatal(err)
	}
}

// ends waits for the exit and returns what was written before it.
func (c *console) ends(code int32) string {
	c.t.Helper()
	got, err := c.read(nil)
	if err != nil || got.exited.GetExitCode() != code || got.exited.GetTerminationReason() != ctrlv1.ProcessTerminationReason_PROCESS_TERMINATION_REASON_EXITED {
		c.t.Errorf("end %v, %v, want exit code %d", got.exited, err, code)
	}
	return got.text[terminal]
}

func TestTerminal(t *testing.T) {
	c := start(t)
	rpc := connectTo(c.session(c.workspace(object{}).ID))
	for name, argv := range map[string][]string{"bash": {"bash"}, "login": loginShell} {
		t.Run(name, func(t *testing.T) {
			tty := openConsole(t, rpc, argv...)
			tty.until("$ ")
			tty.typed("echo hx\x7fi\r")
			tty.until("echo hx\b \bi\r\nhi\r\n$ ")
			tty.typed("stty size\r")
			tty.until("24 80\r\n$ ")
			tty.resize(40, 120)
			tty.typed("stty size\r")
			tty.until("40 120\r\n$ ")
			tty.typed("sleep 60\r")
			tty.until("sleep 60\r\n")
			tty.typed("\x03")
			tty.until("^C\r\n$ ")
			tty.typed("echo $?\r")
			tty.until("130\r\n$ ")
			tty.typed("half a line\x03") // Ctrl-C at the prompt
			tty.until("half a line^C\r\n$ ")
			_, err := rpc.CloseStdin(tty.ctx, &ctrlv1.CloseStdinRequest{ExecId: tty.id})
			wantFailure(t, err, "unimplemented", "FAILURE_REASON_UNSUPPORTED")
			tty.typed("exit 7\r")
			tty.ends(7)
		})
	}
}

// TestShellsInATerminal checks how shells start and end inside each other.
func TestShellsInATerminal(t *testing.T) {
	c := start(t)
	rpc := connectTo(c.session(c.workspace(object{}).ID))

	tty := openConsole(t, rpc, loginShell...)
	tty.until("$ ")
	tty.typed("false\r")
	tty.until("false\r\n$ ")
	tty.typed("\x04") // Ctrl-D
	if got := tty.ends(1); got != "exit\r\n" {
		t.Errorf("Ctrl-D: %q", got)
	}

	tty = openConsole(t, rpc, "sh")
	tty.until("$ ")
	tty.typed("bash\r")
	tty.until("bash\r\n$ ")
	tty.typed("exit 3\r")
	tty.until("exit 3\r\n$ ")
	tty.typed("echo $?\r")
	tty.until("echo $?\r\n3\r\n$ ") // the outer shell is back
	tty.typed("echo echo in | sh\r")
	tty.until("sh\r\nin\r\n$ ") // a shell that reads a pipe has no prompt
	tty.typed("exec bash\r")
	tty.until("exec bash\r\n$ ")
	tty.typed("exit 4\r")
	tty.ends(4)

	tty = openConsole(t, rpc, "sh")
	tty.until("$ ")
	tty.typed("exec sleep 60\r")
	tty.until("exec sleep 60\r\n")
	tty.typed("\x03")
	tty.ends(130) // no shell is left to go on
}

func TestSymbolicLinks(t *testing.T) {
	c := start(t)
	ctx := context10(t)
	session := c.session(c.workspace(object{}).ID)
	rpc := connectTo(session)
	shell := func(script, out, complaint string, code int32) {
		t.Helper()
		got := run(t, rpc, pipe(false, "sh", "-c", "cd /workspace; "+script))
		if got.text[stdout] != out || got.text[stderr] != complaint || got.exited.GetExitCode() != code {
			t.Fatalf("%q: stdout %q, stderr %q, exit code %d", script, got.text[stdout], got.text[stderr], got.exited.GetExitCode())
		}
	}
	file := func(status int, method, name, body string) string {
		t.Helper()
		return string(c.send(status, method, session.Endpoint+"/v1/files?path=/workspace/"+name, session.Credential, nil, strings.NewReader(body)).body)
	}
	file(200, "PUT", "dir/a", "content")
	shell("ln -s a dir/file; ln -s dir folder; ln -s nowhere dangling; ln -s loop loop; ln -s /etc/hostname dir", "", "", 0)
	shell("cat dir/file folder/file dir/hostname", "contentcontentconformance\n", "", 0)
	shell("ln -s a dir/file", "", "sh: ln: dir/file: already_exists: file exists\n", 1)
	shell("ln -s -- a; ln -x a b; ln a b", "", "sh: ln: only ln -s TARGET PATH with the options -f and -n is known\n"+
		"sh: ln: only ln -s TARGET PATH with the options -f and -n is known\nsh: ln: only ln -s TARGET PATH with the options -f and -n is known\n", 1)
	shell("ln -sf nowhere dir/hostname; cat dir/hostname", "", "cat: dir/hostname: No such file or directory\n", 1)

	// Stat describes the link itself.
	for name, target := range map[string]string{"dir/file": "a", "folder/file": "a", "folder": "dir", "dangling": "nowhere", "loop": "loop"} {
		got, err := rpc.Stat(ctx, &ctrlv1.StatRequest{Path: "/workspace/" + name})
		entry := got.GetEntry()
		if err != nil || entry.GetType() != ctrlv1.EntryType_ENTRY_TYPE_SYMLINK || entry.GetSymlinkTarget() != target || entry.GetPath() != "/workspace/"+name || entry.GetSizeBytes() != 0 {
			t.Errorf("stat %s: %v, %v", name, got, err)
		}
	}
	if got, err := rpc.Stat(ctx, &ctrlv1.StatRequest{Path: "/workspace/folder/a"}); err != nil || got.GetEntry().GetType() != ctrlv1.EntryType_ENTRY_TYPE_FILE || got.GetEntry().SymlinkTarget != nil {
		t.Errorf("a file below a link: %v, %v", got, err)
	}

	// ListDir follows a link it is asked for, and none of those it finds.
	list := func(path string) string {
		t.Helper()
		got, err := rpc.ListDir(ctx, &ctrlv1.ListDirRequest{Path: path, Depth: 5})
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, entry := range got.GetEntries() {
			name := strings.TrimPrefix(entry.GetPath(), "/workspace/")
			if entry.SymlinkTarget != nil {
				name += "@"
			}
			names = append(names, name)
		}
		return strings.Join(names, " ")
	}
	if got := list("/workspace"); got != "dangling@ dir dir/a dir/file@ dir/hostname@ folder@ loop@" {
		t.Errorf("list: %s", got)
	}
	if got := list("/workspace/folder"); got != "folder/a folder/file@ folder/hostname@" {
		t.Errorf("list of a link: %s", got)
	}

	// Reading follows links.
	if got := file(200, "GET", "folder/file", ""); got != "content" {
		t.Errorf("read %q", got)
	}
	file(404, "GET", "dangling", "")
	file(400, "GET", "folder", "")
	file(400, "GET", "loop", "")

	// The shell writes to where a link leads, an upload takes its place.
	shell("echo more >> dir/file; cat dir/a", "contentmore\n", "", 0)
	file(200, "PUT", "dir/file", "new")
	shell("cat dir/file; cat dir/a", "newcontentmore\n", "", 0)
	file(409, "PUT", "dangling&create_only=1", "x")
	_, err := rpc.MakeDir(ctx, &ctrlv1.MakeDirRequest{Path: "/workspace/dangling"})
	wantFailure(t, err, "failed_precondition", "FAILURE_REASON_CONFLICT")

	// Removing and moving a link leaves what it leads to alone.
	if _, err := rpc.Move(ctx, &ctrlv1.MoveRequest{Source: "/workspace/folder", Destination: "/workspace/moved"}); err != nil {
		t.Error(err)
	}
	for _, name := range []string{"moved", "dangling", "loop"} {
		if _, err := rpc.Remove(ctx, &ctrlv1.RemoveRequest{Path: "/workspace/" + name}); err != nil {
			t.Errorf("remove %s: %v", name, err)
		}
	}
	if got := list("/workspace"); got != "dir dir/a dir/file dir/hostname@" {
		t.Errorf("list at the end: %s", got)
	}
}

// TestDirectoryLinkTwice makes the link of a directory again, as a client does
// that uploads the same directory twice.
func TestDirectoryLinkTwice(t *testing.T) {
	c := start(t)
	rpc := connectTo(c.session(c.workspace(object{}).ID))
	link := func(code int32, arguments ...string) {
		t.Helper()
		request := pipe(false, append([]string{"ln"}, arguments...)...)
		request.WorkingDirectory = "/workspace"
		if got := run(t, rpc, request); got.exited.GetExitCode() != code {
			t.Errorf("ln %v: %+v", arguments, got)
		}
	}
	list := func(want string) {
		t.Helper()
		got, err := rpc.ListDir(context10(t), &ctrlv1.ListDirRequest{Path: "/workspace", Depth: 5})
		if err != nil {
			t.Fatal(err)
		}
		var entries []string
		for _, entry := range got.GetEntries() {
			text := strings.TrimPrefix(entry.GetPath(), "/workspace/")
			if entry.SymlinkTarget != nil {
				text += "=" + entry.GetSymlinkTarget()
			}
			entries = append(entries, text)
		}
		if got := strings.Join(entries, " "); got != want {
			t.Errorf("entries %q, want %q", got, want)
		}
	}
	for _, name := range []string{"one", "two"} {
		if _, err := rpc.MakeDir(context10(t), &ctrlv1.MakeDirRequest{Path: "/workspace/" + name}); err != nil {
			t.Fatal(err)
		}
	}
	link(0, "-sfn", "--", "one", "/workspace/current")
	list("current=one one two")
	link(0, "-sfn", "--", "one", "/workspace/current")
	list("current=one one two")
	link(0, "-s", "-f", "-n", "two", "current")
	list("current=two one two")
	link(1, "-sn", "one", "current") // without -f nothing is replaced
	list("current=two one two")
	link(0, "-sf", "../one", "current") // without -n the link is followed
	list("current=two one two two/one=../one")
	link(0, "-nfs", "../two", "one") // a real directory gets the link inside
	list("current=two one one/two=../two two two/one=../one")
}
