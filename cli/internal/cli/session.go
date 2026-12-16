package cli

import (
	"context"
	"fmt"
	"strings"
	"time"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"
)

// ptySupported lets tests simulate a platform without Unix PTY support.
var ptySupported = supportsPTY

// requirePTY fails before any terminal check when the platform has no PTY.
func requirePTY(command string) error {
	if ptySupported {
		return nil
	}
	return usageErrorWithHint(
		fmt.Sprintf("Run %s from a Unix terminal, or use `kibo exec -- <command>` without -it.", command),
		"%s requires Unix PTY support", command)
}

// sessionEligible reports whether a workspace can be listed for a terminal or
// desktop session: it is available, or can become available (starting, stopped).
func sessionEligible(w kibotos.Workspace) bool {
	return sessionRank(w) < 3
}

// sessionRank orders eligible workspaces: available, starting, then stopped.
func sessionRank(w kibotos.Workspace) int {
	switch w.Status {
	case kibotos.WorkspaceStatusAvailable:
		return 0
	case kibotos.WorkspaceStatusStarting:
		return 1
	case kibotos.WorkspaceStatusStopped:
		return 2
	}
	return 3
}

func compareSessionWorkspaces(left, right kibotos.Workspace) int {
	return sessionRank(left) - sessionRank(right)
}

const sessionEmptyMessage = "no running or stopped workspaces found"

// sessionKind names the command a session workspace is resolved for, so
// prompts and hints speak about that command rather than a generic shell.
type sessionKind struct {
	// pickerTitle titles the workspace picker.
	pickerTitle string
	// startUsage is the command that starts the workspace itself, for example
	// "kibo shell <workspace> --start".
	startUsage string
	// opens finishes the start question: "Start it and <opens>?".
	opens string
}

var (
	shellSession = sessionKind{
		pickerTitle: "Select a workspace for the shell:",
		startUsage:  "kibo shell <workspace> --start",
		opens:       "open shell",
	}
	execTerminalSession = sessionKind{
		pickerTitle: "Select a workspace for the terminal:",
		startUsage:  "kibo exec <workspace> -it --start",
		opens:       "open a terminal",
	}
	desktopSession = sessionKind{
		pickerTitle: "Select a workspace for desktop:",
		startUsage:  "kibo desktop <workspace> --start",
	}
)

// pickSessionWorkspace resolves ref, or shows the session picker when it is
// empty. An explicit name resolves exactly like its ID; the state filter and
// order apply to the picker only.
func (a *App) pickSessionWorkspace(ctx context.Context, client *kibotos.Client, ref, title string) (string, *kibotos.Workspace, error) {
	if strings.TrimSpace(ref) == "" {
		if !a.isInteractive() {
			return "", nil, missingWorkspaceRef()
		}
		return a.pickWorkspace(withStartHint(ctx), client, sessionEligible, sessionEmptyMessage, title, compareSessionWorkspaces)
	}
	return a.resolveWorkspace(ctx, client, ref, nil, sessionEmptyMessage, title)
}

// awaitSessionWorkspace waits out a starting or creating workspace without
// asking, and rejects one that is stopping. Other statuses pass through.
func (a *App) awaitSessionWorkspace(ctx context.Context, client *kibotos.Client, ws *kibotos.Workspace, kind sessionKind, timeout time.Duration) (*kibotos.Workspace, error) {
	switch ws.Status {
	case kibotos.WorkspaceStatusStarting, kibotos.WorkspaceStatusCreating:
		return a.waitForWorkspaceStatus(ctx, client, ws, kibotos.WorkspaceStatusAvailable, timeout)
	case kibotos.WorkspaceStatusStopping:
		return nil, &CLIError{
			ExitCode: ExitError,
			Code:     "invalid_state",
			Message:  fmt.Sprintf("workspace %s is stopping", ws.ID),
			Hint:     fmt.Sprintf("Wait for it to stop, then run `%s`.", kind.startUsage),
		}
	}
	return ws, nil
}

// resolveSessionWorkspace returns an available workspace for shell and exec -it.
// A stopped or failed workspace starts only with --start or one [Y/n] answer in
// a terminal; --yes never answers that question.
func (a *App) resolveSessionWorkspace(ctx context.Context, client *kibotos.Client, ref string, start bool, timeout time.Duration, kind sessionKind) (string, *kibotos.Workspace, error) {
	id, ws, err := a.pickSessionWorkspace(ctx, client, ref, kind.pickerTitle)
	if err != nil {
		return "", nil, err
	}
	if ws, err = workspaceState(ctx, client, id, ws, true); err != nil {
		return "", nil, err
	}
	if ws, err = a.awaitSessionWorkspace(ctx, client, ws, kind, timeout); err != nil {
		return "", nil, err
	}
	switch {
	case ws.Status == kibotos.WorkspaceStatusAvailable:
		return id, ws, nil
	case startableWorkspace(*ws):
		if !start {
			label := resourceLabel(id, ws.Name)
			if !a.isInteractive() {
				return "", nil, &CLIError{ExitCode: ExitError, Code: "invalid_state",
					Message: fmt.Sprintf("workspace %s is %s", label, ws.Status),
					Hint:    "Pass --start to start the workspace and open a terminal."}
			}
			message := fmt.Sprintf("Workspace %s is %s. Start it and %s?", label, ws.Status, kind.opens)
			if err := a.confirmTransition(message, false); err != nil {
				return "", nil, err
			}
		}
		if ws, err = a.startWorkspace(ctx, client, ws, nil, true, timeout); err != nil {
			return "", nil, err
		}
		return id, ws, nil
	}
	return "", nil, &CLIError{ExitCode: ExitError, Code: "invalid_state", Message: fmt.Sprintf("workspace %s must be available to open a terminal (status: %s)", id, ws.Status)}
}

// validateSessionFlags checks --workdir and --user before any auth or HTTP.
// A flag the command does not define is never reported as changed.
func validateSessionFlags(cmd *cobra.Command, workdir, user string) error {
	for _, flag := range []struct{ name, value string }{{"workdir", workdir}, {"user", user}} {
		if err := validateNonEmptyFlag(cmd, flag.name, flag.value); err != nil {
			return err
		}
		if strings.ContainsRune(flag.value, 0) {
			return usageError("--%s cannot contain a NUL byte", flag.name)
		}
	}
	return nil
}
