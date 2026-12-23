package platform

import (
	"net/http"
	"slices"
	"time"

	v1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/v1"
)

type resolver struct {
	v1.Resolver
	sequence int64
}

func (s *Server) resolverOperations() map[string]handler {
	return map[string]handler{
		"createResolver":  s.createResolver,
		"listResolvers":   s.listResolvers,
		"getResolver":     s.getResolver,
		"updateResolver":  s.updateResolver,
		"replaceResolver": s.replaceResolver,
		"deleteResolver":  s.deleteResolver,
	}
}

func (s *Server) createResolver(c *call) (reply, error) {
	request, err := read[v1.CreateResolverRequest](c)
	if err != nil {
		return reply{}, err
	}
	zone, err := s.createIn(request.Zone)
	if err != nil {
		return reply{}, err
	}
	if err := checkLabels(labelsOf(request.Labels)); err != nil {
		return reply{}, err
	}
	now := time.Now().UTC()
	r := &resolver{sequence: s.next(), Resolver: v1.Resolver{ID: newID("rsv"), Zone: zone, Name: request.Name, Labels: labelsOf(request.Labels), CreatedAt: now, UpdatedAt: now}}
	if err := r.configure(v1.ReplaceResolverRequest{Protocol: request.Protocol, UDP: request.UDP, TCP: request.TCP, TLS: request.TLS, HTTPS: request.HTTPS}); err != nil {
		return reply{}, err
	}
	s.resolvers = append(s.resolvers, r)
	return reply{http.StatusCreated, r.Resolver}, nil
}

func (s *Server) listResolvers(c *call) (reply, error) {
	filter, unavailable, err := s.listZonesOf(c)
	if err != nil {
		return reply{}, err
	}
	matching := slices.DeleteFunc(slices.Clone(s.resolvers), func(r *resolver) bool { return !s.listed(r.Zone, filter) || !c.matchesLabels(r.Labels) })
	matching, next, err := page(s, c, matching, func(r *resolver) string { return byZone(r.Zone, r.sequence) })
	if err != nil {
		return reply{}, err
	}
	data := []v1.Resolver{}
	for _, r := range matching {
		data = append(data, r.Resolver)
	}
	return reply{http.StatusOK, v1.ResolverPage{Data: data, NextPageToken: next, UnavailableZones: unavailable}}, nil
}

func (s *Server) getResolver(c *call) (reply, error) {
	r, err := s.resolver(c.PathValue("id"))
	if err != nil {
		return reply{}, err
	}
	return reply{http.StatusOK, r.Resolver}, nil
}

func (s *Server) updateResolver(c *call) (reply, error) {
	request, err := read[v1.UpdateResolverRequest](c)
	if err != nil {
		return reply{}, err
	}
	r, err := s.resolver(c.PathValue("id"))
	if err != nil {
		return reply{}, err
	}
	labels, err := patchLabels(r.Labels, request.Labels)
	if err != nil {
		return reply{}, err
	}
	if c.sent("name") {
		r.Name = request.Name
	}
	r.Labels, r.UpdatedAt = labels, time.Now().UTC()
	return reply{http.StatusOK, r.Resolver}, nil
}

func (s *Server) replaceResolver(c *call) (reply, error) {
	request, err := read[v1.ReplaceResolverRequest](c)
	if err != nil {
		return reply{}, err
	}
	r, err := s.resolver(c.PathValue("id"))
	if err != nil {
		return reply{}, err
	}
	if err := r.configure(request); err != nil {
		return reply{}, err
	}
	r.UpdatedAt = time.Now().UTC()
	return reply{http.StatusOK, r.Resolver}, nil
}

func (s *Server) deleteResolver(c *call) (reply, error) {
	r, err := s.resolver(c.PathValue("id"))
	if err != nil {
		return reply{}, err
	}
	used := slices.ContainsFunc(s.workspaces, func(w *workspace) bool {
		return !w.deleted && slices.ContainsFunc(w.Network.Resolvers, func(rule v1.NetworkResolverRule) bool { return rule.ResolverID == r.ID })
	})
	if used {
		return reply{}, inUse("The network policy of a workspace refers to the resolver.")
	}
	s.resolvers = slices.DeleteFunc(s.resolvers, func(other *resolver) bool { return other == r })
	return reply{status: http.StatusNoContent}, nil
}

func (s *Server) resolver(id string) (*resolver, error) {
	for _, r := range s.resolvers {
		if r.ID == id {
			return r, s.reachable(r.Zone)
		}
	}
	return nil, notFound("resolver")
}

// configure replaces the upstream. It keeps r when it is not valid.
func (r *resolver) configure(input v1.ReplaceResolverRequest) error {
	branches := map[v1.ResolverProtocol]bool{"udp": input.UDP != nil, "tcp": input.TCP != nil, "tls": input.TLS != nil, "https": input.HTTPS != nil}
	for protocol, set := range branches {
		if set != (protocol == input.Protocol) {
			return invalid(string(protocol), "Set exactly the upstream of the protocol.")
		}
	}
	r.Protocol, r.UDP, r.TCP, r.TLS, r.HTTPS = input.Protocol, input.UDP, input.TCP, input.TLS, input.HTTPS
	r.Revision++
	return nil
}
