package kibotos

import (
	"context"
	"net/http"
	"time"
)

type CreateRegistryCredentialRequest struct {
	// Repository is the one repository the credential can push to, below the
	// repository prefix of the organization and without a tag or digest, such as
	// "images/runner". Required.
	Repository string `json:"repository"`
	// LifetimeSeconds accepts 60 to 3600. Zero selects the server default of 3600.
	LifetimeSeconds int    `json:"lifetime_seconds,omitempty"`
	Zone            string `json:"zone,omitempty"`
}

type RegistryCredential struct {
	ExpiresAt time.Time `json:"expires_at"`
	Password  string    `json:"password"`
	Registry  string    `json:"registry"`
	// Repository is the granted repository, relative to RepositoryPrefix.
	Repository       string `json:"repository"`
	RepositoryPrefix string `json:"repository_prefix"`
	Username         string `json:"username"`
	Zone             string `json:"zone"`
}

// RegistryService issues short-lived credentials for the managed OCI registry.
type RegistryService struct{ client *Client }

// CreateCredential issues a credential that pushes to a single repository.
func (s *RegistryService) CreateCredential(ctx context.Context, body CreateRegistryCredentialRequest, opts ...RequestOption) (*RegistryCredential, error) {
	return requestJSON[RegistryCredential](ctx, s.client, http.MethodPost, "/registry/credentials", nil, body, opts)
}
