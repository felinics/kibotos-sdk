package kibotos

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"net/http"
	"net/url"
	"time"
)

// WorkspaceStatus represents the lifecycle state of a workspace.
// Values map 1:1 to native Kibotos WorkspaceState in lowercase.
type WorkspaceStatus string

const (
	WorkspaceStatusCreating  WorkspaceStatus = "creating"
	WorkspaceStatusAvailable WorkspaceStatus = "available"
	WorkspaceStatusStopping  WorkspaceStatus = "stopping"
	WorkspaceStatusStopped   WorkspaceStatus = "stopped"
	WorkspaceStatusStarting  WorkspaceStatus = "starting"
	WorkspaceStatusDeleting  WorkspaceStatus = "deleting"
	WorkspaceStatusFailed    WorkspaceStatus = "failed"
	WorkspaceStatusUnknown   WorkspaceStatus = "unknown"
)

// NetworkMode represents a workspace's outbound network policy.
type NetworkMode string

const (
	NetworkModePublicInternet NetworkMode = "public_internet"
	NetworkModeDenyAll        NetworkMode = "deny_all"
)

// TimeoutAction represents the action taken when a workspace timeout expires.
type TimeoutAction string

const (
	TimeoutActionStop   TimeoutAction = "stop"
	TimeoutActionDelete TimeoutAction = "delete"
)

// WorkspaceTemplate identifies the template and revision used by a workspace.
type WorkspaceTemplate struct {
	ID       string `json:"id"`
	Revision string `json:"revision"`
}

// WorkspaceResources describes the compute resources allocated to a workspace.
type WorkspaceResources struct {
	VCPUs     int `json:"vcpus"`
	MemoryMiB int `json:"memory_mib"`
	DiskMiB   int `json:"disk_mib"`
}

// WorkspaceNetwork describes a workspace's network policy and application state.
type WorkspaceNetwork struct {
	Mode      NetworkMode           `json:"mode"`
	Allow     []string              `json:"allow"`
	Deny      []string              `json:"deny"`
	Egresses  []NetworkEgressRule   `json:"egresses"`
	Resolvers []NetworkResolverRule `json:"resolvers"`
	Applied   *bool                 `json:"applied"` // nil when the workspace is not running
	// Revision changes on every policy update. Pass it as ExpectedRevision to
	// update the policy only if nobody changed it since it was read. Nil when
	// the API does not report a revision.
	Revision *int64 `json:"revision,omitempty"`
}

// NetworkEgressRule routes the listed IP addresses or CIDRs through an egress.
type NetworkEgressRule struct {
	EgressID     string   `json:"egress_id"`
	Destinations []string `json:"destinations"`
}

// NetworkResolverRule selects a DNS upstream and how to reach it.
type NetworkResolverRule struct {
	ResolverID string              `json:"resolver_id"`
	Path       NetworkResolverPath `json:"path"`
}

type NetworkResolverPath struct {
	Type     string `json:"type"` // direct or egress
	EgressID string `json:"egress_id,omitempty"`
}

// WorkspaceVolume describes a volume attached to a workspace.
type WorkspaceVolume struct {
	ID                  string `json:"id"`
	MountPath           string `json:"mount_path"`
	DeleteWithWorkspace bool   `json:"delete_with_workspace"`
}

// WorkspaceTimeout describes the active auto-timeout policy of a workspace.
type WorkspaceTimeout struct {
	ExpiresAt time.Time     `json:"expires_at"`
	Action    TimeoutAction `json:"action"`
}

type GuestDefaultAccount struct {
	Available         bool    `json:"available"`
	Name              string  `json:"name"`
	UnavailableReason *string `json:"unavailable_reason"`
}

type GuestMemoryKill struct {
	AnonBytes         int64     `json:"anon_bytes"`
	Command           string    `json:"command"`
	FullStallPermille int       `json:"full_stall_permille"`
	KilledAt          time.Time `json:"killed_at"`
	PID               int       `json:"pid"`
	ProcessCount      int       `json:"process_count"`
	RSSBytes          int64     `json:"rss_bytes"`
	SaturatedForMS    int64     `json:"saturated_for_ms"`
	WindowMS          int64     `json:"window_ms"`
}

type GuestProcessLimits struct {
	GuestOOMKills        int `json:"guest_oom_kills"`
	ManagedOOMKills      int `json:"managed_oom_kills"`
	ManagedTaskLimitHits int `json:"managed_task_limit_hits"`
	SessionTaskLimitHits int `json:"session_task_limit_hits"`
}

type GuestTmpfsUsage struct {
	Path      string `json:"path"`
	SizeBytes int64  `json:"size_bytes"`
	UsedBytes int64  `json:"used_bytes"`
}

type GuestObservation struct {
	Condition            string               `json:"condition"`
	DefaultAccount       *GuestDefaultAccount `json:"default_account"`
	Error                *string              `json:"error"`
	LatestMemoryKill     *GuestMemoryKill     `json:"latest_memory_kill"`
	MemoryCondition      *string              `json:"memory_condition"`
	MemoryKillCount      int64                `json:"memory_kill_count"`
	MemorySaturatedSince *time.Time           `json:"memory_saturated_since"`
	ObservedAt           time.Time            `json:"observed_at"`
	ProcessLimits        *GuestProcessLimits  `json:"process_limits"`
	Tmpfs                []GuestTmpfsUsage    `json:"tmpfs"`
	UnresponsiveSince    *time.Time           `json:"unresponsive_since"`
}

type StorageObservation struct {
	ObservedAt time.Time `json:"observed_at"`
	Target     string    `json:"target"`
	VolumeID   *string   `json:"volume_id"`
}

type WorkspaceStop struct {
	Cause      string  `json:"cause"`
	Durability *string `json:"durability"`
	Message    *string `json:"message"`
}

// Workspace represents a Kibotos workspace resource.
type Workspace struct {
	// Directories are the configured directories for the next start, without
	// those the image declares.
	Directories []string `json:"directories"`
	// DirectoriesRevision changes with every update of Directories. Pass it to SetDirectories.
	DirectoriesRevision int64 `json:"directories_revision"`
	// DirectoryObservations are the actual mounts at the last start, with those
	// the image declares and removed ones that still hold data.
	DirectoryObservations []WorkspaceDirectory `json:"directory_observations"`
	LastStop              *WorkspaceStop       `json:"last_stop"`
	GuestObservation      *GuestObservation    `json:"guest_observation"`
	StorageObservations   []StorageObservation `json:"storage_observations"`
	ID                    string               `json:"id"`
	Name                  string               `json:"name"`
	Zone                  string               `json:"zone"`
	Template              WorkspaceTemplate    `json:"template"`
	Status                WorkspaceStatus      `json:"status"`
	Failure               *FailureInfo         `json:"failure"`
	Resources             WorkspaceResources   `json:"resources"`
	Network               WorkspaceNetwork     `json:"network"`
	Volume                *WorkspaceVolume     `json:"volume"`
	Volumes               []WorkspaceVolume    `json:"volumes"`
	Packs                 []WorkspacePack      `json:"packs"`
	Timeout               *WorkspaceTimeout    `json:"timeout"`
	Labels                map[string]string    `json:"labels"`
	CreatedAt             time.Time            `json:"created_at"`
	UpdatedAt             time.Time            `json:"updated_at"`
}

// WorkspaceDirectory is a directory on the writable layer as the last start left it.
type WorkspaceDirectory struct {
	Path        string `json:"path"`
	Mounted     bool   `json:"mounted"`
	RetainsData bool   `json:"retains_data"`
	// UnmountedReason is removed, covered, not_a_directory, storage_full or
	// unknown, and nil while the directory is mounted.
	UnmountedReason *string `json:"unmounted_reason"`
}

// WorkspacePack is a Pack and its resolved revision on a workspace.
type WorkspacePack struct {
	Tag                  *string  `json:"tag"`
	ID                   string   `json:"id"`
	Revision             string   `json:"revision"`
	ProvidedCapabilities []string `json:"provided_capabilities"`
}

// WorkspaceTemplateSpec specifies the template when creating a workspace.
type WorkspaceTemplateSpec struct {
	Tag      string `json:"tag,omitempty"`
	ID       string `json:"id"`
	Revision string `json:"revision,omitempty"`
}

type WorkspaceTemplateInput = WorkspaceTemplateSpec

// WorkspaceResourcesInput specifies optional compute overrides.
type WorkspaceResourcesInput struct {
	VCPUs     int `json:"vcpus,omitempty"`
	MemoryMiB int `json:"memory_mib,omitempty"`
	DiskMiB   int `json:"disk_mib,omitempty"`
}

type WorkspaceResourcesSpec = WorkspaceResourcesInput

// WorkspaceNetworkInput replaces the policy. ExpectedRevision is only valid on SetNetwork.
type WorkspaceNetworkInput struct {
	Mode      NetworkMode           `json:"mode"`
	Allow     []string              `json:"allow,omitempty"`
	Deny      []string              `json:"deny,omitempty"`
	Egresses  []NetworkEgressRule   `json:"egresses,omitempty"`
	Resolvers []NetworkResolverRule `json:"resolvers,omitempty"`
	// Deprecated: Connections whose route changes are cut at once. The API
	// rejects it on workspace create.
	DrainSeconds *int `json:"drain_seconds,omitempty"`
	// ExpectedRevision updates the policy only if the current revision equals
	// this value; a mismatch fails with 409 conflict and changes nothing.
	// Nil replaces the policy unconditionally. Only valid on SetNetwork: the API
	// rejects it on workspace create with 400. Set it from
	// WorkspaceNetwork.Revision when the API reports a policy revision.
	ExpectedRevision *int64 `json:"expected_revision,omitempty"`
}

type WorkspaceNetworkSpec = WorkspaceNetworkInput

// WorkspaceVolumeInput specifies a volume binding.
type WorkspaceVolumeInput struct {
	ID                  string `json:"id"`
	MountPath           string `json:"mount_path,omitempty"`
	DeleteWithWorkspace bool   `json:"delete_with_workspace,omitempty"`
}

type WorkspaceVolumeSpec = WorkspaceVolumeInput

// TimeoutSpec configures a workspace timeout duration and action.
type TimeoutSpec struct {
	Seconds int           `json:"seconds"`
	Action  TimeoutAction `json:"action,omitempty"`
}

// CreateWorkspaceParams defines parameters for POST /v1/workspaces.
// Only Template.ID is required; all other fields are optional.
type CreateWorkspaceParams struct {
	Name      string                  `json:"name,omitempty"`
	Zone      string                  `json:"zone,omitempty"`
	Template  WorkspaceTemplateSpec   `json:"template"`
	Resources *WorkspaceResourcesSpec `json:"resources,omitempty"`
	Network   *WorkspaceNetworkSpec   `json:"network,omitempty"`
	Volume    *WorkspaceVolumeSpec    `json:"volume,omitempty"`
	Volumes   []WorkspaceVolumeInput  `json:"volumes,omitempty"`
	// PackSelectors accepts ordered shorthand IDs and tagged or pinned selections. Use either Packs or PackSelectors.
	PackSelectors []WorkspacePackSelectorInput `json:"-"`
	Packs         []string                     `json:"packs,omitempty"`
	// Directories adds up to 16 absolute paths, none inside another, to the
	// writable layer.
	Directories []string     `json:"directories,omitempty"`
	Timeout     *TimeoutSpec `json:"timeout,omitempty"`
	// NoTimeout disables automatic workspace expiration (sends timeout.seconds=0).
	// Cannot be combined with Timeout.
	NoTimeout bool              `json:"-"`
	Labels    map[string]string `json:"labels,omitempty"`
}

// WorkspacePackSelectorInput encodes an ID alone as string shorthand.
type WorkspacePackSelectorInput struct {
	ID       string `json:"id"`
	Tag      string `json:"tag,omitempty"`
	Revision string `json:"revision,omitempty"`
}

func (p WorkspacePackSelectorInput) MarshalJSON() ([]byte, error) {
	if p.ID == "" {
		return nil, errors.New("kibotos: pack id is required")
	}
	if p.Tag == "" && p.Revision == "" {
		return json.Marshal(p.ID)
	}
	if p.Tag != "" && p.Revision != "" {
		return nil, errors.New("kibotos: pack tag and revision are mutually exclusive")
	}
	type selector WorkspacePackSelectorInput
	return json.Marshal(selector(p))
}

func (p CreateWorkspaceParams) MarshalJSON() ([]byte, error) {
	if p.Template.Tag != "" && p.Template.Revision != "" {
		return nil, errors.New("kibotos: template tag and revision are mutually exclusive")
	}
	type params CreateWorkspaceParams
	if p.PackSelectors == nil {
		return json.Marshal(params(p))
	}
	if p.Packs != nil {
		return nil, errors.New("kibotos: cannot combine Packs and PackSelectors")
	}
	return json.Marshal(struct {
		params
		Packs []WorkspacePackSelectorInput `json:"packs"`
	}{params(p), p.PackSelectors})
}

type CreateWorkspaceRequest = CreateWorkspaceParams

// WorkspaceListParams defines optional filters and pagination for GET /v1/workspaces.
type WorkspaceListParams struct {
	GuestCondition string // "responding" or "unresponsive"
	Status         WorkspaceStatus
	Zone           string
	Labels         map[string]string
	Limit          int
	PageToken      string
}

// UpdateWorkspaceParams defines parameters for PATCH /v1/workspaces/{id}.
// Use Some("new-name") to set Name, Null[string]() to clear Name, or leave Name unset to omit it.
// In Labels, non-nil values set a label and nil values delete the label key.
type UpdateWorkspaceParams struct {
	Name      Nullable[string]
	Labels    map[string]*string
	Resources *WorkspaceResourcesInput
}

type UpdateWorkspaceRequest = UpdateWorkspaceParams

// MarshalJSON encodes only the fields explicitly configured in UpdateWorkspaceParams.
func (p UpdateWorkspaceParams) MarshalJSON() ([]byte, error) {
	body := make(map[string]any, 3)
	if p.Name.Set {
		if p.Name.Valid {
			body["name"] = p.Name.Value
		} else {
			body["name"] = nil
		}
	}
	if p.Labels != nil {
		body["labels"] = p.Labels
	}
	if p.Resources != nil {
		body["resources"] = p.Resources
	}
	return json.Marshal(body)
}

// StartWorkspaceParams defines optional parameters for POST /v1/workspaces/{id}/start.
type StartWorkspaceParams struct {
	Timeout *TimeoutSpec `json:"timeout,omitempty"`
	// NoTimeout disables automatic workspace expiration on start (sends timeout.seconds=0).
	// Cannot be combined with Timeout.
	NoTimeout bool `json:"-"`
}

// StopWorkspaceParams defines optional parameters for POST /v1/workspaces/{id}/stop.
type StopWorkspaceParams struct {
	Force bool `json:"force,omitempty"`
}

// SetWorkspaceTimeoutParams defines parameters for POST /v1/workspaces/{id}/timeout.
// Seconds is always serialized (including 0 to remove the timeout; prefer [WorkspacesService.ClearTimeout]).
type SetWorkspaceTimeoutParams struct {
	Seconds int           `json:"seconds"`
	Action  TimeoutAction `json:"action,omitempty"`
}

// SetWorkspaceNetworkParams defines parameters for PUT /v1/workspaces/{id}/network.
type SetWorkspaceNetworkParams = WorkspaceNetworkInput

// AttachVolumeParams defines parameters for PUT /v1/workspaces/{id}/volume.
type AttachVolumeParams struct {
	ID                  string `json:"id"`
	MountPath           string `json:"mount_path,omitempty"`
	DeleteWithWorkspace bool   `json:"delete_with_workspace,omitempty"`
}

// WaitWorkspaceParams defines parameters for GET /v1/workspaces/{id}/wait.
// If Timeout exceeds the server's 60-second chunk limit (or ctx has a longer deadline),
// Wait automatically loops across 60-second server wait chunks until a target status
// is reached, an unexpected_status error is returned, or the overall deadline expires.
type WaitWorkspaceParams struct {
	Statuses []WorkspaceStatus
	Timeout  time.Duration
}

// WorkspacesService handles communication with the workspaces endpoints.
type WorkspacesService struct {
	client *Client
}

// Create provisions a new workspace (POST /v1/workspaces).
func (s *WorkspacesService) Create(ctx context.Context, params CreateWorkspaceParams, opts ...RequestOption) (*Workspace, error) {
	if params.Template.ID == "" {
		return nil, errors.New("kibotos: template.id is required")
	}
	if params.NoTimeout {
		if params.Timeout != nil {
			return nil, errors.New("kibotos: cannot combine NoTimeout with Timeout")
		}
		params.Timeout = &TimeoutSpec{Seconds: 0}
	} else if params.Timeout != nil && params.Timeout.Seconds == 0 && params.Timeout.Action != "" {
		return nil, errors.New("kibotos: timeout seconds must be positive when action is set (use NoTimeout to disable timeout)")
	}
	var ws Workspace
	if err := s.client.do(ctx, http.MethodPost, "/workspaces", nil, params, &ws, opts...); err != nil {
		return nil, err
	}
	return &ws, nil
}

// List returns a page of workspaces across zones (GET /v1/workspaces).
func (s *WorkspacesService) List(ctx context.Context, params *WorkspaceListParams, opts ...RequestOption) (*MultiZonePage[Workspace], error) {
	q := url.Values{}
	if params != nil {
		if params.GuestCondition != "" {
			q.Set("guest_condition", params.GuestCondition)
		}
		if params.Status != "" {
			q.Set("status", string(params.Status))
		}
		if params.Zone != "" {
			q.Set("zone", params.Zone)
		}
		addLabelParams(q, params.Labels)
		addPaginationParams(q, params.Limit, params.PageToken)
	}
	var page MultiZonePage[Workspace]
	if err := s.client.do(ctx, http.MethodGet, "/workspaces", q, nil, &page, opts...); err != nil {
		return nil, err
	}
	return &page, nil
}

// Iter returns an iterator over all matching workspaces across pages.
func (s *WorkspacesService) Iter(ctx context.Context, params *WorkspaceListParams, opts ...RequestOption) iter.Seq2[Workspace, error] {
	return func(yield func(Workspace, error) bool) {
		var p WorkspaceListParams
		if params != nil {
			p = *params
		}
		for {
			page, err := s.List(ctx, &p, opts...)
			if err != nil {
				yield(Workspace{}, err)
				return
			}
			for _, item := range page.Data {
				if !yield(item, nil) {
					return
				}
			}
			next := page.Token()
			if next == "" || next == p.PageToken {
				return
			}
			p.PageToken = next
		}
	}
}

// Get retrieves a workspace by ID (GET /v1/workspaces/{id}).
func (s *WorkspacesService) Get(ctx context.Context, id string, opts ...RequestOption) (*Workspace, error) {
	if id == "" {
		return nil, errors.New("kibotos: workspace id is required")
	}
	var ws Workspace
	if err := s.client.do(ctx, http.MethodGet, "/workspaces/"+url.PathEscape(id), nil, nil, &ws, opts...); err != nil {
		return nil, err
	}
	return &ws, nil
}

// Update modifies a workspace's name or labels (PATCH /v1/workspaces/{id}).
func (s *WorkspacesService) Update(ctx context.Context, id string, params UpdateWorkspaceParams, opts ...RequestOption) (*Workspace, error) {
	if id == "" {
		return nil, errors.New("kibotos: workspace id is required")
	}
	var ws Workspace
	if err := s.client.do(ctx, http.MethodPatch, "/workspaces/"+url.PathEscape(id), nil, params, &ws, opts...); err != nil {
		return nil, err
	}
	return &ws, nil
}

// Delete initiates deletion of a workspace (DELETE /v1/workspaces/{id}).
func (s *WorkspacesService) Delete(ctx context.Context, id string, opts ...RequestOption) (*Workspace, error) {
	if id == "" {
		return nil, errors.New("kibotos: workspace id is required")
	}
	var ws Workspace
	if err := s.client.do(ctx, http.MethodDelete, "/workspaces/"+url.PathEscape(id), nil, nil, &ws, opts...); err != nil {
		return nil, err
	}
	return &ws, nil
}

// Start starts a stopped workspace (POST /v1/workspaces/{id}/start).
func (s *WorkspacesService) Start(ctx context.Context, id string, params *StartWorkspaceParams, opts ...RequestOption) (*Workspace, error) {
	if id == "" {
		return nil, errors.New("kibotos: workspace id is required")
	}
	var body any
	if params != nil {
		payload := *params
		if payload.NoTimeout {
			if payload.Timeout != nil {
				return nil, errors.New("kibotos: cannot combine NoTimeout with Timeout")
			}
			payload.Timeout = &TimeoutSpec{Seconds: 0}
		} else if payload.Timeout != nil && payload.Timeout.Seconds == 0 && payload.Timeout.Action != "" {
			return nil, errors.New("kibotos: timeout seconds must be positive when action is set (use NoTimeout to disable timeout)")
		}
		body = &payload
	}
	var ws Workspace
	path := "/workspaces/" + url.PathEscape(id) + "/start"
	if err := s.client.do(ctx, http.MethodPost, path, nil, body, &ws, opts...); err != nil {
		return nil, err
	}
	return &ws, nil
}

// Stop stops an available workspace (POST /v1/workspaces/{id}/stop).
func (s *WorkspacesService) Stop(ctx context.Context, id string, params *StopWorkspaceParams, opts ...RequestOption) (*Workspace, error) {
	if id == "" {
		return nil, errors.New("kibotos: workspace id is required")
	}
	var body any
	if params != nil {
		body = params
	}
	var ws Workspace
	path := "/workspaces/" + url.PathEscape(id) + "/stop"
	if err := s.client.do(ctx, http.MethodPost, path, nil, body, &ws, opts...); err != nil {
		return nil, err
	}
	return &ws, nil
}

// SetTimeout sets or updates a workspace's auto-timeout (POST /v1/workspaces/{id}/timeout).
func (s *WorkspacesService) SetTimeout(ctx context.Context, id string, params SetWorkspaceTimeoutParams, opts ...RequestOption) (*Workspace, error) {
	if id == "" {
		return nil, errors.New("kibotos: workspace id is required")
	}
	if params.Seconds == 0 && params.Action != "" {
		return nil, errors.New("kibotos: timeout seconds must be positive when action is set (use ClearTimeout to remove timeout)")
	}
	var ws Workspace
	path := "/workspaces/" + url.PathEscape(id) + "/timeout"
	if err := s.client.do(ctx, http.MethodPost, path, nil, params, &ws, opts...); err != nil {
		return nil, err
	}
	return &ws, nil
}

// ClearTimeout removes a workspace's auto-timeout so it does not expire automatically
// (POST /v1/workspaces/{id}/timeout with seconds=0).
func (s *WorkspacesService) ClearTimeout(ctx context.Context, id string, opts ...RequestOption) (*Workspace, error) {
	return s.SetTimeout(ctx, id, SetWorkspaceTimeoutParams{Seconds: 0}, opts...)
}

// SetNetwork updates a workspace's outbound network policy (PUT /v1/workspaces/{id}/network).
func (s *WorkspacesService) SetNetwork(ctx context.Context, id string, params WorkspaceNetworkInput, opts ...RequestOption) (*Workspace, error) {
	if id == "" {
		return nil, errors.New("kibotos: workspace id is required")
	}
	var ws Workspace
	path := "/workspaces/" + url.PathEscape(id) + "/network"
	// The key is generated once per call and reused by its automatic retries, so
	// a replay of a write that already landed returns the original result
	// instead of failing the ExpectedRevision check. A key from the caller wins.
	if err := s.client.do(ctx, http.MethodPut, path, nil, params, &ws, withGeneratedKey(opts)...); err != nil {
		return nil, err
	}
	return &ws, nil
}

// AttachVolume replaces all existing attachments with this single volume
// (PUT /v1/workspaces/{id}/volume). Use [WorkspacesService.SetVolumes] with the
// full list of bindings to keep multiple volumes attached.
func (s *WorkspacesService) AttachVolume(ctx context.Context, id string, params AttachVolumeParams, opts ...RequestOption) (*Workspace, error) {
	if id == "" {
		return nil, errors.New("kibotos: workspace id is required")
	}
	if params.ID == "" {
		return nil, errors.New("kibotos: volume id is required")
	}
	var ws Workspace
	path := "/workspaces/" + url.PathEscape(id) + "/volume"
	if err := s.client.do(ctx, http.MethodPut, path, nil, params, &ws, opts...); err != nil {
		return nil, err
	}
	return &ws, nil
}

// DetachVolume detaches all volumes from a workspace (DELETE /v1/workspaces/{id}/volume).
// Use [WorkspacesService.SetVolumes] with the bindings to keep to detach a single
// volume from a workspace with multiple attachments.
func (s *WorkspacesService) DetachVolume(ctx context.Context, id string, opts ...RequestOption) (*Workspace, error) {
	if id == "" {
		return nil, errors.New("kibotos: workspace id is required")
	}
	var ws Workspace
	path := "/workspaces/" + url.PathEscape(id) + "/volume"
	if err := s.client.do(ctx, http.MethodDelete, path, nil, nil, &ws, opts...); err != nil {
		return nil, err
	}
	return &ws, nil
}

// Wait blocks until the workspace reaches one of params.Statuses, fails with
// unexpected_status, or the timeout / context deadline expires.
func (s *WorkspacesService) Wait(ctx context.Context, id string, params WaitWorkspaceParams, opts ...RequestOption) (*Workspace, error) {
	if id == "" {
		return nil, errors.New("kibotos: workspace id is required")
	}
	if len(params.Statuses) == 0 {
		return nil, errors.New("kibotos: at least one target status is required")
	}
	var ws Workspace
	statuses := make([]string, len(params.Statuses))
	for i, st := range params.Statuses {
		statuses[i] = string(st)
	}
	if err := s.client.wait(ctx, ResourceKindWorkspace, id, statuses, params.Timeout, &ws, opts); err != nil {
		return nil, err
	}
	return &ws, nil
}
