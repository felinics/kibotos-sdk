package cli

import (
	"context"
	"fmt"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"github.com/felinics/kibotos-sdk/cli/internal/output"
	"github.com/felinics/kibotos-sdk/cli/internal/prompt"
	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"
)

type networkMetadataFlags struct {
	name, zone    string
	labels, unset []string
	clearName     bool
}

func (f *networkMetadataFlags) add(cmd *cobra.Command, create bool) {
	flags := cmd.Flags()
	flags.StringVarP(&f.name, "name", "n", "", "Display name")
	flags.StringArrayVarP(&f.labels, "label", "l", nil, "Set a label (key=value, repeatable)")
	if create {
		flags.StringVarP(&f.zone, "zone", "z", "", "Availability zone")
	} else {
		flags.BoolVar(&f.clearName, "clear-name", false, "Clear the display name")
		flags.StringArrayVar(&f.unset, "unset-label", nil, "Remove a label (repeatable)")
	}
}

func (f networkMetadataFlags) create(cmd *cobra.Command) (map[string]string, error) {
	if err := validateNonEmptyFlag(cmd, "zone", f.zone); err != nil {
		return nil, err
	}
	if _, err := validateResourceName(f.name, true); err != nil {
		return nil, err
	}
	return parseLabels(f.labels)
}

// metadataUpdate is what an update of an egress or resolver can change besides
// its configuration.
type metadataUpdate struct {
	Name   kibotos.Nullable[string]
	Labels map[string]*string
}

func (f networkMetadataFlags) update(cmd *cobra.Command) (metadataUpdate, error) {
	params := metadataUpdate{}
	if cmd.Flags().Changed("name") {
		if f.clearName {
			return params, usageError("--name and --clear-name cannot be combined")
		}
		if _, err := validateResourceName(f.name, true); err != nil {
			return params, err
		}
		params.Name = kibotos.Some(f.name)
	} else if f.clearName {
		params.Name = kibotos.Null[string]()
	}
	var err error
	params.Labels, err = parseUpdateLabels(f.labels, f.unset)
	return params, err
}

const networkMetadataHint = "Pass --name, --clear-name, --label, or --unset-label to update metadata."

func (a *App) networkUpdateMode(cmd *cobra.Command, configFlags ...string) (replace, rename bool, err error) {
	flags := cmd.Flags()
	metadata := flags.Changed("name") || flags.Changed("clear-name") || flags.Changed("label") || flags.Changed("unset-label")
	for _, name := range configFlags {
		replace = replace || flags.Changed(name)
	}
	switch {
	case metadata && replace:
		return false, false, usageError("update configuration and metadata in separate commands")
	case !metadata && !replace && !a.isInteractive():
		return false, false, usageErrorWithHint(networkMetadataHint, "specify configuration or metadata flags to update")
	default:
		return replace, !metadata && !replace, nil
	}
}

// promptNetworkRename asks for a new name. The bool is false when the answer
// leaves the name as it is, which is not an error.
func (a *App) promptNetworkRename(kind, id, current string) (metadataUpdate, bool, error) {
	name, err := a.prompter().Input("New "+kind+" name", current, validateOptionalResourceName)
	if err != nil {
		return metadataUpdate{}, false, err
	}
	if name == "" || name == current {
		a.printer().Statusf("No changes to %s %s.", kind, resourceLabel(id, current))
		return metadataUpdate{}, false, nil
	}
	return metadataUpdate{Name: kibotos.Some(name)}, true, nil
}

func (a *App) newEgressCmd() *cobra.Command {
	root := &cobra.Command{Use: "egress", Aliases: []string{"egresses"}, Short: "Manage network egresses for workspaces"}
	var createMeta, updateMeta networkMetadataFlags
	var createFlags, updateFlags egressFlags
	create := &cobra.Command{Use: "create", Short: "Create a SOCKS5, WireGuard or Shadowsocks egress", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			labels, err := createMeta.create(cmd)
			if err != nil {
				return err
			}
			if err := a.checkOrgFlag(); err != nil {
				return err
			}
			config, resolved, prompted, err := a.egressConfig(cmd, createFlags)
			if err != nil {
				return err
			}
			name := createMeta.name
			if !cmd.Flags().Changed("name") {
				// A URI tag or config file name is only a suggestion.
				suggestion := resolved.defaultName
				if validateOptionalResourceName(suggestion) != nil {
					suggestion = ""
				}
				if prompted {
					label := "Name (optional)"
					if suggestion != "" {
						// Enter takes the suggestion, so "-" is the way to leave it empty.
						label = "Name (optional, - for none)"
					}
					name, err = a.prompter().Input(label, suggestion, func(v string) error {
						if strings.TrimSpace(v) == "-" {
							return nil
						}
						return validateOptionalResourceName(v)
					})
					if err != nil {
						return err
					}
					if strings.TrimSpace(name) == "-" {
						name = ""
					}
				} else if resolved.ssURI != "" || resolved.ssURIEnv != "" {
					name = suggestion
				}
			}
			client, _, err := a.requireClient()
			if err != nil {
				return err
			}
			item, err := client.Egresses.Create(cmd.Context(), kibotos.CreateEgressRequest{
				Name: name, Zone: createMeta.zone, Labels: labels,
				Protocol: config.Protocol, Socks5: config.Socks5, Wireguard: config.Wireguard, Shadowsocks: config.Shadowsocks, ICMPEnabled: config.ICMPEnabled, UDPEnabled: config.UDPEnabled,
			})
			if err != nil {
				return err
			}
			return a.renderEgress(item)
		}}
	create.Example = "  kibo egress create\n  kibo egress create --address proxy.example.com:1080 --no-input --json"
	createMeta.add(create, true)
	createFlags.add(create, true)
	update := &cobra.Command{Use: "update [id-or-name]", Short: "Update metadata or replace egress configuration", Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, ref := cmd.Context(), firstArg(args)
			replace, rename, err := a.networkUpdateMode(cmd, "protocol", "wireguard-config", "shadowsocks-uri", "shadowsocks-uri-env", "endpoint", "peer-public-key", "private-key", "private-key-env", "preshared-key", "preshared-key-env", "tunnel-address", "mtu", "icmp-enabled", "method", "address", "username", "password", "password-env", "tls", "server-name", "ca-cert", "udp-enabled", "drain-seconds")
			if err != nil {
				return err
			}
			var body metadataUpdate
			var replacement kibotos.ReplaceEgressRequest
			var flags egressFlags
			explicit := cmd.Flags().Changed("protocol")
			if replace {
				// Everything that can be checked without the current egress is
				// checked here, before authentication.
				flags, err = updateFlags.resolve(cmd, a.envLookup)
				if err != nil {
					return err
				}
				var missing []string
				replacement, missing, err = mergeEgressConfig(cmd, flags, nil, a.envLookup)
				if err != nil {
					return err
				}
				if explicit {
					if err = a.fillMissingEgressSecrets(&replacement, missing, resourceLabelName(ref, "this egress")); err != nil {
						return err
					}
				}
				a.warnIgnoredWireGuard(flags)
			} else {
				body, err = updateMeta.update(cmd)
				if err != nil {
					return err
				}
			}
			client, id, item, err := resolveNetworkTarget(a, ctx, ref, "egress", a.resolveEgressAnyZone)
			if err != nil {
				return err
			}
			if rename || replace {
				if item == nil {
					item, err = client.Egresses.Get(ctx, id)
					if err != nil {
						return err
					}
				}
			}
			if rename {
				var changed bool
				body, changed, err = a.promptNetworkRename("egress", id, deref(item.Name))
				if err != nil || !changed {
					return err
				}
			}
			if replace {
				if explicit {
					flags.preserveDefaults(cmd, &replacement, item)
				} else {
					var missing []string
					replacement, missing, err = mergeEgressConfig(cmd, flags, item, a.envLookup)
					if err != nil {
						return err
					}
					if err = a.fillMissingEgressSecrets(&replacement, missing, resourceLabelName(deref(item.Name), item.ID)); err != nil {
						return err
					}
					if replacement.Protocol == kibotos.EgressProtocolWireGuard && replacement.Wireguard.PresharedKey == "" {
						a.printer().Warnf("%s", egressPSKWarning)
					}
				}
				item, err = client.Egresses.Replace(ctx, id, replacement)
			} else {
				item, err = client.Egresses.Update(ctx, id, kibotos.UpdateEgressRequest(body))
			}
			if err != nil {
				return err
			}
			return a.renderEgress(item)
		}}
	update.Example = "  kibo egress update\n  kibo egress update egr_123 --protocol shadowsocks --address proxy.example.com:443 --method 2022-blake3-aes-256-gcm --password-env SS_KEY --no-input --json"
	updateMeta.add(update, false)
	updateFlags.add(update, false)

	root.AddCommand(
		newCatalogListCmd(a, "egresses", true, []string{"ID", "NAME", "ZONE", "ADDRESS", "UDP", "REVISION", "PROTOCOL", "METHOD", "PUBLIC KEY", "PEER PUBLIC KEY", "ADDRESSES", "MTU", "ICMP"},
			func(ctx context.Context, c *kibotos.Client, o listOptions) pageSeq[kibotos.Egress] {
				return c.Egresses.Pages(ctx, kibotos.ListEgressesRequest(o))
			}, viewEgress, func(e kibotos.Egress) []string {
				row := []string{e.ID, output.EmptyDash(deref(e.Name)), e.Zone, egressEndpoint(e), strconv.FormatBool(e.UDPEnabled), fmt.Sprint(e.Revision), string(e.Protocol)}
				method := "-"
				if e.Shadowsocks != nil {
					method = string(e.Shadowsocks.Method)
				}
				row = append(row, method)
				if w := e.Wireguard; w != nil {
					return append(row, w.PublicKey, w.PeerPublicKey, strings.Join(w.Addresses, ", "), strconv.Itoa(w.MTU), strconv.FormatBool(e.ICMPEnabled))
				}
				return append(row, "-", "-", "-", "-", "-")
			}),
		networkGetCmd(a, "egress", a.resolveEgressAnyZone, func(ctx context.Context, c *kibotos.Client, id string) (*kibotos.Egress, error) {
			return c.Egresses.Get(ctx, id)
		}, a.renderEgress),
		create, update,
		networkDeleteCmd(a, "egress", a.resolveEgressAnyZone, func(e *kibotos.Egress) string { return deref(e.Name) },
			func(ctx context.Context, c *kibotos.Client, id string) error { return c.Egresses.Delete(ctx, id) }),
	)
	return root
}

func egressEndpoint(e kibotos.Egress) string {
	if e.Wireguard != nil {
		return e.Wireguard.Endpoint
	}
	if e.Shadowsocks != nil {
		return e.Shadowsocks.Address
	}
	if e.Socks5 != nil {
		return e.Socks5.Address
	}
	return "-"
}

func (a *App) renderEgress(e *kibotos.Egress) error {
	items := []output.KV{
		{Key: "ID", Value: e.ID}, {Key: "Name", Value: output.EmptyDash(deref(e.Name))}, {Key: "Zone", Value: e.Zone},
		{Key: "Protocol", Value: string(e.Protocol)},
	}
	switch {
	case e.Wireguard != nil:
		w := e.Wireguard
		items = append(items, output.KV{Key: "Endpoint", Value: w.Endpoint}, output.KV{Key: "Public Key", Value: w.PublicKey}, output.KV{Key: "Peer Public Key", Value: w.PeerPublicKey}, output.KV{Key: "Addresses", Value: strings.Join(w.Addresses, ", ")}, output.KV{Key: "MTU", Value: strconv.Itoa(w.MTU)}, output.KV{Key: "ICMP Enabled", Value: strconv.FormatBool(e.ICMPEnabled)})
	case e.Shadowsocks != nil:
		items = append(items, output.KV{Key: "Address", Value: e.Shadowsocks.Address}, output.KV{Key: "Method", Value: string(e.Shadowsocks.Method)})
	case e.Socks5 != nil:
		items = append(items, output.KV{Key: "Address", Value: e.Socks5.Address}, output.KV{Key: "TLS", Value: strconv.FormatBool(e.Socks5.TLS != nil)})
	}
	items = append(items, output.KV{Key: "UDP Enabled", Value: strconv.FormatBool(e.UDPEnabled)}, output.KV{Key: "Revision", Value: fmt.Sprint(e.Revision)}, output.KV{Key: "Labels", Value: output.FormatLabels(e.Labels)})
	return a.renderCatalogResource(e.ID, viewEgress(*e), items)
}

type resolverFlags struct {
	protocol, upstream string
}

func (f *resolverFlags) add(cmd *cobra.Command) {
	flags := cmd.Flags()
	flags.StringVar(&f.upstream, "upstream", "", "DNS upstream: an IP, host, host:port, or https:// URL")
	flags.StringVar(&f.protocol, "protocol", "", "DNS protocol (udp, tcp, tls or https); inferred from --upstream when omitted")
}

const resolverUpstreamInvalid = "enter an IP address, host, host:port, or https:// URL"

func errResolverUpstream() error { return usageError(resolverUpstreamInvalid) }

// validateDNSAddress accepts an IP or hostname with an optional port (1-65535).
// An IPv6 address with a port must be bracketed; a bare IPv6 address has no port.
func validateDNSAddress(raw string) error {
	host, port := strings.TrimSpace(raw), ""
	switch {
	case host == "" || strings.ContainsAny(host, " \t/@?#\\") || strings.Contains(host, "://"):
		return errResolverUpstream()
	case strings.HasPrefix(host, "["):
		end := strings.Index(host, "]")
		if end < 0 {
			return errResolverUpstream()
		}
		rest := host[end+1:]
		host = host[1:end]
		if addr, err := netip.ParseAddr(host); err != nil || !addr.Is6() {
			return errResolverUpstream()
		}
		if rest != "" {
			if !strings.HasPrefix(rest, ":") {
				return errResolverUpstream()
			}
			port = rest[1:]
			if err := validateDNSPort(port); err != nil {
				return err
			}
		}
		return nil
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return nil
	}
	if i := strings.LastIndex(host, ":"); i >= 0 {
		host, port = host[:i], host[i+1:]
		if err := validateDNSPort(port); err != nil {
			return err
		}
	}
	if !validDNSHostname(host) {
		return errResolverUpstream()
	}
	return nil
}

func validateDNSPort(port string) error {
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 || port != strconv.Itoa(n) {
		return errResolverUpstream()
	}
	return nil
}

func validDNSHostname(host string) bool {
	host = strings.TrimSuffix(host, ".")
	if host == "" || len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
				return false
			}
		}
	}
	return true
}

// parseResolverUpstream builds a resolver config from one upstream. An empty
// protocol is inferred: https:// URLs use https, anything else uses udp.
func parseResolverUpstream(raw string, protocol kibotos.ResolverProtocol) (kibotos.ReplaceResolverRequest, error) {
	raw = strings.TrimSpace(raw)
	req := kibotos.ReplaceResolverRequest{}
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
			return req, errResolverUpstream()
		}
		if protocol != "" && protocol != kibotos.ResolverProtocolHTTPS {
			return req, usageError("--protocol %s needs a host or host:port upstream, not a URL", protocol)
		}
		req.Protocol, req.HTTPS = kibotos.ResolverProtocolHTTPS, kibotos.ResolverHTTPS{URL: raw}
		return req, nil
	}
	if protocol == kibotos.ResolverProtocolHTTPS && raw != "" {
		return req, usageError("--protocol https needs an https:// URL")
	}
	if err := validateDNSAddress(raw); err != nil {
		return req, err
	}
	if protocol == "" {
		protocol = kibotos.ResolverProtocolUDP
	}
	address := kibotos.ResolverAddress{Address: raw}
	req.Protocol = protocol
	switch protocol {
	case kibotos.ResolverProtocolUDP:
		req.UDP = address
	case kibotos.ResolverProtocolTCP:
		req.TCP = address
	case kibotos.ResolverProtocolTLS:
		req.TLS = address
	default:
		return req, usageError("--protocol must be udp, tcp, tls or https")
	}
	return req, nil
}

// mergeResolverConfig applies update flags to the current resolver. A new
// host-style upstream keeps a current tcp or tls protocol; a new protocol keeps
// the current address. Passing both replaces the config.
func mergeResolverConfig(current *kibotos.Resolver, upstream string, protocol kibotos.ResolverProtocol, upstreamSet, protocolSet bool) (kibotos.ReplaceResolverRequest, error) {
	switch {
	case upstreamSet && protocolSet:
		return parseResolverUpstream(upstream, protocol)
	case upstreamSet:
		req, err := parseResolverUpstream(upstream, "")
		if err != nil {
			return req, err
		}
		if req.Protocol == kibotos.ResolverProtocolUDP && (current.Protocol == kibotos.ResolverProtocolTCP || current.Protocol == kibotos.ResolverProtocolTLS) {
			return parseResolverUpstream(upstream, current.Protocol)
		}
		return req, nil
	case protocolSet:
		return parseResolverUpstream(resolverUpstream(*current), protocol)
	}
	return kibotos.ReplaceResolverRequest{}, missingFlagError("--upstream", resolverUpstreamHint)
}

const resolverUpstreamHint = "Pass --upstream <host[:port]> for udp (add --protocol tcp or tls), or --upstream <https://endpoint> for DNS-over-HTTPS."

// validate checks the flags before auth. Both values given must agree; a single
// value only needs to be well formed, since the rest comes from the resolver.
func (f resolverFlags) validate(cmd *cobra.Command) error {
	protocol := kibotos.ResolverProtocol(f.protocol)
	if cmd.Flags().Changed("protocol") {
		switch protocol {
		case "udp", "tcp", "tls", "https":
		default:
			return usageError("--protocol must be udp, tcp, tls or https")
		}
	}
	if cmd.Flags().Changed("upstream") {
		if _, err := parseResolverUpstream(f.upstream, protocol); err != nil {
			return err
		}
	}
	return nil
}

func (f resolverFlags) config() (kibotos.ReplaceResolverRequest, error) {
	if strings.TrimSpace(f.upstream) == "" {
		return kibotos.ReplaceResolverRequest{}, missingFlagError("--upstream", resolverUpstreamHint)
	}
	return parseResolverUpstream(f.upstream, kibotos.ResolverProtocol(f.protocol))
}

// promptResolverConfig asks for the upstream when it is missing and reports
// whether it asked.
func (a *App) promptResolverConfig(f *resolverFlags) (bool, error) {
	if f.upstream != "" {
		return false, nil
	}
	protocol := kibotos.ResolverProtocol(f.protocol)
	upstream, err := a.prompter().Input("DNS upstream (IP, host:port, or https:// URL)", "", func(raw string) error {
		_, err := parseResolverUpstream(raw, protocol)
		return err
	})
	f.upstream = upstream
	return true, err
}

func (a *App) newResolverCmd() *cobra.Command {
	root := &cobra.Command{Use: "resolver", Aliases: []string{"resolvers"}, Short: "Manage custom DNS upstreams for workspaces"}
	var createMeta, updateMeta networkMetadataFlags
	var createFlags, updateFlags resolverFlags
	create := &cobra.Command{Use: "create", Short: "Create a DNS resolver", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			labels, err := createMeta.create(cmd)
			if err != nil {
				return err
			}
			flags := createFlags
			if err := flags.validate(cmd); err != nil {
				return err
			}
			if err := a.checkOrgFlag(); err != nil {
				return err
			}
			name := createMeta.name
			if a.isInteractive() {
				prompted, err := a.promptResolverConfig(&flags)
				if err != nil {
					return err
				}
				if prompted && !cmd.Flags().Changed("name") {
					name, err = a.prompter().Input("Name (optional)", "", validateOptionalResourceName)
					if err != nil {
						return err
					}
				}
			}
			config, err := flags.config()
			if err != nil {
				return err
			}
			client, _, err := a.requireClient()
			if err != nil {
				return err
			}
			item, err := client.Resolvers.Create(cmd.Context(), kibotos.CreateResolverRequest{
				Name: name, Zone: createMeta.zone, Labels: labels, Protocol: config.Protocol,
				UDP: config.UDP, TCP: config.TCP, TLS: config.TLS, HTTPS: config.HTTPS,
			})
			if err != nil {
				return err
			}
			return a.renderResolver(item)
		}}
	createMeta.add(create, true)
	createFlags.add(create)
	update := &cobra.Command{Use: "update [id-or-name]", Short: "Update metadata or replace the DNS upstream", Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, ref := cmd.Context(), firstArg(args)
			replace, rename, err := a.networkUpdateMode(cmd, "protocol", "upstream")
			if err != nil {
				return err
			}
			var body metadataUpdate
			if replace {
				if err := updateFlags.validate(cmd); err != nil {
					return err
				}
			} else {
				body, err = updateMeta.update(cmd)
				if err != nil {
					return err
				}
			}
			client, id, item, err := resolveNetworkTarget(a, ctx, ref, "resolver", a.resolveResolverAnyZone)
			if err != nil {
				return err
			}
			upstreamSet, protocolSet := cmd.Flags().Changed("upstream"), cmd.Flags().Changed("protocol")
			if rename || (replace && !(upstreamSet && protocolSet)) {
				if item == nil {
					item, err = client.Resolvers.Get(ctx, id)
					if err != nil {
						return err
					}
				}
			}
			if rename {
				var changed bool
				body, changed, err = a.promptNetworkRename("resolver", id, deref(item.Name))
				if err != nil || !changed {
					return err
				}
			}
			if replace {
				var replacement kibotos.ReplaceResolverRequest
				replacement, err = mergeResolverConfig(item, updateFlags.upstream, kibotos.ResolverProtocol(updateFlags.protocol), upstreamSet, protocolSet)
				if err != nil {
					return err
				}
				item, err = client.Resolvers.Replace(ctx, id, replacement)
			} else {
				item, err = client.Resolvers.Update(ctx, id, kibotos.UpdateResolverRequest(body))
			}
			if err != nil {
				return err
			}
			return a.renderResolver(item)
		}}
	updateMeta.add(update, false)
	updateFlags.add(update)

	root.AddCommand(
		newCatalogListCmd(a, "resolvers", true, []string{"ID", "NAME", "ZONE", "PROTOCOL", "UPSTREAM", "REVISION"},
			func(ctx context.Context, c *kibotos.Client, o listOptions) pageSeq[kibotos.Resolver] {
				return c.Resolvers.Pages(ctx, kibotos.ListResolversRequest(o))
			}, viewResolver, func(r kibotos.Resolver) []string {
				return []string{r.ID, output.EmptyDash(deref(r.Name)), r.Zone, string(r.Protocol), resolverUpstream(r), fmt.Sprint(r.Revision)}
			}),
		networkGetCmd(a, "resolver", a.resolveResolverAnyZone, func(ctx context.Context, c *kibotos.Client, id string) (*kibotos.Resolver, error) {
			return c.Resolvers.Get(ctx, id)
		}, a.renderResolver),
		create, update,
		networkDeleteCmd(a, "resolver", a.resolveResolverAnyZone, func(r *kibotos.Resolver) string { return deref(r.Name) },
			func(ctx context.Context, c *kibotos.Client, id string) error { return c.Resolvers.Delete(ctx, id) }),
	)
	return root
}

func (a *App) renderResolver(r *kibotos.Resolver) error {
	return a.renderCatalogResource(r.ID, viewResolver(*r), []output.KV{
		{Key: "ID", Value: r.ID}, {Key: "Name", Value: output.EmptyDash(deref(r.Name))}, {Key: "Zone", Value: r.Zone},
		{Key: "Protocol", Value: string(r.Protocol)}, {Key: "Upstream", Value: resolverUpstream(*r)},
		{Key: "Revision", Value: fmt.Sprint(r.Revision)}, {Key: "Labels", Value: output.FormatLabels(r.Labels)},
	})
}

func resolverUpstream(r kibotos.Resolver) string {
	if r.HTTPS != nil {
		return r.HTTPS.URL
	}
	for _, address := range []*kibotos.ResolverAddress{r.UDP, r.TCP, r.TLS} {
		if address != nil {
			return address.Address
		}
	}
	return "-"
}

// resolveEgressAnyZone and resolveResolverAnyZone serve the resource commands,
// which are not scoped to a workspace zone.
func (a *App) resolveEgressAnyZone(ctx context.Context, client *kibotos.Client, ref, promptTitle string) (string, *kibotos.Egress, error) {
	return a.resolveEgress(ctx, client, ref, "", promptTitle)
}

func (a *App) resolveResolverAnyZone(ctx context.Context, client *kibotos.Client, ref, promptTitle string) (string, *kibotos.Resolver, error) {
	return a.resolveResolver(ctx, client, ref, "", promptTitle)
}

type networkResourceResolver[T any] func(context.Context, *kibotos.Client, string, string) (string, *T, error)

func resolveNetworkTarget[T any](a *App, ctx context.Context, ref, kind string, resolve networkResourceResolver[T]) (*kibotos.Client, string, *T, error) {
	if strings.TrimSpace(ref) == "" && !a.isInteractive() {
		return nil, "", nil, missingNetworkRef(kind)
	}
	client, _, err := a.requireClient()
	if err != nil {
		return nil, "", nil, err
	}
	id, item, err := resolve(ctx, client, ref, "")
	return client, id, item, err
}

func networkGetCmd[T any](a *App, kind string, resolve networkResourceResolver[T],
	get func(context.Context, *kibotos.Client, string) (*T, error), render func(*T) error,
) *cobra.Command {
	return &cobra.Command{Use: "get [id-or-name]", Short: "Show a" + networkArticleSuffix(kind) + " " + kind, Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			client, id, _, err := resolveNetworkTarget(a, ctx, firstArg(args), kind, resolve)
			if err != nil {
				return err
			}
			item, err := get(ctx, client, id)
			if err != nil {
				return err
			}
			return render(item)
		}}
}

func networkDeleteCmd[T any](a *App, kind string, resolve networkResourceResolver[T],
	name func(*T) string, deleteResource func(context.Context, *kibotos.Client, string) error,
) *cobra.Command {
	return &cobra.Command{Use: "delete [id-or-name]", Short: "Delete a" + networkArticleSuffix(kind) + " " + kind, Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			client, id, item, err := resolveNetworkTarget(a, ctx, firstArg(args), kind, resolve)
			if err != nil {
				return err
			}
			label := id
			if item != nil {
				label = resourceLabel(id, name(item))
			}
			ok, err := a.confirmDestructive(fmt.Sprintf("Delete %s %s?", kind, label))
			if err != nil {
				return err
			}
			if !ok {
				return prompt.ErrCancelled
			}
			if err := deleteResource(ctx, client, id); err != nil {
				return err
			}
			p := a.printer()
			if p.IsJSON() {
				return p.JSON(map[string]any{"id": id, "deleted": true})
			}
			if p.IsQuiet() {
				return p.ID(id)
			}
			_, _ = fmt.Fprintf(p.Out, "Deleted %s %s.\n", kind, label)
			return nil
		}}
}

// resourceLabelName is the name when set, else the ID.
func resourceLabelName(name, id string) string {
	if name != "" {
		return name
	}
	return id
}
