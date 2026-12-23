package kibotos

import (
	"context"
	"errors"
	"iter"
	"net/http"
	"net/url"
	"time"
)

// TemplateOwner represents the ownership scope of a template.
type TemplateOwner string

const (
	TemplateOwnerPlatform     TemplateOwner = "platform"
	TemplateOwnerOrganization TemplateOwner = "organization"
)

// TemplateRevisionSummary is a compact reference to a template revision.
type TemplateRevisionSummary struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

// Template represents a workspace template.
type Template struct {
	Zone            *string                  `json:"zone"`
	Tags            map[string]string        `json:"tags"`
	ID              string                   `json:"id"`
	Owner           TemplateOwner            `json:"owner"`
	DisplayName     string                   `json:"display_name"`
	Description     string                   `json:"description"`
	DefaultRevision string                   `json:"default_revision"`
	LatestRevision  *TemplateRevisionSummary `json:"latest_revision"`
	Zones           []string                 `json:"zones"`
	CreatedAt       *time.Time               `json:"created_at"`
	UpdatedAt       *time.Time               `json:"updated_at"`
}

// Template revision lifecycle values returned in Status.
const (
	TemplateRevisionStatusBuilding   = "building"
	TemplateRevisionStatusDeleting   = "deleting"
	TemplateRevisionStatusDisabled   = "disabled"
	TemplateRevisionStatusFailed     = "failed"
	TemplateRevisionStatusPending    = "pending"
	TemplateRevisionStatusPublishing = "publishing"
	TemplateRevisionStatusReady      = "ready"
)

// PlatformDirectories lists the directories an image declares for one architecture.
type PlatformDirectories struct {
	Architecture string   `json:"architecture"`
	Directories  []string `json:"directories"`
}

// TemplateRevision represents a specific immutable revision of a template.
type TemplateRevision struct {
	// PlatformDirectories are the VOLUME paths of the image, by architecture.
	PlatformDirectories []PlatformDirectories `json:"platform_directories"`
	SelectionState      string                `json:"selection_state"`
	SelectionReason     *string               `json:"selection_reason"`
	DeliveryState       string                `json:"delivery_state"`
	DeliveryReason      *string               `json:"delivery_reason"`
	PublishedAt         *time.Time            `json:"published_at"`
	ID                  string                `json:"id"`
	TemplateID          string                `json:"template_id"`
	Status              string                `json:"status"`
	Failure             *FailureInfo          `json:"failure"`
	Source              map[string]any        `json:"source"`
	Process             map[string]any        `json:"process"`
	SizeMiB             *int64                `json:"size_mib"`
	Zones               []string              `json:"zones"`
	CreatedAt           *time.Time            `json:"created_at"`
	ReadyAt             *time.Time            `json:"ready_at"`
}

type CreateTemplateRequest struct {
	Description string   `json:"description"`
	Digest      string   `json:"digest"`
	DisplayName string   `json:"display_name"`
	Repository  string   `json:"repository"`
	Shell       string   `json:"shell,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	User        string   `json:"user,omitempty"`
	Zone        string   `json:"zone,omitempty"`
}

type CreateTemplateRevisionRequest struct {
	Description *string  `json:"description,omitempty"`
	Digest      string   `json:"digest"`
	DisplayName *string  `json:"display_name,omitempty"`
	Repository  string   `json:"repository"`
	Shell       string   `json:"shell,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	User        string   `json:"user,omitempty"`
}

type SetTemplateTagRequest struct {
	ExpectAbsent     *bool  `json:"expect_absent,omitempty"`
	ExpectedRevision string `json:"expected_revision,omitempty"`
	Revision         string `json:"revision"`
}

type TemplateTag struct {
	Revision string `json:"revision"`
	Tag      string `json:"tag"`
}

type CreateTemplateResponse struct {
	Template
	Revision TemplateRevision `json:"revision"`
}

// TemplateListParams specifies optional filters and pagination for listing templates.
type TemplateListParams struct {
	Owner     TemplateOwner
	Zone      string
	Limit     int
	PageToken string
}

// TemplateRevisionListParams specifies optional pagination for listing template revisions.
type TemplateRevisionListParams struct {
	Limit     int
	PageToken string
}

// TemplatesService handles communication with the templates endpoints.
type TemplatesService struct {
	client *Client
}

// List returns a page of templates across zones.
func (s *TemplatesService) List(ctx context.Context, params *TemplateListParams, opts ...RequestOption) (*MultiZonePage[Template], error) {
	q := url.Values{}
	if params != nil {
		if params.Owner != "" {
			q.Set("owner", string(params.Owner))
		}
		if params.Zone != "" {
			q.Set("zone", params.Zone)
		}
		addPaginationParams(q, params.Limit, params.PageToken)
	}
	var page MultiZonePage[Template]
	if err := s.client.do(ctx, http.MethodGet, "/templates", q, nil, &page, opts...); err != nil {
		return nil, err
	}
	return &page, nil
}

// Iter returns an iterator over all matching templates across pages.
func (s *TemplatesService) Iter(ctx context.Context, params *TemplateListParams, opts ...RequestOption) iter.Seq2[Template, error] {
	return func(yield func(Template, error) bool) {
		var p TemplateListParams
		if params != nil {
			p = *params
		}
		for {
			page, err := s.List(ctx, &p, opts...)
			if err != nil {
				yield(Template{}, err)
				return
			}
			for _, item := range page.Data {
				if !yield(item, nil) {
					return
				}
			}
			next := page.Token()
			if next == "" || next == p.PageToken {
				return
			}
			p.PageToken = next
		}
	}
}

// Get retrieves a single template by ID.
func (s *TemplatesService) Get(ctx context.Context, id string, opts ...RequestOption) (*Template, error) {
	if id == "" {
		return nil, errors.New("kibotos: template id is required")
	}
	var tpl Template
	if err := s.client.do(ctx, http.MethodGet, "/templates/"+url.PathEscape(id), nil, nil, &tpl, opts...); err != nil {
		return nil, err
	}
	return &tpl, nil
}

// ListRevisions returns a page of revisions for a template.
func (s *TemplatesService) ListRevisions(ctx context.Context, templateID string, params *TemplateRevisionListParams, opts ...RequestOption) (*Page[TemplateRevision], error) {
	if templateID == "" {
		return nil, errors.New("kibotos: template id is required")
	}
	q := url.Values{}
	if params != nil {
		addPaginationParams(q, params.Limit, params.PageToken)
	}
	var page Page[TemplateRevision]
	path := "/templates/" + url.PathEscape(templateID) + "/revisions"
	if err := s.client.do(ctx, http.MethodGet, path, q, nil, &page, opts...); err != nil {
		return nil, err
	}
	return &page, nil
}

// GetRevision retrieves a specific revision of a template.
func (s *TemplatesService) GetRevision(ctx context.Context, templateID, revisionID string, opts ...RequestOption) (*TemplateRevision, error) {
	if templateID == "" {
		return nil, errors.New("kibotos: template id is required")
	}
	if revisionID == "" {
		return nil, errors.New("kibotos: revision id is required")
	}
	var rev TemplateRevision
	path := "/templates/" + url.PathEscape(templateID) + "/revisions/" + url.PathEscape(revisionID)
	if err := s.client.do(ctx, http.MethodGet, path, nil, nil, &rev, opts...); err != nil {
		return nil, err
	}
	return &rev, nil
}

func (s *TemplatesService) Create(ctx context.Context, body CreateTemplateRequest, opts ...RequestOption) (*CreateTemplateResponse, error) {
	return requestJSON[CreateTemplateResponse](ctx, s.client, http.MethodPost, "/templates", nil, body, opts)
}

func (s *TemplatesService) Delete(ctx context.Context, id string, opts ...RequestOption) error {
	if id == "" {
		return errors.New("kibotos: template id is required")
	}
	return s.client.do(ctx, http.MethodDelete, "/templates/"+url.PathEscape(id), nil, nil, nil, withGeneratedKey(opts)...)
}

func (s *TemplatesService) CreateRevision(ctx context.Context, id string, body CreateTemplateRevisionRequest, opts ...RequestOption) (*TemplateRevision, error) {
	if id == "" {
		return nil, errors.New("kibotos: template id is required")
	}
	return requestJSON[TemplateRevision](ctx, s.client, http.MethodPost, "/templates/"+url.PathEscape(id)+"/revisions", nil, body, opts)
}

func (s *TemplatesService) DeleteRevision(ctx context.Context, id, revisionID string, opts ...RequestOption) error {
	if id == "" || revisionID == "" {
		return errors.New("kibotos: template id and revision id are required")
	}
	path := "/templates/" + url.PathEscape(id) + "/revisions/" + url.PathEscape(revisionID)
	return s.client.do(ctx, http.MethodDelete, path, nil, nil, nil, withGeneratedKey(opts)...)
}

func (s *TemplatesService) SetTag(ctx context.Context, id, tag string, body SetTemplateTagRequest, opts ...RequestOption) (*TemplateTag, error) {
	if id == "" || tag == "" {
		return nil, errors.New("kibotos: template id and tag are required")
	}
	path := "/templates/" + url.PathEscape(id) + "/tags/" + url.PathEscape(tag)
	return requestJSON[TemplateTag](ctx, s.client, http.MethodPut, path, nil, body, withGeneratedKey(opts))
}

func (s *TemplatesService) DeleteTag(ctx context.Context, id, tag, expectedRevision string, opts ...RequestOption) error {
	if id == "" || tag == "" || expectedRevision == "" {
		return errors.New("kibotos: template id, tag and expected revision are required")
	}
	path := "/templates/" + url.PathEscape(id) + "/tags/" + url.PathEscape(tag)
	return s.client.do(ctx, http.MethodDelete, path, url.Values{"expected_revision": {expectedRevision}}, nil, nil, withGeneratedKey(opts)...)
}
