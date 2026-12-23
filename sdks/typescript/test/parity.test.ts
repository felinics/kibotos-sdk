import { describe, expect, it, vi } from 'vitest';
import {
  CapabilityUnavailableError, ConflictError, Kibotos, KibotosAPIError, StorageFullError,
  type CreateEgressRequest, type CreateWorkspaceRequest, type GuestObservation,
} from '../src';
import {
  createMockFetch, errorResponse, jsonResponse, sampleTemplate, sampleTemplateRevision, sampleWorkspace,
} from './helpers';

describe('error retry policy', () => {
  it.each([
    [507, 'storage_full', true, StorageFullError],
    [501, 'capability_unavailable', true, CapabilityUnavailableError],
    [503, 'storage_full', true, StorageFullError],
    [503, 'capability_unavailable', true, CapabilityUnavailableError],
    [409, 'template_unavailable', true, ConflictError],
    [409, 'pack_unavailable', true, ConflictError],
    [409, 'resource_exhausted', true, ConflictError],
    [503, 'unavailable', false, KibotosAPIError],
    [429, 'rate_limited', false, KibotosAPIError],
  ] as const)('returns %i %s on the first attempt', async (status, code, retryable, type) => {
    const { fetch, requests } = createMockFetch(() => errorResponse(status, code, 'failed', { retryable }));
    const client = new Kibotos({ apiKey: 'test', fetch, maxRetries: 1 });
    const result = client.workspaces.get('ws');
    await expect(result).rejects.toBeInstanceOf(type);
    await expect(result).rejects.toMatchObject({ retryable: false, status, code });
    expect(requests).toHaveLength(1);
  });

  it.each([
    [507, StorageFullError],
    [501, CapabilityUnavailableError],
  ] as const)('preserves HTTP %i when reading the body fails', async (status, type) => {
    const { fetch, requests } = createMockFetch(() => {
      const response = new Response(null, { status, headers: { 'Request-Id': 'req-truncated' } });
      vi.spyOn(response, 'text').mockRejectedValue(new Error('truncated body'));
      return response;
    });
    const client = new Kibotos({ apiKey: 'test', fetch, maxRetries: 1 });
    const result = client.workspaces.get('ws');
    await expect(result).rejects.toBeInstanceOf(type);
    await expect(result).rejects.toMatchObject({ status, retryable: false, requestId: 'req-truncated' });
    expect(requests).toHaveLength(1);
  });
});

it.each([undefined, 'caller-key'])('reuses the SetTag key across retries (supplied: %s)', async key => {
  const { fetch, requests } = createMockFetch((_, attempt) => attempt === 0
    ? new Response(null, { status: 503, headers: { 'Retry-After': '0' } })
    : jsonResponse({ tag: 'stable', revision: 'r1' }));
  const client = new Kibotos({ apiKey: 'test', fetch, maxRetries: 1 });
  const tag = await client.templates.setTag('demo', 'stable', { revision: 'r1', expect_absent: true }, { idempotencyKey: key });
  expect(tag.revision).toBe('r1');
  const keys = requests.map(r => r.headers.get('Idempotency-Key'));
  expect(keys).toHaveLength(2);
  expect(keys[1]).toBe(keys[0]);
  if (key) expect(keys[0]).toBe(key);
  else expect(keys[0]).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i);
});

it('issues credentials and manages template revisions and tag preconditions', async () => {
  const revision = { ...sampleTemplateRevision, status: 'disabled', selection_state: 'not_selectable' };
  const credential = {
    registry: 'registry.example', repository: 'demo', repository_prefix: 'org/', zone: 'z',
    username: 'writer', password: 'example', expires_at: '2026-01-01T00:00:00Z',
  };
  const create = {
    repository: 'org/demo', digest: 'sha256:' + '1'.repeat(64), display_name: 'Demo',
    description: 'Demo image', zone: 'z', tags: ['stable'],
  };
  const next = { repository: create.repository, digest: 'sha256:' + '2'.repeat(64), shell: '/bin/sh' };
  const template = { ...sampleTemplate, revision, zone: 'z', tags: { stable: revision.id } };
  const tag = 'canary/test';
  const root = '/v1/templates/demo';
  const tagPath = root + '/tags/canary%2Ftest';
  const { fetch, requests } = createMockFetch((req, i) => {
    expect(req.headers.get('Idempotency-Key')).toBe('key-' + i);
    if (req.method === 'DELETE') return new Response(null, { status: 204 });
    if (req.method === 'PUT') return jsonResponse({ tag, revision: (req.body as { revision: string }).revision });
    return jsonResponse([credential, template, revision][i], { status: 201 });
  });
  const client = new Kibotos({ apiKey: 'test', fetch });
  const key = () => ({ idempotencyKey: 'key-' + requests.length });
  const params = { repository: 'demo', zone: 'z', lifetime_seconds: 60 };
  expect(await client.registry.createCredential(params, key())).toEqual(credential);
  expect((await client.templates.create(create, key())).revision.status).toBe('disabled');
  expect((await client.templates.createRevision('demo', next, key())).source).toBeNull();
  const bind = { revision: 'r1', expect_absent: true };
  const move = { revision: 'r2', expected_revision: 'r1' };
  expect(await client.templates.setTag('demo', tag, bind, key())).toEqual({ tag, revision: 'r1' });
  expect(await client.templates.setTag('demo', tag, move, key())).toEqual({ tag, revision: 'r2' });
  await client.templates.deleteTag('demo', tag, 'r2', key());
  await client.templates.deleteRevision('demo', 'r2', key());
  await client.templates.delete('demo', key());
  expect(requests.map(r => [r.method, r.parsedUrl.pathname + r.parsedUrl.search, r.body])).toEqual([
    ['POST', '/v1/registry/credentials', params],
    ['POST', '/v1/templates', create],
    ['POST', root + '/revisions', next],
    ['PUT', tagPath, bind],
    ['PUT', tagPath, move],
    ['DELETE', tagPath + '?expected_revision=r2', undefined],
    ['DELETE', root + '/revisions/r2', undefined],
    ['DELETE', root, undefined],
  ]);
});

it('preserves mixed selectors and guest filters across workspace pages', async () => {
  const packs = ['desktop', { id: 'compiler', tag: 'stable' }, { id: 'node', revision: 'r2' }];
  const create: CreateWorkspaceRequest = { template: { id: 'demo', tag: 'latest' }, packs };
  const observed = '2026-01-01T00:00:00Z';
  const guest: GuestObservation = {
    condition: 'unresponsive', observed_at: observed, unresponsive_since: observed, error: 'timeout',
    memory_condition: 'saturated', memory_saturated_since: observed, memory_kill_count: 1,
    latest_memory_kill: { anon_bytes: 1, command: 'worker', full_stall_permille: 700,
      killed_at: observed, pid: 5, process_count: 2, rss_bytes: 5, window_ms: 900, saturated_for_ms: 812 },
    process_limits: { guest_oom_kills: 1, managed_oom_kills: 0, managed_task_limit_hits: 0, session_task_limit_hits: 2 },
    default_account: { available: false, name: 'user', unavailable_reason: 'no_home' },
    tmpfs: [{ path: '/tmp', size_bytes: 200, used_bytes: 10 }],
  };
  const workspace = {
    ...sampleWorkspace, guest_observation: guest,
    storage_observations: [{ target: 'writable_layer', volume_id: null, observed_at: observed }],
    last_stop: { cause: 'execution_lost', durability: null, message: 'host lost' },
    packs: [{ id: 'compiler', tag: 'stable', revision: 'r3', provided_capabilities: [] }],
  };
  const { fetch, requests } = createMockFetch((req, i) => req.method === 'GET'
    ? jsonResponse({ data: [workspace], unavailable_zones: [], next_page_token: i === 2 ? 'p2' : null })
    : jsonResponse(workspace));
  const client = new Kibotos({ apiKey: 'test', fetch });
  expect((await client.workspaces.create(create)).packs?.[0]?.tag).toBe('stable');
  await client.workspaces.setPacks('ws', { packs });
  let count = 0;
  for await (const ws of client.workspaces.iter({ guest_condition: 'unresponsive' })) {
    expect(ws.guest_observation).toEqual(guest);
    expect(ws.storage_observations[0]?.volume_id).toBeNull();
    expect(ws.last_stop?.cause).toBe('execution_lost');
    count++;
  }
  expect(count).toBe(2);
  expect(requests[0]?.body).toEqual(create);
  expect(requests[1]?.body).toEqual({ packs });
  expect(requests.slice(2).map(r => Object.fromEntries(r.parsedUrl.searchParams))).toEqual([
    { guest_condition: 'unresponsive' }, { guest_condition: 'unresponsive', page_token: 'p2' },
  ]);
});

it.each([
  {
    protocol: 'wireguard', wireguard: {
      endpoint: 'vpn:51820', peer_public_key: 'peer', private_key: 'secret', preshared_key: 'shared',
      addresses: ['10.0.0.1'], mtu: 1320,
    }, icmp_enabled: true, udp_enabled: true,
  },
  {
    protocol: 'shadowsocks', shadowsocks: { address: 'proxy:1234', method: '2022-blake3-aes-256-gcm', password: 'secret' },
    udp_enabled: true, icmp_enabled: false,
  },
] satisfies CreateEgressRequest[])('creates, reads and replaces $protocol egresses', async config => {
  const output = config.protocol === 'wireguard'
    ? { wireguard: { endpoint: 'vpn:51820', peer_public_key: 'peer', public_key: 'derived', addresses: ['10.0.0.1'], mtu: 1320 } }
    : { shadowsocks: { address: 'proxy:1234', method: '2022-blake3-aes-256-gcm' } };
  const egress = { ...output, id: 'e', protocol: config.protocol, icmp_enabled: config.icmp_enabled, udp_enabled: true };
  const { fetch, requests } = createMockFetch(() => jsonResponse(egress));
  const client = new Kibotos({ apiKey: 'test', fetch });
  expect(await client.egresses.create(config)).toEqual(egress);
  const got = await client.egresses.get('e');
  if (got.protocol === 'wireguard') expect(got.wireguard.public_key).toBe('derived');
  else if (got.protocol === 'shadowsocks') expect(got.shadowsocks).toEqual(output.shadowsocks);
  const replacement = { ...config, drain_seconds: 0 };
  expect(await client.egresses.replace('e', replacement)).toEqual(egress);
  expect(requests.map(r => [r.method, r.parsedUrl.pathname, r.body])).toEqual([
    ['POST', '/v1/egresses', config], ['GET', '/v1/egresses/e', undefined], ['PUT', '/v1/egresses/e', replacement],
  ]);
});
