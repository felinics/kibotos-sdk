package kibotos

import (
	"context"
	"iter"

	v1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/v1"
)

// ExposuresService finds and revokes the public addresses of workspace ports.
// [Workspace.Expose] creates them.
type ExposuresService struct{ client *Client }

// ListExposuresRequest filters the exposures of a workspace.
type ListExposuresRequest struct {
	// IncludeRevoked adds those that were revoked or expired.
	IncludeRevoked bool
	// Limit is the size of a page.
	Limit int
	// PageToken asks for the page after an earlier one.
	PageToken string
}

// List returns one page of the exposures of a workspace.
func (s *ExposuresService) List(ctx context.Context, workspaceID string, req ListExposuresRequest, opts ...RequestOption) (*Page[Exposure], error) {
	if err := needID(workspaceID); err != nil {
		return nil, err
	}
	return fetch[Page[Exposure]](ctx, s.client, opts)(v1.NewListExposuresRequest(s.client.server, workspaceID, &v1.ListExposuresParams{
		IncludeRevoked: optional(req.IncludeRevoked), Limit: optional(req.Limit), PageToken: optional(req.PageToken),
	}))
}

// Iter iterates over all exposures of a workspace.
func (s *ExposuresService) Iter(ctx context.Context, workspaceID string, req ListExposuresRequest, opts ...RequestOption) iter.Seq2[Exposure, error] {
	return items(pages(req.PageToken, func(token string) (*Page[Exposure], error) {
		req.PageToken = token
		return s.List(ctx, workspaceID, req, opts...)
	}))
}

// Get returns an exposure.
func (s *ExposuresService) Get(ctx context.Context, workspaceID, exposureID string, opts ...RequestOption) (*Exposure, error) {
	if err := needID(workspaceID, exposureID); err != nil {
		return nil, err
	}
	return fetch[Exposure](ctx, s.client, opts)(v1.NewGetExposureRequest(s.client.server, workspaceID, exposureID))
}

// Revoke ends an exposure before it expires.
func (s *ExposuresService) Revoke(ctx context.Context, workspaceID, exposureID string, opts ...RequestOption) (*Exposure, error) {
	if err := needID(workspaceID, exposureID); err != nil {
		return nil, err
	}
	return fetch[Exposure](ctx, s.client, opts)(v1.NewRevokeExposureRequest(s.client.server, workspaceID, exposureID))
}
