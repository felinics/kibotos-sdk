//go:build e2e

package e2e

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestExec(t *testing.T) {
	t.Parallel()
	ws := shared(t)

	r := call{args: []string{"exec", ws, "--", "sh", "-c", "echo out; echo err >&2; exit 7"}}.try(t)
	check(t, r == result{7, "out\n", "err\n"}, "result %+v", r)
	got := asJSON(t, "exec", ws, "--env", "NAME=a b", "--workdir", "/tmp", "--", "sh", "-c", `echo "$NAME"; pwd`)
	check(t, got["exit_code"] == 0.0 && got["stdout"] == "a b\n/tmp\n" && got["stderr"] == "" && got["termination_reason"] == "exited", "result %v", got)
	check(t, kibo(t, "exec", ws, "--user", "root", "--", "whoami") == "root\n", "--user has no effect")

	// Bytes pass unchanged in both directions.
	data := bytes.Repeat([]byte("\x00\xff\r\nkibo"), 100_000)
	out := call{args: []string{"exec", ws, "--stdin", "-", "--", "cat"}, stdin: bytes.NewReader(data)}.ok(t)
	check(t, out == string(data), "cat returned %d of %d bytes", len(out), len(data))
	check(t, kibo(t, "exec", ws, "--stdin", "text", "--", "cat") == "text", "--stdin does not reach the command")

	// The statuses of a shell: 128 plus the signal, 124 after the time limit.
	r = call{args: []string{"exec", ws, "--", "sh", "-c", "kill -TERM $$"}}.try(t)
	check(t, r.code == 143, "status %d after SIGTERM", r.code)
	begin := time.Now()
	r = call{args: []string{"exec", ws, "--timeout", "1", "--", "sleep", "60"}}.try(t)
	check(t, r.code == 124 && time.Since(begin) < 30*time.Second, "status %d after the time limit, %v", r.code, time.Since(begin))
	r = call{args: []string{"exec", ws, "--", "no-such-command"}}.try(t)
	check(t, r.code != 0, "a missing command succeeds")

	fails(t, 1, "workspace_not_found", "exec", "wks_00000000000000000000000000", "--", "true")
	fails(t, 2, "invalid_usage", "exec", ws)
}

func TestExecStream(t *testing.T) {
	t.Parallel()
	ws := shared(t)
	c := call{args: []string{"exec", ws, "--json", "--stream", "--", "sh", "-c", "echo one; sleep 1; echo two >&2; exit 3"}}
	cmd, cancel := c.command()
	defer cancel()
	stdout, err := cmd.StdoutPipe()
	need(t, err)
	need(t, cmd.Start())
	var types []string
	var arrived []time.Time
	for lines := bufio.NewScanner(stdout); lines.Scan(); {
		var event struct {
			Type string `json:"type"`
		}
		need(t, json.Unmarshal(lines.Bytes(), &event))
		types, arrived = append(types, event.Type), append(arrived, time.Now())
	}
	_ = cmd.Wait()
	check(t, slices.Equal(types, []string{"started", "stdout", "stderr", "exited"}), "events %v", types)
	check(t, len(arrived) == 4 && arrived[2].Sub(arrived[1]) > 500*time.Millisecond, "the output did not arrive while the command ran")
	check(t, cmd.ProcessState.ExitCode() == 3, "status %d", cmd.ProcessState.ExitCode())
}

// TestExecInterrupted ends kibo, which must not leave its command running.
func TestExecInterrupted(t *testing.T) {
	t.Parallel()
	ws := shared(t)
	dir := directory(t, ws)
	c := call{args: []string{"exec", ws, "--", "sh", "-c", "echo ready; sleep 4; echo late > " + dir + "/late"}}
	cmd, cancel := c.command()
	defer cancel()
	stdout, err := cmd.StdoutPipe()
	need(t, err)
	need(t, cmd.Start())
	line, err := bufio.NewReader(stdout).ReadString('\n')
	check(t, line == "ready\n" && err == nil, "%q, %v", line, err)
	begin := time.Now()
	need(t, cmd.Process.Signal(os.Interrupt))
	_ = cmd.Wait()
	check(t, cmd.ProcessState.ExitCode() == 1 && time.Since(begin) < 10*time.Second, "%v after %v", cmd.ProcessState, time.Since(begin))
	time.Sleep(6 * time.Second)
	check(t, call{args: []string{"files", "stat", ws, dir + "/late"}}.try(t).code == 1, "the command went on")
}

func TestExecTerminal(t *testing.T) {
	t.Parallel()
	ws := shared(t)

	// The terminal has the size of the local one, also after a change.
	term := onTerminal(t, "exec", ws, "-it", "--", "sh")
	term.send("stty size\r")
	term.expect("24 80")
	term.resize(40, 120)
	eventually(t, "the new size", func() bool {
		before := len(term.text())
		term.send("stty size\r")
		time.Sleep(200 * time.Millisecond)
		return strings.Contains(term.text()[before:], "40 120")
	})
	term.send("echo typed-$((1+1)) || echo typed-2\r")
	term.expect("typed-2")
	term.send("exit 5\r")
	term.exits(5)

	// Ctrl-C is for the command, not for kibo.
	term = onTerminal(t, "exec", ws, "-it", "--", "sh", "-c", "echo ready; sleep 300")
	term.expect("ready")
	term.send("\x03")
	term.exits(130)

	r := call{args: []string{"exec", ws, "-it", "--", "sh"}}.try(t)
	check(t, r.code == 2, "exec -it without a terminal: status %d", r.code)
}

func TestShell(t *testing.T) {
	t.Parallel()
	term := onTerminal(t, "shell", shared(t), "--env", "GREETING=hello", "--workdir", "/tmp")
	term.send("echo $GREETING-from; pwd\r")
	term.expect("hello-from", "/tmp")
	term.send("exit\r")
	term.exits(0)
	fails(t, 2, "invalid_usage", "shell", shared(t))
}

// directory returns an own directory in the shared workspace.
func directory(t *testing.T, ws string) string {
	t.Helper()
	dir := "/tmp/" + run + "-" + randomHex(4)
	kibo(t, "files", "mkdir", ws, dir)
	cleanup(t, "files", "rm", ws, dir)
	return dir
}

func TestFiles(t *testing.T) {
	t.Parallel()
	ws := shared(t)
	dir := directory(t, ws)
	local := t.TempDir()
	content := "first\nsecond\x00\xff"
	write(t, local+"/a.txt", content)

	put := asJSON(t, "files", "put", ws, local+"/a.txt", dir+"/a.txt", "--mode", "0640")
	check(t, put["path"] == dir+"/a.txt" && put["size_bytes"] == float64(len(content)) && len(fmt.Sprint(put["sha256"])) == 64, "put %v", put)
	fails(t, 1, "already_exists", "files", "put", ws, local+"/a.txt", dir+"/a.txt", "--create-only")
	stat := asJSON(t, "files", "stat", ws, dir+"/a.txt")
	check(t, stat["type"] == "file" && stat["mode"] == "0640" && stat["size_bytes"] == float64(len(content)), "stat %v", stat)
	check(t, kibo(t, "files", "get", ws, dir+"/a.txt") == content, "the content is different")
	check(t, kibo(t, "files", "get", ws, dir+"/a.txt", "-", "--range", "bytes=0-4") == "first", "the range is different")
	got := asJSON(t, "files", "get", ws, dir+"/a.txt", local+"/b.txt", "--range", "bytes=6-11")
	data, err := os.ReadFile(local + "/b.txt")
	check(t, err == nil && string(data) == "second" && got["content_range"] == fmt.Sprintf("bytes 6-11/%d", len(content)), "got %v, %q, %v", got, data, err)

	kibo(t, "files", "mkdir", ws, dir+"/deep/er")
	moved := asJSON(t, "files", "mv", ws, dir+"/a.txt", dir+"/deep/er/c.txt")
	check(t, moved["path"] == dir+"/deep/er/c.txt", "moved %v", moved)
	var paths []string
	for _, entry := range asJSON(t, "files", "ls", ws, dir, "--depth", "3").list("entries") {
		paths = append(paths, strings.TrimPrefix(fmt.Sprint(entry["path"]), dir))
	}
	slices.Sort(paths)
	check(t, slices.Equal(paths, []string{"/deep", "/deep/er", "/deep/er/c.txt"}), "paths %v", paths)

	removed := asJSON(t, "files", "rm", ws, dir+"/deep", "--yes")
	check(t, removed["deleted"] == true, "removed %v", removed)
	failure := fails(t, 1, "not_found", "files", "get", ws, dir+"/deep/er/c.txt", local+"/c.txt")
	check(t, strings.Contains(fmt.Sprint(failure["message"]), dir+"/deep"), "message %v", failure["message"])
}

func TestCopy(t *testing.T) {
	t.Parallel()
	ws := shared(t)
	dir := directory(t, ws)
	local := t.TempDir()
	write(t, local+"/src/one.txt", "one")
	write(t, local+"/src/sub/two.txt", "two")
	write(t, local+"/src/sub/empty", "")
	need(t, os.Mkdir(local+"/src/none", 0o755))
	need(t, os.Chmod(local+"/src/one.txt", 0o755))

	up := asJSON(t, "cp", local+"/src", ws+":"+dir+"/src")
	check(t, up["files"] == 3.0 && up["size_bytes"] == 6.0, "uploaded %v", up)
	down := asJSON(t, "cp", ws+":"+dir+"/src", local+"/back")
	check(t, down["files"] == 3.0, "downloaded %v", down)
	for path, want := range map[string]string{"one.txt": "one", "sub/two.txt": "two", "sub/empty": ""} {
		data, err := os.ReadFile(local + "/back/" + path)
		check(t, err == nil && string(data) == want, "%s: %q, %v", path, data, err)
	}
	if info, err := os.Stat(local + "/back/none"); err != nil || !info.IsDir() {
		t.Errorf("the empty directory is missing: %v", err)
	}
	if info, err := os.Stat(local + "/back/one.txt"); err != nil || info.Mode().Perm()&0o100 == 0 {
		t.Errorf("one.txt lost its permission to run: %v", err)
	}

	// Large enough for several requests.
	large := bytes.Repeat([]byte("0123456789abcdef"), 300_000)
	call{args: []string{"cp", "-", ws + ":" + dir + "/large"}, stdin: bytes.NewReader(large)}.ok(t)
	check(t, kibo(t, "cp", ws+":"+dir+"/large", "-") == string(large), "the large file changed")
	kibo(t, "cp", local+"/src/one.txt", ws+":"+dir+"/")
	check(t, kibo(t, "files", "get", ws, dir+"/one.txt") == "one", "a file copied to a directory is not in it")

	// Symbolic links stay links in a directory, and lead to the file on their own.
	need(t, os.Symlink("one.txt", local+"/src/link"))
	kibo(t, "cp", local+"/src", ws+":"+dir+"/links")
	check(t, kibo(t, "cp", ws+":"+dir+"/links/link", "-") == "one", "the link does not lead to the file")
	kibo(t, "cp", ws+":"+dir+"/links", local+"/links")
	target, err := os.Readlink(local + "/links/link")
	check(t, err == nil && target == "one.txt", "the link leads to %q, %v", target, err)
	fails(t, 2, "invalid_usage", "cp", local+"/src/one.txt", local+"/x")
	fails(t, 1, "not_found", "cp", ws+":"+dir+"/missing", local+"/x")
}

// echoSocket is in the only directory with sockets that Kibotos connects to.
const echoSocket = "/run/kibotos/services/echo.sock"

// echo makes sure that something in the shared workspace answers with what it
// gets, on TCP port 7 and on a Unix socket. The conformance server has that;
// elsewhere a small program does it. Whether root may create a socket in that
// directory is up to the deployment.
const echo = `
import os, socketserver, threading
path = "` + echoSocket + `"
class Echo(socketserver.BaseRequestHandler):
    def handle(self):
        while data := self.request.recv(65536):
            self.request.sendall(data)
class TCP(socketserver.ThreadingTCPServer):
    allow_reuse_address = True
threading.Thread(target=TCP(("127.0.0.1", 7), Echo).serve_forever).start()
try:
    os.makedirs(os.path.dirname(path), exist_ok=True)
    os.umask(0o177)
    threading.Thread(target=socketserver.ThreadingUnixStreamServer(path, Echo).serve_forever).start()
    print("ready", flush=True)
except OSError as e:
    print("only TCP:", e, flush=True)
`

func withEcho(t *testing.T) (ws string, unix bool) {
	t.Helper()
	if controlURL != "" {
		return shared(t), true
	}
	ws = newWorkspace(t)
	c := call{args: []string{"exec", ws, "--user", "root", "--stdin", echo, "--", "python3", "-"}}
	cmd, cancel := c.command()
	stdout, err := cmd.StdoutPipe()
	need(t, err)
	need(t, cmd.Start())
	t.Cleanup(func() { cancel(); _ = cmd.Wait() })
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if reason, ok := strings.CutPrefix(line, "only TCP: "); ok {
		note(t, "kibo tunnel --unix-path: root cannot create a socket in the directory of the platform: %s", strings.TrimSpace(reason))
		return ws, false
	}
	if line != "ready\n" {
		t.Fatalf("the echo service does not start: %q, %v", line, err)
	}
	return ws, true
}

// startTunnel starts kibo tunnel and returns the address it listens on. end
// interrupts it and returns what it wrote to stderr.
func startTunnel(t *testing.T, ws string, target ...string) (address string, end func() string) {
	t.Helper()
	c := call{args: append(append([]string{"tunnel", ws}, target...), "--listen", "127.0.0.1:0")}
	cmd, cancel := c.command()
	t.Cleanup(cancel)
	stdout, err := cmd.StdoutPipe()
	need(t, err)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	need(t, cmd.Start())
	line, err := bufio.NewReader(stdout).ReadString('\n')
	address, ok := strings.CutPrefix(strings.TrimSpace(line), "Listening on ")
	if !ok {
		_ = cmd.Wait()
		t.Fatalf("tunnel %v printed %q, %v\n%s", target, line, err, &stderr)
	}
	return address, func() string {
		t.Helper()
		need(t, cmd.Process.Signal(os.Interrupt))
		_, _ = io.Copy(io.Discard, stdout)
		_ = cmd.Wait()
		check(t, cmd.ProcessState.ExitCode() == 0, "tunnel %v ends with %v", target, cmd.ProcessState)
		return stderr.String()
	}
}

func TestTunnel(t *testing.T) {
	t.Parallel()
	ws, unix := withEcho(t)
	targets := [][]string{{"7"}, {"7", "--family", "ipv4"}}
	if unix {
		targets = append(targets, []string{"--unix-path", echoSocket})
	}
	for _, target := range targets {
		address, end := startTunnel(t, ws, target...)
		// Several connections at once, each with its own data.
		done := make(chan error)
		for i := range 3 {
			go func() { done <- throughEcho(address, bytes.Repeat([]byte{byte('a' + i)}, 200_000)) }()
		}
		for range 3 {
			if err := <-done; err != nil {
				t.Errorf("tunnel %v: %v", target, err)
			}
		}
		if stderr := end(); stderr != "" {
			t.Errorf("tunnel %v wrote %s", target, stderr)
		}
	}
	covered([]string{"tunnel"})
	fails(t, 2, "invalid_usage", "tunnel", ws, "7", "--unix-path", echoSocket)

	address, end := startTunnel(t, ws, "--unix-path", "/run/other.sock")
	check(t, throughEcho(address, []byte("x")) != nil, "a socket in another directory is reachable")
	if stderr := end(); !strings.Contains(stderr, "Hint: Kibotos connects only to sockets below /run/kibotos/services") {
		t.Errorf("the refused connection wrote %s", stderr)
	}
}
