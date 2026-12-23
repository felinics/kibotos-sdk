package kibotos

import (
	"context"
	"iter"

	v1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/v1"
)

// EgressesService manages egresses: proxies and
// tunnels workspaces send traffic through.
type EgressesService struct{ client *Client }

// ListEgressesRequest filters a list of egresses.
type ListEgressesRequest struct {
	// Zone keeps the egresses of one zone.
	Zone string
	// Labels keeps the egresses that have all these labels.
	Labels map[string]string
	// Limit is the size of a page.
	Limit int
	// PageToken asks for the page after an earlier one.
	PageToken string
}

// UpdateEgressRequest changes an egress. Fields that are not set stay as they
// are.
type UpdateEgressRequest struct {
	// Name is the new name: [Some] sets it, [Null] removes it.
	Name Nullable[string] `json:"name,omitzero"`
	// Labels to set. Labels that are not named stay, and nil deletes one.
	Labels map[string]*string `json:"labels,omitzero"`
}

// Create creates an egress.
func (s *EgressesService) Create(ctx context.Context, req CreateEgressRequest, opts ...RequestOption) (*Egress, error) {
	return fetch[Egress](ctx, s.client, opts)(v1.NewCreateEgressRequest(s.client.server, nil, req))
}

// List returns one page of egresses.
func (s *EgressesService) List(ctx context.Context, req ListEgressesRequest, opts ...RequestOption) (*Page[Egress], error) {
	return fetch[Page[Egress]](ctx, s.client, opts)(withLabels(req.Labels)(v1.NewListEgressesRequest(s.client.server, &v1.ListEgressesParams{
		Zone: optional(req.Zone), Limit: optional(req.Limit), PageToken: optional(req.PageToken),
	})))
}

// Pages iterates over all pages. Use it instead of Iter to see which zones
// did not answer.
func (s *EgressesService) Pages(ctx context.Context, req ListEgressesRequest, opts ...RequestOption) iter.Seq2[*Page[Egress], error] {
	return pages(req.PageToken, func(token string) (*Page[Egress], error) {
		req.PageToken = token
		return s.List(ctx, req, opts...)
	})
}

// Iter iterates over all egresses.
func (s *EgressesService) Iter(ctx context.Context, req ListEgressesRequest, opts ...RequestOption) iter.Seq2[Egress, error] {
	return items(s.Pages(ctx, req, opts...))
}

// Get returns an egress.
func (s *EgressesService) Get(ctx context.Context, id string, opts ...RequestOption) (*Egress, error) {
	if err := needID(id); err != nil {
		return nil, err
	}
	return fetch[Egress](ctx, s.client, opts)(v1.NewGetEgressRequest(s.client.server, id))
}

// Update changes the name and the labels of an egress.
func (s *EgressesService) Update(ctx context.Context, id string, req UpdateEgressRequest, opts ...RequestOption) (*Egress, error) {
	if err := needID(id); err != nil {
		return nil, err
	}
	body, err := jsonBody(req)
	if err != nil {
		return nil, err
	}
	return fetch[Egress](ctx, s.client, opts)(v1.NewUpdateEgressRequestWithBody(s.client.server, id, jsonType, body))
}

// Replace sets the complete configuration of an egress. The API never returns
// secrets, so send them again.
func (s *EgressesService) Replace(ctx context.Context, id string, req ReplaceEgressRequest, opts ...RequestOption) (*Egress, error) {
	if err := needID(id); err != nil {
		return nil, err
	}
	return fetch[Egress](ctx, s.client, opts)(v1.NewReplaceEgressRequest(s.client.server, id, nil, req))
}

// Delete deletes an egress. It fails while a workspace uses it.
func (s *EgressesService) Delete(ctx context.Context, id string, opts ...RequestOption) error {
	if err := needID(id); err != nil {
		return err
	}
	return send(ctx, s.client, opts)(v1.NewDeleteEgressRequest(s.client.server, id))
}
