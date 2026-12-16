package cli

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

const (
	secretPriv   = "PRIVSENTINEL0123456789abcdefghijklmnopqrstu="
	secretPSK    = "PSKSENTINEL0123456789abcdefghijklmnopqrstuv="
	secretSSPass = "SSPASSSENTINEL0123456789abcdefghijklmnopq="
	secretSOCKS  = "SOCKSPASSSENTINEL42"
	ssMethod     = "2022-blake3-aes-256-gcm"
	ssURI        = "ss://" + ssMethod + ":" + secretSSPass + "@ss.example:8388#edge"
)

const wgConfigText = `# generated
[Interface]
PrivateKey = ` + secretPriv + `
Address = 10.0.0.2/32, fd00::2/128
DNS = 1.1.1.1
ListenPort = 51820

[Peer]
PublicKey = PEERPUB=
PresharedKey = ` + secretPSK + `
Endpoint = wg.example:51820
AllowedIPs = 0.0.0.0/0
PersistentKeepalive = 25
`

func writeTempFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestParseWireGuardConfig(t *testing.T) {
	in, ignored, err := parseWireGuardConfig(strings.NewReader(wgConfigText))
	if err != nil {
		t.Fatal(err)
	}
	if in.Endpoint != "wg.example:51820" || in.PeerPublicKey != "PEERPUB=" || in.PrivateKey != secretPriv || in.PresharedKey == nil || *in.PresharedKey != secretPSK {
		t.Fatalf("%+v", in)
	}
	if strings.Join(in.Addresses, ",") != "10.0.0.2,fd00::2" {
		t.Fatalf("prefix lengths not stripped: %v", in.Addresses)
	}
	if strings.Join(ignored, ",") != "DNS,ListenPort,AllowedIPs,PersistentKeepalive" {
		t.Fatalf("ignored = %v", ignored)
	}
	multi := "[Interface]\nPrivateKey = " + secretPriv + "\nAddress = 10.0.0.2/32\nAddress = fd00::2\nMTU = 1380\n[Peer]\nPublicKey = P\nEndpoint = h:1\n"
	in, _, err = parseWireGuardConfig(strings.NewReader(multi))
	if err != nil || len(in.Addresses) != 2 || in.MTU != 1380 || in.PresharedKey != nil {
		t.Fatalf("%+v %v", in, err)
	}
	for name, tc := range map[string]struct{ text, want string }{
		"two peers":        {wgConfigText + "[Peer]\nPublicKey = X\nEndpoint = h:1\n", "line 14"},
		"missing key":      {"[Interface]\nAddress = 10.0.0.2\n[Peer]\nPublicKey = P\nEndpoint = h:1\n", "line 1: [Interface] needs PrivateKey"},
		"two ipv4":         {"[Interface]\nPrivateKey = " + secretPriv + "\nAddress = 10.0.0.2, 10.0.0.3\n[Peer]\nPublicKey = P\nEndpoint = h:1\n", "line 3"},
		"mtu range":        {"[Interface]\nPrivateKey = " + secretPriv + "\nMTU = 1500\n[Peer]\nPublicKey = P\nEndpoint = h:1\n", "line 3: MTU"},
		"no peer":          {"[Interface]\nPrivateKey = " + secretPriv + "\n", "[Peer]"},
		"no endpoint":      {"[Interface]\nPrivateKey = " + secretPriv + "\n[Peer]\nPublicKey = P\n", "line 3: [Peer] needs Endpoint"},
		"stray line":       {"[Interface]\n" + secretPriv + "\n", "line 2: unsupported setting"},
		"duplicate secret": {"[Interface]\nPrivateKey = " + secretPriv + "\nPrivateKey = " + secretPriv + "\n", "line 3"},
	} {
		_, _, err := parseWireGuardConfig(strings.NewReader(tc.text))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
		if err != nil && (strings.Contains(err.Error(), secretPriv) || strings.Contains(err.Error(), secretPSK)) {
			t.Errorf("%s: error leaks a key: %v", name, err)
		}
	}
	if _, _, err := parseWireGuardConfig(strings.NewReader(strings.Repeat("#", 64<<10+1))); err == nil || !strings.Contains(err.Error(), "64 KiB") {
		t.Errorf("oversized config: %v", err)
	}
	if _, _, err := readWireGuardConfigFile(filepath.Join(t.TempDir(), "missing.conf")); err == nil {
		t.Error("missing file accepted")
	}
}

func TestParseShadowsocksURI(t *testing.T) {
	enc := base64.RawURLEncoding.EncodeToString
	pw := "a+b/c=d"
	for name, tc := range map[string]struct{ uri, addr, method, password, tag string }{
		"sip002 plain":     {ssURI, "ss.example:8388", ssMethod, secretSSPass, "edge"},
		"percent encoded":  {"ss://" + ssMethod + ":a%2Bb%2Fc%3Dd@ss.example:8388/#My%20Node", "ss.example:8388", ssMethod, pw, "My Node"},
		"base64url":        {"ss://" + enc([]byte(ssMethod+":"+pw)) + "@ss.example:8388#t", "ss.example:8388", ssMethod, pw, "t"},
		"base64 padded":    {"ss://" + base64.StdEncoding.EncodeToString([]byte(ssMethod+":"+pw)) + "@[2001:db8::1]:443", "[2001:db8::1]:443", ssMethod, pw, ""},
		"legacy whole b64": {"ss://" + enc([]byte(ssMethod+":"+pw+"@ss.example:8388")) + "#legacy", "ss.example:8388", ssMethod, pw, "legacy"},
	} {
		got, tag, err := parseShadowsocksURI(tc.uri)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got.Address != tc.addr || got.Method != tc.method || got.Password != tc.password || tag != tc.tag {
			t.Errorf("%s: %+v tag %q", name, got, tag)
		}
	}
	for name, tc := range map[string]string{
		"plugin":        "ss://" + ssMethod + ":" + secretSSPass + "@ss.example:8388/?plugin=obfs-local%3Bobfs%3Dhttp",
		"legacy method": "ss://aes-256-gcm:" + secretSSPass + "@ss.example:8388",
		"missing port":  "ss://" + ssMethod + ":" + secretSSPass + "@ss.example",
		"bad port":      "ss://" + ssMethod + ":" + secretSSPass + "@ss.example:99999",
		"no scheme":     ssMethod + ":" + secretSSPass + "@ss.example:8388",
		"garbage":       "ss://!!!notbase64",
		"no password":   "ss://" + ssMethod + ":@ss.example:8388",
	} {
		_, _, err := parseShadowsocksURI(tc)
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		if strings.Contains(err.Error(), secretSSPass) || strings.Contains(err.Error(), "ss.example") {
			t.Errorf("%s: error leaks input: %v", name, err)
		}
	}
}

func TestEgressCreateFromWireGuardConfig(t *testing.T) {
	path := writeTempFile(t, "office.conf", wgConfigText)
	body := `{"protocol":"wireguard","wireguard":{"endpoint":"wg.example:51820","private_key":"` + secretPriv + `","peer_public_key":"PEERPUB=","preshared_key":"` + secretPSK + `","addresses":["10.0.0.2","fd00::2"],"mtu":1380},"udp_enabled":false}`
	h := wave3Harness(t, expectedRequest{"POST", "/v1/egresses", body, wgPublicJSON})
	code, stdout, stderr := h.run("egress", "create", "--wireguard-config", path, "--mtu", "1380", "--no-input", "--json")
	if code != 0 {
		t.Fatalf("exit %d stdout %q stderr %q", code, stdout, stderr)
	}
	requireText(t, stderr, "Ignored WireGuard settings Kibotos does not use: DNS, ListenPort, AllowedIPs, PersistentKeepalive. Use `kibo resolver` for DNS and a workspace network policy for routing.")
	rejectText(t, stdout+stderr, secretPriv, secretPSK)

	// An explicit flag wins over the file.
	body = `{"protocol":"wireguard","wireguard":{"endpoint":"other.example:1","private_key":"` + secretPriv + `","peer_public_key":"PEERPUB=","preshared_key":"` + secretPSK + `","addresses":["10.0.0.2","fd00::2"]},"udp_enabled":false}`
	h = wave3Harness(t, expectedRequest{"POST", "/v1/egresses", body, wgPublicJSON})
	expectSuccess(t, h, "egress", "create", "--wireguard-config", path, "--endpoint", "other.example:1", "--no-input", "--json")

	// Guided: the config file name is the default name.
	body = `{"name":"office","protocol":"wireguard","wireguard":{"endpoint":"wg.example:51820","private_key":"` + secretPriv + `","peer_public_key":"PEERPUB=","preshared_key":"` + secretPSK + `","addresses":["10.0.0.2","fd00::2"]},"udp_enabled":false}`
	h = wave3Harness(t, expectedRequest{"POST", "/v1/egresses", body, wgPublicJSON})
	stdout, stderr = guidedResult(t, h, "2\n"+path+"\n\n", ExitOK, "egress", "create")
	requireText(t, stderr, "WireGuard config file (wg-quick .conf):", "Name (optional, - for none) [office]:")
	rejectText(t, stdout+stderr, secretPriv, secretPSK)
}

func TestEgressCreateFromShadowsocksURI(t *testing.T) {
	body := `{"name":"edge","protocol":"shadowsocks","shadowsocks":{"address":"ss.example:8388","method":"` + ssMethod + `","password":"` + secretSSPass + `"},"udp_enabled":false}`
	h := wave3Harness(t, expectedRequest{"POST", "/v1/egresses", body, ssPublicJSON})
	h.env["SS_URI"] = ssURI
	code, stdout, stderr := h.run("egress", "create", "--shadowsocks-uri-env", "SS_URI", "--no-input", "--json")
	if code != 0 {
		t.Fatalf("exit %d stdout %q stderr %q", code, stdout, stderr)
	}
	rejectText(t, stdout+stderr, secretSSPass, "SS_URI="+ssURI)

	h = wave3Harness(t, expectedRequest{"POST", "/v1/egresses", body, ssPublicJSON})
	stdout, stderr = guidedResult(t, h, "3\n"+ssURI+"\n\n", ExitOK, "egress", "create")
	requireText(t, stderr, "Egress protocol:", "SOCKS5 proxy", "WireGuard tunnel from a wg-quick config file", "Shadowsocks 2022 server from an ss:// URI", "Shadowsocks URI (ss://…, input hidden):", "Name (optional, - for none) [edge]:")
	rejectText(t, stdout+stderr, secretSSPass)

	// "-" leaves the suggested name empty.
	noName := `{"protocol":"shadowsocks","shadowsocks":{"address":"ss.example:8388","method":"` + ssMethod + `","password":"` + secretSSPass + `"},"udp_enabled":false}`
	h = wave3Harness(t, expectedRequest{"POST", "/v1/egresses", noName, ssPublicJSON})
	_, stderr = guidedResult(t, h, "3\n"+ssURI+"\n-\n", ExitOK, "egress", "create")
	requireText(t, stderr, "Name (optional, - for none) [edge]:")

	// Explicit flags win over the URI.
	body = `{"name":"mine","protocol":"shadowsocks","shadowsocks":{"address":"other.example:1","method":"` + ssMethod + `","password":"` + secretSSPass + `"},"udp_enabled":false}`
	h = wave3Harness(t, expectedRequest{"POST", "/v1/egresses", body, ssPublicJSON})
	h.env["SS_URI"] = ssURI
	expectSuccess(t, h, "egress", "create", "--shadowsocks-uri-env", "SS_URI", "--address", "other.example:1", "--name", "mine", "--no-input", "--json")
}

func TestEgressSecretsNeverPrinted(t *testing.T) {
	wgPath := writeTempFile(t, "wg.conf", wgConfigText)
	const wgResp = `{"id":"egr_wg","protocol":"wireguard","wireguard":{"public_key":"derived","peer_public_key":"PEERPUB=","endpoint":"wg.example:51820","addresses":["10.0.0.2"],"mtu":1420}}`
	const ssResp = `{"id":"egr_ss","protocol":"shadowsocks","shadowsocks":{"address":"ss.example:8388","method":"` + ssMethod + `"}}`
	const socksResp = `{"id":"egr_s","protocol":"socks5","socks5":{"address":"proxy:1080","username":"bob"}}`
	secrets := []string{secretPriv, secretPSK, secretSSPass, secretSOCKS, ssURI, strings.TrimPrefix(ssURI, "ss://")}
	for _, mode := range [][]string{nil, {"--json"}, {"-q"}} {
		for name, tc := range map[string]struct {
			args []string
			reqs []expectedRequest
		}{
			"wg create":    {[]string{"egress", "create", "--wireguard-config", wgPath}, []expectedRequest{{"POST", "/v1/egresses", "", wgResp}}},
			"ss create":    {[]string{"egress", "create", "--shadowsocks-uri-env", "SS_URI"}, []expectedRequest{{"POST", "/v1/egresses", "", ssResp}}},
			"socks create": {[]string{"egress", "create", "--address", "proxy:1080", "--username", "bob", "--password-env", "SOCKS_PW"}, []expectedRequest{{"POST", "/v1/egresses", "", socksResp}}},
			"wg update": {[]string{"egress", "update", "egr_wg", "--wireguard-config", wgPath}, []expectedRequest{
				{"GET", "/v1/egresses/egr_wg", "", wgResp}, {"PUT", "/v1/egresses/egr_wg", "", wgResp}}},
			"ss update": {[]string{"egress", "update", "egr_ss", "--shadowsocks-uri-env", "SS_URI"}, []expectedRequest{
				{"GET", "/v1/egresses/egr_ss", "", ssResp}, {"PUT", "/v1/egresses/egr_ss", "", ssResp}}},
			"socks update": {[]string{"egress", "update", "egr_s", "--password-env", "SOCKS_PW"}, []expectedRequest{
				{"GET", "/v1/egresses/egr_s", "", socksResp}, {"PUT", "/v1/egresses/egr_s", "", socksResp}}},
			"missing wg key": {[]string{"egress", "update", "egr_wg"}, nil},
		} {
			t.Run(name+strings.Join(mode, ""), func(t *testing.T) {
				reqs := tc.reqs
				if name == "missing wg key" {
					reqs = []expectedRequest{{"GET", "/v1/egresses/egr_wg", "", wgResp}}
				}
				h := wave3Harness(t, reqs...)
				h.env["SS_URI"], h.env["SOCKS_PW"] = ssURI, secretSOCKS
				args := append(append([]string{}, tc.args...), mode...)
				args = append(args, "--no-input")
				if name == "missing wg key" {
					args = append(args, "--preshared-key-env", "SOCKS_PW", "--mtu", "1400")
				}
				_, stdout, stderr := h.run(args...)
				rejectText(t, stdout+stderr, secrets...)
			})
		}
	}
	// Error paths: parser and validation errors never echo values.
	for name, args := range map[string][]string{
		"bad ss":      {"egress", "create", "--shadowsocks-uri", "ss://" + "aes-256-gcm:" + secretSSPass + "@h:1"},
		"plugin":      {"egress", "create", "--shadowsocks-uri", strings.Replace(ssURI, "#edge", "/?plugin=x#edge", 1)},
		"bad wg":      {"egress", "create", "--wireguard-config", writeTempFile(t, "bad.conf", "[Interface]\nPrivateKey = "+secretPriv+"\n[Peer]\nPublicKey = "+secretPSK+"\n")},
		"two sources": {"egress", "create", "--shadowsocks-uri", ssURI, "--wireguard-config", wgPath},
	} {
		t.Run(name, func(t *testing.T) {
			h := wave3Harness(t)
			code, stdout, stderr := h.run(append(args, "--no-input", "--json")...)
			if code != ExitUsage {
				t.Fatalf("exit %d, stderr %q", code, stderr)
			}
			rejectText(t, stdout+stderr, secrets...)
		})
	}
	// The interactive prompts never echo secrets either.
	h := wave3Harness(t, expectedRequest{"POST", "/v1/egresses", "", socksResp})
	h.env["SOCKS_PW"] = ""
	stdout, stderr := guidedResult(t, h, secretSOCKS+"\n\n", ExitOK, "egress", "create", "--address", "proxy:1080", "--username", "bob")
	requireText(t, stderr, "SOCKS5 password (input hidden):")
	rejectText(t, stdout+stderr, secrets...)

	promptKey := base64.StdEncoding.EncodeToString([]byte("PROMPTKEYSENTINEL0123456789abcde"))
	h = wave3Harness(t, expectedRequest{"GET", "/v1/egresses/egr_wg", "", wgResp}, expectedRequest{"PUT", "/v1/egresses/egr_wg", "", wgResp})
	stdout, stderr = guidedResult(t, h, promptKey+"\n", ExitOK, "egress", "update", "egr_wg", "--mtu", "1300")
	requireText(t, stderr, "WireGuard private key for egr_wg (input hidden):")
	rejectText(t, stdout+stderr, append(secrets, promptKey)...)
}

func TestEgressUpdateMerge(t *testing.T) {
	const socks = `{"id":"egr_s","name":"s","protocol":"socks5","udp_enabled":true,"socks5":{"address":"old:1080","username":"bob","tls":{"server_name":"old.example","ca_cert":"CAPEM"}}}`
	const socksPlain = `{"id":"egr_s","protocol":"socks5","udp_enabled":false,"socks5":{"address":"old:1080","username":null,"tls":null}}`
	const ss = `{"id":"egr_ss","protocol":"shadowsocks","udp_enabled":true,"shadowsocks":{"address":"old.example:443","method":"2022-blake3-aes-128-gcm"}}`
	const wg = `{"id":"egr_wg","protocol":"wireguard","udp_enabled":true,"icmp_enabled":true,"wireguard":{"public_key":"derived","peer_public_key":"OLDPEER=","endpoint":"old.example:51820","addresses":["10.9.0.2"],"mtu":1300}}`
	get := func(id, resp string) expectedRequest { return expectedRequest{"GET", "/v1/egresses/" + id, "", resp} }
	put := func(id, body string) expectedRequest { return expectedRequest{"PUT", "/v1/egresses/" + id, body, "{}"} }
	keepTLS := `"tls":{"server_name":"old.example","ca_cert":"CAPEM"}`
	wgBody := func(endpoint, peer, addrs, mtu, psk, icmp string) string {
		return `{"protocol":"wireguard","wireguard":{"endpoint":"` + endpoint + `","private_key":"` + secretPriv + `","peer_public_key":"` + peer + `","addresses":` + addrs + mtu + psk + `},"udp_enabled":true,"icmp_enabled":` + icmp + `}`
	}
	type tc struct {
		name, resp string
		id         string
		args       []string
		want       string
	}
	cases := []tc{
		{"socks5 keeps address username tls", socks, "egr_s", []string{"--password-env", "PW"},
			`{"protocol":"socks5","socks5":{"address":"old:1080","username":"bob","password":"` + secretSOCKS + `",` + keepTLS + `},"udp_enabled":true}`},
		{"socks5 new address only", socks, "egr_s", []string{"--address", "new:1080", "--password-env", "PW"},
			`{"protocol":"socks5","socks5":{"address":"new:1080","username":"bob","password":"` + secretSOCKS + `",` + keepTLS + `},"udp_enabled":true}`},
		{"socks5 tls false drops tls", socks, "egr_s", []string{"--tls=false", "--password-env", "PW"},
			`{"protocol":"socks5","socks5":{"address":"old:1080","username":"bob","password":"` + secretSOCKS + `"},"udp_enabled":true}`},
		{"socks5 server name overrides", socks, "egr_s", []string{"--server-name", "new.example", "--password-env", "PW"},
			`{"protocol":"socks5","socks5":{"address":"old:1080","username":"bob","password":"` + secretSOCKS + `","tls":{"server_name":"new.example","ca_cert":"CAPEM"}},"udp_enabled":true}`},
		{"socks5 udp explicit", socksPlain, "egr_s", []string{"--udp-enabled"},
			`{"protocol":"socks5","socks5":{"address":"old:1080"},"udp_enabled":true}`},
		{"socks5 udp preserved", socksPlain, "egr_s", []string{"--address", "n:1"},
			`{"protocol":"socks5","socks5":{"address":"n:1"},"udp_enabled":false}`},
		{"socks5 udp false explicit", socks, "egr_s", []string{"--udp-enabled=false", "--password-env", "PW"},
			`{"protocol":"socks5","socks5":{"address":"old:1080","username":"bob","password":"` + secretSOCKS + `",` + keepTLS + `},"udp_enabled":false}`},
		{"shadowsocks keeps address and method", ss, "egr_ss", []string{"--password-env", "PW"},
			`{"protocol":"shadowsocks","shadowsocks":{"address":"old.example:443","method":"2022-blake3-aes-128-gcm","password":"` + secretSOCKS + `"},"udp_enabled":true}`},
		{"shadowsocks uri replaces", ss, "egr_ss", []string{"--shadowsocks-uri", ssURI},
			`{"protocol":"shadowsocks","shadowsocks":{"address":"ss.example:8388","method":"` + ssMethod + `","password":"` + secretSSPass + `"},"udp_enabled":true}`},
		{"wireguard keeps peer address mtu icmp", wg, "egr_wg", []string{"--private-key-env", "KEY"},
			wgBody("old.example:51820", "OLDPEER=", `["10.9.0.2"]`, `,"mtu":1300`, "", "true")},
		{"wireguard config overrides", wg, "egr_wg", []string{"--wireguard-config", "@WG@"},
			wgBody("wg.example:51820", "PEERPUB=", `["10.0.0.2","fd00::2"]`, `,"mtu":1300`, `,"preshared_key":"`+secretPSK+`"`, "true")},
		{"wireguard endpoint and icmp", wg, "egr_wg", []string{"--private-key-env", "KEY", "--endpoint", "n.example:1", "--icmp-enabled=false"},
			wgBody("n.example:1", "OLDPEER=", `["10.9.0.2"]`, `,"mtu":1300`, "", "false")},
		{"explicit protocol keeps udp and icmp", wg, "egr_wg", []string{"--protocol", "wireguard", "--private-key-env", "KEY", "--endpoint", "n:1", "--peer-public-key", "NP", "--tunnel-address", "10.1.0.2"},
			wgBody("n:1", "NP", `["10.1.0.2"]`, "", "", "true")},
		{"explicit protocol switch", socks, "egr_s", []string{"--protocol", "shadowsocks", "--shadowsocks-uri", ssURI},
			`{"protocol":"shadowsocks","shadowsocks":{"address":"ss.example:8388","method":"` + ssMethod + `","password":"` + secretSSPass + `"},"udp_enabled":true}`},
	}
	wgPath := writeTempFile(t, "wg.conf", wgConfigText)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := wave3Harness(t, get(c.id, c.resp), put(c.id, c.want))
			h.env["PW"], h.env["KEY"] = secretSOCKS, secretPriv
			args := []string{"egress", "update", c.id, "--no-input", "--json"}
			for _, a := range c.args {
				args = append(args, strings.ReplaceAll(a, "@WG@", wgPath))
			}
			code, stdout, stderr := h.run(args...)
			if code != 0 {
				t.Fatalf("exit %d stdout %q stderr %q", code, stdout, stderr)
			}
			if c.name == "wireguard keeps peer address mtu icmp" {
				requireText(t, stderr, "Kibotos does not return the preshared key. This update removes it unless you pass --preshared-key-env or --wireguard-config.")
			}
			rejectText(t, stdout+stderr, secretSOCKS, secretPriv, secretPSK, secretSSPass)
		})
	}

	t.Run("missing secrets stop after the GET", func(t *testing.T) {
		for _, m := range []struct {
			id, resp, flag, hint string
			args                 []string
		}{
			{"egr_s", socks, "--password", "Kibotos never returns egress secrets. Pass --password-env <VAR> with the SOCKS5 password.", []string{"--address", "n:1"}},
			{"egr_ss", ss, "--password", "Kibotos never returns egress secrets. Pass --password-env <VAR> or --shadowsocks-uri-env <VAR>.", []string{"--address", "n:1"}},
			{"egr_wg", wg, "--private-key", "Kibotos never returns WireGuard keys. Pass --wireguard-config <file> or --private-key-env <VAR>.", []string{"--mtu", "1400"}},
		} {
			h := wave3Harness(t, get(m.id, m.resp))
			code, stdout, stderr := h.run(append([]string{"egress", "update", m.id, "--no-input", "--json"}, m.args...)...)
			if code != ExitUsage || stdout != "" {
				t.Fatalf("%s: exit %d stdout %q stderr %q", m.id, code, stdout, stderr)
			}
			d := envelope(t, stderr)
			if d.Hint != m.hint || !strings.Contains(stderr, `"missing_flags"`) || !strings.Contains(stderr, m.flag) {
				t.Errorf("%s: %s", m.id, stderr)
			}
		}
	})

	t.Run("interactive password prompts", func(t *testing.T) {
		h := wave3Harness(t, get("egr_s", socks), put("egr_s", `{"protocol":"socks5","socks5":{"address":"old:1080","username":"bob","password":"`+secretSOCKS+`",`+keepTLS+`},"udp_enabled":true}`))
		stdout, stderr := guidedResult(t, h, secretSOCKS+"\n", ExitOK, "egress", "update", "egr_s", "--udp-enabled")
		requireText(t, stderr, "SOCKS5 password for bob (input hidden):")
		rejectText(t, stdout+stderr, secretSOCKS)
		h = wave3Harness(t, get("egr_ss", ss), put("egr_ss", `{"protocol":"shadowsocks","shadowsocks":{"address":"old.example:443","method":"2022-blake3-aes-128-gcm","password":"`+secretSSPass+`"},"udp_enabled":true}`))
		stdout, stderr = guidedResult(t, h, secretSSPass+"\n", ExitOK, "egress", "update", "egr_ss", "--udp-enabled")
		requireText(t, stderr, "Shadowsocks password (input hidden):")
		rejectText(t, stdout+stderr, secretSSPass)
	})

	t.Run("config without Address keeps tunnel addresses", func(t *testing.T) {
		noAddr := writeTempFile(t, "noaddr.conf", "[Interface]\nPrivateKey = "+secretPriv+"\n[Peer]\nPublicKey = PEERPUB=\nEndpoint = wg.example:51820\n")
		h := wave3Harness(t, get("egr_wg", wg), put("egr_wg", wgBody("wg.example:51820", "PEERPUB=", `["10.9.0.2"]`, `,"mtu":1300`, "", "true")))
		expectSuccess(t, h, "egress", "update", "egr_wg", "--no-input", "--json", "--wireguard-config", noAddr)
	})

	t.Run("interactive WireGuard private key", func(t *testing.T) {
		key := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32)))
		want := strings.Replace(wgBody("old.example:51820", "OLDPEER=", `["10.9.0.2"]`, `,"mtu":1300`, "", "true"), secretPriv, key, 1)
		h := wave3Harness(t, get("egr_wg", wg), put("egr_wg", want))
		stdout, stderr := guidedResult(t, h, "not-a-key\n"+key+"\n", ExitOK, "egress", "update", "egr_wg", "--mtu", "1300")
		requireText(t, stderr, "WireGuard private key for egr_wg (input hidden):", "enter a base64 WireGuard private key (32 bytes)")
		rejectText(t, stdout+stderr, key, "not-a-key"+"\n"+key)
		rejectText(t, strings.ReplaceAll(stderr, "enter a base64 WireGuard private key (32 bytes)", ""), "not-a-key")
	})

	t.Run("explicit protocol validates before auth", func(t *testing.T) {
		for _, args := range [][]string{
			{"--protocol", "wireguard"},
			{"--protocol", "shadowsocks", "--address", "h:1", "--method", ssMethod},
			{"--protocol", "socks5"},
			{"--protocol", "socks5", "--address", "h:1", "--username", "bob"},
		} {
			h := wave3Harness(t)
			code, _, stderr := h.run(append([]string{"egress", "update", "egr_s", "--no-input", "--json"}, args...)...)
			if code != ExitUsage {
				t.Errorf("%v: exit %d, stderr %q", args, code, stderr)
			}
		}
	})

	t.Run("foreign flags and protocol mismatch", func(t *testing.T) {
		h := wave3Harness(t, get("egr_s", socks))
		code, _, stderr := h.run("egress", "update", "egr_s", "--no-input", "--json", "--method", ssMethod)
		if code != ExitUsage || !strings.Contains(stderr, "--method") {
			t.Fatalf("exit %d stderr %q", code, stderr)
		}
	})

	t.Run("tls false with server name is a usage error before auth", func(t *testing.T) {
		h := wave3Harness(t)
		code, _, stderr := h.run("egress", "update", "egr_s", "--no-input", "--json", "--tls=false", "--server-name", "x")
		if code != ExitUsage {
			t.Fatalf("exit %d stderr %q", code, stderr)
		}
	})
}

func TestInferEgressProtocol(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, ""},
		{[]string{"--endpoint", "h:1"}, "wireguard"},
		{[]string{"--wireguard-config", "x"}, "wireguard"},
		{[]string{"--mtu", "1400"}, "wireguard"},
		{[]string{"--shadowsocks-uri-env", "X"}, "shadowsocks"},
		{[]string{"--method", ssMethod, "--address", "h:1"}, "shadowsocks"},
		{[]string{"--address", "h:1"}, "socks5"},
		{[]string{"--username", "u"}, "socks5"},
		{[]string{"--tls"}, "socks5"},
		{[]string{"--password-env", "X"}, ""},
		{[]string{"--protocol", "wireguard"}, "wireguard"},
	} {
		var f egressFlags
		cmd := &cobra.Command{Use: "x"}
		f.add(cmd, true)
		if err := cmd.ParseFlags(tc.args); err != nil {
			t.Fatal(err)
		}
		got, ok := inferEgressProtocol(cmd, f)
		if string(got) != tc.want || ok != (tc.want != "") {
			t.Errorf("%v: got %q %v", tc.args, got, ok)
		}
	}
}
