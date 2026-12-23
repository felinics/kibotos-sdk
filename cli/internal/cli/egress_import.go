package cli

import (
	"bufio"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
	"github.com/spf13/cobra"
)

// maxEgressImport bounds imported WireGuard config files.
const maxEgressImport = 64 << 10

var shadowsocksMethods = []string{"2022-blake3-aes-128-gcm", "2022-blake3-aes-256-gcm", "2022-blake3-chacha20-poly1305"}

func validShadowsocksMethod(method string) bool {
	for _, m := range shadowsocksMethods {
		if m == method {
			return true
		}
	}
	return false
}

// Parser errors cite line numbers and key names, never values: the input holds secrets.

// readWireGuardConfigFile parses a wg-quick file of at most 64 KiB.
func readWireGuardConfigFile(path string) (kibotos.EgressWireGuardInput, []string, error) {
	file, err := os.Open(path)
	if err != nil {
		return kibotos.EgressWireGuardInput{}, nil, err
	}
	defer file.Close()
	return parseWireGuardConfig(file)
}

// parseWireGuardConfig reads a wg-quick config. The second result lists the
// setting names Kibotos does not use, in first-seen order.
func parseWireGuardConfig(r io.Reader) (kibotos.EgressWireGuardInput, []string, error) {
	var out kibotos.EgressWireGuardInput
	data, err := io.ReadAll(io.LimitReader(r, maxEgressImport+1))
	if err != nil {
		return out, nil, err
	}
	if len(data) > maxEgressImport {
		return out, nil, errors.New("the WireGuard config must be at most 64 KiB")
	}
	var (
		section                       string
		interfaceLine, peers          int
		peerLine                      int
		privateKey, publicKey         bool
		endpoint                      bool
		ignored                       []string
		seenIgnored                   = map[string]bool{}
		families                      = map[bool]bool{}
		seenInterface, seenPeerFields = map[string]bool{}, map[string]bool{}
	)
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	scanner.Buffer(make([]byte, 0, 4096), maxEgressImport+1)
	for n := 1; scanner.Scan(); n++ {
		line := scanner.Text()
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") {
			switch strings.ToLower(line) {
			case "[interface]":
				if interfaceLine != 0 {
					return out, nil, fmt.Errorf("line %d: only one [Interface] section is allowed", n)
				}
				section, interfaceLine = "interface", n
			case "[peer]":
				peers++
				if peers > 1 {
					return out, nil, fmt.Errorf("line %d: exactly one [Peer] section is allowed; Kibotos supports a single peer", n)
				}
				section, peerLine = "peer", n
			default:
				return out, nil, fmt.Errorf("line %d: unknown section", n)
			}
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if !ok || key == "" {
			return out, nil, fmt.Errorf("line %d: expected `Key = Value`", n)
		}
		if section == "" {
			return out, nil, fmt.Errorf("line %d: settings must be inside [Interface] or [Peer]", n)
		}
		lower := strings.ToLower(key)
		seen := seenInterface
		if section == "peer" {
			seen = seenPeerFields
		}
		switch {
		case section == "interface" && lower == "privatekey":
			privateKey = true
			out.PrivateKey = value
		case section == "interface" && lower == "address":
			if value == "" {
				return out, nil, fmt.Errorf("line %d: Address is empty", n)
			}
			for _, part := range strings.Split(value, ",") {
				part = strings.TrimSpace(part)
				ip, err := netip.ParseAddr(part)
				if err != nil {
					prefix, perr := netip.ParsePrefix(part)
					if perr != nil {
						return out, nil, fmt.Errorf("line %d: Address must be IP addresses, optionally with a prefix length", n)
					}
					ip = prefix.Addr()
				}
				ip = ip.Unmap()
				if ip.Zone() != "" || families[ip.Is4()] {
					return out, nil, fmt.Errorf("line %d: Address allows at most one IPv4 and one IPv6 address", n)
				}
				families[ip.Is4()] = true
				out.Addresses = append(out.Addresses, ip.String())
			}
			continue
		case section == "interface" && lower == "mtu":
			v, err := strconv.Atoi(value)
			if err != nil || v < 1280 || v > 1420 {
				return out, nil, fmt.Errorf("line %d: MTU must be a number from 1280 to 1420", n)
			}
			out.MTU = v
		case section == "peer" && lower == "publickey":
			publicKey = true
			out.PeerPublicKey = value
		case section == "peer" && lower == "endpoint":
			endpoint = true
			if validateHostPort(value) != nil {
				return out, nil, fmt.Errorf("line %d: Endpoint must be host:port with a port from 1 to 65535", n)
			}
			out.Endpoint = value
		case section == "peer" && lower == "presharedkey":
			if value == "" {
				return out, nil, fmt.Errorf("line %d: PresharedKey is empty", n)
			}
			out.PresharedKey = value
		case ignoredWireGuardKeys[lower] != "":
			if !seenIgnored[lower] {
				seenIgnored[lower] = true
				ignored = append(ignored, ignoredWireGuardKeys[lower])
			}
			continue
		default:
			// The name is not echoed: a malformed line may be a key.
			return out, nil, fmt.Errorf("line %d: unsupported setting", n)
		}
		if seen[lower] {
			return out, nil, fmt.Errorf("line %d: %s is set more than once", n, key)
		}
		seen[lower] = true
	}
	if err := scanner.Err(); err != nil {
		return out, nil, errors.New("the WireGuard config has a line that is too long")
	}
	switch {
	case interfaceLine == 0:
		return out, nil, errors.New("the WireGuard config needs an [Interface] section")
	case !privateKey:
		return out, nil, fmt.Errorf("line %d: [Interface] needs PrivateKey", interfaceLine)
	case peers == 0:
		return out, nil, errors.New("the WireGuard config needs exactly one [Peer] section")
	case !publicKey:
		return out, nil, fmt.Errorf("line %d: [Peer] needs PublicKey", peerLine)
	case !endpoint:
		return out, nil, fmt.Errorf("line %d: [Peer] needs Endpoint", peerLine)
	}
	if out.PrivateKey == "" {
		return out, nil, fmt.Errorf("line %d: PrivateKey is empty", interfaceLine)
	}
	if out.PeerPublicKey == "" {
		return out, nil, fmt.Errorf("line %d: PublicKey is empty", peerLine)
	}
	return out, ignored, nil
}

// ignoredWireGuardKeys maps lower-cased wg-quick settings Kibotos does not use
// to their canonical names. Only these names are ever echoed back.
var ignoredWireGuardKeys = map[string]string{
	"dns": "DNS", "allowedips": "AllowedIPs", "persistentkeepalive": "PersistentKeepalive", "listenport": "ListenPort", "table": "Table",
	"preup": "PreUp", "postup": "PostUp", "predown": "PreDown", "postdown": "PostDown", "saveconfig": "SaveConfig", "fwmark": "FwMark",
}

var errBadShadowsocksURI = errors.New("the Shadowsocks URI is not valid; expected ss://method:password@host:port")

// parseShadowsocksURI accepts SIP002 (percent-encoded or base64 userinfo) and
// the legacy whole-string base64 form. The second result is the #tag.
func parseShadowsocksURI(raw string) (kibotos.EgressShadowsocksInput, string, error) {
	var out kibotos.EgressShadowsocksInput
	var method string
	raw = strings.TrimSpace(raw)
	if len(raw) < 5 || !strings.EqualFold(raw[:5], "ss://") {
		return out, "", errors.New("the Shadowsocks URI must start with ss://")
	}
	rest := raw[5:]
	var tag string
	if i := strings.IndexByte(rest, '#'); i >= 0 {
		if t, err := url.PathUnescape(rest[i+1:]); err == nil {
			tag = strings.TrimSpace(t)
		}
		rest = rest[:i]
	}
	if i := strings.IndexByte(rest, '?'); i >= 0 {
		query, err := url.ParseQuery(rest[i+1:])
		if err != nil {
			return out, "", errBadShadowsocksURI
		}
		if _, ok := query["plugin"]; ok {
			return out, "", errors.New("Shadowsocks plugins are not supported; Kibotos connects to plain Shadowsocks 2022 servers")
		}
		rest = rest[:i]
	}
	rest = strings.TrimSuffix(rest, "/")
	userinfo, hostport, found := cutLast(rest, "@")
	if !found {
		decoded, ok := decodeBase64(rest)
		if !ok {
			return out, "", errBadShadowsocksURI
		}
		userinfo, hostport, found = cutLast(decoded, "@")
		if !found {
			return out, "", errBadShadowsocksURI
		}
		method, out.Password, found = strings.Cut(userinfo, ":")
		if !found {
			return out, "", errBadShadowsocksURI
		}
	} else {
		plain, err := url.PathUnescape(userinfo)
		if err != nil {
			return out, "", errBadShadowsocksURI
		}
		if strings.Contains(plain, ":") {
			method, out.Password, _ = strings.Cut(plain, ":")
		} else {
			decoded, ok := decodeBase64(plain)
			if !ok {
				return out, "", errBadShadowsocksURI
			}
			method, out.Password, found = strings.Cut(decoded, ":")
			if !found {
				return out, "", errBadShadowsocksURI
			}
		}
	}
	if !validShadowsocksMethod(method) {
		return out, "", errors.New("the Shadowsocks method must be 2022-blake3-aes-128-gcm, 2022-blake3-aes-256-gcm, or 2022-blake3-chacha20-poly1305")
	}
	if out.Password == "" {
		return out, "", errors.New("the Shadowsocks URI has no password")
	}
	host, port, err := net.SplitHostPort(hostport)
	if err != nil || host == "" {
		return out, "", errors.New("the Shadowsocks URI needs host:port")
	}
	if validatePort(port) != nil {
		return out, "", errors.New("the Shadowsocks URI port must be from 1 to 65535")
	}
	out.Method, out.Address = kibotos.ShadowsocksMethod(method), net.JoinHostPort(host, port)
	return out, tag, nil
}

func cutLast(s, sep string) (before, after string, found bool) {
	if i := strings.LastIndex(s, sep); i >= 0 {
		return s[:i], s[i+len(sep):], true
	}
	return s, "", false
}

func decodeBase64(s string) (string, bool) {
	s = strings.TrimRight(s, "=")
	for _, enc := range []*base64.Encoding{base64.RawURLEncoding, base64.RawStdEncoding} {
		if b, err := enc.DecodeString(s); err == nil {
			return string(b), true
		}
	}
	return "", false
}

// inferEgressProtocol picks the protocol from the flags that were passed.
func inferEgressProtocol(cmd *cobra.Command, f egressFlags) (kibotos.EgressProtocol, bool) {
	flags := cmd.Flags()
	anyChanged := func(names ...string) bool {
		for _, name := range names {
			if flags.Changed(name) {
				return true
			}
		}
		return false
	}
	switch {
	case flags.Changed("protocol"):
		return kibotos.EgressProtocol(f.protocol), true
	case anyChanged(egressWireGuardFlags...) || f.wgConfig != "":
		return kibotos.EgressProtocolWireGuard, true
	case anyChanged("shadowsocks-uri", "shadowsocks-uri-env", "method") || f.ssURI != "" || f.ssURIEnv != "":
		return kibotos.EgressProtocolShadowsocks, true
	case anyChanged("address", "username", "tls", "server-name", "ca-cert"):
		return kibotos.EgressProtocolSocks5, true
	}
	return "", false
}

var egressWireGuardFlags = []string{"wireguard-config", "endpoint", "peer-public-key", "private-key", "private-key-env", "preshared-key", "preshared-key-env", "tunnel-address", "mtu", "icmp-enabled"}
