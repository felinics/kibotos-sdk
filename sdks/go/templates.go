package kibotos

import (
	"context"
	"iter"

	v1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/v1"
)

// TemplatesService manages templates, the images workspaces start from.
type TemplatesService struct{ client *Client }

// ListTemplatesRequest filters a list of templates.
type ListTemplatesRequest struct {
	// Owner keeps the templates of Kibotos or those of the organization.
	Owner CatalogOwner
	// Zone keeps the templates of one zone.
	Zone string
	// Limit is the size of a page.
	Limit int
	// PageToken asks for the page after an earlier one.
	PageToken string
}

// ListTemplateRevisionsRequest selects a page of revisions.
type ListTemplateRevisionsRequest struct {
	// Limit is the size of a page.
	Limit int
	// PageToken asks for the page after an earlier one.
	PageToken string
}

// Create registers an image that was pushed with
// [RegistryService.CreateCredential] as a new template. [TemplatesService.Build]
// builds and registers one in a single call.
func (s *TemplatesService) Create(ctx context.Context, req CreateTemplateRequest, opts ...RequestOption) (*TemplateWithRevision, error) {
	return fetch[TemplateWithRevision](ctx, s.client, opts)(v1.NewCreateTemplateRequest(s.client.server, nil, req))
}

// List returns one page of templates.
func (s *TemplatesService) List(ctx context.Context, req ListTemplatesRequest, opts ...RequestOption) (*Page[Template], error) {
	return fetch[Page[Template]](ctx, s.client, opts)(v1.NewListTemplatesRequest(s.client.server, &v1.ListTemplatesParams{
		Owner: optional(req.Owner), Zone: optional(req.Zone), Limit: optional(req.Limit), PageToken: optional(req.PageToken),
	}))
}

// Pages iterates over all pages. Use it instead of Iter to see which zones
// did not answer.
func (s *TemplatesService) Pages(ctx context.Context, req ListTemplatesRequest, opts ...RequestOption) iter.Seq2[*Page[Template], error] {
	return pages(req.PageToken, func(token string) (*Page[Template], error) {
		req.PageToken = token
		return s.List(ctx, req, opts...)
	})
}

// Iter iterates over all templates.
func (s *TemplatesService) Iter(ctx context.Context, req ListTemplatesRequest, opts ...RequestOption) iter.Seq2[Template, error] {
	return items(s.Pages(ctx, req, opts...))
}

// Get returns a template.
func (s *TemplatesService) Get(ctx context.Context, id string, opts ...RequestOption) (*Template, error) {
	if err := needID(id); err != nil {
		return nil, err
	}
	return fetch[Template](ctx, s.client, opts)(v1.NewGetTemplateRequest(s.client.server, id))
}

// Delete deletes a template of the organization. Delete its revisions first.
func (s *TemplatesService) Delete(ctx context.Context, id string, opts ...RequestOption) error {
	if err := needID(id); err != nil {
		return err
	}
	return send(ctx, s.client, opts)(v1.NewDeleteTemplateRequest(s.client.server, id, nil))
}

// CreateRevision registers a pushed image as a new revision.
func (s *TemplatesService) CreateRevision(ctx context.Context, id string, req CreateTemplateRevisionRequest, opts ...RequestOption) (*TemplateRevision, error) {
	if err := needID(id); err != nil {
		return nil, err
	}
	return fetch[TemplateRevision](ctx, s.client, opts)(v1.NewCreateTemplateRevisionRequest(s.client.server, id, nil, req))
}

// ListRevisions returns one page of the revisions of a template.
func (s *TemplatesService) ListRevisions(ctx context.Context, id string, req ListTemplateRevisionsRequest, opts ...RequestOption) (*Page[TemplateRevision], error) {
	if err := needID(id); err != nil {
		return nil, err
	}
	return fetch[Page[TemplateRevision]](ctx, s.client, opts)(v1.NewListTemplateRevisionsRequest(s.client.server, id, &v1.ListTemplateRevisionsParams{
		Limit: optional(req.Limit), PageToken: optional(req.PageToken),
	}))
}

// IterRevisions iterates over all revisions of a template.
func (s *TemplatesService) IterRevisions(ctx context.Context, id string, req ListTemplateRevisionsRequest, opts ...RequestOption) iter.Seq2[TemplateRevision, error] {
	return items(pages(req.PageToken, func(token string) (*Page[TemplateRevision], error) {
		req.PageToken = token
		return s.ListRevisions(ctx, id, req, opts...)
	}))
}

// GetRevision returns a revision of a template.
func (s *TemplatesService) GetRevision(ctx context.Context, id, revisionID string, opts ...RequestOption) (*TemplateRevision, error) {
	if err := needID(id, revisionID); err != nil {
		return nil, err
	}
	return fetch[TemplateRevision](ctx, s.client, opts)(v1.NewGetTemplateRevisionRequest(s.client.server, id, revisionID))
}

// DeleteRevision deletes a revision that no tag and no workspace uses.
func (s *TemplatesService) DeleteRevision(ctx context.Context, id, revisionID string, opts ...RequestOption) error {
	if err := needID(id, revisionID); err != nil {
		return err
	}
	return send(ctx, s.client, opts)(v1.NewDeleteTemplateRevisionRequest(s.client.server, id, revisionID, nil))
}

// SetTag points a tag at a revision. It fails if somebody else moved the tag
// first.
func (s *TemplatesService) SetTag(ctx context.Context, id, tag string, req SetTemplateTagRequest, opts ...RequestOption) (*TemplateTag, error) {
	if err := needID(id, tag); err != nil {
		return nil, err
	}
	return fetch[TemplateTag](ctx, s.client, opts)(v1.NewSetTemplateTagRequest(s.client.server, id, tag, nil, req))
}

// DeleteTag deletes a tag that points at expectedRevision.
func (s *TemplatesService) DeleteTag(ctx context.Context, id, tag, expectedRevision string, opts ...RequestOption) error {
	if err := needID(id, tag, expectedRevision); err != nil {
		return err
	}
	return send(ctx, s.client, opts)(v1.NewDeleteTemplateTagRequest(s.client.server, id, tag, &v1.DeleteTemplateTagParams{ExpectedRevision: expectedRevision}))
}

// Build builds a template from a directory, an archive or an image, registers
// it and returns its ID and revision. It returns a [*BuildError] when the
// build fails. When ctx ends before the build does, the build is canceled. The
// options are for the request that creates it.
//
// The API key needs the scope templates:read besides templates:write, because
// Build follows the log and waits for the end.
func (s *TemplatesService) Build(ctx context.Context, req BuildRequest, opts ...RequestOption) (*BuildResult, error) {
	return s.client.Builds.run(ctx, BuildKindTemplate, req, opts)
}
