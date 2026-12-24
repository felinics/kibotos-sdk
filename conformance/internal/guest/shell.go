package guest

import (
	"bytes"
	"context"
	"io"
	"path"
	"strconv"
	"strings"
)

// program is a command with its arguments applied.
type program func(*shell, stdio) int

// stdio is where a command reads and writes.
type stdio struct {
	in       io.Reader
	out, err io.Writer
}

// shell runs commands for a process. It understands sequences with ;, && and
// ||, if, exec, pipes, quotes, $NAME, $? and the redirections <, >, >>, 2>,
// 2>&1 and >&2.
type shell struct {
	process *Process
	ctx     context.Context // of the command in the foreground
	env     map[string]string
	cwd     string
	status  int
}

// ended unwinds a command that was killed or interrupted.
type ended struct{}

// exit unwinds a shell that ran exit.
type exit struct{ code int }

// lookup finds what argv runs, or returns nil when there is no such command.
func lookup(argv []string, files *Files, cwd string, as account) program {
	name := argv[0]
	if strings.Contains(name, "/") {
		at := name
		if !path.IsAbs(at) {
			at = path.Join(cwd, at)
		}
		if file, err := files.Open(at, as.name); err == nil { // a script
			return func(sh *shell, io stdio) int { return sh.script(string(file.Content), io) }
		}
		if directory := path.Dir(name); directory != "/bin" && directory != "/usr/bin" {
			return nil
		}
		name = path.Base(name)
	}
	command := commands[name]
	if command == nil {
		return nil
	}
	return func(sh *shell, io stdio) int { return command(sh, argv[1:], io) }
}

// execute runs the program of a process and returns its exit code.
func (p *Process) execute(run program) (code int) {
	sh := &shell{process: p, ctx: p.ctx, env: p.env, cwd: p.cwd}
	defer sh.recover(&code)
	files := stdio{in: &inputReader{sh}, out: &outputWriter{sh, 0}, err: &outputWriter{sh, len(p.channels) - 1}}
	return run(sh, files)
}

func (sh *shell) recover(code *int) {
	switch reason := recover().(type) {
	case nil:
	case ended:
		*code = 130
	case exit:
		*code = reason.code
	default:
		panic(reason)
	}
}

// inputReader is the stdin of a process.
type inputReader struct{ sh *shell }

func (r *inputReader) Read(buffer []byte) (int, error) {
	p, ctx := r.sh.process, r.sh.ctx
	p.mu.Lock()
	defer p.mu.Unlock()
	for {
		switch {
		case ctx.Err() != nil:
			panic(ended{})
		case len(p.input) > 0:
			n := copy(buffer, p.input)
			p.input = p.input[n:]
			return n, nil
		case p.tty.eof:
			p.tty.eof = false
			return 0, io.EOF
		case p.closed:
			return 0, io.EOF
		}
		change := p.change
		p.mu.Unlock()
		select {
		case <-change:
		case <-ctx.Done():
		}
		p.mu.Lock()
	}
}

// outputWriter is stdout, stderr or the terminal of a process.
type outputWriter struct {
	sh    *shell
	index int
}

func (w *outputWriter) Write(data []byte) (int, error) {
	if w.sh.ctx.Err() != nil {
		panic(ended{})
	}
	written := data
	if w.sh.process.pty {
		written = onTerminal(data)
	}
	w.sh.process.write(w.sh.ctx, w.index, written)
	return len(data), nil
}

// interactive reads commands from the terminal and shows a prompt.
func (sh *shell) interactive(files stdio) int {
	p := sh.process
	next := func() { p.input = append(p.input, '\n') } // Ctrl-C at the prompt gives a new one
	p.mu.Lock()
	p.interrupt = next
	p.mu.Unlock()
	for {
		_, _ = io.WriteString(files.out, "$ ")
		line, err := readLine(files.in)
		if err != nil && line == "" {
			_, _ = io.WriteString(files.out, "exit\n")
			return sh.status
		}
		ctx, cancel := context.WithCancel(p.ctx)
		p.mu.Lock()
		p.interrupt = cancel
		p.mu.Unlock()
		sh.ctx = ctx
		sh.foreground(line, files)
		cancel()
		sh.ctx = p.ctx
		p.mu.Lock()
		p.interrupt = next
		p.mu.Unlock()
	}
}

// foreground runs one line, which Ctrl-C can end without ending the shell.
func (sh *shell) foreground(line string, files stdio) {
	defer func() {
		switch reason := recover().(type) {
		case nil:
		case ended:
			if sh.process.ctx.Err() != nil {
				panic(reason)
			}
			sh.status = 130
		default:
			panic(reason)
		}
	}()
	sh.script(line, files)
}

func readLine(in io.Reader) (string, error) {
	var line []byte
	one := make([]byte, 1)
	for {
		if _, err := in.Read(one); err != nil {
			return string(line), err
		}
		if line = append(line, one[0]); one[0] == '\n' {
			return string(line), nil
		}
	}
}

// script runs commands and returns the status of the last one.
func (sh *shell) script(text string, files stdio) int {
	statements, err := parse(text)
	if err != nil {
		sh.status = sh.complain(files, 2, err.Error())
		return sh.status
	}
	return sh.run(statements, files)
}

func (sh *shell) run(statements []statement, files stdio) int {
	for _, next := range statements {
		if next.after == "&&" && sh.status != 0 || next.after == "||" && sh.status == 0 {
			continue
		}
		sh.status = sh.pipeline(next.pipeline, files)
	}
	return sh.status
}

// pipeline runs commands one after the other and hands each one the whole
// output of the one before.
func (sh *shell) pipeline(steps []step, files stdio) int {
	status := 0
	in := files.in
	for i, next := range steps {
		part := stdio{in: in, out: files.out, err: files.err}
		buffer := &bytes.Buffer{}
		if i < len(steps)-1 {
			part.out = buffer
		}
		status = sh.step(next, part)
		in = buffer
	}
	return status
}

// nowhere is /dev/null for writing.
type nowhere struct{ sh *shell }

func (w nowhere) Write(data []byte) (int, error) {
	if w.sh.ctx.Err() != nil {
		panic(ended{})
	}
	return len(data), nil
}

// step runs one command or if with its redirections.
func (sh *shell) step(next step, files stdio) (status int) {
	var argv []string
	for i := 0; i < len(next.words); i++ {
		word := next.words[i]
		switch word.operator {
		case "":
			argv = append(argv, sh.expand(word)...)
			continue
		case "2>&1":
			files.err = files.out
			continue
		case ">&2":
			files.out = files.err
			continue
		}
		i++
		name := strings.Join(sh.expand(next.words[i]), " ")
		if word.operator == "<" {
			files.in = strings.NewReader("")
			if name != "/dev/null" {
				file, err := sh.process.files.Open(sh.path(name), sh.process.as.name)
				if err != nil {
					return sh.complain(files, 1, "cannot open "+name)
				}
				files.in = bytes.NewReader(file.Content)
			}
			continue
		}
		var to io.Writer = nowhere{sh}
		if name != "/dev/null" {
			buffer := &bytes.Buffer{}
			to = buffer
			complaints := files
			defer func() { // also when the command ends the shell
				if !sh.save(sh.path(name), buffer.Bytes(), word.operator == ">>") {
					status = sh.complain(complaints, 1, "cannot create "+name)
				}
			}()
		}
		if word.operator == "2>" {
			files.err = to
		} else {
			files.out = to
		}
	}
	if next.branches != nil {
		return sh.choose(next.branches, files)
	}
	return sh.command(argv, files)
}

// save writes what a command wrote to a file.
func (sh *shell) save(at string, content []byte, add bool) bool {
	p := sh.process
	if add {
		if file, err := p.files.Open(at, p.as.name); err == nil {
			content = append(bytes.Clone(file.Content), content...)
		}
	}
	_, err := p.files.Put(Write{Path: at, User: p.as.name, Mode: 0o644, Follow: true}, content)
	return err == nil
}

// choose runs the first branch whose condition holds.
func (sh *shell) choose(branches []branch, files stdio) int {
	for _, next := range branches {
		if next.condition == nil || sh.run(next.condition, files) == 0 {
			sh.status = 0
			return sh.run(next.body, files)
		}
	}
	return 0
}

// command runs a command after NAME=value words, which set variables.
func (sh *shell) command(argv []string, files stdio) int {
	for len(argv) > 0 {
		name, value, ok := strings.Cut(argv[0], "=")
		if !ok || strings.ContainsAny(name, "/ -") || name == "" {
			break
		}
		sh.env[name] = value
		argv = argv[1:]
	}
	if len(argv) == 0 {
		return 0
	}
	if argv[0] == "exec" {
		return sh.exec(argv[1:], files)
	}
	run := lookup(argv, sh.process.files, sh.cwd, sh.process.as)
	if run == nil {
		return sh.complain(files, 127, argv[0]+": not found")
	}
	return run(sh, files)
}

// exec runs a command in place of the shell, which ends with it.
func (sh *shell) exec(argv []string, files stdio) int {
	if len(argv) == 0 {
		return 0
	}
	defer func() {
		if reason := recover(); reason == (ended{}) && sh.process.ctx.Err() == nil {
			panic(exit{130}) // Ctrl-C ended the command, so no shell is left
		} else if reason != nil {
			panic(reason)
		}
	}()
	panic(exit{sh.command(argv, files)})
}

func (sh *shell) complain(files stdio, status int, message string) int {
	_, _ = io.WriteString(files.err, "sh: "+message+"\n")
	return status
}

func (sh *shell) path(name string) string {
	if !path.IsAbs(name) {
		return path.Join(sh.cwd, name)
	}
	return name
}

// expand replaces variables. An unquoted variable may give several words, or
// none.
func (sh *shell) expand(word word) []string {
	words, current, started := []string{}, "", false
	for _, part := range word.parts {
		text := part.text
		if !part.raw {
			text = sh.variables(text)
		}
		if part.quoted || part.text == text {
			current, started = current+text, true
			continue
		}
		fields := strings.Fields(text)
		for i, field := range fields {
			if i > 0 {
				words, current = append(words, current), ""
			}
			current, started = current+field, true
		}
	}
	if started {
		words = append(words, current)
	}
	return words
}

func (sh *shell) variables(text string) string {
	var out strings.Builder
	for i := 0; i < len(text); i++ {
		if text[i] != '$' || i+1 == len(text) {
			out.WriteByte(text[i])
			continue
		}
		rest := text[i+1:]
		switch {
		case rest[0] == '?':
			out.WriteString(strconv.Itoa(sh.status))
			i++
		case rest[0] == '$':
			out.WriteString(strconv.Itoa(int(sh.process.PID)))
			i++
		case rest[0] == '{' && strings.Contains(rest, "}"):
			name, _, _ := strings.Cut(rest[1:], "}")
			out.WriteString(sh.env[name])
			i += len(name) + 2
		default:
			n := 0
			for n < len(rest) && (rest[n] == '_' || rest[n] >= '0' && rest[n] <= '9' || rest[n]|32 >= 'a' && rest[n]|32 <= 'z') {
				n++
			}
			if n == 0 {
				out.WriteByte('$')
				continue
			}
			out.WriteString(sh.env[rest[:n]])
			i += n
		}
	}
	return out.String()
}
