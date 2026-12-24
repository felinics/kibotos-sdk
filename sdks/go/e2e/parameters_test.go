//go:build e2e

package e2e

import (
	"strings"
	"testing"
	"time"

	kibotos "github.com/felinics/kibotos-sdk/sdks/go"
)

// TestEveryParameter sends what the other tests leave out. The conformance
// server notes every query parameter and every property of a body, and
// conformance.sh fails when a method cannot send one that the contract has.
//
// It is enough that a request follows the contract, so nothing here exists and
// most calls fail.
func TestEveryParameter(t *testing.T) {
	control(t, "GET", "/report", nil, nil) // skips the test without a conformance server
	t.Parallel()
	ctx := t.Context()
	sent := func(err error) {
		t.Helper()
		if kibotos.HasCode(err, "invalid_request") && strings.Contains(err.Error(), "does not follow the contract") {
			t.Error(err)
		}
	}
	const token = "none"
	name, noLabels := kibotos.Some("x"), map[string]*string{"a": nil}
	ws := client.Workspaces.Ref("wks_none")

	// Lists.
	_, err := client.Workspaces.List(ctx, kibotos.ListWorkspacesRequest{Status: kibotos.WorkspaceStatusFailed, GuestCondition: kibotos.GuestConditionResponding, Zone: "x", Labels: labels, Limit: 1, PageToken: token})
	sent(err)
	_, err = client.Volumes.List(ctx, kibotos.ListVolumesRequest{Zone: "x", Attached: kibotos.Ptr(false), Labels: labels, Limit: 1, PageToken: token})
	sent(err)
	_, err = client.Templates.List(ctx, kibotos.ListTemplatesRequest{Owner: kibotos.CatalogOwnerPlatform, Zone: "x", Limit: 1, PageToken: token})
	sent(err)
	_, err = client.Templates.ListRevisions(ctx, "x", kibotos.ListTemplateRevisionsRequest{Limit: 1, PageToken: token})
	sent(err)
	_, err = client.Packs.List(ctx, kibotos.ListPacksRequest{Zone: "x", Limit: 1, PageToken: token})
	sent(err)
	_, err = client.Builds.List(ctx, kibotos.ListBuildsRequest{Kind: kibotos.BuildKindPack, Status: kibotos.BuildStatusFailed, Zone: "x", Limit: 1, PageToken: token})
	sent(err)
	_, err = client.Egresses.List(ctx, kibotos.ListEgressesRequest{Zone: "x", Labels: labels, Limit: 1, PageToken: token})
	sent(err)
	_, err = client.Resolvers.List(ctx, kibotos.ListResolversRequest{Zone: "x", Labels: labels, Limit: 1, PageToken: token})
	sent(err)
	_, err = client.Exposures.List(ctx, ws.ID, kibotos.ListExposuresRequest{IncludeRevoked: true, Limit: 1, PageToken: token})
	sent(err)
	_, err = client.Zones.List(ctx, kibotos.ListZonesRequest{Limit: 1, PageToken: token})
	sent(err)

	// Workspaces.
	resources := kibotos.Resources{Vcpus: 1, MemoryMib: 1024, DiskMib: 20480}
	volumes := []kibotos.VolumeMount{{ID: "vol_none", MountPath: "/data", DeleteWithWorkspace: true}}
	packs := []kibotos.PackRef{{ID: "x", Tag: "stable"}, {ID: "y", Revision: "r1"}}
	egresses := []kibotos.NetworkEgressRule{{EgressID: "egr_none", Destinations: []string{"0.0.0.0/0"}}}
	resolvers := []kibotos.NetworkResolverRule{{ResolverID: "rsv_none", Path: kibotos.NetworkResolverPath{Type: kibotos.ResolverPathTypeEgress, EgressID: "egr_none"}}}
	timeout := kibotos.Timeout{Seconds: 60, Action: kibotos.TimeoutActionDelete}
	for _, template := range []kibotos.TemplateRef{{ID: "none", Tag: "stable"}, {ID: "none", Revision: "r1"}} {
		_, err = client.Workspaces.Create(ctx, kibotos.CreateWorkspaceRequest{
			Name: "x", Template: template, Zone: "x", Labels: labels, Resources: resources, Timeout: timeout, Packs: packs, Directories: []string{"/srv"},
			Volume: volumes[0], Volumes: volumes, Network: kibotos.NetworkPolicy{
				Mode: kibotos.NetworkModeDenyAll, Allow: []string{"9.9.9.9/32"}, Deny: []string{"8.8.8.8/32"}, DrainSeconds: 1, Egresses: egresses, Resolvers: resolvers,
			},
		})
		sent(err)
	}
	sent(ws.Update(ctx, kibotos.UpdateWorkspaceRequest{Name: name, Labels: noLabels, Resources: resources}))
	sent(ws.Start(ctx, kibotos.WithStartTimeout(timeout)))
	sent(ws.Stop(ctx, kibotos.WithForce()))
	sent(ws.SetTimeout(ctx, timeout))
	sent(ws.SetPacks(ctx, packs))
	sent(ws.SetVolumes(ctx, volumes))
	sent(ws.SetNetwork(ctx, kibotos.SetNetworkRequest{
		Mode: kibotos.NetworkModeDenyAll, Allow: []string{"9.9.9.9/32"}, Deny: []string{"8.8.8.8/32"}, DrainSeconds: 1, ExpectedRevision: 1, Egresses: egresses, Resolvers: resolvers,
	}))
	_, err = ws.Metrics(ctx, kibotos.MetricsRequest{Start: time.Now().Add(-time.Minute), End: time.Now()})
	sent(err)
	_, err = ws.Expose(ctx, 80, time.Minute)
	sent(err)

	// Volumes, templates and Packs.
	_, err = client.Volumes.Create(ctx, kibotos.CreateVolumeRequest{Name: "x", SizeGib: 1, Zone: "x", Labels: labels})
	sent(err)
	_, err = client.Volumes.Update(ctx, "vol_none", kibotos.UpdateVolumeRequest{Name: name, Labels: noLabels})
	sent(err)
	digest := "sha256:" + strings.Repeat("ab", 32)
	_, err = client.Templates.Create(ctx, kibotos.CreateTemplateRequest{DisplayName: "x", Description: "x", Repository: "x", Digest: digest, Tags: []string{"a"}, User: "app", Shell: "/bin/sh", Zone: "x"})
	sent(err)
	_, err = client.Templates.CreateRevision(ctx, "tpl_none", kibotos.CreateTemplateRevisionRequest{DisplayName: "x", Description: "x", Repository: "x", Digest: digest, Tags: []string{"a"}, User: "app", Shell: "/bin/sh"})
	sent(err)
	_, err = client.Packs.Create(ctx, kibotos.CreatePackRequest{DisplayName: "x", Description: "x", Repository: "x", Digest: digest, Tags: []string{"a"}, Zone: "x"})
	sent(err)
	_, err = client.Packs.CreateRevision(ctx, "pck_none", kibotos.CreatePackRevisionRequest{DisplayName: "x", Description: "x", Repository: "x", Digest: digest, Tags: []string{"a"}})
	sent(err)
	_, err = client.Templates.SetTag(ctx, "tpl_none", "a", kibotos.SetTemplateTagRequest{Revision: "r2", ExpectedRevision: "r1"})
	sent(err)
	_, err = client.Templates.SetTag(ctx, "tpl_none", "a", kibotos.SetTemplateTagRequest{Revision: "r2", ExpectAbsent: true})
	sent(err)
	_, err = client.Packs.SetTag(ctx, "pck_none", "a", kibotos.SetPackTagRequest{Revision: "r2", ExpectedRevision: "r1"})
	sent(err)
	_, err = client.Packs.SetTag(ctx, "pck_none", "a", kibotos.SetPackTagRequest{Revision: "r2", ExpectAbsent: true})
	sent(err)
	_, err = client.Registry.CreateCredential(ctx, kibotos.CreateRegistryCredentialRequest{Repository: "x", LifetimeSeconds: 60, Zone: "x"})
	sent(err)

	// Builds.
	archive := kibotos.CreateBuildSource{Type: kibotos.BuildSourceTypeArchive, Containerfile: "Containerfile", Target: "x", BuildArgs: map[string]string{"A": "b"}, NoCache: true}
	for _, source := range []kibotos.CreateBuildSource{archive, {Type: kibotos.BuildSourceTypeImage, Image: "x"}} {
		_, err = client.Builds.Create(ctx, kibotos.CreateBuildRequest{
			Kind: kibotos.BuildKindTemplate, Source: source, DisplayName: "x", Description: "x", RevisionOf: "tpl_none", Tags: []string{"a"}, Zone: "x",
			User: "app", AddUser: true, Shell: "/bin/sh", BuilderResources: resources,
		})
		sent(err)
	}
	_, err = client.Builds.Start(ctx, "bld_none", kibotos.StartBuildRequest{
		Secrets: map[string]string{"token": "hunter22"}, RegistryLogins: []kibotos.RegistryLogin{{Registry: "ghcr.io", Username: "octocat", Password: "hunter22"}},
	})
	sent(err)
	_, err = client.Builds.Logs(ctx, "bld_none", kibotos.BuildLogsRequest{Offset: 1, Wait: time.Second})
	sent(err)

	// Egresses and resolvers: each protocol has its own part of the request.
	socks5 := kibotos.EgressSocks5Input{Address: "proxy.example.com:1080", Username: "x", Password: "x", TLS: &kibotos.EgressTLSInput{ServerName: "proxy.example.com", CACert: "x"}}
	shadowsocks := kibotos.EgressShadowsocksInput{Address: "proxy.example.com:8388", Method: kibotos.ShadowsocksMethodAES128GCM, Password: "x"}
	key := strings.Repeat("k", 43) + "="
	wireguard := kibotos.EgressWireGuardInput{Endpoint: "vpn.example.com:51820", Addresses: []string{"10.0.0.2"}, MTU: 1420, PeerPublicKey: key, PresharedKey: key, PrivateKey: key}
	for _, req := range []kibotos.CreateEgressRequest{
		{Protocol: kibotos.EgressProtocolSocks5, Socks5: socks5}, {Protocol: kibotos.EgressProtocolShadowsocks, Shadowsocks: shadowsocks}, {Protocol: kibotos.EgressProtocolWireGuard, Wireguard: wireguard},
	} {
		req.Name, req.Zone, req.Labels, req.UDPEnabled, req.ICMPEnabled = "x", "x", labels, true, true
		_, err = client.Egresses.Create(ctx, req)
		sent(err)
		_, err = client.Egresses.Replace(ctx, "egr_none", kibotos.ReplaceEgressRequest{
			Protocol: req.Protocol, Socks5: req.Socks5, Shadowsocks: req.Shadowsocks, Wireguard: req.Wireguard, UDPEnabled: true, ICMPEnabled: true, DrainSeconds: 1,
		})
		sent(err)
	}
	_, err = client.Egresses.Update(ctx, "egr_none", kibotos.UpdateEgressRequest{Name: name, Labels: noLabels})
	sent(err)
	address := kibotos.ResolverAddress{Address: "9.9.9.9:53"}
	for _, req := range []kibotos.CreateResolverRequest{
		{Protocol: kibotos.ResolverProtocolUDP, UDP: address}, {Protocol: kibotos.ResolverProtocolTCP, TCP: address}, {Protocol: kibotos.ResolverProtocolTLS, TLS: address},
		{Protocol: kibotos.ResolverProtocolHTTPS, HTTPS: kibotos.ResolverHTTPS{URL: "https://dns.example.com/dns-query"}},
	} {
		req.Name, req.Zone, req.Labels = "x", "x", labels
		_, err = client.Resolvers.Create(ctx, req)
		sent(err)
		_, err = client.Resolvers.Replace(ctx, "rsv_none", kibotos.ReplaceResolverRequest{Protocol: req.Protocol, UDP: req.UDP, TCP: req.TCP, TLS: req.TLS, HTTPS: req.HTTPS})
		sent(err)
	}
	_, err = client.Resolvers.Update(ctx, "rsv_none", kibotos.UpdateResolverRequest{Name: name, Labels: noLabels})
	sent(err)
}
