/**
 * Sends what the other tests leave out. The conformance server notes every query parameter and
 * every property of a body, and `pnpm test:conformance` fails when a method cannot send one that
 * the contract has.
 *
 * It is enough that a request follows the contract, so nothing here exists and most calls fail.
 */
import { KibotosAPIError, type CreateBuildRequest, type ReplaceEgressRequest } from '@kibotos/sdk';
import { it } from 'vitest';
import { controlUrl, kibotos, labels } from './deployment';

it.skipIf(!controlUrl)('sends every parameter', async () => {
  const { builds, egresses, exposures, packs, registry, resolvers, templates, volumes, workspaces, zones } = kibotos;
  const ws = workspaces.ref('wks_none');
  const page = { limit: 1, page_token: 'none' };
  const mine = { ...page, zone: 'x', labels };
  const resources = { vcpus: 1, memory_mib: 1024, disk_mib: 20480 };
  const timeout = { seconds: 60, action: 'delete' } as const;
  const selectors = [{ id: 'x', tag: 'stable' }, { id: 'y', revision: 'r1' }];
  const volume = { id: 'vol_none', mount_path: '/data', delete_with_workspace: true };
  const network = {
    mode: 'deny_all' as const,
    allow: ['9.9.9.9/32'],
    deny: ['8.8.8.8/32'],
    drain_seconds: 1,
    egresses: [{ egress_id: 'egr_none', destinations: ['0.0.0.0/0'] }],
    resolvers: [{ resolver_id: 'rsv_none', path: { type: 'egress' as const, egress_id: 'egr_none' } }],
  };
  const metadata = { name: 'x', labels: { a: null } };
  const image = { display_name: 'x', description: 'x', repository: 'x', digest: `sha256:${'ab'.repeat(32)}`, tags: ['a'] };
  const account = { user: 'app', shell: '/bin/sh' };
  const build: Omit<CreateBuildRequest, 'source'> = {
    kind: 'template', display_name: 'x', description: 'x', revision_of: 'tpl_none', tags: ['a'], zone: 'x', add_user: true,
  };
  const key = `${'k'.repeat(43)}=`;
  const upstreams: ReplaceEgressRequest[] = [
    { protocol: 'socks5', socks5: { address: 'proxy.example.com:1080', username: 'x', password: 'x', tls: { server_name: 'proxy.example.com', ca_cert: 'x' } } },
    { protocol: 'shadowsocks', shadowsocks: { address: 'proxy.example.com:8388', method: '2022-blake3-aes-128-gcm', password: 'x' } },
    { protocol: 'wireguard', wireguard: { endpoint: 'vpn.example.com:51820', addresses: ['10.0.0.2'], mtu: 1420, peer_public_key: key, preshared_key: key, private_key: key } },
  ];
  const address = { address: '9.9.9.9:53' };
  const servers = [
    { protocol: 'udp', udp: address },
    { protocol: 'tcp', tcp: address },
    { protocol: 'tls', tls: address },
    { protocol: 'https', https: { url: 'https://dns.example.com/dns-query' } },
  ] as const;

  const calls: Promise<unknown>[] = [
    workspaces.list({ ...mine, status: 'failed', guest_condition: 'responding' }),
    volumes.list({ ...mine, attached: false }),
    egresses.list(mine),
    resolvers.list(mine),
    templates.list({ ...page, owner: 'platform', zone: 'x' }),
    templates.listRevisions('tpl_none', page),
    packs.list({ ...page, zone: 'x' }),
    builds.list({ ...page, kind: 'pack', status: 'failed', zone: 'x' }),
    exposures.list(ws.id, { ...page, include_revoked: true }),
    zones.list(page),

    ...selectors.map(({ id, ...version }) =>
      workspaces.create({
        name: 'x', template: { id, ...version }, zone: 'x', labels, resources, timeout, packs: selectors, directories: ['/srv'], volume, volumes: [volume], network,
      }),
    ),
    ws.update({ ...metadata, resources }),
    ws.start({ timeout }),
    ws.stop({ force: true }),
    ws.setTimeout(timeout),
    ws.setPacks(selectors),
    ws.setVolumes([volume]),
    ws.setNetwork({ ...network, expected_revision: 1 }),
    ws.metrics({ start: new Date(Date.now() - 60_000), end: new Date() }),
    ws.expose(80, { ttlSeconds: 60 }),

    volumes.create({ name: 'x', size_gib: 1, zone: 'x', labels }),
    volumes.update('vol_none', metadata),
    templates.create({ ...image, ...account, zone: 'x' }),
    templates.createRevision('tpl_none', { ...image, ...account }),
    packs.create({ ...image, zone: 'x' }),
    packs.createRevision('pck_none', image),
    ...[{ expect_absent: true }, { expected_revision: 'r1' }].flatMap((expected) => [
      templates.setTag('tpl_none', 'a', { revision: 'r2', ...expected }),
      packs.setTag('pck_none', 'a', { revision: 'r2', ...expected }),
    ]),
    registry.createCredential({ repository: 'x', lifetime_seconds: 60, zone: 'x' }),

    builds.create({
      ...build, ...account, builder_resources: resources,
      source: { type: 'archive', containerfile: 'Containerfile', target: 'x', build_args: { A: 'b' }, no_cache: true },
    }),
    builds.create({ ...build, source: { type: 'image', image: 'x' } }),
    builds.start('bld_none', { secrets: { token: 'hunter22' }, registry_logins: [{ registry: 'ghcr.io', username: 'octocat', password: 'hunter22' }] }),
    builds.logs('bld_none', { offset: 1, timeoutSeconds: 1 }),

    ...upstreams.flatMap((upstream) => [
      egresses.create({ name: 'x', zone: 'x', labels, udp_enabled: true, icmp_enabled: true, ...upstream }),
      egresses.replace('egr_none', { udp_enabled: true, icmp_enabled: true, drain_seconds: 1, ...upstream }),
    ]),
    egresses.update('egr_none', metadata),
    ...servers.flatMap((server) => [
      resolvers.create({ name: 'x', zone: 'x', labels, ...server }),
      resolvers.replace('rsv_none', server),
    ]),
    resolvers.update('rsv_none', metadata),
  ];
  for (const call of await Promise.allSettled(calls)) {
    if (call.status === 'rejected' && !(call.reason instanceof KibotosAPIError)) throw call.reason;
  }
});
