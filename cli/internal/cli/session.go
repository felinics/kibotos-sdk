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

// pickSessionWorkspace resolves ref, or shows the session picker when it is
// empty. An explicit name resolves exactly like its ID; the state filter and
// order apply to the picker only.
func (a *App) pickSessionWorkspace(ctx context.Context, client *kibotos.Client, ref, title string) (string, *kibotos.Workspace, error) {
	if strings.TrimSpace(ref) == "" {
		if !a.isInteractive() {
			return "", nil, missingWorkspaceRef()
		}
		return a.pickWorkspace(ctx, client, sessionEligible, sessionEmptyMessage, title, compareSessionWorkspaces)
	}
	return a.resolveWorkspace(ctx, client, ref, nil, sessionEmptyMessage, title)
}

// awaitSessionWorkspace waits out a starting or creating workspace without
// asking, and rejects one that is stopping. Other statuses pass through.
func (a *App) awaitSessionWorkspace(ctx context.Context, client *kibotos.Client, ws *kibotos.Workspace, command string, timeout time.Duration) (*kibotos.Workspace, error) {
	switch ws.Status {
	case kibotos.WorkspaceStatusStarting, kibotos.WorkspaceStatusCreating:
		return a.waitForWorkspaceStatus(ctx, client, ws, kibotos.WorkspaceStatusAvailable, timeout)
	case kibotos.WorkspaceStatusStopping:
		return nil, &CLIError{
			ExitCode: ExitError,
			Code:     "invalid_state",
			Message:  fmt.Sprintf("workspace %s is stopping", ws.ID),
			Hint:     fmt.Sprintf("Wait for it to stop, then run `kibo %s <workspace> --start`.", command),
		}
	}
	return ws, nil
}

// resolveSessionWorkspace returns an available workspace for shell and exec -it.
// A stopped workspace starts only with --start or one [Y/n] answer in a
// terminal; --yes never answers that question.
func (a *App) resolveSessionWorkspace(ctx context.Context, client *kibotos.Client, ref string, start bool, timeout time.Duration) (string, *kibotos.Workspace, error) {
	id, ws, err := a.pickSessionWorkspace(ctx, client, ref, "Select a workspace for the shell:")
	if err != nil {
		return "", nil, err
	}
	if ws, err = workspaceState(ctx, client, id, ws, true); err != nil {
		return "", nil, err
	}
	if ws, err = a.awaitSessionWorkspace(ctx, client, ws, "shell", timeout); err != nil {
		return "", nil, err
	}
	switch ws.Status {
	case kibotos.WorkspaceStatusAvailable:
		return id, ws, nil
	case kibotos.WorkspaceStatusStopped:
		if !start {
			if !a.isInteractive() {
				return "", nil, &CLIError{ExitCode: ExitError, Code: "invalid_state", Message: "workspace is stopped", Hint: "Pass --start to start the workspace and open a terminal."}
			}
			message := fmt.Sprintf("Workspace %s is stopped. Start it and open shell?", resourceLabel(id, ws.Name))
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
