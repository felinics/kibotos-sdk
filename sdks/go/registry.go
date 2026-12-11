package kibotos

import (
	"context"
	"net/http"
	"time"
)

type CreateRegistryCredentialRequest struct {
	// LifetimeSeconds accepts 60 to 3600. Zero selects the server default of 3600.
	LifetimeSeconds int    `json:"lifetime_seconds,omitempty"`
	Zone            string `json:"zone,omitempty"`
}

type RegistryCredential struct {
	ExpiresAt        time.Time `json:"expires_at"`
	Password         string    `json:"password"`
	Registry         string    `json:"registry"`
	RepositoryPrefix string    `json:"repository_prefix"`
	Username         string    `json:"username"`
	Zone             string    `json:"zone"`
}

// RegistryService issues short-lived credentials for the managed OCI registry.
type RegistryService struct{ client *Client }

func (s *RegistryService) CreateCredential(ctx context.Context, body CreateRegistryCredentialRequest, opts ...RequestOption) (*RegistryCredential, error) {
	return requestJSON[RegistryCredential](ctx, s.client, http.MethodPost, "/registry/credentials", nil, body, opts)
}
