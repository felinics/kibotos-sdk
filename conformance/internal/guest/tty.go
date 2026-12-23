package guest

import (
	"bytes"

	ctrlv1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/rpc/kibotos/ctrl/v1"
)

// tty is the line discipline of a terminal: it echoes what is typed and hands
// it to the program line by line.
type tty struct {
	line []byte
	eof  bool // Ctrl-D was typed at the start of a line
}

// typed handles typed bytes. Process.mu is held.
func (p *Process) typed(data []byte) {
	for _, key := range data {
		switch key {
		case '\r', '\n':
			p.tty.line = append(p.tty.line, '\n')
			p.echo("\r\n")
			p.enter()
		case 0x03:
			p.echo("^C\r\n")
			p.tty.line = nil
			if p.interrupt != nil {
				p.interrupt()
			} else {
				p.killWith(2, ctrlv1.ProcessTerminationReason_PROCESS_TERMINATION_REASON_SIGNALED)
			}
		case 0x04:
			if len(p.tty.line) == 0 {
				p.tty.eof = true
			}
			p.enter()
		case 0x7f, 0x08:
			if n := len(p.tty.line); n > 0 {
				p.tty.line = p.tty.line[:n-1]
				p.echo("\b \b")
			}
		default:
			p.tty.line = append(p.tty.line, key)
			p.echo(string([]byte{key}))
		}
	}
}

func (p *Process) enter() {
	p.input = append(p.input, p.tty.line...)
	p.tty.line = nil
}

func (p *Process) echo(text string) { p.produce(0, []byte(text)) }

// onTerminal turns the line ends of a program into those of a terminal.
func onTerminal(data []byte) []byte {
	return bytes.ReplaceAll(data, []byte("\n"), []byte("\r\n"))
}
