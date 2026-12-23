package guest

import (
	"fmt"
	"io"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
)

// commands are the programs of the fake guest.
var commands map[string]func(sh *shell, args []string, files stdio) int

func init() {
	commands = map[string]func(*shell, []string, stdio) int{
		"echo": echo, "printf": printf, "cat": cat, "head": head, "wc": wc, "seq": seq, "lines": lines,
		"true":  func(*shell, []string, stdio) int { return 0 },
		"false": func(*shell, []string, stdio) int { return 1 },
		"exit": func(sh *shell, args []string, _ stdio) int {
			code := sh.status
			if len(args) > 0 {
				code, _ = strconv.Atoi(args[0])
			}
			panic(exit{code & 0xff})
		},
		"sleep": func(sh *shell, args []string, files stdio) int {
			seconds, err := strconv.ParseFloat(strings.Join(args, " "), 64)
			if err != nil {
				return sh.complain(files, 1, "sleep: invalid time")
			}
			sh.wait(time.Duration(seconds * float64(time.Second)))
			return 0
		},
		"env": func(sh *shell, _ []string, files stdio) int {
			for _, name := range slices.Sorted(maps.Keys(sh.env)) {
				_, _ = fmt.Fprintf(files.out, "%s=%s\n", name, sh.env[name])
			}
			return 0
		},
		"export": func(sh *shell, args []string, _ stdio) int {
			for _, arg := range args {
				if name, value, ok := strings.Cut(arg, "="); ok {
					sh.env[name] = value
				}
			}
			return 0
		},
		"pwd": func(sh *shell, _ []string, files stdio) int {
			_, _ = fmt.Fprintln(files.out, sh.cwd)
			return 0
		},
		"cd": func(sh *shell, args []string, files stdio) int {
			to := sh.process.as.home
			if len(args) > 0 {
				to = path.Clean(sh.path(args[0]))
			}
			if !sh.process.files.isDirectory(to, sh.process.as) {
				return sh.complain(files, 2, "cd: can't cd to "+to)
			}
			sh.cwd = to
			return 0
		},
		"id": func(sh *shell, args []string, files stdio) int {
			as := sh.process.as
			switch strings.Join(args, " ") {
			case "-u", "-g":
				_, _ = fmt.Fprintln(files.out, as.uid)
			case "-un", "-u -n":
				_, _ = fmt.Fprintln(files.out, as.name)
			default:
				_, _ = fmt.Fprintf(files.out, "uid=%d(%s) gid=%d(%s) groups=%d(%s)\n", as.uid, as.name, as.uid, as.name, as.uid, as.name)
			}
			return 0
		},
		"whoami": func(sh *shell, _ []string, files stdio) int {
			_, _ = fmt.Fprintln(files.out, sh.process.as.name)
			return 0
		},
		"tty": func(sh *shell, _ []string, files stdio) int {
			if !sh.process.pty {
				_, _ = fmt.Fprintln(files.out, "not a tty")
				return 1
			}
			_, _ = fmt.Fprintln(files.out, "/dev/pts/0")
			return 0
		},
		// stty size reports the size of the terminal, and stty watch reports it
		// again after each change.
		"stty": stty,
		// trap '' TERM makes the process ignore SIGTERM.
		"trap": func(sh *shell, args []string, _ stdio) int {
			sh.process.mu.Lock()
			defer sh.process.mu.Unlock()
			sh.process.ignoreTerm = len(args) == 2 && args[0] == "" && strings.TrimPrefix(args[1], "SIG") == "TERM"
			return 0
		},
		"kill": func(sh *shell, args []string, _ stdio) int {
			sh.process.terminate(signalOf(args), 2)
			panic(ended{})
		},
		"sh": runShell, "bash": runShell, "command": command, "ln": ln,
	}
}

// builtins are the commands that are part of the shell and have no file.
var builtins = []string{"cd", "command", "echo", "exec", "exit", "export", "false", "kill", "printf", "pwd", "trap", "true"}

// command -v NAME tells what NAME runs, and fails when there is no such
// command. command NAME runs it.
func command(sh *shell, args []string, files stdio) int {
	if len(args) == 0 {
		return 0
	}
	if args[0] != "-v" {
		return sh.command(args, files)
	}
	if args = args[1:]; len(args) == 0 {
		return 0
	}
	name := args[0]
	switch {
	case slices.Contains(builtins, name):
	case lookup([]string{name}, sh.process.files, sh.cwd, sh.process.as) == nil:
		return 1
	case !strings.Contains(name, "/"):
		name = "/usr/bin/" + name
	}
	_, _ = fmt.Fprintln(files.out, name)
	return 0
}

// ln -s TARGET PATH makes a symbolic link, and a directory at PATH gets it
// inside. -f replaces what is there. -n takes a link to a directory at PATH for
// what it is and not for the directory.
func ln(sh *shell, args []string, files stdio) int {
	given := ""
	for len(args) > 0 && len(args[0]) > 1 && args[0][0] == '-' {
		flags := args[0][1:]
		if args = args[1:]; flags == "-" {
			break
		}
		given += flags
	}
	if len(args) != 2 || strings.Trim(given, "sfn") != "" || !strings.Contains(given, "s") {
		return sh.complain(files, 1, "ln: only ln -s TARGET PATH with the options -f and -n is known")
	}
	p := sh.process
	target, name := args[0], args[1]
	keep := false
	if strings.Contains(given, "n") {
		entry, err := p.files.Stat(sh.path(name), p.as.name)
		keep = err == nil && entry.SymlinkTarget != nil
	}
	if !keep && p.files.isDirectory(path.Clean(sh.path(name)), p.as) {
		name = path.Join(name, path.Base(target))
	}
	if err := p.files.Symlink(target, sh.path(name), p.as.name, strings.Contains(given, "f")); err != nil {
		return sh.complain(files, 1, "ln: "+name+": "+err.Error())
	}
	return 0
}

// signalOf reads the signal of kill -9 $$.
func signalOf(args []string) int32 {
	if len(args) > 1 {
		switch strings.TrimPrefix(strings.TrimPrefix(args[0], "-"), "SIG") {
		case "9", "KILL":
			return 9
		case "2", "INT":
			return 2
		}
	}
	return 15
}

func runShell(sh *shell, args []string, files stdio) (code int) {
	inner := &shell{process: sh.process, ctx: sh.ctx, env: maps.Clone(sh.env), cwd: sh.cwd}
	defer func() {
		switch reason := recover().(type) {
		case nil:
		case exit:
			code = reason.code
		default:
			panic(reason)
		}
	}()
	// Options before the script, such as -l or -e, do not matter here.
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		if strings.HasSuffix(args[0], "c") {
			if len(args) < 2 {
				return sh.complain(files, 2, "-c requires an argument")
			}
			return inner.script(args[1], files)
		}
		args = args[1:]
	}
	if len(args) > 0 {
		file, err := sh.process.files.Open(sh.path(args[0]), sh.process.as.name)
		if err != nil {
			return sh.complain(files, 127, "cannot open "+args[0])
		}
		return inner.script(string(file.Content), files)
	}
	if _, typed := files.in.(*inputReader); typed && sh.process.pty {
		// What the terminal reads and writes belongs to the inner shell now.
		return inner.interactive(stdio{in: &inputReader{inner}, out: &outputWriter{inner, 0}, err: &outputWriter{inner, 0}})
	}
	for {
		line, err := readLine(files.in)
		if line != "" {
			inner.script(line, files)
		}
		if err != nil {
			return inner.status
		}
	}
}

// wait pauses a command.
func (sh *shell) wait(duration time.Duration) {
	select {
	case <-time.After(duration):
	case <-sh.ctx.Done():
		panic(ended{})
	}
}

func echo(_ *shell, args []string, files stdio) int {
	end := "\n"
	if len(args) > 0 && args[0] == "-n" {
		args, end = args[1:], ""
	}
	_, _ = io.WriteString(files.out, strings.Join(args, " ")+end)
	return 0
}

// printf knows %s, %d, %% and the usual escapes, and repeats its format until
// every argument was used.
func printf(sh *shell, args []string, files stdio) int {
	if len(args) == 0 {
		return sh.complain(files, 2, "printf: usage: printf format [arguments]")
	}
	format, args := args[0], args[1:]
	for first := true; first || len(args) > 0; first = false {
		used := false
		var out []byte
		for i := 0; i < len(format); i++ {
			switch {
			case format[i] == '%' && i+1 < len(format):
				i++
				if format[i] == '%' {
					out = append(out, '%')
					continue
				}
				used = true
				if len(args) > 0 {
					out, args = append(out, args[0]...), args[1:]
				}
			case format[i] == '\\' && i+1 < len(format):
				length := 0
				var decoded byte
				decoded, length = escape(format[i+1:])
				out = append(out, decoded)
				i += length
			default:
				out = append(out, format[i])
			}
		}
		_, _ = files.out.Write(out)
		if !used {
			break
		}
	}
	return 0
}

// escape decodes what follows a backslash and returns its length.
func escape(text string) (byte, int) {
	switch text[0] {
	case 'n':
		return '\n', 1
	case 't':
		return '\t', 1
	case 'r':
		return '\r', 1
	case 'x':
		if len(text) >= 3 {
			if value, err := strconv.ParseUint(text[1:3], 16, 8); err == nil {
				return byte(value), 3
			}
		}
	}
	digits := 0
	for digits < 3 && digits < len(text) && text[digits] >= '0' && text[digits] <= '7' {
		digits++
	}
	if digits > 0 {
		value, _ := strconv.ParseUint(text[:digits], 8, 16)
		return byte(value), digits
	}
	return text[0], 1
}

// open returns the content of the named files one after the other, or stdin.
func open(sh *shell, names []string, files stdio) (io.Reader, int) {
	if len(names) == 0 {
		return files.in, 0
	}
	var readers []io.Reader
	for _, name := range names {
		switch name {
		case "-":
			readers = append(readers, files.in)
		case "/dev/null":
		case "/dev/zero":
			readers = append(readers, zeros{})
		default:
			file, err := sh.process.files.Open(sh.path(name), sh.process.as.name)
			if err != nil {
				_, _ = fmt.Fprintf(files.err, "cat: %s: No such file or directory\n", name)
				return nil, 1
			}
			readers = append(readers, strings.NewReader(string(file.Content)))
		}
	}
	return io.MultiReader(readers...), 0
}

type zeros struct{}

func (zeros) Read(buffer []byte) (int, error) {
	clear(buffer)
	return len(buffer), nil
}

func cat(sh *shell, args []string, files stdio) int {
	in, status := open(sh, args, files)
	if status == 0 {
		_, _ = io.Copy(struct{ io.Writer }{files.out}, struct{ io.Reader }{in})
	}
	return status
}

// head -c COUNT [FILE] is the only form.
func head(sh *shell, args []string, files stdio) int {
	if len(args) < 2 || args[0] != "-c" {
		return sh.complain(files, 1, "head: only head -c COUNT is known")
	}
	count, err := strconv.ParseInt(args[1], 10, 64)
	if err != nil {
		return sh.complain(files, 1, "head: invalid number of bytes")
	}
	in, status := open(sh, args[2:], files)
	if status == 0 {
		_, _ = io.Copy(struct{ io.Writer }{files.out}, io.LimitReader(in, count))
	}
	return status
}

// wc -c counts bytes and wc -l lines.
func wc(sh *shell, args []string, files stdio) int {
	if len(args) == 0 || args[0] != "-c" && args[0] != "-l" {
		return sh.complain(files, 1, "wc: only wc -c and wc -l are known")
	}
	in, status := open(sh, args[1:], files)
	if status != 0 {
		return status
	}
	count := 0
	buffer := make([]byte, 32<<10)
	for {
		n, err := in.Read(buffer)
		if args[0] == "-c" {
			count += n
		} else {
			count += strings.Count(string(buffer[:n]), "\n")
		}
		if err != nil {
			_, _ = fmt.Fprintln(files.out, count)
			return 0
		}
	}
}

func seq(sh *shell, args []string, files stdio) int {
	first, last := 1, 0
	var err error
	switch len(args) {
	case 1:
		last, err = strconv.Atoi(args[0])
	case 2:
		if first, err = strconv.Atoi(args[0]); err == nil {
			last, err = strconv.Atoi(args[1])
		}
	default:
		return sh.complain(files, 1, "seq: seq [FIRST] LAST")
	}
	if err != nil {
		return sh.complain(files, 1, "seq: invalid number")
	}
	for i := first; i <= last; i++ {
		_, _ = fmt.Fprintln(files.out, i)
	}
	return 0
}

// lines COUNT SECONDS writes "line N" to stdout and "error N" to stderr with a
// pause after each pair. It is not a program of a real workspace.
func lines(sh *shell, args []string, files stdio) int {
	count, pause := 10, 0.01
	if len(args) > 0 {
		count, _ = strconv.Atoi(args[0])
	}
	if len(args) > 1 {
		pause, _ = strconv.ParseFloat(args[1], 64)
	}
	for i := 1; i <= count; i++ {
		_, _ = fmt.Fprintf(files.out, "line %d\n", i)
		_, _ = fmt.Fprintf(files.err, "error %d\n", i)
		sh.wait(time.Duration(pause * float64(time.Second)))
	}
	return 0
}

func stty(sh *shell, args []string, files stdio) int {
	p := sh.process
	if !p.pty {
		return sh.complain(files, 1, "stty: standard input is not a terminal")
	}
	rows, columns := uint32(0), uint32(0)
	for {
		p.mu.Lock()
		changed := p.change
		current := [2]uint32{p.rows, p.columns}
		p.mu.Unlock()
		if current != [2]uint32{rows, columns} {
			rows, columns = current[0], current[1]
			_, _ = fmt.Fprintf(files.out, "%d %d\n", rows, columns)
			continue
		}
		if len(args) == 0 || args[0] != "watch" {
			return 0
		}
		select {
		case <-changed:
		case <-sh.ctx.Done():
			panic(ended{})
		}
	}
}
