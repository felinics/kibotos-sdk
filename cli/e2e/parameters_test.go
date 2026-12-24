//go:build e2e

package e2e

import (
	"strings"
	"testing"
)

// TestEveryParameter sends what the other tests leave out. The conformance
// server notes every query parameter and every property of a body, and
// conformance.sh fails when no flag of kibo leads to one that the contract has.
//
// It is enough that a request follows the contract, so most of what the
// commands name does not exist and most of them fail. None may be refused for
// its flags.
func TestEveryParameter(t *testing.T) {
	if controlURL == "" {
		t.Skip("SKIP: needs the conformance server, set KIBOTOS_CONTROL_URL")
	}
	t.Parallel()
	dir := t.TempDir()
	write(t, dir+"/Containerfile", "FROM scratch\n")
	write(t, dir+"/ca.pem", "x")
	write(t, dir+"/large", strings.Repeat("x", 20<<20)) // is sent in parts
	key := strings.Repeat("k", 43) + "="
	digest := "x@sha256:" + strings.Repeat("ab", 32)
	const (
		page     = " --limit 1 --page-token none"
		register = " --display-name x --description x --tag a"
		builder  = " --builder-vcpus 1 --builder-memory 1Gi --builder-disk 9Gi"
		account  = " --user app --shell /bin/sh"
		socks5   = " --protocol socks5 --address proxy.example.com:1080 --username x --password-env E2E_PASSWORD --tls --server-name x.example.com --ca-cert $DIR/ca.pem"
		shadow   = " --protocol shadowsocks --address proxy.example.com:8388 --method 2022-blake3-aes-128-gcm --password-env E2E_PASSWORD"
		wire     = " --protocol wireguard --endpoint vpn.example.com:51820 --tunnel-address 10.0.0.2 --mtu 1420 --peer-public-key $KEY --preshared-key-env E2E_KEY --private-key-env E2E_KEY"
	)
	lines := []string{
		"ws list --status failed --guest-condition responding --zone x --label a=b" + page,
		"volume list --attached false --zone x --label a=b" + page,
		"template list --owner platform --zone x" + page,
		"template revision list tpl_none" + page,
		"pack list --zone x" + page,
		"build list --kind pack --status failed --zone x" + page,
		"egress list --zone x --label a=b" + page,
		"resolver list --zone x --label a=b" + page,
		"exposure list $WS --include-revoked" + page,
		"zone list" + page,

		"ws create -t none --template-tag stable --zone x --name x --label a=b --vcpus 1 --memory 1Gi --disk 20Gi --network deny_all" +
			" --pack x:stable --pack y@r1 --volume vol_none --mount /data --delete-with-workspace --timeout 1m --timeout-action delete",
		"ws create -t none@r1 --zone x",
		"files put $WS $DIR/large x --create-only --mode 0600 --user root",
		"files get $WS x $DIR/x --user root",
		"ws start $WS --timeout 1m --timeout-action delete",
		"ws metrics $WS --start 2026-01-01T00:00:00Z --end 2026-01-01T00:01:00Z",
		"ws network $WS --mode public_internet --allow 9.9.9.9 --deny 8.8.8.8 --drain-seconds 1 --egress egr_none=0.0.0.0/0 --resolver rsv_none=egr_none",
		"ws stop $WS --force",
		"ws resize $WS --vcpus 4 --memory 8Gi --disk 40Gi",
		"ws packs set $WS x:stable y@r1",
		"ws volume attach $WS $VOLUME --mount /data --delete-with-workspace",

		"volume create --name x --size 1 --zone x --label a=b",
		"template register --image $IMAGE --zone x" + register + account,
		"template revision register tpl_none --image $IMAGE" + register + account,
		"pack register --image $IMAGE --zone x" + register,
		"pack revision register pck_none --image $IMAGE" + register,
		"registry credential x --lifetime 1m --zone x",
		"template build $DIR --zone x --target x --no-cache --build-arg A=b --add-user" + register + account + builder,
		"template revision build tpl_none $DIR" + register + account + builder,
		"template build --image x --display-name x --no-wait --registry-login registry=ghcr.io,username=x,env=E2E_PASSWORD",

		"egress create --name x --zone x --label a=b --udp-enabled" + socks5,
		"egress create --udp-enabled" + shadow,
		"egress create --icmp-enabled" + wire,
		"egress update $EGRESS --name x --label a=b",
		"egress update $EGRESS --drain-seconds 1 --udp-enabled" + socks5,
		"egress update $EGRESS" + shadow,
		"egress update $EGRESS --icmp-enabled" + wire,
		"resolver create --name x --zone x --label a=b --protocol tls --upstream 9.9.9.9",
		"resolver update $RESOLVER --name x --label a=b",
	}
	for _, protocol := range []string{"udp", "tcp", "tls"} {
		lines = append(lines, "resolver create --protocol "+protocol+" --upstream 9.9.9.9", "resolver update $RESOLVER --protocol "+protocol+" --upstream 9.9.9.9")
	}
	for _, command := range []string{"create", "update $RESOLVER"} {
		lines = append(lines, "resolver "+command+" --protocol https --upstream https://dns.example.com/dns-query")
	}

	ws := newWorkspace(t)
	egress := id(t, "egress", "create", "--address", "proxy.example.com:1080")
	resolver := id(t, "resolver", "create", "--upstream", "9.9.9.9")
	volume := id(t, "volume", "create", "--name", run, "--size", "1", "--label", label)
	names := strings.NewReplacer("$VOLUME", volume, "$DIR", dir, "$KEY", key, "$IMAGE", digest, "$WS", ws, "$EGRESS", egress, "$RESOLVER", resolver)
	for _, line := range lines {
		args := append(strings.Fields(names.Replace(line)), "--no-input", "--yes", "--json")
		r := call{args: args, env: []string{"E2E_PASSWORD=hunter22", "E2E_KEY=" + key}}.try(t)
		check(t, r.code != 2, "%s: %s", line, r.stderr)
		check(t, !strings.Contains(r.stdout+r.stderr, "hunter22"), "%s prints a secret", line)
	}
}
