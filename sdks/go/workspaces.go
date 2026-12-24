package kibotos

import (
	"context"
	"iter"

	v1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/v1"
)

// WorkspacesService creates and finds workspaces. What can be done with one
// is found on [Workspace].
type WorkspacesService struct{ client *Client }

// ListWorkspacesRequest filters a list of workspaces.
type ListWorkspacesRequest struct {
	// Status keeps the workspaces with this status.
	Status WorkspaceStatus
	// GuestCondition keeps the workspaces that respond, or those that do not.
	GuestCondition GuestCondition
	// Zone keeps the workspaces of one zone.
	Zone string
	// Labels keeps the workspaces that have all these labels.
	Labels map[string]string
	// Limit is the size of a page.
	Limit int
	// PageToken asks for the page after an earlier one.
	PageToken string
}

// Create creates a workspace and waits until it is available. Use
// [WithoutWait] to return at once and [WithWaitTimeout] to wait longer or
// shorter than [DefaultWaitTimeout].
//
// If the workspace was created but did not become available, Create returns it
// together with the error, so that you can look at it or delete it.
func (s *WorkspacesService) Create(ctx context.Context, req CreateWorkspaceRequest, opts ...RequestOption) (*Workspace, error) {
	options, err := collect(opts, optionWithoutWait, optionWaitTimeout)
	if err != nil {
		return nil, err
	}
	if req.Timeout != (Timeout{}) {
		if req.Timeout, err = timeoutInput(req.Timeout); err != nil {
			return nil, err
		}
		if req.Timeout == (Timeout{}) {
			// The zero value would be left out. An action makes it visible
			// and means nothing without an expiration.
			req.Timeout.Action = TimeoutActionStop
		}
	}
	data, err := doRequest[WorkspaceData](ctx, s.client, options)(v1.NewCreateWorkspaceRequest(s.client.server, nil, req))
	if err != nil {
		return nil, err
	}
	ws := s.handle(*data)
	return ws, ws.settle(ctx, options, WorkspaceStatusAvailable)
}

// Get returns a workspace.
func (s *WorkspacesService) Get(ctx context.Context, id string, opts ...RequestOption) (*Workspace, error) {
	ws := s.Ref(id)
	if err := ws.Refresh(ctx, opts...); err != nil {
		return nil, err
	}
	return ws, nil
}

// Ref returns a handle for a workspace without asking the server. Its data,
// except for the ID, is empty until a method such as [Workspace.Refresh] fills
// it.
func (s *WorkspacesService) Ref(id string) *Workspace {
	return s.handle(WorkspaceData{ID: id})
}

// List returns one page of workspaces.
func (s *WorkspacesService) List(ctx context.Context, req ListWorkspacesRequest, opts ...RequestOption) (*Page[*Workspace], error) {
	page, err := fetch[Page[WorkspaceData]](ctx, s.client, opts)(withLabels(req.Labels)(v1.NewListWorkspacesRequest(s.client.server, &v1.ListWorkspacesParams{
		Status: optional(req.Status), GuestCondition: optional(req.GuestCondition), Zone: optional(req.Zone),
		Limit: optional(req.Limit), PageToken: optional(req.PageToken),
	})))
	if err != nil {
		return nil, err
	}
	out := &Page[*Workspace]{NextPageToken: page.NextPageToken, UnavailableZones: page.UnavailableZones, Data: []*Workspace{}}
	for _, data := range page.Data {
		out.Data = append(out.Data, s.handle(data))
	}
	return out, nil
}

// Pages iterates over all pages. Use it instead of Iter to see which zones
// did not answer.
func (s *WorkspacesService) Pages(ctx context.Context, req ListWorkspacesRequest, opts ...RequestOption) iter.Seq2[*Page[*Workspace], error] {
	return pages(req.PageToken, func(token string) (*Page[*Workspace], error) {
		req.PageToken = token
		return s.List(ctx, req, opts...)
	})
}

// Iter iterates over all workspaces.
func (s *WorkspacesService) Iter(ctx context.Context, req ListWorkspacesRequest, opts ...RequestOption) iter.Seq2[*Workspace, error] {
	return items(s.Pages(ctx, req, opts...))
}

func (s *WorkspacesService) handle(data WorkspaceData) *Workspace {
	session := newSession(s.client, data.ID)
	return &Workspace{
		WorkspaceData: data, Session: session, Files: session.Files, Desktop: session.Desktop, client: s.client, id: data.ID,
	}
}
