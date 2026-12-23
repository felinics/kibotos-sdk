package guest

import (
	"bytes"
	"context"
	"errors"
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
// ||, pipes, quotes, $NAME, $? and the redirections <, >, >>, 2>, 2>&1 and >&2.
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
	p.mu.Lock()
	p.interrupt = func() {} // Ctrl-C at the prompt only ends the line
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
		p.interrupt = func() {}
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
	words, err := split(text)
	if err != nil {
		return sh.complain(files, 2, err.Error())
	}
	var pipeline [][]word
	var current []word
	skip := false
	run := func() {
		pipeline = append(pipeline, current)
		if !skip && len(pipeline[0]) > 0 {
			sh.status = sh.pipeline(pipeline, files)
		}
		pipeline, current = nil, nil
	}
	for _, word := range words {
		switch word.operator {
		case "":
			current = append(current, word)
		case "|":
			pipeline, current = append(pipeline, current), nil
		case ">", ">>", "<", "2>", "2>&1", ">&2":
			current = append(current, word)
		default:
			run()
			skip = word.operator == "&&" && sh.status != 0 || word.operator == "||" && sh.status == 0
		}
	}
	run()
	return sh.status
}

// pipeline runs commands one after the other and hands each one the whole
// output of the one before.
func (sh *shell) pipeline(commands [][]word, files stdio) int {
	status := 0
	in := files.in
	for i, words := range commands {
		step := stdio{in: in, out: files.out, err: files.err}
		buffer := &bytes.Buffer{}
		if i < len(commands)-1 {
			step.out = buffer
		}
		status = sh.command(words, step)
		in = buffer
	}
	return status
}

// command runs one command with its redirections.
func (sh *shell) command(words []word, files stdio) int {
	var argv []string
	type target struct {
		path    string
		append  bool
		content *bytes.Buffer
	}
	var targets []target
	for i := 0; i < len(words); i++ {
		word := words[i]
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
		if i++; i == len(words) || words[i].operator != "" {
			return sh.complain(files, 2, "a redirection needs a file")
		}
		name := strings.Join(sh.expand(words[i]), " ")
		if word.operator == "<" {
			file, err := sh.process.files.Open(sh.path(name), sh.process.as.name)
			if err != nil {
				return sh.complain(files, 1, "cannot open "+name)
			}
			files.in = bytes.NewReader(file.Content)
			continue
		}
		buffer := &bytes.Buffer{}
		if word.operator == "2>" {
			files.err = buffer
		} else {
			files.out = buffer
		}
		if name != "/dev/null" {
			targets = append(targets, target{sh.path(name), word.operator == ">>", buffer})
		}
	}
	status := 0
	for len(argv) > 0 { // NAME=value words in front
		name, value, ok := strings.Cut(argv[0], "=")
		if !ok || strings.ContainsAny(name, "/ -") || name == "" {
			break
		}
		sh.env[name] = value
		argv = argv[1:]
	}
	if len(argv) > 0 {
		if run := lookup(argv, sh.process.files, sh.cwd, sh.process.as); run != nil {
			status = run(sh, files)
		} else {
			status = sh.complain(files, 127, argv[0]+": not found")
		}
	}
	for _, target := range targets {
		content := target.content.Bytes()
		if target.append {
			if file, err := sh.process.files.Open(target.path, sh.process.as.name); err == nil {
				content = append(bytes.Clone(file.Content), content...)
			}
		}
		if _, err := sh.process.files.Put(Write{Path: target.path, User: sh.process.as.name, Mode: 0o644}, content); err != nil {
			status = sh.complain(files, 1, "cannot create "+target.path)
		}
	}
	return status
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

// word is an operator, or text in parts that differ in how they are expanded.
type word struct {
	operator string
	parts    []part
}

type part struct {
	text   string
	quoted bool // no splitting into words
	raw    bool // no variables either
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

// operators, the longer ones first.
var operators = []string{"2>&1", "1>&2", "&&", "||", ">>", ">&2", "2>", "1>", "|", ";", "\n", ">", "<"}

// split cuts a script into words and operators.
func split(text string) ([]word, error) {
	var words []word
	var current *word
	add := func(p part) {
		if current == nil {
			current = &word{}
		}
		if n := len(current.parts); n > 0 && !p.quoted && !current.parts[n-1].quoted {
			current.parts[n-1].text += p.text
			return
		}
		current.parts = append(current.parts, p)
	}
	end := func() {
		if current != nil {
			words, current = append(words, *current), nil
		}
	}
scan:
	for i := 0; i < len(text); {
		for _, operator := range operators {
			digit := operator[0] == '1' || operator[0] == '2'
			if strings.HasPrefix(text[i:], operator) && (!digit || current == nil) {
				end()
				i += len(operator)
				switch operator {
				case "1>&2":
					operator = ">&2"
				case "1>":
					operator = ">"
				case "\n":
					operator = ";"
				}
				words = append(words, word{operator: operator})
				continue scan
			}
		}
		switch text[i] {
		case ' ', '\t', '\r':
			end()
			i++
		case '#':
			if current != nil {
				add(part{text: "#"})
				i++
				break
			}
			for i < len(text) && text[i] != '\n' {
				i++
			}
		case '\'':
			length := strings.IndexByte(text[i+1:], '\'')
			if length < 0 {
				return nil, errors.New("unterminated quoted string")
			}
			add(part{text: text[i+1 : i+1+length], quoted: true, raw: true})
			i += length + 2
		case '"':
			var content strings.Builder
			for i++; i < len(text) && text[i] != '"'; i++ {
				if text[i] == '\\' && i+1 < len(text) && strings.IndexByte("\"\\$`", text[i+1]) >= 0 {
					i++
					if text[i] == '$' { // an escaped dollar sign is no variable
						add(part{text: content.String(), quoted: true})
						content.Reset()
						add(part{text: "$", quoted: true, raw: true})
						continue
					}
				}
				content.WriteByte(text[i])
			}
			if i == len(text) {
				return nil, errors.New("unterminated quoted string")
			}
			add(part{text: content.String(), quoted: true})
			i++
		case '\\':
			if i+1 < len(text) {
				add(part{text: text[i+1 : i+2], quoted: true, raw: true})
			}
			i += 2
		default:
			add(part{text: text[i : i+1]})
			i++
		}
	}
	end()
	return words, nil
}
