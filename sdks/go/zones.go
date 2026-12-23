package kibotos

import (
	"context"
	"iter"

	v1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/v1"
)

// ZonesService lists the availability zones.
type ZonesService struct{ client *Client }

// ListZonesRequest selects a page of zones.
type ListZonesRequest struct {
	// Limit is the size of a page.
	Limit int
	// PageToken asks for the page after an earlier one.
	PageToken string
}

// List returns one page of zones.
func (s *ZonesService) List(ctx context.Context, req ListZonesRequest, opts ...RequestOption) (*Page[Zone], error) {
	return fetch[Page[Zone]](ctx, s.client, opts)(v1.NewListZonesRequest(s.client.server, &v1.ListZonesParams{
		Limit: optional(req.Limit), PageToken: optional(req.PageToken),
	}))
}

// Iter iterates over all zones.
func (s *ZonesService) Iter(ctx context.Context, req ListZonesRequest, opts ...RequestOption) iter.Seq2[Zone, error] {
	return items(pages(req.PageToken, func(token string) (*Page[Zone], error) {
		req.PageToken = token
		return s.List(ctx, req, opts...)
	}))
}
