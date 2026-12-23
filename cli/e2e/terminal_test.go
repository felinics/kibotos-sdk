//go:build e2e

package e2e

import (
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"
)

// terminal is a kibo process on a real terminal.
type terminal struct {
	t    *testing.T
	args []string
	tty  *os.File
	cmd  *exec.Cmd

	mu     sync.Mutex
	output string // without escape sequences
	seen   int    // what expect has consumed
	ended  chan struct{}
}

var escapes = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07]*\x07|\r`)

// onTerminal starts kibo on a terminal of 24 lines and 80 columns.
func onTerminal(t *testing.T, args ...string) *terminal {
	t.Helper()
	return call{args: args, env: []string{"TERM=xterm-256color"}}.onTerminal(t)
}

func (c call) onTerminal(t *testing.T) *terminal {
	t.Helper()
	cmd, cancel := c.command()
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 24, Cols: 80})
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	term := &terminal{t: t, args: c.args, tty: tty, cmd: cmd, ended: make(chan struct{})}
	go func() {
		defer close(term.ended)
		var raw strings.Builder
		buffer := make([]byte, 4096)
		for {
			n, err := tty.Read(buffer)
			raw.Write(buffer[:n])
			term.mu.Lock()
			term.output = escapes.ReplaceAllString(raw.String(), "")
			term.mu.Unlock()
			if err != nil { // EIO on Linux
				break
			}
		}
		_ = cmd.Wait()
	}()
	t.Cleanup(func() {
		cancel()
		<-term.ended
		_ = tty.Close()
	})
	return term
}

func (term *terminal) text() string {
	term.mu.Lock()
	defer term.mu.Unlock()
	return term.output
}

// expect waits until the text appears after what the last call has found.
func (term *terminal) expect(texts ...string) {
	term.t.Helper()
	for _, text := range texts {
		term.expectWithin(time.Minute, text)
	}
}

// expectWithin is expect with another limit.
func (term *terminal) expectWithin(limit time.Duration, texts ...string) {
	term.t.Helper()
	for _, text := range texts {
		for end := time.Now().Add(limit); ; time.Sleep(10 * time.Millisecond) {
			ended := false
			select {
			case <-term.ended:
				ended = true
			default:
			}
			output := term.text()
			if i := strings.Index(output[term.seen:], text); i >= 0 {
				term.seen += i + len(text)
				break
			}
			if ended || time.Now().After(end) {
				term.t.Fatalf("kibo %s: %q is not in the output after %q\nleft: %q", strings.Join(term.args, " "), text, output[:term.seen], output[term.seen:])
			}
		}
	}
}

func (term *terminal) send(text string) {
	term.t.Helper()
	if _, err := term.tty.WriteString(text); err != nil {
		term.t.Fatal(err)
	}
}

func (term *terminal) resize(rows, columns uint16) {
	term.t.Helper()
	if err := pty.Setsize(term.tty, &pty.Winsize{Rows: rows, Cols: columns}); err != nil {
		term.t.Fatal(err)
	}
}

// exits waits for the end of kibo with this status.
func (term *terminal) exits(status int) {
	term.t.Helper()
	select {
	case <-term.ended:
	case <-time.After(time.Until(deadline)):
		term.t.Fatalf("kibo %s does not end: %q", strings.Join(term.args, " "), term.text())
	}
	if code := term.cmd.ProcessState.ExitCode(); code != status {
		term.t.Fatalf("kibo %s: exit status %d, want %d: %q", strings.Join(term.args, " "), code, status, term.text())
	}
	if status == 0 {
		covered(term.args)
	}
}
