import { expect, it } from 'vitest';
import { Kibotos } from '../src/index';
import { createMockFetch, jsonResponse, sampleWorkspace } from './helpers';

const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i;

it('issues sessions and replaces directories', async () => {
  const session = {
    id: 'ses_1', workspace_id: 'wks_1', endpoint: 'https://ws.example', credential: 'short-lived', generation: 3,
    scopes: ['files:read'], expires_at: '2026-01-01T00:05:00Z', max_request_body_bytes: 0,
  };
  const updated = { ...sampleWorkspace, directories: ['/data'], directories_revision: 2 };
  const { fetch, requests } = createMockFetch((req) => jsonResponse(req.method === 'PUT' ? updated : session));
  const { workspaces } = new Kibotos({ apiKey: 'test', fetch });
  const renewal = {
    expected_generation: 3,
    service_targets: [{ tcp_family: 'ipv4' as const, tcp_port: 5432 }, { unix_path: '/run/app.sock' }],
  };
  const directories = { directories: ['/data'], expected_directories_revision: 1 };
  expect(await workspaces.createSession('wks_1')).toEqual(session);
  expect(await workspaces.createSession('wks_1', renewal)).toEqual(session);
  expect((await workspaces.setDirectories('wks_1', directories)).directories_revision).toBe(2);
  expect(requests.map((r) => [r.method, r.parsedUrl.pathname, r.body])).toEqual([
    ['POST', '/v1/workspaces/wks_1/sessions', {}],
    ['POST', '/v1/workspaces/wks_1/sessions', renewal],
    ['PUT', '/v1/workspaces/wks_1/directories', directories],
  ]);
  for (const r of requests) expect(r.headers.get('Idempotency-Key')).toMatch(uuid);
});

it('manages organization Packs', async () => {
  const revision = { id: 'r1', pack_id: 'pck/1' };
  const { fetch, requests } = createMockFetch((req) =>
    req.method === 'DELETE' ? new Response(null, { status: 204 }) : jsonResponse(req.method === 'PUT' ? { tag: 'beta/1', revision: 'r1' } : revision),
  );
  const { packs } = new Kibotos({ apiKey: 'test', fetch });
  const image = { repository: 'org/tools', digest: 'sha256:' + '1'.repeat(64) };
  const create = { ...image, display_name: 'Tools', description: 'Build tools', tags: ['stable'], zone: 'z' };
  const move = { revision: 'r1', expected_revision: 'r0' };
  expect((await packs.create(create)).pack_id).toBe('pck/1');
  expect((await packs.createRevision('pck/1', image)).id).toBe('r1');
  expect((await packs.setTag('pck/1', 'beta/1', move)).tag).toBe('beta/1');
  await packs.deleteTag('pck/1', 'beta/1', 'r1');
  await packs.deleteRevision('pck/1', 'r1');
  await packs.delete('pck/1');
  const root = '/v1/packs/pck%2F1';
  expect(requests.map((r) => [r.method, r.parsedUrl.pathname + r.parsedUrl.search, r.body])).toEqual([
    ['POST', '/v1/packs', create],
    ['POST', root + '/revisions', image],
    ['PUT', root + '/tags/beta%2F1', move],
    ['DELETE', root + '/tags/beta%2F1?expected_revision=r1', undefined],
    ['DELETE', root + '/revisions/r1', undefined],
    ['DELETE', root, undefined],
  ]);
  for (const r of requests) expect(r.headers.get('Idempotency-Key')).toMatch(uuid);
});
