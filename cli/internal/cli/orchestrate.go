package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/felinics/kibotos-sdk/cli/internal/prompt"
	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"
)

func (a *App) stopWorkspaceAndWait(ctx context.Context, client *kibotos.Client, ws *kibotos.Workspace, force bool, timeout time.Duration) (*kibotos.Workspace, error) {
	p := a.printer()
	p.Statusf("Stopping workspace %s...", ws.ID)
	var params *kibotos.StopWorkspaceParams
	if force {
		params = &kibotos.StopWorkspaceParams{Force: true}
	}
	stopping, err := client.Workspaces.Stop(ctx, ws.ID, params)
	if err != nil {
		return nil, err
	}
	return a.waitForWorkspaceStatus(ctx, client, stopping, kibotos.WorkspaceStatusStopped, timeout)
}

func (a *App) startWorkspaceAndWait(ctx context.Context, client *kibotos.Client, ws *kibotos.Workspace, timeout time.Duration) (*kibotos.Workspace, error) {
	return a.startWorkspace(ctx, client, ws, nil, true, timeout)
}

func (a *App) startWorkspace(ctx context.Context, client *kibotos.Client, ws *kibotos.Workspace, params *kibotos.StartWorkspaceParams, shouldWait bool, timeout time.Duration) (*kibotos.Workspace, error) {
	p := a.printer()
	p.Statusf("Starting workspace %s...", ws.ID)
	starting, err := client.Workspaces.Start(ctx, ws.ID, params)
	if err != nil || !shouldWait {
		return starting, err
	}
	return a.waitForWorkspaceStatus(ctx, client, starting, kibotos.WorkspaceStatusAvailable, timeout)
}

func (a *App) restartWorkspaceAndWait(ctx context.Context, client *kibotos.Client, ws *kibotos.Workspace, force, shouldWait bool, timeout time.Duration) (*kibotos.Workspace, error) {
	stopped, err := a.stopWorkspaceAndWait(ctx, client, ws, force, timeout)
	if err != nil {
		return nil, err
	}
	return a.startWorkspace(ctx, client, stopped, nil, shouldWait, timeout)
}

func (a *App) withStoppedWorkspace(ctx context.Context, client *kibotos.Client, ws *kibotos.Workspace, action string, restart bool, timeout time.Duration, mutate func() (*kibotos.Workspace, error)) (*kibotos.Workspace, error) {
	if ws.Status != kibotos.WorkspaceStatusAvailable || (!restart && !a.isInteractive()) {
		return mutate()
	}
	if !restart {
		message := fmt.Sprintf("Workspace %s is running. Stop, %s, and start it again?", resourceLabel(ws.ID, ws.Name), action)
		if err := a.confirmTransition(message); err != nil {
			return nil, err
		}
	}
	if _, err := a.stopWorkspaceAndWait(ctx, client, ws, false, timeout); err != nil {
		return nil, err
	}
	a.printer().Statusf("Applying changes to workspace %s...", ws.ID)
	updated, err := mutate()
	if err != nil {
		return nil, err
	}
	return a.startWorkspaceAndWait(ctx, client, updated, timeout)
}

func (a *App) confirmTransition(message string) error {
	ok, err := a.prompter().Confirm(message, true)
	if err != nil {
		return err
	}
	if !ok {
		return prompt.ErrCancelled
	}
	return nil
}

// workspaceState loads the workspace only when an operation needs more than its ID.
func workspaceState(ctx context.Context, client *kibotos.Client, id string, picked *kibotos.Workspace, needed bool) (*kibotos.Workspace, error) {
	if picked != nil {
		return picked, nil
	}
	if needed {
		return client.Workspaces.Get(ctx, id)
	}
	return &kibotos.Workspace{ID: id}, nil
}

func addTransitionTimeout(cmd *cobra.Command, raw *string) {
	cmd.Flags().StringVar(raw, "wait-timeout", fmt.Sprintf("%ds", defaultWaitTimeoutSeconds), "Maximum duration for each workspace transition (e.g. 5m, 300)")
}

func transitionTimeout(raw string) (time.Duration, error) {
	seconds, err := parseDurationSeconds(raw, "wait-timeout")
	return time.Duration(seconds) * time.Second, err
}

// Restart always waits for the stop even with --no-wait.
func resolveRestartWait(cmd *cobra.Command, wait, noWait bool, raw string) (bool, time.Duration, error) {
	shouldWait, timeout, err := resolveWait(cmd, wait, noWait, raw)
	if shouldWait || err != nil {
		return shouldWait, timeout, err
	}
	timeout, err = transitionTimeout(raw)
	return false, timeout, err
}

func (a *App) waitForWorkspaceStatus(ctx context.Context, client *kibotos.Client, ws *kibotos.Workspace, status kibotos.WorkspaceStatus, timeout time.Duration) (*kibotos.Workspace, error) {
	if ws.Status == status {
		return ws, nil
	}
	return a.waitWorkspace(ctx, client, ws.ID, []kibotos.WorkspaceStatus{status}, timeout)
}

func joinStatuses[T ~string](st []T) []string {
	out := make([]string, len(st))
	for i, s := range st {
		out[i] = string(s)
	}
	return out
}

// waitWorkspace waits for a workspace to reach one of st, showing progress and
// recording the target so error hints can name the resource. The target stays
// set on error for classifyError.
func (a *App) waitWorkspace(ctx context.Context, c *kibotos.Client, id string, st []kibotos.WorkspaceStatus, timeout time.Duration) (*kibotos.Workspace, error) {
	names := joinStatuses(st)
	a.activeWait = &waitTarget{Kind: kibotos.ResourceKindWorkspace, ID: id, Statuses: names}
	target := strings.Join(names, " or ")
	stopSpin := a.printer().StartSpinner(fmt.Sprintf("Waiting for workspace %s to reach %s...", id, target))
	ws, err := c.Workspaces.Wait(ctx, id, kibotos.WaitWorkspaceParams{Statuses: st, Timeout: timeout})
	if err != nil {
		stopSpin(fmt.Sprintf("Workspace %s did not reach %s", id, target), false)
		return nil, err
	}
	a.activeWait = nil
	if ws.Status == kibotos.WorkspaceStatusFailed {
		stopSpin(fmt.Sprintf("Workspace %s failed", id), false)
	} else {
		stopSpin(fmt.Sprintf("Workspace %s is %s", id, ws.Status), true)
	}
	return ws, nil
}

// waitVolume is the volume counterpart of waitWorkspace.
func (a *App) waitVolume(ctx context.Context, c *kibotos.Client, id string, st []kibotos.VolumeStatus, timeout time.Duration) (*kibotos.Volume, error) {
	names := joinStatuses(st)
	a.activeWait = &waitTarget{Kind: kibotos.ResourceKindVolume, ID: id, Statuses: names}
	target := strings.Join(names, " or ")
	stopSpin := a.printer().StartSpinner(fmt.Sprintf("Waiting for volume %s to reach %s...", id, target))
	vol, err := c.Volumes.Wait(ctx, id, kibotos.WaitVolumeParams{Statuses: st, Timeout: timeout})
	if err != nil {
		stopSpin(fmt.Sprintf("Volume %s did not reach %s", id, target), false)
		return nil, err
	}
	a.activeWait = nil
	if vol.Status == kibotos.VolumeStatusFailed {
		stopSpin(fmt.Sprintf("Volume %s failed", id), false)
	} else {
		stopSpin(fmt.Sprintf("Volume %s is %s", id, vol.Status), true)
	}
	return vol, nil
}

// pollTimeout converts an expired poll deadline into a typed wait timeout.
// Cancellation and other errors are returned unchanged.
func (a *App) pollTimeout(ctx context.Context, err error, kind kibotos.ResourceKind, id, target, last string, timeout time.Duration) error {
	if err == nil || errors.Is(err, context.Canceled) {
		return err
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return &kibotos.WaitTimeoutError{Kind: kind, ID: id, Statuses: []string{target}, LastStatus: last, Timeout: timeout}
	}
	return err
}

func parseWorkspaceStatuses(raw []string) ([]kibotos.WorkspaceStatus, error) {
	var out []kibotos.WorkspaceStatus
	for _, r := range raw {
		s, err := validateWorkspaceStatus(r)
		if err != nil {
			return nil, err
		}
		if s != "" {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil, errNoStatus()
	}
	return out, nil
}

func parseVolumeStatuses(raw []string) ([]kibotos.VolumeStatus, error) {
	var out []kibotos.VolumeStatus
	for _, r := range raw {
		s, err := validateVolumeStatus(r)
		if err != nil {
			return nil, err
		}
		if s != "" {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil, errNoStatus()
	}
	return out, nil
}

func errNoStatus() error {
	return usageErrorWithHint("Pass --status with one or more statuses, for example --status available,stopped.", "--status must include at least one status")
}
