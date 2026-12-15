package cli

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"

	"github.com/felinics/kibotos-sdk/cli/internal/prompt"
	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"
)

type egressFlags struct {
	protocol, endpoint, peerKey, privateKey, privateEnv, presharedKey, presharedEnv, method string
	addresses                                                                               []string
	mtu                                                                                     int
	icmp                                                                                    bool
	address, username, password, passwordEnv, serverName, caPath                            string
	tls, udp                                                                                bool
	drain                                                                                   int
	wgConfig, ssURI, ssURIEnv                                                               string

	// Filled by resolve: values taken from an imported file or URI, which
	// explicit flags override, and what the import tells the caller.
	imported    map[string]bool
	defaultName string
	ignored     []string
}

func (f *egressFlags) add(cmd *cobra.Command, create bool) {
	flags := cmd.Flags()
	flags.StringVar(&f.protocol, "protocol", "", "Egress protocol (socks5, wireguard, shadowsocks); inferred from the other flags when omitted")
	flags.StringVar(&f.wgConfig, "wireguard-config", "", "Import a wg-quick config file (explicit flags override its values)")
	flags.StringVar(&f.ssURI, "shadowsocks-uri", "", "Import an ss:// URI (prefer --shadowsocks-uri-env)")
	flags.StringVar(&f.ssURIEnv, "shadowsocks-uri-env", "", "Environment variable containing an ss:// URI")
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

// changed reports whether a value came from an explicit flag or an import.
func (f egressFlags) changed(cmd *cobra.Command, name string) bool {
	return f.imported[name] || cmd.Flags().Changed(name)
}

// resolve fills unset values from --wireguard-config or the Shadowsocks URI.
// Explicit flags always win.
func (f egressFlags) resolve(cmd *cobra.Command, env func(string) string) (egressFlags, error) {
	flags := cmd.Flags()
	f.imported = map[string]bool{}
	for _, name := range []string{"wireguard-config", "shadowsocks-uri", "shadowsocks-uri-env"} {
		if v, _ := flags.GetString(name); flags.Changed(name) && v == "" {
			return f, usageError("--%s requires a value", name)
		}
	}
	hasURI := f.ssURI != "" || f.ssURIEnv != ""
	switch {
	case f.ssURI != "" && f.ssURIEnv != "":
		return f, usageError("choose --shadowsocks-uri or --shadowsocks-uri-env")
	case f.wgConfig != "" && hasURI:
		return f, usageError("choose --wireguard-config or a Shadowsocks URI, not both")
	}
	set := func(name string) bool {
		if f.changed(cmd, name) {
			return false
		}
		f.imported[name] = true
		return true
	}
	if f.wgConfig != "" {
		cfg, ignored, err := readWireGuardConfigFile(f.wgConfig)
		if err != nil {
			return f, usageError("--wireguard-config: %v", err)
		}
		f.ignored = ignored
		f.defaultName = strings.TrimSuffix(filepath.Base(f.wgConfig), filepath.Ext(f.wgConfig))
		if set("endpoint") {
			f.endpoint = cfg.Endpoint
		}
		if set("peer-public-key") {
			f.peerKey = cfg.PeerPublicKey
		}
		if len(cfg.Addresses) > 0 && set("tunnel-address") {
			f.addresses = cfg.Addresses
		}
		if cfg.MTU != 0 && set("mtu") {
			f.mtu = cfg.MTU
		}
		if !flags.Changed("private-key-env") && set("private-key") {
			f.privateKey = cfg.PrivateKey
		}
		if cfg.PresharedKey != nil && !flags.Changed("preshared-key-env") && set("preshared-key") {
			f.presharedKey = *cfg.PresharedKey
		}
	}
	if hasURI {
		raw := f.ssURI
		if f.ssURIEnv != "" {
			if raw = env(f.ssURIEnv); raw == "" {
				return f, usageError("--shadowsocks-uri-env must name a nonempty environment variable")
			}
		}
		cfg, tag, err := parseShadowsocksURI(raw)
		if err != nil {
			return f, usageError("Shadowsocks URI: %v", err)
		}
		f.defaultName = tag
		if set("address") {
			f.address = cfg.Address
		}
		if set("method") {
			f.method = cfg.Method
		}
		if !flags.Changed("password-env") && set("password") {
			f.password = cfg.Password
		}
	}
	return f, nil
}

func (f egressFlags) socks5Config(cmd *cobra.Command, password *string) (kibotos.EgressSocks5Input, error) {
	config := kibotos.EgressSocks5Input{Address: f.address, Password: password}
	flags := cmd.Flags()
	if flags.Changed("username") {
		config.Username = &f.username
	}
	if err := f.checkTLSFlags(cmd); err != nil {
		return config, err
	}
	if f.tls || flags.Changed("server-name") || flags.Changed("ca-cert") {
		config.TLS = &kibotos.EgressTLSInput{}
		if flags.Changed("server-name") {
			config.TLS.ServerName = &f.serverName
		}
		if flags.Changed("ca-cert") {
			pem, err := f.readCA()
			if err != nil {
				return config, err
			}
			config.TLS.CACert = &pem
		}
	}
	return config, nil
}

func (f egressFlags) checkTLSFlags(cmd *cobra.Command) error {
	flags := cmd.Flags()
	if flags.Changed("tls") && !f.tls && (flags.Changed("server-name") || flags.Changed("ca-cert")) {
		return usageError("--tls=false removes TLS, so it cannot be combined with --server-name or --ca-cert")
	}
	return nil
}

func (f egressFlags) readCA() (string, error) {
	file, err := os.Open(f.caPath)
	if err != nil {
		return "", err
	}
	defer file.Close()
	const maxCA = 64 << 10
	pem, err := io.ReadAll(io.LimitReader(file, maxCA+1))
	if err != nil {
		return "", err
	}
	if len(pem) == 0 || len(pem) > maxCA {
		return "", usageError("--ca-cert requires a PEM file of at most 64 KiB")
	}
	return string(pem), nil
}

// secret reads a secret from --<name>, --<name>-env, or an import. It returns
// nil when none was given.
func (f egressFlags) secret(cmd *cobra.Command, env func(string) string, name, value, variable string) (*string, error) {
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
	if f.changed(cmd, name) {
		return &value, nil
	}
	return nil, nil
}

// egressForeignFlags lists the flags a protocol does not accept.
func egressForeignFlags(proto kibotos.EgressProtocol) []string {
	socksOnly := []string{"username", "tls", "server-name", "ca-cert"}
	ssFlags := []string{"method", "shadowsocks-uri", "shadowsocks-uri-env"}
	switch proto {
	case kibotos.EgressProtocolWireGuard:
		return append(append(append([]string{}, socksOnly...), ssFlags...), "address", "password", "password-env")
	case kibotos.EgressProtocolShadowsocks:
		return append(append([]string{}, socksOnly...), egressWireGuardFlags...)
	}
	return append(append([]string{}, ssFlags...), egressWireGuardFlags...)
}

func (f egressFlags) rejectForeign(cmd *cobra.Command, proto kibotos.EgressProtocol, hint, format string) error {
	for _, name := range egressForeignFlags(proto) {
		if cmd.Flags().Changed(name) {
			return usageErrorWithHint(hint, format, name, proto)
		}
	}
	return nil
}

func validateTunnelAddresses(addresses []string) error {
	families := map[bool]bool{}
	for _, address := range addresses {
		ip, err := netip.ParseAddr(address)
		if err != nil || ip.Zone() != "" || families[ip.Unmap().Is4()] {
			return usageError("pass at most one IPv4 and one IPv6 --tunnel-address, without prefixes or zone IDs")
		}
		families[ip.Unmap().Is4()] = true
	}
	return nil
}

func validateEgressMTU(mtu int) error {
	if mtu != 0 && (mtu < 1280 || mtu > 1420) {
		return usageError("set --mtu to 0 for the platform default or a value from 1280 to 1420")
	}
	return nil
}

func validateShadowsocksMethod(method string) error {
	if !validShadowsocksMethod(method) {
		return usageError("choose --method 2022-blake3-aes-128-gcm, 2022-blake3-aes-256-gcm, or 2022-blake3-chacha20-poly1305")
	}
	return nil
}

// config validates a complete configuration for the protocol in f.protocol.
// f must come from resolve.
func (f egressFlags) config(cmd *cobra.Command, env func(string) string) (kibotos.ReplaceEgressRequest, error) {
	body := kibotos.ReplaceEgressRequest{Protocol: kibotos.EgressProtocol(f.protocol), UDPEnabled: f.udp}
	socks := body.Protocol == kibotos.EgressProtocolSocks5
	wg := body.Protocol == kibotos.EgressProtocolWireGuard
	ss := body.Protocol == kibotos.EgressProtocolShadowsocks
	if !socks && !wg && !ss {
		return body, usageError("choose --protocol socks5, wireguard, or shadowsocks")
	}
	if err := f.rejectForeign(cmd, body.Protocol, "", "remove --%s when using --protocol %s"); err != nil {
		return body, err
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
		if err := validateEgressMTU(f.mtu); err != nil {
			return body, err
		}
		if cmd.Flags().Changed("icmp-enabled") {
			body.ICMPEnabled = &f.icmp
		}
		priv, err := f.secret(cmd, env, "private-key", f.privateKey, f.privateEnv)
		if err != nil {
			return body, err
		}
		psk, err := f.secret(cmd, env, "preshared-key", f.presharedKey, f.presharedEnv)
		if err != nil {
			return body, err
		}
		if psk != nil && *psk == "" {
			return body, usageError("omit --preshared-key or pass a nonempty key")
		}
		if priv == nil || *priv == "" {
			return body, missingFlagError("--private-key", "Pass --wireguard-config <file> or --private-key-env naming the variable containing the WireGuard private key.")
		}
		if strings.TrimSpace(f.peerKey) == "" {
			return body, missingFlagError("--peer-public-key", "Pass --peer-public-key with the remote peer's public key.")
		}
		if len(f.addresses) == 0 {
			return body, missingFlagError("--tunnel-address", "Pass --tunnel-address with the local tunnel client IP.")
		}
		if err := validateTunnelAddresses(f.addresses); err != nil {
			return body, err
		}
		body.WireGuard = &kibotos.EgressWireGuardInput{Endpoint: f.endpoint, PrivateKey: *priv, PresharedKey: psk, PeerPublicKey: f.peerKey, Addresses: f.addresses, MTU: f.mtu}
		return body, nil
	}
	password, err := f.secret(cmd, env, "password", f.password, f.passwordEnv)
	if err != nil {
		return body, err
	}
	if ss {
		if f.method == "" {
			return body, missingFlagError("--method", "Pass a supported Shadowsocks 2022 method, e.g. --method 2022-blake3-aes-256-gcm, or import with --shadowsocks-uri-env <VAR>.")
		}
		if err := validateShadowsocksMethod(f.method); err != nil {
			return body, err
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

const (
	egressNeverReturns    = "Kibotos never returns egress secrets. "
	egressSocks5Hint      = "Pass --password-env <VAR> with the SOCKS5 password."
	egressShadowsocksHint = "Pass --password-env <VAR> or --shadowsocks-uri-env <VAR>."
	egressPrivateKeyHint  = "Kibotos never returns WireGuard keys. Pass --wireguard-config <file> or --private-key-env <VAR>."
	egressPSKWarning      = "Kibotos does not return the preshared key. This update removes it unless you pass --preshared-key-env or --wireguard-config."
)

// validateUpdate checks the flags that can be checked without knowing the
// protocol, so mistakes fail before any prompt or request.
func (f egressFlags) validateUpdate(cmd *cobra.Command, env func(string) string) error {
	flags := cmd.Flags()
	if _, err := optionalIntFlag(cmd, "drain-seconds", f.drain, 0, 3600); err != nil {
		return err
	}
	if err := validateEgressMTU(f.mtu); err != nil {
		return err
	}
	if err := f.checkTLSFlags(cmd); err != nil {
		return err
	}
	for _, s := range []struct{ name, value, variable string }{
		{"private-key", f.privateKey, f.privateEnv}, {"preshared-key", f.presharedKey, f.presharedEnv}, {"password", f.password, f.passwordEnv},
	} {
		if _, err := f.secret(cmd, env, s.name, s.value, s.variable); err != nil {
			return err
		}
	}
	if flags.Changed("preshared-key") && f.presharedKey == "" {
		return usageError("omit --preshared-key or pass a nonempty key")
	}
	for _, name := range []string{"endpoint", "address"} {
		if flags.Changed(name) {
			if v, _ := flags.GetString(name); validateHostPort(v) != nil {
				return validateHostPort(v)
			}
		}
	}
	if f.changed(cmd, "tunnel-address") {
		if err := validateTunnelAddresses(f.addresses); err != nil {
			return err
		}
	}
	if flags.Changed("method") {
		if err := validateShadowsocksMethod(f.method); err != nil {
			return err
		}
	}
	if flags.Changed("ca-cert") {
		if _, err := f.readCA(); err != nil {
			return err
		}
	}
	return nil
}

// mergeEgressConfig builds the replacement for an update. Without --protocol
// the configuration is the current one with the passed flags applied; with
// --protocol it is a new configuration, validated like create. A nil current
// only validates the flags. The result lists the secret flags still missing,
// since the API never returns secrets.
func mergeEgressConfig(cmd *cobra.Command, f egressFlags, current *kibotos.Egress, env func(string) string) (kibotos.ReplaceEgressRequest, []string, error) {
	var body kibotos.ReplaceEgressRequest
	var err error
	if f.imported == nil {
		if f, err = f.resolve(cmd, env); err != nil {
			return body, nil, err
		}
	}
	if cmd.Flags().Changed("protocol") {
		if body, err = f.config(cmd, env); err != nil {
			return body, nil, err
		}
		if err := requireEgressAddress(&body); err != nil {
			return body, nil, err
		}
		var missing []string
		if s := body.Socks5; body.Protocol == kibotos.EgressProtocolSocks5 && s.Username != nil && *s.Username != "" && s.Password == nil {
			missing = []string{"--password"}
		}
		if current != nil {
			f.preserveDefaults(cmd, &body, current)
		}
		return body, missing, nil
	}
	if current == nil {
		return body, nil, f.validateUpdate(cmd, env)
	}
	proto := current.Protocol
	if err := f.rejectForeign(cmd, proto, fmt.Sprintf("Pass --protocol to replace the egress with a different protocol; this egress is %s.", proto), "--%[1]s does not apply to a %[2]s egress"); err != nil {
		return body, nil, err
	}
	if err := f.validateUpdate(cmd, env); err != nil {
		return body, nil, err
	}
	body.Protocol, body.UDPEnabled = proto, current.UDPEnabled
	if f.changed(cmd, "udp-enabled") {
		body.UDPEnabled = f.udp
	}
	if body.DrainSeconds, err = optionalIntFlag(cmd, "drain-seconds", f.drain, 0, 3600); err != nil {
		return body, nil, err
	}
	pick := func(name, flag, old string) string {
		if f.changed(cmd, name) {
			return flag
		}
		return old
	}
	var missing []string
	switch proto {
	case kibotos.EgressProtocolWireGuard:
		if f.drain != 0 {
			return body, nil, usageError("omit --drain-seconds or set it to 0 for WireGuard")
		}
		var old kibotos.EgressWireGuard
		if current.WireGuard != nil {
			old = *current.WireGuard
		}
		in := kibotos.EgressWireGuardInput{
			Endpoint: pick("endpoint", f.endpoint, old.Endpoint), PeerPublicKey: pick("peer-public-key", f.peerKey, old.PeerPublicKey),
			Addresses: old.Addresses, MTU: old.MTU,
		}
		if f.changed(cmd, "tunnel-address") {
			in.Addresses = f.addresses
		}
		if f.changed(cmd, "mtu") {
			in.MTU = f.mtu
		}
		if err := validateHostPort(in.Endpoint); err != nil {
			return body, nil, err
		}
		icmp := current.ICMPEnabled
		if f.changed(cmd, "icmp-enabled") {
			icmp = f.icmp
		}
		body.ICMPEnabled = &icmp
		priv, err := f.secret(cmd, env, "private-key", f.privateKey, f.privateEnv)
		if err != nil {
			return body, nil, err
		}
		if in.PresharedKey, err = f.secret(cmd, env, "preshared-key", f.presharedKey, f.presharedEnv); err != nil {
			return body, nil, err
		}
		if priv == nil || *priv == "" {
			missing = []string{"--private-key"}
		} else {
			in.PrivateKey = *priv
		}
		body.WireGuard = &in
	case kibotos.EgressProtocolShadowsocks:
		var old kibotos.EgressShadowsocks
		if current.Shadowsocks != nil {
			old = *current.Shadowsocks
		}
		in := kibotos.EgressShadowsocksInput{Address: pick("address", f.address, old.Address), Method: pick("method", f.method, old.Method)}
		if err := validateHostPort(in.Address); err != nil {
			return body, nil, err
		}
		password, err := f.secret(cmd, env, "password", f.password, f.passwordEnv)
		if err != nil {
			return body, nil, err
		}
		if password == nil || *password == "" {
			missing = []string{"--password"}
		} else {
			in.Password = *password
		}
		body.Shadowsocks = &in
	default:
		old := current.Socks5
		in := kibotos.EgressSocks5Input{Address: pick("address", f.address, old.Address), Username: old.Username}
		if err := validateHostPort(in.Address); err != nil {
			return body, nil, err
		}
		if f.changed(cmd, "username") {
			in.Username = nil
			if f.username != "" {
				in.Username = &f.username
			}
		}
		flags := cmd.Flags()
		tlsFlags := f.tls || flags.Changed("server-name") || flags.Changed("ca-cert")
		switch {
		case flags.Changed("tls") && !f.tls:
		case tlsFlags || old.TLS != nil:
			in.TLS = &kibotos.EgressTLSInput{}
			if old.TLS != nil {
				copied := *old.TLS
				in.TLS = &copied
			}
			if flags.Changed("server-name") {
				in.TLS.ServerName = &f.serverName
			}
			if flags.Changed("ca-cert") {
				pem, err := f.readCA()
				if err != nil {
					return body, nil, err
				}
				in.TLS.CACert = &pem
			}
		}
		if in.Password, err = f.secret(cmd, env, "password", f.password, f.passwordEnv); err != nil {
			return body, nil, err
		}
		if in.Username != nil && *in.Username != "" && in.Password == nil {
			missing = []string{"--password"}
		}
		body.Socks5 = in
	}
	return body, missing, nil
}

// requireEgressAddress checks the endpoint of a complete configuration.
func requireEgressAddress(body *kibotos.ReplaceEgressRequest) error {
	address, flag := body.Socks5.Address, "address"
	switch {
	case body.WireGuard != nil:
		address, flag = body.WireGuard.Endpoint, "endpoint"
	case body.Shadowsocks != nil:
		address = body.Shadowsocks.Address
	}
	if address == "" {
		return missingFlagError("--"+flag, "Pass --"+flag+" with the upstream host:port.")
	}
	return validateHostPort(address)
}

// preserveDefaults keeps UDP and ICMP from the current egress unless the flags
// set them, so a protocol replacement does not silently change forwarding.
func (f egressFlags) preserveDefaults(cmd *cobra.Command, body *kibotos.ReplaceEgressRequest, current *kibotos.Egress) {
	if !cmd.Flags().Changed("udp-enabled") {
		body.UDPEnabled = current.UDPEnabled
	}
	if body.WireGuard != nil && body.ICMPEnabled == nil && current.Protocol == kibotos.EgressProtocolWireGuard {
		icmp := current.ICMPEnabled
		body.ICMPEnabled = &icmp
	}
}

// fillMissingEgressSecrets prompts for a missing password in a terminal.
// Keys and anything else cannot be prompted, so those exit 2.
// egressPasswordHint names the flags that fit the body's protocol. Only an
// update prefixes the never-returns notice; a create has nothing to return.
func egressPasswordHint(body *kibotos.ReplaceEgressRequest, update bool) string {
	hint := egressSocks5Hint
	if body.Shadowsocks != nil {
		hint = egressShadowsocksHint
	}
	if update {
		return egressNeverReturns + hint
	}
	return hint
}

// hiddenInputError maps a prompt that cannot hide input to the usage error for
// the flag that supplies the same secret without a prompt.
func hiddenInputError(err error, flag, hint string) error {
	if errors.Is(err, prompt.ErrHiddenInputUnavailable) {
		return missingFlagError(flag, hint)
	}
	return err
}

func (a *App) fillMissingEgressSecrets(body *kibotos.ReplaceEgressRequest, missing []string, target string) error {
	if len(missing) == 0 {
		return nil
	}
	if !a.isInteractive() {
		if body.WireGuard != nil {
			return missingFlagError("--private-key", egressPrivateKeyHint)
		}
		return missingFlagError("--password", egressPasswordHint(body, target != ""))
	}
	if body.WireGuard != nil {
		key, err := a.prompter().Password(fmt.Sprintf("WireGuard private key for %s (input hidden)", target), func(v string) error {
			if raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(v)); err != nil || len(raw) != 32 {
				return fmt.Errorf("enter a base64 WireGuard private key (32 bytes)")
			}
			return nil
		})
		if err != nil {
			return hiddenInputError(err, "--private-key", egressPrivateKeyHint)
		}
		body.WireGuard.PrivateKey = strings.TrimSpace(key)
		return nil
	}
	label := "Shadowsocks password (input hidden)"
	if body.Shadowsocks == nil {
		label = "SOCKS5 password (input hidden)"
		if u := body.Socks5.Username; target != "" && u != nil {
			label = fmt.Sprintf("SOCKS5 password for %s (input hidden)", *u)
		}
	}
	secret, err := a.prompter().Password(label, validateNonEmpty)
	if err != nil {
		return hiddenInputError(err, "--password", egressPasswordHint(body, target != ""))
	}
	if body.Shadowsocks != nil {
		body.Shadowsocks.Password = secret
	} else {
		body.Socks5.Password = &secret
	}
	return nil
}

func (a *App) warnIgnoredWireGuard(f egressFlags) {
	if len(f.ignored) > 0 {
		a.printer().Warnf("Ignored WireGuard settings Kibotos does not use: %s. Use `kibo resolver` for DNS and a workspace network policy for routing.", strings.Join(f.ignored, ", "))
	}
}

// egressConfig builds the create body, prompting in a terminal for what the
// flags do not settle: the protocol, then one item for it. The bool reports
// whether anything was prompted. The returned flags carry the default name.
func (a *App) egressConfig(cmd *cobra.Command, f egressFlags) (kibotos.ReplaceEgressRequest, egressFlags, bool, error) {
	var body kibotos.ReplaceEgressRequest
	if err := f.validateUpdate(cmd, a.envLookup); err != nil {
		return body, f, false, err
	}
	flags, prompted, interactive := cmd.Flags(), false, a.isInteractive()
	proto, ok := inferEgressProtocol(cmd, f)
	if !ok {
		if !interactive {
			return body, f, false, missingFlagError("--protocol", "Pass --address <host:port> for SOCKS5, --wireguard-config <file>, or --shadowsocks-uri-env <VAR> (or --protocol).")
		}
		choice, err := a.prompter().Select("Egress protocol:", "Protocol", []prompt.Option{
			{Value: "socks5", Label: "socks5", Description: "SOCKS5 proxy"},
			{Value: "wireguard", Label: "wireguard", Description: "WireGuard tunnel from a wg-quick config file"},
			{Value: "shadowsocks", Label: "shadowsocks", Description: "Shadowsocks 2022 server from an ss:// URI"},
		}, 0)
		if err != nil {
			return body, f, true, err
		}
		proto, prompted = kibotos.EgressProtocol(choice.Value), true
	}
	f.protocol = string(proto)
	anyChanged := func(names ...string) bool {
		for _, name := range names {
			if flags.Changed(name) {
				return true
			}
		}
		return false
	}
	if interactive {
		switch {
		case proto == kibotos.EgressProtocolWireGuard && !anyChanged("wireguard-config", "endpoint", "peer-public-key", "private-key", "private-key-env", "tunnel-address"):
			path, err := a.prompter().Input("WireGuard config file (wg-quick .conf)", "", func(path string) error {
				_, _, err := readWireGuardConfigFile(path)
				return err
			})
			if err != nil {
				return body, f, true, err
			}
			f.wgConfig, prompted = path, true
		case proto == kibotos.EgressProtocolShadowsocks && !anyChanged("shadowsocks-uri", "shadowsocks-uri-env", "method", "address", "password", "password-env"):
			uri, err := a.prompter().Password("Shadowsocks URI (ss://…, input hidden)", func(uri string) error {
				_, _, err := parseShadowsocksURI(uri)
				return err
			})
			if err != nil {
				return body, f, true, hiddenInputError(err, "--shadowsocks-uri", "Pass --shadowsocks-uri-env <VAR> with the Shadowsocks ss:// URI.")
			}
			f.ssURI, prompted = uri, true
		}
	}
	f, err := f.resolve(cmd, a.envLookup)
	if err != nil {
		return body, f, prompted, err
	}
	a.warnIgnoredWireGuard(f)
	if body, err = f.config(cmd, a.envLookup); err != nil {
		return body, f, prompted, err
	}
	address, flag, label := &body.Socks5.Address, "address", "SOCKS5 address (host:port)"
	if body.WireGuard != nil {
		address, flag, label = &body.WireGuard.Endpoint, "endpoint", "WireGuard endpoint (host:port)"
	}
	if body.Shadowsocks != nil {
		address, label = &body.Shadowsocks.Address, "Shadowsocks address (host:port)"
	}
	if *address == "" && !f.changed(cmd, flag) {
		if !interactive {
			return body, f, false, missingFlagError("--"+flag, "Pass --"+flag+" with the upstream host:port.")
		}
		if *address, err = a.prompter().Input(label, "", validateHostPort); err != nil {
			return body, f, true, err
		}
		prompted = true
	} else if err := validateHostPort(*address); err != nil {
		return body, f, prompted, err
	}
	if s := body.Socks5; body.Protocol == kibotos.EgressProtocolSocks5 && s.Username != nil && *s.Username != "" && s.Password == nil {
		if interactive {
			prompted = true
		}
		err = a.fillMissingEgressSecrets(&body, []string{"--password"}, "")
	}
	return body, f, prompted, err
}
