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
	a.printer().Progressf("Stopping workspace %s...", ws.ID)
	opts := []kibotos.RequestOption{kibotos.WithoutWait()}
	if force {
		opts = append(opts, kibotos.WithForce())
	}
	if err := ws.Stop(ctx, opts...); err != nil {
		return nil, err
	}
	return a.waitForWorkspaceStatus(ctx, client, ws, kibotos.WorkspaceStatusStopped, timeout)
}

func (a *App) startWorkspace(ctx context.Context, client *kibotos.Client, ws *kibotos.Workspace, opts []kibotos.RequestOption, shouldWait bool, timeout time.Duration) (*kibotos.Workspace, error) {
	a.printer().Progressf("Starting workspace %s...", ws.ID)
	if err := ws.Start(ctx, append(opts, kibotos.WithoutWait())...); err != nil || !shouldWait {
		return ws, err
	}
	return a.waitForWorkspaceStatus(ctx, client, ws, kibotos.WorkspaceStatusAvailable, timeout)
}

// restartTimeout returns the options for the start that follows a stop of ws. A
// start without a timeout sets one hour, so a workspace that never expires would
// begin to expire. Call it before the stop, which clears the timeout of ws.
func restartTimeout(ws *kibotos.Workspace) []kibotos.RequestOption {
	if ws.Timeout != nil {
		return nil
	}
	return []kibotos.RequestOption{kibotos.WithStartTimeout(kibotos.Timeout{Seconds: kibotos.NoTimeout})}
}

// restartOptions control one stop-then-start sequence. Applied reports that a
// change (such as a Pack list) is already saved, which changes the recovery hint
// when the stop fails. Wait covers only the final wait for available; the stop
// is always awaited.
type restartOptions struct {
	Start   []kibotos.RequestOption
	Force   bool
	Applied bool
	Wait    bool
	Timeout time.Duration
}

// restartWorkspaceAndWait stops a running workspace, waits for stopped, and
// starts it again. Failures carry the transition phase and a recovery hint.
func (a *App) restartWorkspaceAndWait(ctx context.Context, client *kibotos.Client, ws *kibotos.Workspace, opts restartOptions) (*kibotos.Workspace, error) {
	start := opts.Start
	if len(start) == 0 {
		start = restartTimeout(ws)
	}
	stopped, err := a.stopWorkspaceAndWait(ctx, client, ws, opts.Force, opts.Timeout)
	if err != nil {
		return nil, a.transitionFailureFor(ctx, client, err, ws, "stop", opts.Applied, true)
	}
	started, err := a.startWorkspace(ctx, client, stopped, start, opts.Wait, opts.Timeout)
	if err != nil {
		return nil, a.transitionFailureFor(ctx, client, err, ws, "start", opts.Applied, true)
	}
	return started, nil
}

// workspaceChange describes the mutation a transition wraps. Clears is the
// question to ask when the change discards data (it also makes the single
// transition question default to No).
type workspaceChange struct {
	Action string
	Clears string
}

// transitionOptions control one implicit stop, apply and start sequence.
// Restart is the explicit opt-in; Wait covers only the final wait for available.
type transitionOptions struct {
	Restart, Wait bool
	Timeout       time.Duration
}

// willTransition reports whether a change must stop a running workspace first.
// Callers finish every local check before asking, so a declined or invalid
// request never reaches the API.
func (a *App) willTransition(ws *kibotos.Workspace, restart bool) bool {
	return ws.Status == kibotos.WorkspaceStatusAvailable && (restart || a.isInteractive())
}

// withStoppedWorkspace applies a change that needs a stopped workspace. A
// running workspace is stopped, changed and started again only with consent:
// --restart, or one terminal question. --yes never answers that question.
func (a *App) withStoppedWorkspace(ctx context.Context, client *kibotos.Client, ws *kibotos.Workspace, change workspaceChange, opts transitionOptions, mutate func(*kibotos.Workspace) error) (*kibotos.Workspace, error) {
	if !a.willTransition(ws, opts.Restart) {
		return ws, mutate(ws)
	}
	clears := change.Clears != ""
	if !opts.Restart {
		message := fmt.Sprintf("Workspace %s is running. Stop it, %s, and start it again?", workspaceLabel(ws), change.Action)
		if err := a.confirmTransition(message, clears); err != nil {
			return nil, err
		}
	} else if clears {
		ok, err := a.confirmDestructive(change.Clears)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, prompt.ErrCancelled
		}
	}
	start := restartTimeout(ws)
	if _, err := a.stopWorkspaceAndWait(ctx, client, ws, false, opts.Timeout); err != nil {
		return nil, a.transitionFailure(ctx, client, err, ws, "stop", false)
	}
	a.printer().Progressf("Applying changes to workspace %s...", ws.ID)
	if err := mutate(ws); err != nil {
		return nil, a.transitionFailure(ctx, client, err, ws, "apply", false)
	}
	started, err := a.startWorkspace(ctx, client, ws, start, opts.Wait, opts.Timeout)
	if err != nil {
		return nil, a.transitionFailure(ctx, client, err, ws, "start", true)
	}
	return started, nil
}

// confirmTransition asks the single question for an implicit transition.
// A destructive question defaults to No; --yes does not answer either kind.
func (a *App) confirmTransition(message string, destructive bool) error {
	ok, err := a.prompter().Confirm(message, !destructive)
	if err != nil {
		return err
	}
	if !ok {
		return prompt.ErrCancelled
	}
	return nil
}

// transitionFailure wraps a failure in the middle of a stop, apply and start
// sequence. It reads the workspace once so the error and its hint can state the
// current status and the command that recovers. phase is stop, apply or start;
// applied reports whether the change is already saved.
func (a *App) transitionFailure(ctx context.Context, client *kibotos.Client, err error, ws *kibotos.Workspace, phase string, applied bool) error {
	return a.transitionFailureFor(ctx, client, err, ws, phase, applied, false)
}

// transitionFailureFor is transitionFailure for a caller that may itself be
// the recovery. When rerunStarts is true (ws restart), rerunning the command
// on a stopped workspace starts it, so the hint does not say it stays stopped.
func (a *App) transitionFailureFor(ctx context.Context, client *kibotos.Client, err error, ws *kibotos.Workspace, phase string, applied, rerunStarts bool) error {
	// A cancelled context must not stop the status lookup.
	lookup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	var snapshot *kibotos.ResourceSnapshot
	status := "unknown"
	if cur, getErr := client.Workspaces.Get(lookup, ws.ID); getErr == nil && cur != nil {
		status = string(cur.Status)
		snapshot = &kibotos.ResourceSnapshot{Kind: kibotos.ResourceKindWorkspace, ID: ws.ID, Status: status, Zone: cur.Zone, Failure: cur.Failure}
	}
	state := "is " + status
	if status == "unknown" {
		state = "has an unknown status"
	}
	var hint string
	switch {
	case phase == "stop" && applied:
		hint = fmt.Sprintf("The Pack changes were saved and take effect on the next start. Workspace %s %s. Restart it with `kibo ws restart %s`.", ws.ID, state, ws.ID)
	case phase == "stop" && errors.Is(err, context.Canceled):
		hint = fmt.Sprintf("No changes were applied. Workspace %s %s. If it stopped, start it again with `kibo ws start %s`.", ws.ID, state, ws.ID)
	case phase == "stop" && status == string(kibotos.WorkspaceStatusStopped) && rerunStarts:
		hint = fmt.Sprintf("No changes were applied. Workspace %s is stopped. Start it with `kibo ws start %s`.", ws.ID, ws.ID)
	case phase == "stop" && status == string(kibotos.WorkspaceStatusStopped):
		hint = fmt.Sprintf("No changes were applied. Workspace %s is stopped. Rerunning the command leaves it stopped, so start it with `kibo ws start %s` afterwards.", ws.ID, ws.ID)
	case phase == "stop":
		hint = fmt.Sprintf("No changes were applied. Workspace %s %s. Check it with `kibo ws get %s` and rerun the command.", ws.ID, state, ws.ID)
	case phase == "apply" && errors.Is(err, context.Canceled):
		hint = fmt.Sprintf("Workspace %s is stopped. The change may not have been applied; check with `kibo ws get %s`. Start the workspace with `kibo ws start %s` when you are done.", ws.ID, ws.ID, ws.ID)
	case phase == "apply":
		hint = fmt.Sprintf("Workspace %s is stopped and the change was not applied. Fix the problem and rerun the command, or start the workspace with `kibo ws start %s`.", ws.ID, ws.ID)
	case !applied && status == string(kibotos.WorkspaceStatusStarting):
		hint = fmt.Sprintf("Workspace %s is still starting. Wait for it with `kibo ws wait %s`.", ws.ID, ws.ID)
	case !applied && status == string(kibotos.WorkspaceStatusAvailable):
		hint = fmt.Sprintf("Workspace %s is available.", ws.ID)
	case !applied:
		hint = fmt.Sprintf("Workspace %s %s. Start it with `kibo ws start %s`.", ws.ID, state, ws.ID)
	case status == string(kibotos.WorkspaceStatusStarting):
		hint = fmt.Sprintf("The change was applied; workspace %s is still starting. Wait for it with `kibo ws wait %s`.", ws.ID, ws.ID)
	case status == string(kibotos.WorkspaceStatusAvailable):
		hint = fmt.Sprintf("The change was applied and workspace %s is available.", ws.ID)
	default:
		hint = fmt.Sprintf("The change was applied, but workspace %s %s. Start it with `kibo ws start %s`.", ws.ID, state, ws.ID)
	}
	return &errorWithHint{Err: err, Hint: hint, Resource: snapshot, Transition: &transitionInfo{Phase: phase, ChangesApplied: applied}}
}

// workspaceState loads the workspace only when an operation needs more than its ID.
func workspaceState(ctx context.Context, client *kibotos.Client, id string, picked *kibotos.Workspace, needed bool) (*kibotos.Workspace, error) {
	if picked != nil {
		return picked, nil
	}
	if needed {
		return client.Workspaces.Get(ctx, id)
	}
	return client.Workspaces.Ref(id), nil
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
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ws := c.Workspaces.Ref(id)
	if err := ws.Wait(waitCtx, st...); err != nil {
		stopSpin(fmt.Sprintf("Workspace %s did not reach %s", id, target), false)
		return nil, waitError(err, timeout)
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
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	vol, err := c.Volumes.Wait(waitCtx, id, st...)
	if err != nil {
		stopSpin(fmt.Sprintf("Volume %s did not reach %s", id, target), false)
		return nil, waitError(err, timeout)
	}
	a.activeWait = nil
	if vol.Status == kibotos.VolumeStatusFailed {
		stopSpin(fmt.Sprintf("Volume %s failed", id), false)
	} else {
		stopSpin(fmt.Sprintf("Volume %s is %s", id, vol.Status), true)
	}
	return vol, nil
}

// waitError puts the limit the user gave into a timeout, instead of the time
// that was measured.
func waitError(err error, limit time.Duration) error {
	var timeout *kibotos.WaitTimeoutError
	if errors.As(err, &timeout) {
		timeout.Timeout = limit
	}
	return err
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
