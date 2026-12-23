package platform

import (
	"net/http"

	"github.com/felinics/kibotos-sdk/conformance/internal/dataplane"
	v1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/v1"
	"github.com/felinics/kibotos-sdk/conformance/internal/guest"
)

func (s *Server) sessionOperations() map[string]handler {
	return map[string]handler{"createWorkspaceSession": s.createWorkspaceSession}
}

func (s *Server) createWorkspaceSession(c *call) (reply, error) {
	request, err := read[v1.CreateWorkspaceSessionRequest](c)
	if err != nil {
		return reply{}, err
	}
	targets := []guest.Target{}
	for _, input := range list(request.ServiceTargets) {
		target, err := guest.NewTarget(string(value(input.TCPFamily, "")), value(input.TCPPort, 0), value(input.UnixPath, ""))
		if err != nil {
			return reply{}, invalid("service_targets", err.Error())
		}
		targets = append(targets, target)
	}
	w, err := s.workspace(c)
	if err != nil {
		return reply{}, err
	}
	if w.Status != "available" {
		return reply{}, invalidState(w.Status)
	}
	if expected := request.ExpectedGeneration; expected != nil && *expected != w.generation {
		return reply{}, conflict("The workspace has started a new execution since.").with("generation", w.generation)
	}
	scopes := []string{dataplane.FilesRead, dataplane.FilesWrite, dataplane.Processes, dataplane.Desktop}
	if len(targets) > 0 {
		scopes = append(scopes, dataplane.Services)
	}
	settings := s.control.Settings()
	session := s.sessions.Issue(dataplane.Grant{WorkspaceID: w.ID, Guest: w.guest, Scopes: scopes, Targets: targets, Lifetime: settings.SessionLifetime()})
	named := make([]v1.WorkspaceSessionScope, len(scopes))
	for i, scope := range scopes {
		named[i] = v1.WorkspaceSessionScope(scope)
	}
	return reply{http.StatusCreated, v1.WorkspaceSession{
		ID: newID("dps"), WorkspaceID: w.ID, Generation: w.generation, Endpoint: s.sessions.Endpoint, Credential: session.Credential, Scopes: &named,
		ExpiresAt: session.ExpiresAt, MaxRequestBodyBytes: int(settings.MaxRequestBodyBytes),
	}}, nil
}
