package platform

import (
	"crypto/ecdh"
	"encoding/base64"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	v1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/v1"
)

type egress struct {
	v1.Egress
	sequence int64
}

func (s *Server) egressOperations() map[string]handler {
	return map[string]handler{
		"createEgress":  s.createEgress,
		"listEgresses":  s.listEgresses,
		"getEgress":     s.getEgress,
		"updateEgress":  s.updateEgress,
		"replaceEgress": s.replaceEgress,
		"deleteEgress":  s.deleteEgress,
	}
}

func (s *Server) createEgress(c *call) (reply, error) {
	request, err := read[v1.CreateEgressRequest](c)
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
	e := &egress{sequence: s.next(), Egress: v1.Egress{ID: newID("egr"), Zone: zone, Name: request.Name, Labels: labelsOf(request.Labels), CreatedAt: now, UpdatedAt: now}}
	if err := e.configure(v1.ReplaceEgressRequest{
		Protocol: request.Protocol, Socks5: request.Socks5, Wireguard: request.Wireguard, Shadowsocks: request.Shadowsocks,
		UDPEnabled: request.UDPEnabled, IcmpEnabled: request.IcmpEnabled,
	}); err != nil {
		return reply{}, err
	}
	s.egresses = append(s.egresses, e)
	return reply{http.StatusCreated, e.Egress}, nil
}

func (s *Server) listEgresses(c *call) (reply, error) {
	filter, unavailable, err := s.listZonesOf(c)
	if err != nil {
		return reply{}, err
	}
	matching := slices.DeleteFunc(slices.Clone(s.egresses), func(e *egress) bool { return !s.listed(e.Zone, filter) || !c.matchesLabels(e.Labels) })
	matching, next, err := page(s, c, matching, func(e *egress) string { return byZone(e.Zone, e.sequence) })
	if err != nil {
		return reply{}, err
	}
	data := []v1.Egress{}
	for _, e := range matching {
		data = append(data, e.Egress)
	}
	return reply{http.StatusOK, v1.EgressPage{Data: data, NextPageToken: next, UnavailableZones: unavailable}}, nil
}

func (s *Server) getEgress(c *call) (reply, error) {
	e, err := s.egress(c.PathValue("id"))
	if err != nil {
		return reply{}, err
	}
	return reply{http.StatusOK, e.Egress}, nil
}

func (s *Server) updateEgress(c *call) (reply, error) {
	request, err := read[v1.UpdateEgressRequest](c)
	if err != nil {
		return reply{}, err
	}
	e, err := s.egress(c.PathValue("id"))
	if err != nil {
		return reply{}, err
	}
	labels, err := patchLabels(e.Labels, request.Labels)
	if err != nil {
		return reply{}, err
	}
	if c.sent("name") {
		e.Name = request.Name
	}
	e.Labels, e.UpdatedAt = labels, time.Now().UTC()
	return reply{http.StatusOK, e.Egress}, nil
}

func (s *Server) replaceEgress(c *call) (reply, error) {
	request, err := read[v1.ReplaceEgressRequest](c)
	if err != nil {
		return reply{}, err
	}
	e, err := s.egress(c.PathValue("id"))
	if err != nil {
		return reply{}, err
	}
	if request.Protocol != e.Protocol && s.usesEgress(e.ID) {
		return reply{}, inUse("The protocol of an egress a workspace uses cannot change.")
	}
	if request.Protocol == "wireguard" && value(request.DrainSeconds, 0) != 0 {
		return reply{}, invalid("drain_seconds", "drain_seconds must be 0 for WireGuard.")
	}
	if e.UDPEnabled && !value(request.UDPEnabled, false) && s.carriesUDP(e.ID) {
		return reply{}, inUse("A udp resolver uses the egress.")
	}
	if err := e.configure(request); err != nil {
		return reply{}, err
	}
	e.UpdatedAt = time.Now().UTC()
	return reply{http.StatusOK, e.Egress}, nil
}

func (s *Server) deleteEgress(c *call) (reply, error) {
	e, err := s.egress(c.PathValue("id"))
	if err != nil {
		return reply{}, err
	}
	if s.usesEgress(e.ID) {
		return reply{}, inUse("The network policy of a workspace refers to the egress.")
	}
	s.egresses = slices.DeleteFunc(s.egresses, func(other *egress) bool { return other == e })
	return reply{status: http.StatusNoContent}, nil
}

func (s *Server) egress(id string) (*egress, error) {
	for _, e := range s.egresses {
		if e.ID == id {
			return e, s.reachable(e.Zone)
		}
	}
	return nil, notFound("egress")
}

func (s *Server) usesEgress(id string) bool {
	return slices.ContainsFunc(s.workspaces, func(w *workspace) bool {
		return !w.deleted && slices.ContainsFunc(w.Network.Egresses, func(rule v1.NetworkEgressRule) bool { return rule.EgressID == id })
	})
}

// carriesUDP reports whether queries to a udp resolver go through an egress.
func (s *Server) carriesUDP(id string) bool {
	return slices.ContainsFunc(s.workspaces, func(w *workspace) bool {
		return !w.deleted && slices.ContainsFunc(w.Network.Resolvers, func(rule v1.NetworkResolverRule) bool {
			r, err := s.resolver(rule.ResolverID)
			return err == nil && r.Protocol == "udp" && rule.Path.EgressID != nil && *rule.Path.EgressID == id
		})
	})
}

// configure replaces the settings of the protocol. It keeps e when they are
// not valid.
func (e *egress) configure(input v1.ReplaceEgressRequest) error {
	branches := map[v1.EgressProtocol]bool{"socks5": input.Socks5 != nil, "wireguard": input.Wireguard != nil, "shadowsocks": input.Shadowsocks != nil}
	for protocol, set := range branches {
		if set != (protocol == input.Protocol) {
			return invalid(string(protocol), "Set exactly the settings of the protocol.")
		}
	}
	if value(input.IcmpEnabled, false) && input.Protocol != "wireguard" {
		return invalid("icmp_enabled", "Only a WireGuard egress carries ICMP.")
	}
	next := e.Egress
	next.Protocol, next.Socks5, next.Wireguard, next.Shadowsocks = input.Protocol, nil, nil, nil
	next.UDPEnabled, next.IcmpEnabled = value(input.UDPEnabled, false), value(input.IcmpEnabled, false)
	next.Revision++
	switch input.Protocol {
	case "socks5":
		if reserved(input.Socks5.Address) {
			return invalid("socks5.address", reservedAddress)
		}
		next.Socks5 = &v1.EgressSocks5{Address: input.Socks5.Address, Username: input.Socks5.Username}
		if tls := input.Socks5.TLS; tls != nil {
			next.Socks5.TLS = &v1.EgressTLS{CaCert: tls.CaCert, ServerName: tls.ServerName}
		}
	case "shadowsocks":
		if reserved(input.Shadowsocks.Address) {
			return invalid("shadowsocks.address", reservedAddress)
		}
		next.Shadowsocks = &v1.EgressShadowsocks{Address: input.Shadowsocks.Address, Method: input.Shadowsocks.Method}
	case "wireguard":
		tunnel, err := wireGuard(*input.Wireguard)
		if err != nil {
			return err
		}
		next.Wireguard = tunnel
	}
	e.Egress = next
	return nil
}

const reservedAddress = "The address must be public. The platform never sends to private or special-purpose addresses."

// reservedRanges are the private and special-purpose addresses.
var reservedRanges = prefixes(
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24",
	"192.168.0.0/16", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
	"::/128", "::1/128", "::ffff:0:0/96", "64:ff9b::/96", "100::/64", "2001:db8::/32", "fc00::/7", "fe80::/10", "ff00::/8",
)

func prefixes(ranges ...string) []netip.Prefix {
	var parsed []netip.Prefix
	for _, r := range ranges {
		parsed = append(parsed, netip.MustParsePrefix(r))
	}
	return parsed
}

// reserved reports whether the host of host:port is localhost or an IP address
// no egress can have. Other host names are not resolved.
func reserved(endpoint string) bool {
	host, _, err := net.SplitHostPort(endpoint)
	if err != nil {
		host = endpoint
	}
	address, err := netip.ParseAddr(host)
	if err != nil {
		return strings.EqualFold(host, "localhost")
	}
	address = address.WithZone("") // no range contains an address with a zone
	return slices.ContainsFunc(reservedRanges, func(r netip.Prefix) bool { return r.Contains(address) })
}

func wireGuard(input v1.EgressWireGuardInput) (*v1.EgressWireGuard, error) {
	private, err := base64.StdEncoding.DecodeString(value(input.PrivateKey, ""))
	if err != nil {
		return nil, invalid("wireguard.private_key", "private_key must be standard base64.")
	}
	key, err := ecdh.X25519().NewPrivateKey(private)
	if err != nil {
		return nil, invalid("wireguard.private_key", "private_key must hold 32 bytes.")
	}
	if peer, err := base64.StdEncoding.DecodeString(input.PeerPublicKey); err != nil || len(peer) != 32 {
		return nil, invalid("wireguard.peer_public_key", "peer_public_key must be standard base64 of 32 bytes.")
	}
	for _, address := range input.Addresses {
		if _, err := netip.ParseAddr(address); err != nil {
			return nil, invalid("wireguard.addresses", "addresses must be IP addresses without a prefix length.")
		}
	}
	if reserved(input.Endpoint) {
		return nil, invalid("wireguard.endpoint", reservedAddress)
	}
	mtu := value(input.Mtu, 0)
	if mtu == 0 {
		mtu = 1420
	}
	if mtu < 1280 || mtu > 1420 {
		return nil, invalid("wireguard.mtu", "mtu must be between 1280 and 1420.")
	}
	return &v1.EgressWireGuard{
		Addresses: input.Addresses, Endpoint: input.Endpoint, Mtu: mtu, PeerPublicKey: input.PeerPublicKey,
		PublicKey: base64.StdEncoding.EncodeToString(key.PublicKey().Bytes()),
	}, nil
}
