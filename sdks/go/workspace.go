package kibotos

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"sync"
	"time"

	v1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/v1"
)

// Workspace is an isolated Linux machine. [WorkspacesService] creates and
// finds them.
//
// The embedded data is what the API said last; it changes only when a method
// of the handle talks to the API. The methods can be called concurrently, but
// do not read the data while [Workspace.Refresh], [Workspace.Wait] or a method
// that changes the workspace runs.
type Workspace struct {
	WorkspaceData

	// Session is the access to the inside of the workspace that the methods
	// and fields of the handle use. It follows the workspace: after a restart
	// it goes on with the new run. [Workspace.OpenSession] opens others.
	Session *Session `json:"-"`
	// Files is the same as Session.Files.
	Files *Files `json:"-"`
	// Desktop is the same as Session.Desktop.
	Desktop *Desktop `json:"-"`

	client *Client
	id     string
	mu     sync.Mutex // guards WorkspaceData
}

// UpdateWorkspaceRequest changes a workspace. Fields that are not set stay as
// they are.
type UpdateWorkspaceRequest struct {
	// Name is the new name: [Some] sets it, [Null] removes it.
	Name Nullable[string] `json:"name,omitzero"`
	// Labels to set. Labels that are not named stay, and nil deletes one.
	Labels map[string]*string `json:"labels,omitzero"`
	// Resources can change while the workspace is stopped or failed. The disk
	// can only grow.
	Resources Resources `json:"resources,omitzero"`
}

// MetricsRequest selects a time range. Without it, [Workspace.Metrics] returns
// the last hour.
type MetricsRequest struct {
	// Start is the beginning of the range.
	Start time.Time
	// End is the end of the range.
	End time.Time
}

// Command prepares a command that runs in w.Session, see [Session.Command].
func (w *Workspace) Command(name string, args ...string) *Command {
	return w.Session.Command(name, args...)
}

// Attach is [Session.Attach] of w.Session.
func (w *Workspace) Attach(ctx context.Context, processID string, from map[Stream]int64) (*Process, error) {
	return w.Session.Attach(ctx, processID, from)
}

// LookupProcess is [Session.LookupProcess] of w.Session.
func (w *Workspace) LookupProcess(ctx context.Context, pid int) (string, error) {
	return w.Session.LookupProcess(ctx, pid)
}

// DialContext connects to a service inside the workspace with w.Session, see
// [Session.DialContext].
func (w *Workspace) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return w.Session.DialContext(ctx, network, address)
}

// ForwardPort is [Session.ForwardPort] of w.Session.
func (w *Workspace) ForwardPort(ctx context.Context, port int, localAddress string) (*PortForward, error) {
	return w.Session.ForwardPort(ctx, port, localAddress)
}

// Refresh loads the current data of the workspace.
func (w *Workspace) Refresh(ctx context.Context, opts ...RequestOption) error {
	return w.change(ctx, opts, func(server string) (*http.Request, error) {
		return v1.NewGetWorkspaceRequest(server, w.id)
	})
}

// Wait waits until the workspace has one of the statuses, by default
// [WorkspaceStatusAvailable]. It waits until the deadline of the context, or
// [DefaultWaitTimeout] if it has none. When the workspace can no longer reach
// any of them, the error matches [IsUnexpectedStatus].
func (w *Workspace) Wait(ctx context.Context, statuses ...WorkspaceStatus) error {
	if err := needID(w.id); err != nil {
		return err
	}
	if len(statuses) == 0 {
		statuses = []WorkspaceStatus{WorkspaceStatusAvailable}
	}
	data, err := wait[WorkspaceData](ctx, w.client, waiter[WorkspaceStatus]{
		kind: ResourceKindWorkspace, id: w.id, statuses: statuses, limit: DefaultWaitTimeout,
		request: func(statuses []WorkspaceStatus, seconds *int) (*http.Request, error) {
			return v1.NewWaitWorkspaceRequest(w.client.server, w.id, &v1.WaitWorkspaceParams{Status: statuses, Timeout: seconds})
		},
		load: func() (*http.Request, error) { return v1.NewGetWorkspaceRequest(w.client.server, w.id) },
	})
	if err != nil {
		if last, ok := ResourceFromError(err); ok && last.Workspace != nil && last.ID == w.id {
			w.update(last.Workspace)
		}
		return err
	}
	w.update(data)
	return nil
}

// Start starts a stopped or failed workspace and waits until it is available.
// [WithStartTimeout] sets when it expires; the default is one hour.
// [WithoutWait] and [WithWaitTimeout] work as for [WorkspacesService.Create].
func (w *Workspace) Start(ctx context.Context, opts ...RequestOption) error {
	options, err := collect(opts, optionWithoutWait, optionWaitTimeout, optionStartTimeout)
	if err != nil {
		return err
	}
	var req v1.StartWorkspaceRequest
	if slices.Contains(options.special, optionStartTimeout) {
		if req.Timeout, err = timeoutInput(options.timeout); err != nil {
			return err
		}
		if req.Timeout == (Timeout{}) {
			req.Timeout.Action = TimeoutActionStop
		}
	}
	return w.move(ctx, options, WorkspaceStatusAvailable, func(server string) (*http.Request, error) {
		return v1.NewStartWorkspaceRequest(server, w.id, nil, req)
	})
}

// Stop stops the workspace and waits until it is stopped. Its files stay; its
// processes end. [WithForce] does not give them time to end.
// [WithoutWait] and [WithWaitTimeout] work as for [WorkspacesService.Create].
func (w *Workspace) Stop(ctx context.Context, opts ...RequestOption) error {
	options, err := collect(opts, optionWithoutWait, optionWaitTimeout, optionForce)
	if err != nil {
		return err
	}
	return w.move(ctx, options, WorkspaceStatusStopped, func(server string) (*http.Request, error) {
		return v1.NewStopWorkspaceRequest(server, w.id, nil, v1.StopWorkspaceRequest{Force: options.force})
	})
}

// Delete deletes the workspace and its files. It returns before that is done;
// [Workspace.Wait] cannot see the end, because the workspace is gone then.
func (w *Workspace) Delete(ctx context.Context, opts ...RequestOption) error {
	defer w.Session.reset()
	return w.change(ctx, opts, func(server string) (*http.Request, error) {
		return v1.NewDeleteWorkspaceRequest(server, w.id)
	})
}

// Update changes the name, the labels or the resources of the workspace.
func (w *Workspace) Update(ctx context.Context, req UpdateWorkspaceRequest, opts ...RequestOption) error {
	body, err := jsonBody(req)
	if err != nil {
		return err
	}
	return w.change(ctx, opts, func(server string) (*http.Request, error) {
		return v1.NewUpdateWorkspaceRequestWithBody(server, w.id, jsonType, body)
	})
}

// SetTimeout sets when the workspace expires, counted from now. Use
// Timeout{Seconds: [NoTimeout]} to turn the expiration off.
func (w *Workspace) SetTimeout(ctx context.Context, timeout Timeout, opts ...RequestOption) error {
	timeout, err := timeoutInput(timeout)
	if err != nil {
		return err
	}
	return w.change(ctx, opts, func(server string) (*http.Request, error) {
		return v1.NewSetWorkspaceTimeoutRequest(server, w.id, nil, timeout)
	})
}

// SetNetwork replaces the outbound network policy.
func (w *Workspace) SetNetwork(ctx context.Context, req SetNetworkRequest, opts ...RequestOption) error {
	return w.change(ctx, opts, func(server string) (*http.Request, error) {
		return v1.NewSetWorkspaceNetworkRequest(server, w.id, nil, req)
	})
}

// SetPacks replaces the Packs of the workspace. The change takes effect on the
// next start.
func (w *Workspace) SetPacks(ctx context.Context, packs []PackRef, opts ...RequestOption) error {
	return w.change(ctx, opts, func(server string) (*http.Request, error) {
		return v1.NewSetWorkspacePacksRequest(server, w.id, v1.SetWorkspacePacksRequest{Packs: list(packs)})
	})
}

// SetVolumes replaces all volumes of a stopped or failed workspace. Volumes
// that are not in the list are detached and keep their data.
func (w *Workspace) SetVolumes(ctx context.Context, volumes []VolumeMount, opts ...RequestOption) error {
	return w.change(ctx, opts, func(server string) (*http.Request, error) {
		return v1.NewSetWorkspaceVolumesRequest(server, w.id, v1.SetWorkspaceVolumesRequest{Volumes: list(volumes)})
	})
}

// AttachVolume adds a volume to a stopped or failed workspace and keeps the
// others. For a volume that is attached already, it changes where and how it is
// mounted.
//
// It loads the volumes and then replaces the list, so that a change made at the
// same time can be lost.
func (w *Workspace) AttachVolume(ctx context.Context, volume VolumeMount, opts ...RequestOption) error {
	return w.changeVolumes(ctx, opts, func(volumes []VolumeMount) ([]VolumeMount, error) {
		if i := slices.IndexFunc(volumes, func(v VolumeMount) bool { return v.ID == volume.ID }); i >= 0 {
			volumes[i] = volume
			return volumes, nil
		}
		return append(volumes, volume), nil
	})
}

// DetachVolume removes one volume from a stopped or failed workspace and keeps
// the others. The volume keeps its data. It is an error if the volume is not
// attached to the workspace.
//
// It loads the volumes and then replaces the list, so that a change made at the
// same time can be lost.
func (w *Workspace) DetachVolume(ctx context.Context, volumeID string, opts ...RequestOption) error {
	return w.changeVolumes(ctx, opts, func(volumes []VolumeMount) ([]VolumeMount, error) {
		rest := slices.DeleteFunc(volumes, func(v VolumeMount) bool { return v.ID == volumeID })
		if len(rest) == len(volumes) {
			return nil, fmt.Errorf("kibotos: volume %q is not attached to workspace %s", volumeID, w.id)
		}
		return rest, nil
	})
}

// changeVolumes replaces the volumes by what edit makes of the present ones.
// The API has requests for a single volume, but these drop all others.
func (w *Workspace) changeVolumes(ctx context.Context, opts []RequestOption, edit func([]VolumeMount) ([]VolumeMount, error)) error {
	if err := w.Refresh(ctx, opts...); err != nil {
		return err
	}
	var volumes []VolumeMount
	for _, v := range w.data().Volumes {
		volumes = append(volumes, VolumeMount(v))
	}
	volumes, err := edit(volumes)
	if err != nil {
		return err
	}
	return w.SetVolumes(ctx, volumes, opts...)
}

// SetDirectories replaces the paths that are mounted from the writable layer.
// The change takes effect on the next start. It fails with a conflict if
// somebody else changed them since the data of the handle was loaded.
func (w *Workspace) SetDirectories(ctx context.Context, directories []string, opts ...RequestOption) error {
	if w.data().DirectoriesRevision == 0 {
		if err := w.Refresh(ctx, opts...); err != nil {
			return err
		}
	}
	return w.change(ctx, opts, func(server string) (*http.Request, error) {
		return v1.NewSetWorkspaceDirectoriesRequest(server, w.id, nil, v1.SetWorkspaceDirectoriesRequest{
			Directories: list(directories), ExpectedDirectoriesRevision: w.data().DirectoriesRevision,
		})
	})
}

// Metrics returns the resource usage of the workspace over time.
func (w *Workspace) Metrics(ctx context.Context, req MetricsRequest, opts ...RequestOption) (*WorkspaceMetrics, error) {
	if err := needID(w.id); err != nil {
		return nil, err
	}
	return fetch[WorkspaceMetrics](ctx, w.client, opts)(v1.NewGetWorkspaceMetricsRequest(w.client.server, w.id, &v1.GetWorkspaceMetricsParams{
		Start: optional(req.Start), End: optional(req.End),
	}))
}

// Expose creates a public HTTPS address for a TCP port of the workspace. It
// expires after ttl; zero stands for the default of one hour. Anyone who
// has the address can use it.
func (w *Workspace) Expose(ctx context.Context, port int, ttl time.Duration, opts ...RequestOption) (*Exposure, error) {
	if err := needID(w.id); err != nil {
		return nil, err
	}
	if ttl < 0 {
		return nil, errors.New("kibotos: ttl is negative")
	}
	return fetch[Exposure](ctx, w.client, opts)(v1.NewCreateExposureRequest(w.client.server, w.id, nil, v1.CreateExposureRequest{
		Port: port, TTLSeconds: int((ttl + time.Second - 1) / time.Second),
	}))
}

// Exposures returns the active exposures of the workspace.
func (w *Workspace) Exposures(ctx context.Context, opts ...RequestOption) ([]Exposure, error) {
	exposures := []Exposure{}
	for exposure, err := range w.client.Exposures.Iter(ctx, w.id, ListExposuresRequest{}, opts...) {
		if err != nil {
			return nil, err
		}
		exposures = append(exposures, exposure)
	}
	return exposures, nil
}

// change sends a request that answers with the workspace.
func (w *Workspace) change(ctx context.Context, opts []RequestOption, request func(server string) (*http.Request, error)) error {
	options, err := collect(opts)
	if err != nil {
		return err
	}
	return w.changeWith(ctx, options, request)
}

func (w *Workspace) changeWith(ctx context.Context, options requestOptions, request func(server string) (*http.Request, error)) error {
	if err := needID(w.id); err != nil {
		return err
	}
	data, err := doRequest[WorkspaceData](ctx, w.client, options)(request(w.client.server))
	if err != nil {
		return err
	}
	w.update(data)
	return nil
}

// move starts or stops the workspace.
func (w *Workspace) move(ctx context.Context, options requestOptions, status WorkspaceStatus, request func(server string) (*http.Request, error)) error {
	// A credential belongs to one run of the workspace.
	defer w.Session.reset()
	if err := w.changeWith(ctx, options, request); err != nil {
		return err
	}
	return w.settle(ctx, options, status)
}

// settle waits for the status unless the caller does not want to.
func (w *Workspace) settle(ctx context.Context, options requestOptions, status WorkspaceStatus) error {
	if options.skipWait || w.data().Status == status {
		return nil
	}
	if options.waitTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, options.waitTimeout)
		defer cancel()
	}
	return w.Wait(ctx, status)
}

func (w *Workspace) data() WorkspaceData {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.WorkspaceData
}

func (w *Workspace) update(data *WorkspaceData) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if data.ID != "" { // some answers have no content
		w.WorkspaceData = *data
	}
}

// list makes sure that no elements are sent as [] and not as null.
func list[T any](values []T) []T {
	if values == nil {
		return []T{}
	}
	return values
}
