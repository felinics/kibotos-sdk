package kibotos

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"
)

// PackOwner tells who published a Pack.
type PackOwner string

const (
	PackOwnerPlatform     PackOwner = "platform"
	PackOwnerOrganization PackOwner = "organization"
)

type Pack struct {
	Owner                PackOwner         `json:"owner"`
	Tags                 map[string]string `json:"tags"`
	ID                   string            `json:"id"`
	DisplayName          string            `json:"display_name"`
	Description          string            `json:"description"`
	DefaultRevision      string            `json:"default_revision"`
	Architectures        []string          `json:"architectures"`
	Architecture         string            `json:"architecture"`
	Version              string            `json:"version"`
	GuestRequirements    []string          `json:"guest_requirements"`
	ProvidedCapabilities []string          `json:"provided_capabilities"`
	PublishedAt          time.Time         `json:"published_at"`
	Zones                []string          `json:"zones"`
}

type PackRevision struct {
	SelectionState       string    `json:"selection_state"`
	SelectionReason      *string   `json:"selection_reason"`
	DeliveryState        string    `json:"delivery_state"`
	DeliveryReason       *string   `json:"delivery_reason"`
	ID                   string    `json:"id"`
	PackID               string    `json:"pack_id"`
	Architectures        []string  `json:"architectures"`
	Architecture         string    `json:"architecture"`
	Version              string    `json:"version"`
	GuestRequirements    []string  `json:"guest_requirements"`
	ProvidedCapabilities []string  `json:"provided_capabilities"`
	PublishedAt          time.Time `json:"published_at"`
	Zones                []string  `json:"zones"`
}

type PackListParams struct {
	Zone      string
	Limit     int
	PageToken string
}

// CreatePackRequest publishes an image of the managed registry as an organization Pack.
type CreatePackRequest struct {
	Description string   `json:"description"`
	Digest      string   `json:"digest"`
	DisplayName string   `json:"display_name"`
	Repository  string   `json:"repository"`
	Tags        []string `json:"tags,omitempty"`
	Zone        string   `json:"zone,omitempty"`
}

type CreatePackRevisionRequest struct {
	Description *string  `json:"description,omitempty"`
	Digest      string   `json:"digest"`
	DisplayName *string  `json:"display_name,omitempty"`
	Repository  string   `json:"repository"`
	Tags        []string `json:"tags,omitempty"`
}

// SetPackTagRequest moves a tag. Set ExpectedRevision to the revision the tag
// points to now, or ExpectAbsent for a new tag.
type SetPackTagRequest struct {
	ExpectAbsent     *bool  `json:"expect_absent,omitempty"`
	ExpectedRevision string `json:"expected_revision,omitempty"`
	Revision         string `json:"revision"`
}

type PackTag struct {
	Revision string `json:"revision"`
	Tag      string `json:"tag"`
}

// PacksService reads the Packs of Kibotos and manages those of the organization.
type PacksService struct{ client *Client }

func (s *PacksService) List(ctx context.Context, params *PackListParams, opts ...RequestOption) (*MultiZonePage[Pack], error) {
	query := url.Values{}
	if params != nil {
		addPaginationParams(query, params.Limit, params.PageToken)
		if params.Zone != "" {
			query.Set("zone", params.Zone)
		}
	}
	return requestJSON[MultiZonePage[Pack]](ctx, s.client, http.MethodGet, "/packs", query, nil, opts)
}

func (s *PacksService) Get(ctx context.Context, id string, opts ...RequestOption) (*Pack, error) {
	if id == "" {
		return nil, errors.New("kibotos: pack id is required")
	}
	return requestJSON[Pack](ctx, s.client, http.MethodGet, "/packs/"+url.PathEscape(id), nil, nil, opts)
}

func (s *PacksService) GetRevision(ctx context.Context, packID, revisionID string, opts ...RequestOption) (*PackRevision, error) {
	if packID == "" || revisionID == "" {
		return nil, errors.New("kibotos: pack id and revision id are required")
	}
	path := "/packs/" + url.PathEscape(packID) + "/revisions/" + url.PathEscape(revisionID)
	return requestJSON[PackRevision](ctx, s.client, http.MethodGet, path, nil, nil, opts)
}

// Create publishes an organization Pack and returns its first revision. The ID
// of the Pack is in PackID.
func (s *PacksService) Create(ctx context.Context, body CreatePackRequest, opts ...RequestOption) (*PackRevision, error) {
	return requestJSON[PackRevision](ctx, s.client, http.MethodPost, "/packs", nil, body, opts)
}

// Delete deletes an organization Pack that has no revisions left.
func (s *PacksService) Delete(ctx context.Context, id string, opts ...RequestOption) error {
	if id == "" {
		return errors.New("kibotos: pack id is required")
	}
	return s.client.do(ctx, http.MethodDelete, "/packs/"+url.PathEscape(id), nil, nil, nil, withGeneratedKey(opts)...)
}

func (s *PacksService) CreateRevision(ctx context.Context, id string, body CreatePackRevisionRequest, opts ...RequestOption) (*PackRevision, error) {
	if id == "" {
		return nil, errors.New("kibotos: pack id is required")
	}
	return requestJSON[PackRevision](ctx, s.client, http.MethodPost, "/packs/"+url.PathEscape(id)+"/revisions", nil, body, opts)
}

// DeleteRevision deletes a revision that no tag and no workspace refers to.
func (s *PacksService) DeleteRevision(ctx context.Context, id, revisionID string, opts ...RequestOption) error {
	if id == "" || revisionID == "" {
		return errors.New("kibotos: pack id and revision id are required")
	}
	path := "/packs/" + url.PathEscape(id) + "/revisions/" + url.PathEscape(revisionID)
	return s.client.do(ctx, http.MethodDelete, path, nil, nil, nil, withGeneratedKey(opts)...)
}

func (s *PacksService) SetTag(ctx context.Context, id, tag string, body SetPackTagRequest, opts ...RequestOption) (*PackTag, error) {
	if id == "" || tag == "" {
		return nil, errors.New("kibotos: pack id and tag are required")
	}
	path := "/packs/" + url.PathEscape(id) + "/tags/" + url.PathEscape(tag)
	return requestJSON[PackTag](ctx, s.client, http.MethodPut, path, nil, body, withGeneratedKey(opts))
}

func (s *PacksService) DeleteTag(ctx context.Context, id, tag, expectedRevision string, opts ...RequestOption) error {
	if id == "" || tag == "" || expectedRevision == "" {
		return errors.New("kibotos: pack id, tag and expected revision are required")
	}
	path := "/packs/" + url.PathEscape(id) + "/tags/" + url.PathEscape(tag)
	return s.client.do(ctx, http.MethodDelete, path, url.Values{"expected_revision": {expectedRevision}}, nil, nil, withGeneratedKey(opts)...)
}
