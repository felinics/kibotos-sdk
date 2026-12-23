package platform

import (
	"net/http"
	"strings"
	"time"

	v1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/v1"
)

func (s *Server) registryOperations() map[string]handler {
	return map[string]handler{"createRegistryCredential": s.createRegistryCredential}
}

func (s *Server) createRegistryCredential(c *call) (reply, error) {
	request, err := read[v1.CreateRegistryCredentialRequest](c)
	if err != nil {
		return reply{}, err
	}
	zone, err := s.createIn(request.Zone)
	if err != nil {
		return reply{}, err
	}
	if strings.ContainsAny(request.Repository, ":@") {
		return reply{}, invalid("repository", "repository has no tag or digest.")
	}
	return reply{http.StatusCreated, v1.RegistryCredential{
		Registry: "registry.example.com", RepositoryPrefix: "org-conformance", Repository: request.Repository, Zone: zone,
		Username: "conformance", Password: newID("pwd"), ExpiresAt: time.Now().UTC().Add(time.Duration(value(request.LifetimeSeconds, 3600)) * time.Second),
	}}, nil
}
