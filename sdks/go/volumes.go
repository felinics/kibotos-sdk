package kibotos

import (
	"context"
	"iter"
	"net/http"

	v1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/v1"
)

// VolumesService manages volumes.
type VolumesService struct{ client *Client }

// ListVolumesRequest filters a list of volumes.
type ListVolumesRequest struct {
	// Zone keeps the volumes of one zone.
	Zone string
	// Attached keeps the volumes that are bound to a workspace, or those that
	// are not.
	Attached *bool
	// Labels keeps the volumes that have all these labels.
	Labels map[string]string
	// Limit is the size of a page.
	Limit int
	// PageToken asks for the page after an earlier one.
	PageToken string
}

// UpdateVolumeRequest changes a volume. Fields that are not set stay as they
// are.
type UpdateVolumeRequest struct {
	// Name is the new name: [Some] sets it, [Null] removes it.
	Name Nullable[string] `json:"name,omitzero"`
	// Labels to set. Labels that are not named stay, and nil deletes one.
	Labels map[string]*string `json:"labels,omitzero"`
}

// Create creates a volume. It returns before the volume is available; a
// workspace can be created with it right away.
func (s *VolumesService) Create(ctx context.Context, req CreateVolumeRequest, opts ...RequestOption) (*Volume, error) {
	return fetch[Volume](ctx, s.client, opts)(v1.NewCreateVolumeRequest(s.client.server, nil, req))
}

// List returns one page of volumes.
func (s *VolumesService) List(ctx context.Context, req ListVolumesRequest, opts ...RequestOption) (*Page[Volume], error) {
	return fetch[Page[Volume]](ctx, s.client, opts)(withLabels(req.Labels)(v1.NewListVolumesRequest(s.client.server, &v1.ListVolumesParams{
		Zone: optional(req.Zone), Attached: req.Attached, Limit: optional(req.Limit), PageToken: optional(req.PageToken),
	})))
}

// Pages iterates over all pages. Use it instead of Iter to see which zones
// did not answer.
func (s *VolumesService) Pages(ctx context.Context, req ListVolumesRequest, opts ...RequestOption) iter.Seq2[*Page[Volume], error] {
	return pages(req.PageToken, func(token string) (*Page[Volume], error) {
		req.PageToken = token
		return s.List(ctx, req, opts...)
	})
}

// Iter iterates over all volumes.
func (s *VolumesService) Iter(ctx context.Context, req ListVolumesRequest, opts ...RequestOption) iter.Seq2[Volume, error] {
	return items(s.Pages(ctx, req, opts...))
}

// Get returns a volume.
func (s *VolumesService) Get(ctx context.Context, id string, opts ...RequestOption) (*Volume, error) {
	if err := needID(id); err != nil {
		return nil, err
	}
	return fetch[Volume](ctx, s.client, opts)(v1.NewGetVolumeRequest(s.client.server, id))
}

// Update changes the name and the labels of a volume.
func (s *VolumesService) Update(ctx context.Context, id string, req UpdateVolumeRequest, opts ...RequestOption) (*Volume, error) {
	if err := needID(id); err != nil {
		return nil, err
	}
	body, err := jsonBody(req)
	if err != nil {
		return nil, err
	}
	return fetch[Volume](ctx, s.client, opts)(v1.NewUpdateVolumeRequestWithBody(s.client.server, id, jsonType, body))
}

// Resize makes a volume larger. It returns before the new size is available.
func (s *VolumesService) Resize(ctx context.Context, id string, sizeGiB int, opts ...RequestOption) (*Volume, error) {
	if err := needID(id); err != nil {
		return nil, err
	}
	return fetch[Volume](ctx, s.client, opts)(v1.NewResizeVolumeRequest(s.client.server, id, nil, v1.ResizeVolumeRequest{SizeGib: sizeGiB}))
}

// Delete deletes a volume and its data. The volume must not be bound to a
// workspace.
func (s *VolumesService) Delete(ctx context.Context, id string, opts ...RequestOption) (*Volume, error) {
	if err := needID(id); err != nil {
		return nil, err
	}
	return fetch[Volume](ctx, s.client, opts)(v1.NewDeleteVolumeRequest(s.client.server, id))
}

// Wait waits until a volume has one of the statuses, by default
// [VolumeStatusAvailable]. It waits until the deadline of the context, or
// [DefaultWaitTimeout] if it has none.
//
// Do not wait for [VolumeStatusAttached]: a volume that a workspace uses can
// stay available. Its WorkspaceID tells whether a workspace is bound to it.
func (s *VolumesService) Wait(ctx context.Context, id string, statuses ...VolumeStatus) (*Volume, error) {
	if err := needID(id); err != nil {
		return nil, err
	}
	if len(statuses) == 0 {
		statuses = []VolumeStatus{VolumeStatusAvailable}
	}
	return wait[Volume](ctx, s.client, waiter[VolumeStatus]{
		kind: ResourceKindVolume, id: id, statuses: statuses, limit: DefaultWaitTimeout,
		request: func(statuses []VolumeStatus, seconds *int) (*http.Request, error) {
			return v1.NewWaitVolumeRequest(s.client.server, id, &v1.WaitVolumeParams{Status: statuses, Timeout: seconds})
		},
		load: func() (*http.Request, error) { return v1.NewGetVolumeRequest(s.client.server, id) },
	})
}
