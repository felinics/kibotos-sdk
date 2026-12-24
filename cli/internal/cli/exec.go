package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

type processStatus int

func (s processStatus) Error() string { return fmt.Sprintf("process exited with status %d", s) }

// processResult turns the end of a remote process into the exit status of kibo.
func processResult(state *kibotos.ProcessState) error {
	switch {
	case state.TerminationReason == kibotos.TerminationReasonTimedOut:
		return processStatus(124)
	case state.Signal > 0 && state.Signal < 128:
		return processStatus(128 + int(state.Signal))
	case state.Success() && state.TerminationReason == kibotos.TerminationReasonExited:
		return nil
	case state.ExitCode > 0 && state.ExitCode <= 255:
		return processStatus(state.ExitCode)
	}
	return processStatus(1)
}

// processExit is the end of a process in JSON output.
type processExit struct {
	ExitCode          *int   `json:"exit_code"`
	Signal            *int   `json:"signal"`
	TerminationReason string `json:"termination_reason"`
}

func viewProcessExit(state *kibotos.ProcessState) processExit {
	exit := processExit{TerminationReason: string(state.TerminationReason)}
	if state.ExitCode >= 0 {
		exit.ExitCode = &state.ExitCode
	}
	if signal := int(state.Signal); signal != 0 {
		exit.Signal = &signal
	}
	return exit
}

// execFlags are the flags of exec and shell that describe the process.
type execFlags struct {
	workdir, user string
	env           []string
	timeout       int
}

func (f *execFlags) register(cmd *cobra.Command) {
	flags := cmd.Flags()
	flags.StringVar(&f.workdir, "workdir", "", "Working directory inside the workspace")
	flags.StringVar(&f.user, "user", "", "Run as this workspace user")
	flags.StringArrayVar(&f.env, "env", nil, "Environment variable (KEY=VALUE, repeatable)")
}

// validate checks the flags before any auth or HTTP.
func (f *execFlags) validate(cmd *cobra.Command) error {
	if _, err := parseExecEnv(f.env); err != nil {
		return err
	}
	return validateSessionFlags(cmd, f.workdir, f.user)
}

func (f *execFlags) command(ws *kibotos.Workspace, argv []string) *kibotos.Command {
	c := ws.Command(argv[0], argv[1:]...)
	c.Dir, c.User, c.Timeout = f.workdir, f.user, time.Duration(f.timeout)*time.Second
	c.Env, _ = parseExecEnv(f.env) // checked by validate
	return c
}

func (a *App) newExecCmd() *cobra.Command {
	var flags execFlags
	var stdin string
	var stream, interactive, tty, start bool
	var waitTimeout string
	cmd := &cobra.Command{
		Use:   "exec [workspace] [flags] [-- command [args...]]",
		Short: "Run a command inside a workspace",
		RunE: func(cmd *cobra.Command, args []string) error {
			var argv []string
			dash := cmd.ArgsLenAtDash()
			workspaceArgs := args
			if dash >= 0 {
				workspaceArgs = args[:dash]
				argv = args[dash:]
			}
			if len(workspaceArgs) > 1 {
				return unexpectedExecArgument(workspaceArgs[0], workspaceArgs[1:], argv)
			}
			if dash >= 0 && len(argv) > 0 && argv[0] == "" {
				return usageErrorWithHint("Pass a nonempty command after --, for example `kibo exec <workspace> -- pwd`.", "command cannot be empty")
			}
			ref := firstArg(workspaceArgs)
			if err := flags.validate(cmd); err != nil {
				return err
			}
			if cmd.Flags().Changed("timeout") && flags.timeout <= 0 {
				return usageError("--timeout must be positive")
			}
			if interactive != tty {
				return usageError("use -it to open an interactive terminal")
			}
			if start && !tty {
				return usageErrorWithHint("Start the workspace with `kibo ws start <workspace>` before running a command.", "--start requires -it")
			}
			timeout, err := transitionTimeout(waitTimeout)
			if err != nil {
				return err
			}
			prompting := a.isInteractive()
			if strings.TrimSpace(ref) == "" && !prompting {
				return missingWorkspaceRef()
			}
			if len(argv) == 0 {
				if tty {
					argv = loginShellArgv()
				} else if !prompting {
					return missingExecCommand()
				}
			}
			var terminal *os.File
			if tty {
				if stream || cmd.Flags().Changed("stdin") || a.printer().IsJSON() {
					return usageError("-it requires terminal output and cannot be combined with --stream, --stdin, or --json")
				}
				if err := requirePTY("exec -it"); err != nil {
					return err
				}
				file, ok := a.stdin.(*os.File)
				if !ok || !term.IsTerminal(int(file.Fd())) {
					return usageErrorWithHint("Run with terminal stdin, or pass -- <command> without -it.", "-it requires a terminal on stdin")
				}
				terminal = file
			}
			hasStdin := cmd.Flags().Changed("stdin")
			ctx := cmd.Context()
			var client *kibotos.Client
			var id string
			if tty {
				if client, _, err = a.requireClient(); err != nil {
					return err
				}
				id, _, err = a.resolveSessionWorkspace(ctx, client, ref, start, timeout, execTerminalSession)
			} else {
				client, id, err = a.resolveAvailableWorkspace(ctx, ref)
			}
			if err != nil {
				return err
			}
			if len(argv) == 0 {
				line, err := a.prompter().Input("Command", "", validateNonEmpty)
				if err != nil {
					return err
				}
				argv = []string{"/bin/sh", "-c", line}
			}
			command := flags.command(client.Workspaces.Ref(id), argv)
			switch {
			case tty:
				return a.runPTY(ctx, command, terminal)
			case hasStdin && stdin == "-":
				if a.stdinIsTerminal() {
					a.printer().Statusf("Reading stdin from the terminal; press Ctrl-D to finish.")
				}
				command.Stdin = a.remainingStdin()
			case hasStdin:
				command.Stdin = strings.NewReader(stdin)
			}
			// Without this a closed stdout, as in `kibo exec ... | head`, would
			// end kibo at once and leave the remote process behind.
			signal.Ignore(syscall.SIGPIPE)
			run := a.runExec
			if a.printer().IsJSON() {
				run = a.execJSON
				if stream {
					run = a.execEvents
				}
			}
			if err = run(ctx, command); errors.Is(err, syscall.EPIPE) {
				return processStatus(128 + int(syscall.SIGPIPE))
			}
			return err
		},
	}
	f := cmd.Flags()
	flags.register(cmd)
	f.IntVar(&flags.timeout, "timeout", 0, "Kill the process after this many seconds (default: no limit)")
	f.StringVar(&stdin, "stdin", "", "Input text, or - to read local stdin")
	f.BoolVar(&stream, "stream", false, "With --json, print newline-delimited events while the process runs")
	f.BoolVarP(&interactive, "interactive", "i", false, "Forward terminal input (use with -t)")
	f.BoolVarP(&tty, "tty", "t", false, "Allocate a remote PTY (use with -i)")
	f.BoolVar(&start, "start", false, "Start the workspace if it is stopped (requires -it)")
	addTransitionTimeout(cmd, &waitTimeout)
	cmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return a.execFlagError(cmd, err)
	})
	return cmd
}

// unexpectedExecArgument reports extra positional arguments before the command.
func unexpectedExecArgument(workspace string, extra, argv []string) error {
	command := append(append([]string{}, extra...), argv...)
	return usageErrorWithHint(
		fmt.Sprintf("Put the remote command after --, for example `kibo exec %s -- %s`.", workspace, shellJoin(command)),
		"unexpected argument %q after the workspace", extra[0])
}

// execFlagError adds a hint when an unknown flag probably belongs to the remote command.
func (a *App) execFlagError(cmd *cobra.Command, err error) error {
	wrapped := wrapUsageError(err)
	if wrapped.Hint != "" || !strings.HasPrefix(err.Error(), "unknown ") {
		return wrapped
	}
	token := ""
	if name, ok := strings.CutPrefix(err.Error(), "unknown flag: "); ok {
		token, _, _ = strings.Cut(name, "=")
	} else if _, tok, ok := strings.Cut(err.Error(), " in "); ok {
		token = tok
	}
	if token == "" {
		return wrapped
	}
	rest := []string{"<command>", token}
	if tail, ok := a.argsAfterWorkspace(cmd, token); ok {
		rest = tail
	}
	wrapped.Hint = fmt.Sprintf("If %s belongs to the remote command, put the command after --, for example `kibo exec <workspace> -- %s`.", token, shellJoin(rest))
	return wrapped
}

// argsAfterWorkspace returns the raw exec arguments after the workspace, up to
// and including the offending token, followed by anything after it.
func (a *App) argsAfterWorkspace(cmd *cobra.Command, token string) ([]string, bool) {
	args := a.rawArgs
	start := -1
	for i, arg := range args {
		if arg == "exec" {
			start = i + 1
			break
		}
	}
	if start < 0 {
		return nil, false
	}
	args = args[start:]
	found := -1
	for i, arg := range args {
		if arg == token || (strings.HasPrefix(token, "--") && strings.HasPrefix(arg, token+"=")) {
			found = i
			break
		}
	}
	if found < 0 {
		return nil, false
	}
	// The workspace is the first positional before the offending token.
	workspace := -1
	for i := 0; i < found; i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			workspace = i
			break
		}
		if name, ok := strings.CutPrefix(arg, "--"); ok && !strings.Contains(name, "=") {
			if f := cmd.Flags().Lookup(name); f != nil && f.NoOptDefVal == "" {
				i++
			}
		}
	}
	return args[workspace+1:], true
}

// shellJoin renders words as a command line, quoting any that need it.
func shellJoin(words []string) string {
	quoted := make([]string, len(words))
	for i, word := range words {
		if word == "" || strings.ContainsAny(word, " \t\n'\"$&|;<>()*?\\") && !(strings.HasPrefix(word, "<") && strings.HasSuffix(word, ">")) {
			word = "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
		}
		quoted[i] = word
	}
	return strings.Join(quoted, " ")
}

func loginShellArgv() []string {
	return []string{"/bin/sh", "-lc", "if command -v bash >/dev/null 2>&1; then exec bash -l; else exec sh -l; fi"}
}

func missingExecCommand() error {
	return usageErrorWithHint("Pass -- <command> after the workspace, for example `kibo exec wks_123 -- pwd`.", "command is required")
}

func parseExecEnv(entries []string) (map[string]string, error) {
	if len(entries) == 0 {
		return nil, nil
	}
	env := make(map[string]string, len(entries))
	for _, entry := range entries {
		name, value, ok := strings.Cut(entry, "=")
		if !ok || name == "" || strings.ContainsAny(name, " \t\r\n\x00") || strings.ContainsRune(value, 0) {
			return nil, usageError("invalid --env entry: expected KEY=VALUE")
		}
		env[name] = value
	}
	return env, nil
}

// runExec runs a command and passes its output on as it arrives.
func (a *App) runExec(ctx context.Context, command *kibotos.Command) error {
	command.Stdout, command.Stderr = a.stdout, a.stderr
	err := command.Run(ctx)
	if exit := (*kibotos.ExitError)(nil); errors.As(err, &exit) {
		if reason := exit.TerminationReason; reason == kibotos.TerminationReasonOutOfMemory || reason == kibotos.TerminationReasonMemorySaturated {
			a.printer().Warnf("the command was killed because the workspace ran out of memory")
		}
		return processResult(exit.ProcessState)
	}
	return err
}

// maxJSONOutput limits what one JSON result holds of each output stream.
const maxJSONOutput = 8 << 20

// limitedBuffer keeps the first maxJSONOutput bytes.
type limitedBuffer struct {
	bytes.Buffer
	truncated bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := maxJSONOutput - b.Len(); len(p) > room {
		b.truncated = true
		b.Buffer.Write(p[:room])
	} else {
		b.Buffer.Write(p)
	}
	return len(p), nil
}

// execJSON runs a command and prints one JSON object with its output.
func (a *App) execJSON(ctx context.Context, command *kibotos.Command) error {
	var stdout, stderr limitedBuffer
	command.Stdout, command.Stderr = &stdout, &stderr
	err := command.Run(ctx)
	state := command.State
	if state == nil || (err != nil && state.Success() && state.LostOutput == 0) {
		return err
	}
	if err := a.printer().JSON(struct {
		processExit
		Stdout     string `json:"stdout"`
		Stderr     string `json:"stderr"`
		Truncated  bool   `json:"truncated"`
		DurationMS int64  `json:"duration_ms"`
	}{
		viewProcessExit(state), stdout.String(), stderr.String(),
		stdout.truncated || stderr.truncated || state.LostOutput > 0, state.Duration.Milliseconds(),
	}); err != nil {
		return err
	}
	return processResult(state)
}

// execEvents runs a command and prints one JSON object per line: started,
// stdout and stderr with a piece of the output, and exited.
func (a *App) execEvents(ctx context.Context, command *kibotos.Command) error {
	events := &eventWriter{encoder: json.NewEncoder(a.stdout)}
	stdout, stderr := &textEvents{events: events, name: "stdout"}, &textEvents{events: events, name: "stderr"}
	command.Stdout, command.Stderr = stdout, stderr
	events.Lock() // output waits until the started event was printed
	err := command.Start(ctx)
	if err == nil {
		err = events.encode("started", map[string]any{"pid": command.Process.PID})
	}
	events.Unlock()
	if command.Process == nil {
		return err
	}
	if err == nil {
		err = command.Wait(ctx)
	}
	state := command.State
	if state == nil {
		// Cancelled, or nobody reads the events any more.
		stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_ = command.Process.Kill(stop)
		return err
	}
	if state.Success() && state.LostOutput == 0 && err != nil {
		return err
	}
	for _, output := range []*textEvents{stdout, stderr} {
		if err := output.flush(); err != nil {
			return err
		}
	}
	if err := events.encode("exited", struct {
		processExit
		DurationMS int64 `json:"duration_ms"`
	}{viewProcessExit(state), state.Duration.Milliseconds()}); err != nil {
		return err
	}
	return processResult(state)
}

type eventWriter struct {
	sync.Mutex
	encoder *json.Encoder
}

func (w *eventWriter) encode(name string, data any) error {
	return w.encoder.Encode(struct {
		Type string `json:"type"`
		Data any    `json:"data"`
	}{name, data})
}

// textEvents turns one output stream into events. A character that was split
// between two pieces is kept together.
type textEvents struct {
	events *eventWriter
	name   string
	rest   []byte
}

func (t *textEvents) Write(p []byte) (int, error) {
	t.rest = append(t.rest, p...)
	end := len(t.rest)
	for i := 1; i < utf8.UTFMax && i <= len(t.rest); i++ {
		if b := t.rest[len(t.rest)-i]; utf8.RuneStart(b) {
			if !utf8.FullRune(t.rest[len(t.rest)-i:]) {
				end -= i
			}
			break
		}
	}
	return len(p), t.send(end)
}

func (t *textEvents) flush() error { return t.send(len(t.rest)) }

func (t *textEvents) send(n int) error {
	if n == 0 {
		return nil
	}
	data := string(t.rest[:n])
	t.rest = append(t.rest[:0], t.rest[n:]...)
	t.events.Lock()
	defer t.events.Unlock()
	return t.events.encode(t.name, map[string]string{"data": data})
}
