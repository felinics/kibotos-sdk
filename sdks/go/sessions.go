package kibotos

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"
)

// WorkspaceSessionScope is something a workspace session allows.
type WorkspaceSessionScope string

const (
	WorkspaceSessionScopeFilesRead        WorkspaceSessionScope = "files:read"
	WorkspaceSessionScopeFilesWrite       WorkspaceSessionScope = "files:write"
	WorkspaceSessionScopeProcessesExecute WorkspaceSessionScope = "processes:execute"
	WorkspaceSessionScopeDesktopControl   WorkspaceSessionScope = "desktop:control"
	WorkspaceSessionScopeServicesConnect  WorkspaceSessionScope = "services:connect"
)

// ServiceTarget is a service inside a workspace: a loopback TCP port, or a Unix
// socket with UnixPath alone.
type ServiceTarget struct {
	TCPFamily string `json:"tcp_family,omitempty"` // ipv4 or ipv6
	TCPPort   int    `json:"tcp_port,omitempty"`
	UnixPath  string `json:"unix_path,omitempty"`
}

// CreateWorkspaceSessionParams is empty for a first session.
type CreateWorkspaceSessionParams struct {
	// ExpectedGeneration is the Generation of the session being renewed. The
	// request fails if the workspace has started again since.
	ExpectedGeneration int64 `json:"expected_generation,omitempty"`
	// ServiceTargets lists up to 16 services the session may connect to. Needs workspaces:write.
	ServiceTargets []ServiceTarget `json:"service_targets,omitempty"`
}

// WorkspaceSession gives access to the inside of one running workspace, at an
// address of its own. Send Credential as a bearer token, only to Endpoint, and do
// not follow redirects.
type WorkspaceSession struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	Endpoint    string `json:"endpoint"`
	Credential  string `json:"credential"`
	// Generation tells which run of the workspace the session belongs to.
	Generation int64 `json:"generation"`
	// Scopes lists what the session allows. It follows from the scopes of the caller.
	Scopes    []WorkspaceSessionScope `json:"scopes"`
	ExpiresAt time.Time               `json:"expires_at"`
	// MaxRequestBodyBytes is the largest request body Endpoint accepts. Zero means no limit.
	MaxRequestBodyBytes int64 `json:"max_request_body_bytes"`
}

// CreateSession issues a session for the files, processes, desktop and services
// of a running workspace. A session cannot be extended: get another one before
// it expires, with the Generation of the previous one.
func (s *WorkspacesService) CreateSession(ctx context.Context, id string, params *CreateWorkspaceSessionParams, opts ...RequestOption) (*WorkspaceSession, error) {
	if id == "" {
		return nil, errors.New("kibotos: workspace id is required")
	}
	if params == nil {
		params = &CreateWorkspaceSessionParams{}
	}
	return requestJSON[WorkspaceSession](ctx, s.client, http.MethodPost, "/workspaces/"+url.PathEscape(id)+"/sessions", nil, params, opts)
}
