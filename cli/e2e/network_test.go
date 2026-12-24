//go:build e2e

package e2e

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func throughEcho(address string, data []byte) error {
	conn, err := net.DialTimeout("tcp", address, 10*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(time.Minute)); err != nil {
		return err
	}
	go func() {
		_, _ = conn.Write(data)
		_ = conn.(*net.TCPConn).CloseWrite()
	}()
	back, err := io.ReadAll(conn)
	if err != nil {
		return err
	}
	if !bytes.Equal(back, data) {
		return fmt.Errorf("%d of %d bytes came back", len(back), len(data))
	}
	return nil
}

func TestEgressesAndResolvers(t *testing.T) {
	t.Parallel()
	name := run + "-net"
	secret := []string{"E2E_PASSWORD=" + randomHex(8)}
	created := call{env: secret, args: []string{"egress", "create", "--name", name, "--label", label, "--address", "proxy-1.example.com:1080",
		"--username", "user", "--password-env", "E2E_PASSWORD", "--json"}}.ok(t)
	check(t, !strings.Contains(created, strings.TrimPrefix(secret[0], "E2E_PASSWORD=")), "the output has the password")
	egress := fmt.Sprint(parse(t, nil, created)["id"])
	cleanup(t, "egress", "delete", egress)
	check(t, contains(t, egress, "egress", "list", "--label", label), "%s is not in the list", egress)
	got := asJSON(t, "egress", "get", name)
	check(t, got["id"] == egress && got["protocol"] == "socks5" && got.at("socks5", "address") == "proxy-1.example.com:1080", "got %v", got)
	updated := asJSON(t, "egress", "update", egress, "--name", name+"-2")
	check(t, updated["name"] == name+"-2", "updated %v", updated)
	fails(t, 2, "invalid_usage", "egress", "update", egress, "--address", "proxy-2.example.com:1080") // the platform never returns the password
	updated = parse(t, nil, call{env: secret, args: []string{"egress", "update", egress, "--address", "proxy-2.example.com:1080", "--username", "user",
		"--password-env", "E2E_PASSWORD", "--json"}}.ok(t))
	check(t, updated.at("socks5", "address") == "proxy-2.example.com:1080", "updated %v", updated)

	resolver := id(t, "resolver", "create", "--name", name, "--label", label, "--upstream", "1.1.1.1")
	cleanup(t, "resolver", "delete", resolver)
	check(t, contains(t, resolver, "resolver", "list", "--label", label), "%s is not in the list", resolver)
	got = asJSON(t, "resolver", "get", name)
	check(t, got["id"] == resolver && got["protocol"] == "udp", "got %v", got)
	updated = asJSON(t, "resolver", "update", resolver, "--upstream", "https://dns.example.com/dns-query")
	check(t, updated["protocol"] == "https", "updated %v", updated)

	ws := newWorkspace(t)
	network := func(args ...string) object {
		t.Helper()
		out := asJSON(t, append([]string{"workspace", "network"}, args...)...)
		// The network, alone or in the workspace.
		if inner, ok := out["network"].(map[string]any); ok {
			return inner
		}
		return out
	}
	policy := network(ws, "--mode", "deny_all")
	check(t, policy["mode"] == "deny_all", "policy %v", policy)
	policy = network(ws, "--mode", "public_internet", "--allow", "203.0.113.0/24")
	check(t, fmt.Sprint(policy["allow"]) == "[203.0.113.0/24]", "policy %v", policy)
	policy = network("allow", ws, "198.51.100.7")
	check(t, strings.Contains(fmt.Sprint(policy["allow"]), "198.51.100.7"), "policy %v", policy)
	policy = network("allow", ws, "198.51.100.7", "203.0.113.0/24", "--remove")
	check(t, fmt.Sprint(policy["allow"]) == "[]", "policy %v", policy)
	policy = network("deny", ws, "198.51.100.0/24")
	check(t, fmt.Sprint(policy["deny"]) == "[198.51.100.0/24]", "policy %v", policy)
	policy = network("use-egress", ws, egress, "10.0.0.0/8")
	check(t, strings.Contains(fmt.Sprint(policy["egresses"]), egress), "policy %v", policy)
	policy = network("use-resolver", ws, resolver)
	check(t, strings.Contains(fmt.Sprint(policy["resolvers"]), resolver), "policy %v", policy)
	failure := fails(t, 1, "resource_in_use", "egress", "delete", egress, "--yes")
	check(t, failure["hint"] != "", "failure %v", failure)
	network("use-resolver", ws, "--clear")
	policy = network("use-egress", ws, "--clear")
	check(t, fmt.Sprint(policy["egresses"], policy["resolvers"]) == "[] []", "policy %v", policy)
	check(t, strings.Contains(kibo(t, "workspace", "get", ws), "public_internet"), "the details do not show the mode")

	kibo(t, "resolver", "delete", resolver, "--yes")
	fails(t, 1, "resolver_not_found", "resolver", "get", resolver)
	eventually(t, "the deletion of the egress", func() bool {
		return call{args: []string{"egress", "delete", egress, "--yes"}}.try(t).code == 0
	})
	fails(t, 1, "egress_not_found", "egress", "get", egress)
}

func TestExposures(t *testing.T) {
	t.Parallel()
	ws := newWorkspace(t)
	created := asJSON(t, "exposure", "create", ws, "8080", "--ttl", "10m")
	exposure := fmt.Sprint(created["id"])
	check(t, created["port"] == 8080.0 && strings.HasPrefix(fmt.Sprint(created["url"]), "https://"), "created %v", created)
	check(t, contains(t, exposure, "exposure", "list", ws), "%s is not in the list", exposure)
	got := asJSON(t, "exposure", "get", ws, exposure)
	check(t, got["url"] == created["url"], "got %v", got)

	// open uses the same exposure again, and opens the browser on a terminal.
	opened := kibo(t, "open", ws, "8080", "--no-open")
	check(t, strings.TrimSpace(opened) == created["url"], "open printed %q", opened)
	browser := filepath.Join(home, randomHex(4))
	term := call{args: []string{"open", ws, "8080"}, env: []string{"KIBO_E2E_BROWSER=" + browser}}.onTerminal(t)
	term.exits(0)
	eventually(t, "the start of the browser", func() bool {
		data, err := os.ReadFile(browser)
		return err == nil && strings.TrimSpace(string(data)) == created["url"]
	})

	revoked := asJSON(t, "exposure", "revoke", ws, "8080", "--yes")
	check(t, len(revoked) > 0, "revoked %v", revoked)
	check(t, !contains(t, exposure, "exposure", "list", ws), "%s is still in the list", exposure)
}
