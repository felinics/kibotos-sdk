package kibotos

import (
	"context"
	"iter"

	v1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/v1"
)

// PacksService manages Packs, software that is mounted into workspaces.
type PacksService struct{ client *Client }

// ListPacksRequest filters a list of Packs.
type ListPacksRequest struct {
	// Zone keeps the Packs of one zone.
	Zone string
	// Limit is the size of a page.
	Limit int
	// PageToken asks for the page after an earlier one.
	PageToken string
}

// Create registers an image that was pushed with
// [RegistryService.CreateCredential] as a new Pack and returns its first
// revision. [PacksService.Build] builds and registers one in a single call.
func (s *PacksService) Create(ctx context.Context, req CreatePackRequest, opts ...RequestOption) (*PackRevision, error) {
	return fetch[PackRevision](ctx, s.client, opts)(v1.NewCreatePackRequest(s.client.server, nil, req))
}

// List returns one page of Packs.
func (s *PacksService) List(ctx context.Context, req ListPacksRequest, opts ...RequestOption) (*Page[Pack], error) {
	return fetch[Page[Pack]](ctx, s.client, opts)(v1.NewListPacksRequest(s.client.server, &v1.ListPacksParams{
		Zone: optional(req.Zone), Limit: optional(req.Limit), PageToken: optional(req.PageToken),
	}))
}

// Pages iterates over all pages. Use it instead of Iter to see which zones
// did not answer.
func (s *PacksService) Pages(ctx context.Context, req ListPacksRequest, opts ...RequestOption) iter.Seq2[*Page[Pack], error] {
	return pages(req.PageToken, func(token string) (*Page[Pack], error) {
		req.PageToken = token
		return s.List(ctx, req, opts...)
	})
}

// Iter iterates over all Packs.
func (s *PacksService) Iter(ctx context.Context, req ListPacksRequest, opts ...RequestOption) iter.Seq2[Pack, error] {
	return items(s.Pages(ctx, req, opts...))
}

// Get returns a Pack.
func (s *PacksService) Get(ctx context.Context, id string, opts ...RequestOption) (*Pack, error) {
	if err := needID(id); err != nil {
		return nil, err
	}
	return fetch[Pack](ctx, s.client, opts)(v1.NewGetPackRequest(s.client.server, id))
}

// Delete deletes a Pack of the organization. Delete its revisions first.
func (s *PacksService) Delete(ctx context.Context, id string, opts ...RequestOption) error {
	if err := needID(id); err != nil {
		return err
	}
	return send(ctx, s.client, opts)(v1.NewDeletePackRequest(s.client.server, id, nil))
}

// CreateRevision registers a pushed image as a new revision.
func (s *PacksService) CreateRevision(ctx context.Context, id string, req CreatePackRevisionRequest, opts ...RequestOption) (*PackRevision, error) {
	if err := needID(id); err != nil {
		return nil, err
	}
	return fetch[PackRevision](ctx, s.client, opts)(v1.NewCreatePackRevisionRequest(s.client.server, id, nil, req))
}

// GetRevision returns a revision of a Pack.
func (s *PacksService) GetRevision(ctx context.Context, id, revisionID string, opts ...RequestOption) (*PackRevision, error) {
	if err := needID(id, revisionID); err != nil {
		return nil, err
	}
	return fetch[PackRevision](ctx, s.client, opts)(v1.NewGetPackRevisionRequest(s.client.server, id, revisionID))
}

// DeleteRevision deletes a revision that no tag and no workspace uses.
func (s *PacksService) DeleteRevision(ctx context.Context, id, revisionID string, opts ...RequestOption) error {
	if err := needID(id, revisionID); err != nil {
		return err
	}
	return send(ctx, s.client, opts)(v1.NewDeletePackRevisionRequest(s.client.server, id, revisionID, nil))
}

// SetTag points a tag at a revision. It fails if somebody else moved the tag
// first.
func (s *PacksService) SetTag(ctx context.Context, id, tag string, req SetPackTagRequest, opts ...RequestOption) (*PackTag, error) {
	if err := needID(id, tag); err != nil {
		return nil, err
	}
	return fetch[PackTag](ctx, s.client, opts)(v1.NewSetPackTagRequest(s.client.server, id, tag, nil, req))
}

// DeleteTag deletes a tag that points at expectedRevision.
func (s *PacksService) DeleteTag(ctx context.Context, id, tag, expectedRevision string, opts ...RequestOption) error {
	if err := needID(id, tag, expectedRevision); err != nil {
		return err
	}
	return send(ctx, s.client, opts)(v1.NewDeletePackTagRequest(s.client.server, id, tag, &v1.DeletePackTagParams{ExpectedRevision: expectedRevision}))
}

// Build builds a Pack from a directory, an archive or an image, registers it
// and returns its ID and revision. It returns a [*BuildError] when the build
// fails. When ctx ends before the build does, the build is canceled. The
// options are for the request that creates it.
//
// The image needs the label app.kibotos.pack.schema with the value v1 and the
// label app.kibotos.pack.mount with a name. In a workspace, its files are below
// /opt/kibotos/packs/NAME.
//
// The API key needs the scope packs:read besides packs:write, because Build
// follows the log and waits for the end.
func (s *PacksService) Build(ctx context.Context, req BuildRequest, opts ...RequestOption) (*BuildResult, error) {
	return s.client.Builds.run(ctx, BuildKindPack, req, opts)
}
