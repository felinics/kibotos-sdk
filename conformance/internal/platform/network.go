package platform

import (
	"net/netip"

	v1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/v1"
)

// setNetwork replaces the network policy of w. Nothing changes when the policy
// is not valid.
func (s *Server) setNetwork(w *workspace, input v1.WorkspaceNetworkInput) error {
	next := v1.WorkspaceNetwork{
		Mode: input.Mode, Allow: list(input.Allow), Deny: list(input.Deny), Egresses: list(input.Egresses), Resolvers: list(input.Resolvers),
		Applied: w.Network.Applied, Revision: pointer(value(w.Network.Revision, 0) + 1),
	}
	if next.Mode == "deny_all" && len(next.Allow)+len(next.Deny)+len(next.Egresses)+len(next.Resolvers) > 0 {
		return invalid("network.mode", "deny_all takes no further rules.")
	}
	for field, entries := range map[string][]string{"network.allow": next.Allow, "network.deny": next.Deny} {
		if err := checkDestinations(field, entries); err != nil {
			return err
		}
	}
	for _, rule := range next.Egresses {
		e, err := s.egress(rule.EgressID)
		if err != nil {
			return err
		}
		if e.Zone != w.Zone {
			return zoneMismatch("egress")
		}
		if err := checkDestinations("network.egresses.destinations", rule.Destinations); err != nil {
			return err
		}
		if e.Protocol == "wireguard" && s.usedByAnother(w, e.ID) {
			return inUse("A WireGuard egress serves one workspace.")
		}
	}
	for _, rule := range next.Resolvers {
		r, err := s.resolver(rule.ResolverID)
		if err != nil {
			return err
		}
		if r.Zone != w.Zone {
			return zoneMismatch("resolver")
		}
		if (rule.Path.Type == "egress") != (rule.Path.EgressID != nil) {
			return invalid("network.resolvers.path.egress_id", "Set egress_id exactly when type is egress.")
		}
		if rule.Path.EgressID != nil && (len(next.Egresses) == 0 || next.Egresses[0].EgressID != *rule.Path.EgressID) {
			return invalid("network.resolvers.path.egress_id", "The egress must be listed in the same policy.")
		}
		if rule.Path.EgressID != nil && r.Protocol == "udp" {
			if e, err := s.egress(*rule.Path.EgressID); err != nil || !e.UDPEnabled {
				return invalid("network.resolvers.path.egress_id", "A udp resolver needs an egress with udp_enabled.")
			}
		}
	}
	w.Network = next
	return nil
}

func (s *Server) usedByAnother(w *workspace, egressID string) bool {
	for _, other := range s.workspaces {
		if other == w || other.deleted {
			continue
		}
		for _, rule := range other.Network.Egresses {
			if rule.EgressID == egressID {
				return true
			}
		}
	}
	return false
}

// checkDestinations accepts canonical IP addresses and CIDRs.
func checkDestinations(field string, entries []string) error {
	for _, entry := range entries {
		address, addressErr := netip.ParseAddr(entry)
		prefix, prefixErr := netip.ParsePrefix(entry)
		if (addressErr != nil || address.String() != entry) && (prefixErr != nil || prefix.Masked().String() != entry) {
			return invalid(field, "Each entry must be a canonical IP address or CIDR.")
		}
	}
	return nil
}

func zoneMismatch(kind string) *problem {
	return fail(400, "zone_mismatch", "The "+kind+" must belong to the zone of the workspace.")
}
