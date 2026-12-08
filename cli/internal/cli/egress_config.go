package cli

import (
	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"
	"io"
	"net"
	"net/netip"
	"os"
	"strings"
)

type egressFlags struct {
	protocol, endpoint, peerKey, privateKey, privateEnv, presharedKey, presharedEnv, method string
	addresses                                                                               []string
	mtu                                                                                     int
	icmp                                                                                    bool
	address, username, password, passwordEnv, serverName, caPath                            string
	tls, udp                                                                                bool
	drain                                                                                   int
}

func (f *egressFlags) add(cmd *cobra.Command, create bool) {
	flags := cmd.Flags()
	flags.StringVar(&f.protocol, "protocol", "socks5", "Egress protocol (socks5, wireguard, shadowsocks)")
	flags.StringVar(&f.endpoint, "endpoint", "", "WireGuard peer endpoint (host:port)")
	flags.StringVar(&f.peerKey, "peer-public-key", "", "WireGuard peer public key")
	flags.StringVar(&f.privateKey, "private-key", "", "WireGuard private key (prefer --private-key-env)")
	flags.StringVar(&f.privateEnv, "private-key-env", "", "Environment variable containing the WireGuard private key")
	flags.StringVar(&f.presharedKey, "preshared-key", "", "WireGuard preshared key (prefer --preshared-key-env)")
	flags.StringVar(&f.presharedEnv, "preshared-key-env", "", "Environment variable containing the WireGuard preshared key")
	flags.StringArrayVar(&f.addresses, "tunnel-address", nil, "WireGuard client IP without a prefix (one per family)")
	flags.IntVar(&f.mtu, "mtu", 0, "WireGuard MTU (0 for the platform default of 1420, or 1280–1420)")
	flags.BoolVar(&f.icmp, "icmp-enabled", false, "Forward ICMP to policy destinations through WireGuard")
	flags.StringVar(&f.method, "method", "", "Shadowsocks 2022 method (2022-blake3-aes-128-gcm, 2022-blake3-aes-256-gcm, or 2022-blake3-chacha20-poly1305)")
	flags.StringVar(&f.address, "address", "", "SOCKS5 or Shadowsocks host:port")
	flags.StringVar(&f.username, "username", "", "SOCKS5 username")
	flags.StringVar(&f.password, "password", "", "Upstream password (prefer --password-env)")
	flags.StringVar(&f.passwordEnv, "password-env", "", "Read the upstream password from this environment variable")
	flags.BoolVar(&f.tls, "tls", false, "Connect to the SOCKS5 endpoint over TLS")
	flags.StringVar(&f.serverName, "server-name", "", "TLS server name for SNI and certificate verification")
	flags.StringVar(&f.caPath, "ca-cert", "", "Path to a PEM file with TLS trust roots")
	flags.BoolVar(&f.udp, "udp-enabled", false, "Forward UDP to policy destinations")
	if !create {
		flags.IntVar(&f.drain, "drain-seconds", 0, "Seconds to drain established connections (0–3600)")
	}
}

func validateHostPort(address string) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil || host == "" || validatePort(port) != nil {
		return usageError("enter an endpoint as host:port with a port from 1 to 65535")
	}
	return nil
}

func (f egressFlags) socks5Config(cmd *cobra.Command, password *string) (kibotos.EgressSocks5Input, error) {
	config := kibotos.EgressSocks5Input{Address: f.address, Password: password}
	flags := cmd.Flags()
	if flags.Changed("username") {
		config.Username = &f.username
	}
	if f.tls || flags.Changed("server-name") || flags.Changed("ca-cert") {
		config.TLS = &kibotos.EgressTLSInput{}
		if flags.Changed("server-name") {
			config.TLS.ServerName = &f.serverName
		}
		if flags.Changed("ca-cert") {
			file, err := os.Open(f.caPath)
			if err != nil {
				return config, err
			}
			defer file.Close()
			const maxCA = 64 << 10
			pem, err := io.ReadAll(io.LimitReader(file, maxCA+1))
			if err != nil {
				return config, err
			}
			if len(pem) == 0 || len(pem) > maxCA {
				return config, usageError("--ca-cert requires a PEM file of at most 64 KiB")
			}
			config.TLS.CACert = kibotos.Ptr(string(pem))
		}
	}
	return config, nil
}

func egressSecret(cmd *cobra.Command, env func(string) string, name, value, variable string) (*string, error) {
	flags := cmd.Flags()
	if flags.Changed(name + "-env") {
		if flags.Changed(name) {
			return nil, usageError("choose --%s or --%s-env", name, name)
		}
		value = env(variable)
		if value == "" {
			return nil, usageError("--%s-env must name a nonempty environment variable", name)
		}
		return &value, nil
	}
	if flags.Changed(name) {
		return &value, nil
	}
	return nil, nil
}

func (f egressFlags) config(cmd *cobra.Command, env func(string) string) (kibotos.ReplaceEgressRequest, error) {
	body := kibotos.ReplaceEgressRequest{Protocol: kibotos.EgressProtocol(f.protocol), UDPEnabled: f.udp}
	socks := body.Protocol == kibotos.EgressProtocolSocks5
	wg := body.Protocol == kibotos.EgressProtocolWireGuard
	ss := body.Protocol == kibotos.EgressProtocolShadowsocks
	if !socks && !wg && !ss {
		return body, usageError("choose --protocol socks5, wireguard, or shadowsocks")
	}
	for _, group := range []struct {
		allowed bool
		names   []string
	}{
		{socks, []string{"username", "tls", "server-name", "ca-cert"}},
		{!wg, []string{"address", "password", "password-env"}},
		{wg, []string{"endpoint", "peer-public-key", "private-key", "private-key-env", "preshared-key", "preshared-key-env", "tunnel-address", "mtu", "icmp-enabled"}},
		{ss, []string{"method"}},
	} {
		if !group.allowed {
			for _, name := range group.names {
				if cmd.Flags().Changed(name) {
					return body, usageError("remove --%s when using --protocol %s", name, f.protocol)
				}
			}
		}
	}
	var err error
	body.DrainSeconds, err = optionalIntFlag(cmd, "drain-seconds", f.drain, 0, 3600)
	if err != nil {
		return body, err
	}
	if wg {
		if f.drain != 0 {
			return body, usageError("omit --drain-seconds or set it to 0 for WireGuard")
		}
		if f.mtu != 0 && (f.mtu < 1280 || f.mtu > 1420) {
			return body, usageError("set --mtu to 0 for the platform default or a value from 1280 to 1420")
		}
		if cmd.Flags().Changed("icmp-enabled") {
			body.ICMPEnabled = &f.icmp
		}
		priv, err := egressSecret(cmd, env, "private-key", f.privateKey, f.privateEnv)
		if err != nil {
			return body, err
		}
		psk, err := egressSecret(cmd, env, "preshared-key", f.presharedKey, f.presharedEnv)
		if err != nil {
			return body, err
		}
		if psk != nil && *psk == "" {
			return body, usageError("omit --preshared-key or pass a nonempty key")
		}
		if priv == nil || *priv == "" {
			return body, missingFlagError("--private-key", "Pass --private-key-env naming the variable containing the WireGuard private key.")
		}
		if strings.TrimSpace(f.peerKey) == "" {
			return body, missingFlagError("--peer-public-key", "Pass --peer-public-key with the remote peer's public key.")
		}
		if len(f.addresses) == 0 {
			return body, missingFlagError("--tunnel-address", "Pass --tunnel-address with the local tunnel client IP.")
		}
		families := map[bool]bool{}
		for _, address := range f.addresses {
			ip, err := netip.ParseAddr(address)
			if err != nil || ip.Zone() != "" || families[ip.Unmap().Is4()] {
				return body, usageError("pass at most one IPv4 and one IPv6 --tunnel-address, without prefixes or zone IDs")
			}
			families[ip.Unmap().Is4()] = true
		}
		body.WireGuard = &kibotos.EgressWireGuardInput{Endpoint: f.endpoint, PrivateKey: *priv, PresharedKey: psk, PeerPublicKey: f.peerKey, Addresses: f.addresses, MTU: f.mtu}
		return body, nil
	}
	password, err := egressSecret(cmd, env, "password", f.password, f.passwordEnv)
	if err != nil {
		return body, err
	}
	if ss {
		switch f.method {
		case "":
			return body, missingFlagError("--method", "Pass a supported Shadowsocks 2022 method, e.g. --method 2022-blake3-aes-256-gcm.")
		case "2022-blake3-aes-128-gcm", "2022-blake3-aes-256-gcm", "2022-blake3-chacha20-poly1305":
		default:
			return body, usageError("choose --method 2022-blake3-aes-128-gcm, 2022-blake3-aes-256-gcm, or 2022-blake3-chacha20-poly1305")
		}
		if password == nil || *password == "" {
			return body, missingFlagError("--password", "Pass --password-env naming the variable containing the Shadowsocks key.")
		}
		body.Shadowsocks = &kibotos.EgressShadowsocksInput{Address: f.address, Method: f.method, Password: *password}
		return body, nil
	}
	body.Socks5, err = f.socks5Config(cmd, password)
	return body, err
}

// Only the endpoint can be prompted. Secrets always come from explicit flags or the environment.
func (a *App) egressConfig(cmd *cobra.Command, f egressFlags, guided bool) (kibotos.ReplaceEgressRequest, bool, error) {
	body, err := f.config(cmd, a.envLookup)
	if err != nil {
		return body, false, err
	}
	address, flag, label := &body.Socks5.Address, "address", "SOCKS5 address (host:port)"
	if body.WireGuard != nil {
		address, flag, label = &body.WireGuard.Endpoint, "endpoint", "WireGuard endpoint (host:port)"
	}
	if body.Shadowsocks != nil {
		address, label = &body.Shadowsocks.Address, "Shadowsocks address (host:port)"
	}
	if *address == "" && !cmd.Flags().Changed(flag) {
		if !guided || !a.isInteractive() {
			return body, false, missingFlagError("--"+flag, "Pass --"+flag+" with the upstream host:port.")
		}
		*address, err = a.prompter().Input(label, "", validateHostPort)
		return body, true, err
	}
	return body, false, validateHostPort(*address)
}
