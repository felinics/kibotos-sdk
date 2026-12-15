package cli

import (
	"os"
	"strings"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

func (a *App) newShellCmd() *cobra.Command {
	var flags kibotos.ExecRequest
	var env []string
	var start bool
	var waitTimeout string
	cmd := &cobra.Command{
		Use:     "shell [workspace]",
		Short:   "Open an interactive shell inside a workspace",
		Example: "  kibo shell\n  kibo shell wks_123 --start --no-input",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			req := flags
			req.Argv = loginShellArgv()
			var err error
			req.Env, err = parseExecEnv(env)
			if err != nil {
				return err
			}
			for _, flag := range []struct{ name, value string }{{"workdir", req.WorkingDir}, {"user", req.User}} {
				if err := validateNonEmptyFlag(cmd, flag.name, flag.value); err != nil {
					return err
				}
				if strings.ContainsRune(flag.value, 0) {
					return usageError("--%s cannot contain a NUL byte", flag.name)
				}
			}
			timeout, err := transitionTimeout(waitTimeout)
			if err != nil {
				return err
			}
			ref := strings.TrimSpace(firstArg(args))
			if ref == "" && !a.isInteractive() {
				return missingWorkspaceRef()
			}
			if a.printer().IsJSON() {
				return usageErrorWithHint("Use terminal output for shell, or use `kibo exec --json` to run a command.", "shell cannot be combined with JSON output")
			}
			if err := requirePTY("shell"); err != nil {
				return err
			}
			terminal, ok := a.stdin.(*os.File)
			if !ok || !term.IsTerminal(int(terminal.Fd())) {
				return usageErrorWithHint("Run shell with terminal stdin, or use `kibo exec` to run a command.", "shell requires a terminal on stdin")
			}
			client, _, err := a.requireClient()
			if err != nil {
				return err
			}
			id, _, err := a.resolveSessionWorkspace(cmd.Context(), client, ref, start, timeout)
			if err != nil {
				return err
			}
			return a.runPTY(cmd.Context(), client, id, req, terminal)
		},
	}
	f := cmd.Flags()
	f.StringVar(&flags.WorkingDir, "workdir", "", "Working directory inside the workspace")
	f.StringVar(&flags.User, "user", "", "Run as this workspace user")
	f.StringArrayVar(&env, "env", nil, "Environment variable (KEY=VALUE, repeatable)")
	f.BoolVar(&start, "start", false, "Start the workspace if it is stopped")
	addTransitionTimeout(cmd, &waitTimeout)
	return cmd
}
