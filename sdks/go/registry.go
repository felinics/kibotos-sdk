package kibotos

import (
	"context"

	v1 "github.com/felinics/kibotos-sdk/sdks/go/internal/gen/v1"
)

// RegistryService issues credentials for the image registry of a zone.
type RegistryService struct{ client *Client }

// CreateCredential issues a credential that allows pushing to one repository.
// Register the pushed image with [TemplatesService.Create] or
// [PacksService.Create]. To let Kibotos build the image, use
// [TemplatesService.Build] or [PacksService.Build] instead.
func (s *RegistryService) CreateCredential(ctx context.Context, req CreateRegistryCredentialRequest, opts ...RequestOption) (*RegistryCredential, error) {
	return fetch[RegistryCredential](ctx, s.client, opts)(v1.NewCreateRegistryCredentialRequest(s.client.server, req))
}
