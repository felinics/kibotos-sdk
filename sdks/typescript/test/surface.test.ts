import { readFileSync } from 'node:fs';
import { expect, it } from 'vitest';
import { Kibotos, type Workspace } from '../src/index';
import { createMockFetch, jsonResponse, sampleWorkspace } from './helpers';

interface Operation {
  id: string;
  method: string;
  path: RegExp;
}

/** The operations of the contract, except those that return the contract itself. */
function readOperations(): Operation[] {
  const contract = readFileSync(new URL('../../../contracts/v1.yaml', import.meta.url), 'utf8');
  const operations: Operation[] = [];
  let path = '';
  let method = '';
  let id = '';
  for (const line of contract.slice(contract.indexOf('\npaths:')).split('\n')) {
    path = /^ {2}(\/\S+):$/.exec(line)?.[1] ?? path;
    method = /^ {4}(get|post|put|patch|delete):$/.exec(line)?.[1] ?? method;
    id = /^ {6}operationId: (\S+)$/.exec(line)?.[1] ?? id;
    const tag = /^ {8}- (\S+)$/.exec(line)?.[1];
    if (id && tag && !line.includes(': ')) {
      if (tag !== 'OpenAPI') {
        operations.push({ id, method: method.toUpperCase(), path: new RegExp(`^${path.replace(/\{\w+\}/g, '[^/]+')}$`) });
      }
      id = '';
    }
  }
  return operations;
}

/** Every operation of the v1 API with the public method that calls it. */
const METHODS: Record<string, (kibotos: Kibotos, workspace: Workspace) => Promise<unknown>> = {
  listZones: (k) => k.zones.list(),
  createRegistryCredential: (k) => k.registry.createCredential({ kind: 'template', name: 'tools' } as never),

  listWorkspaces: (k) => k.workspaces.list(),
  createWorkspace: (k) => k.workspaces.create({ template: 'python-3.12' }, { wait: false }),
  getWorkspace: (k) => k.workspaces.get('w'),
  updateWorkspace: (_, w) => w.update({ name: 'a' }),
  deleteWorkspace: (_, w) => w.delete(),
  startWorkspace: (_, w) => w.start({}, { wait: false }),
  stopWorkspace: (_, w) => w.stop({}, { wait: false }),
  waitWorkspace: (_, w) => w.wait({ status: 'available' }),
  setWorkspaceTimeout: (_, w) => w.setTimeout({ seconds: 60 }),
  setWorkspaceNetwork: (_, w) => w.setNetwork({ mode: 'deny_all' }),
  setWorkspacePacks: (_, w) => w.setPacks(['git']),
  setWorkspaceVolumes: (_, w) => w.setVolumes([]),
  setWorkspaceDirectories: (_, w) => w.setDirectories(['/data'], { expectedRevision: 1 }),
  getWorkspaceMetrics: (_, w) => w.metrics(),
  // Every call to the data plane starts with a session.
  createWorkspaceSession: (_, w) => w.files.stat('/').catch(() => {}),
  createExposure: (_, w) => w.expose(8080),
  listExposures: (_, w) => w.exposures(),
  getExposure: (k) => k.exposures.get('w', 'e'),
  revokeExposure: (k) => k.exposures.revoke('w', 'e'),

  listVolumes: (k) => k.volumes.list(),
  createVolume: (k) => k.volumes.create({ size_gib: 1 }),
  getVolume: (k) => k.volumes.get('v'),
  updateVolume: (k) => k.volumes.update('v', { name: 'a' }),
  resizeVolume: (k) => k.volumes.resize('v', { size_gib: 2 }),
  waitVolume: (k) => k.volumes.wait('v', { status: 'available' }),
  deleteVolume: (k) => k.volumes.delete('v'),

  listTemplates: (k) => k.templates.list(),
  createTemplate: (k) => k.templates.create({} as never),
  getTemplate: (k) => k.templates.get('t'),
  deleteTemplate: (k) => k.templates.delete('t'),
  listTemplateRevisions: (k) => k.templates.listRevisions('t'),
  createTemplateRevision: (k) => k.templates.createRevision('t', {} as never),
  getTemplateRevision: (k) => k.templates.getRevision('t', 'r'),
  deleteTemplateRevision: (k) => k.templates.deleteRevision('t', 'r'),
  setTemplateTag: (k) => k.templates.setTag('t', 'latest', { revision: 'r' }),
  deleteTemplateTag: (k) => k.templates.deleteTag('t', 'latest', 'r'),

  listPacks: (k) => k.packs.list(),
  createPack: (k) => k.packs.create({} as never),
  getPack: (k) => k.packs.get('p'),
  deletePack: (k) => k.packs.delete('p'),
  createPackRevision: (k) => k.packs.createRevision('p', {} as never),
  getPackRevision: (k) => k.packs.getRevision('p', 'r'),
  deletePackRevision: (k) => k.packs.deleteRevision('p', 'r'),
  setPackTag: (k) => k.packs.setTag('p', 'latest', { revision: 'r' }),
  deletePackTag: (k) => k.packs.deleteTag('p', 'latest', 'r'),

  listBuilds: (k) => k.builds.list(),
  createBuild: (k) => k.builds.create({ kind: 'template', source: { type: 'image', image: 'alpine' } }),
  getBuild: (k) => k.builds.get('b'),
  createBuildUpload: (k) => k.builds.upload('b', new Blob(['x'])).catch(() => {}),
  startBuild: (k) => k.builds.start('b'),
  cancelBuild: (k) => k.builds.cancel('b'),
  waitBuild: (k) => k.builds.wait('b', { status: 'succeeded' }),
  getBuildLogs: (k) => k.builds.logs('b'),

  listEgresses: (k) => k.egresses.list(),
  createEgress: (k) => k.egresses.create({ protocol: 'socks5' }),
  getEgress: (k) => k.egresses.get('e'),
  replaceEgress: (k) => k.egresses.replace('e', { protocol: 'socks5' }),
  updateEgress: (k) => k.egresses.update('e', { name: 'a' }),
  deleteEgress: (k) => k.egresses.delete('e'),

  listResolvers: (k) => k.resolvers.list(),
  createResolver: (k) => k.resolvers.create({ protocol: 'https' } as never),
  getResolver: (k) => k.resolvers.get('r'),
  replaceResolver: (k) => k.resolvers.replace('r', { protocol: 'https' } as never),
  updateResolver: (k) => k.resolvers.update('r', { name: 'a' }),
  deleteResolver: (k) => k.resolvers.delete('r'),
};

/** Operations the SDK leaves out on purpose, with the reason. */
const LEFT_OUT: Record<string, string> = {
  attachWorkspaceVolume: 'Replaces all volumes. attachVolume() keeps the others, with setWorkspaceVolumes.',
  detachWorkspaceVolume: 'Removes all volumes. detachVolume(id) removes one, with setWorkspaceVolumes.',
};

const operations = readOperations();

it('has a public method for every operation of the contract', () => {
  expect(operations.length).toBeGreaterThan(50);
  expect(operations.map(({ id }) => id).sort()).toEqual([...Object.keys(METHODS), ...Object.keys(LEFT_OUT)].sort());
});

it.each(operations.filter(({ id }) => id in METHODS))('$id sends $method $path', async ({ id, method, path }) => {
  const { fetch, requests } = createMockFetch(() =>
    // Good enough for all of them: an object, a page, a build log.
    jsonResponse({ ...sampleWorkspace, data: [], next_page_token: null }),
  );
  const kibotos = new Kibotos({ apiKey: 'kb_test', baseUrl: 'https://api.example.com', fetch, maxRetries: 0 });
  await METHODS[id]!(kibotos, kibotos.workspaces.ref('w'));
  expect(requests[0]?.method).toBe(method);
  expect(requests[0]?.parsedUrl.pathname).toMatch(path);
  expect(requests[0]?.headers.get('Authorization')).toBe('Bearer kb_test');
  expect(requests[0]?.headers.has('Idempotency-Key')).toBe(method !== 'GET');
});
