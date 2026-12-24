package kibotos

import (
	"context"
	"iter"

	v1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/v1"
)

// ResolversService manages resolvers: DNS servers
// workspaces can use.
type ResolversService struct{ client *Client }

// ListResolversRequest filters a list of resolvers.
type ListResolversRequest struct {
	// Zone keeps the resolvers of one zone.
	Zone string
	// Labels keeps the resolvers that have all these labels.
	Labels map[string]string
	// Limit is the size of a page.
	Limit int
	// PageToken asks for the page after an earlier one.
	PageToken string
}

// UpdateResolverRequest changes a resolver. Fields that are not set stay as they
// are.
type UpdateResolverRequest struct {
	// Name is the new name: [Some] sets it, [Null] removes it.
	Name Nullable[string] `json:"name,omitzero"`
	// Labels to set. Labels that are not named stay, and nil deletes one.
	Labels map[string]*string `json:"labels,omitzero"`
}

// Create creates a resolver.
func (s *ResolversService) Create(ctx context.Context, req CreateResolverRequest, opts ...RequestOption) (*Resolver, error) {
	return fetch[Resolver](ctx, s.client, opts)(v1.NewCreateResolverRequest(s.client.server, nil, req))
}

// List returns one page of resolvers.
func (s *ResolversService) List(ctx context.Context, req ListResolversRequest, opts ...RequestOption) (*Page[Resolver], error) {
	return fetch[Page[Resolver]](ctx, s.client, opts)(withLabels(req.Labels)(v1.NewListResolversRequest(s.client.server, &v1.ListResolversParams{
		Zone: optional(req.Zone), Limit: optional(req.Limit), PageToken: optional(req.PageToken),
	})))
}

// Pages iterates over all pages. Use it instead of Iter to see which zones
// did not answer.
func (s *ResolversService) Pages(ctx context.Context, req ListResolversRequest, opts ...RequestOption) iter.Seq2[*Page[Resolver], error] {
	return pages(req.PageToken, func(token string) (*Page[Resolver], error) {
		req.PageToken = token
		return s.List(ctx, req, opts...)
	})
}

// Iter iterates over all resolvers.
func (s *ResolversService) Iter(ctx context.Context, req ListResolversRequest, opts ...RequestOption) iter.Seq2[Resolver, error] {
	return items(s.Pages(ctx, req, opts...))
}

// Get returns a resolver.
func (s *ResolversService) Get(ctx context.Context, id string, opts ...RequestOption) (*Resolver, error) {
	if err := needID(id); err != nil {
		return nil, err
	}
	return fetch[Resolver](ctx, s.client, opts)(v1.NewGetResolverRequest(s.client.server, id))
}

// Update changes the name and the labels of a resolver.
func (s *ResolversService) Update(ctx context.Context, id string, req UpdateResolverRequest, opts ...RequestOption) (*Resolver, error) {
	if err := needID(id); err != nil {
		return nil, err
	}
	body, err := jsonBody(req)
	if err != nil {
		return nil, err
	}
	return fetch[Resolver](ctx, s.client, opts)(v1.NewUpdateResolverRequestWithBody(s.client.server, id, jsonType, body))
}

// Replace sets the complete configuration of a resolver.
func (s *ResolversService) Replace(ctx context.Context, id string, req ReplaceResolverRequest, opts ...RequestOption) (*Resolver, error) {
	if err := needID(id); err != nil {
		return nil, err
	}
	return fetch[Resolver](ctx, s.client, opts)(v1.NewReplaceResolverRequest(s.client.server, id, nil, req))
}

// Delete deletes a resolver. It fails while a workspace uses it.
func (s *ResolversService) Delete(ctx context.Context, id string, opts ...RequestOption) error {
	if err := needID(id); err != nil {
		return err
	}
	return send(ctx, s.client, opts)(v1.NewDeleteResolverRequest(s.client.server, id))
}
