import { describe, expect, it } from 'vitest';
import { Kibotos, KibotosError, type WorkspaceVolume } from '../src/index';
import { createMockFetch, jsonResponse, sampleWorkspace } from './helpers';

describe('the volumes of a workspace', () => {
  const data = { id: 'vol_data', mount_path: '/data', delete_with_workspace: true };
  const cache = { id: 'vol_cache', mount_path: '/cache', delete_with_workspace: false };

  /** A workspace, as the API knows it, and what was sent to change it. */
  function workspaceWith(...volumes: WorkspaceVolume[]) {
    const { fetch, requests } = createMockFetch((request) => {
      if (request.method === 'PUT') {
        const body = request.body as { volumes: Partial<WorkspaceVolume>[] };
        volumes = body.volumes.map((volume) => ({ id: '', mount_path: '/data', delete_with_workspace: false, ...volume }));
      }
      return jsonResponse({ ...sampleWorkspace, id: 'wks_1', volumes });
    });
    const kibotos = new Kibotos({ apiKey: 'kb_test', baseUrl: 'https://api.example.com', fetch });
    const sent = () => requests.map(({ method, parsedUrl, body }) => [method, parsedUrl.pathname, body]);
    return { kibotos, workspace: kibotos.workspaces.ref('wks_1'), requests, sent };
  }

  it('attaches one and keeps the others', async () => {
    const { workspace, requests, sent } = workspaceWith(data);
    await workspace.attachVolume({ id: 'vol_cache', mount_path: '/cache' }, { idempotencyKey: 'attach-cache' });
    expect(sent()).toEqual([
      ['GET', '/v1/workspaces/wks_1', undefined],
      ['PUT', '/v1/workspaces/wks_1/volumes', { volumes: [data, { id: 'vol_cache', mount_path: '/cache' }] }],
    ]);
    expect(requests.map(({ headers }) => headers.get('Idempotency-Key'))).toEqual([null, 'attach-cache']);
    expect(workspace.volumes).toEqual([data, cache]);
  });

  it('changes the mount path and options of one that is attached already', async () => {
    const { workspace } = workspaceWith(data, cache);
    await workspace.attachVolume({ id: 'vol_data', mount_path: '/srv' });
    expect(workspace.volumes).toEqual([{ id: 'vol_data', mount_path: '/srv', delete_with_workspace: false }, cache]);
  });

  it('starts from the current list, not from the one it read before', async () => {
    const { workspace, kibotos } = workspaceWith(data);
    await workspace.refresh();
    await kibotos.workspaces.ref('wks_1').attachVolume({ id: 'vol_cache', mount_path: '/cache' });
    expect(workspace.volumes).toEqual([data]);
    await workspace.detachVolume('vol_data');
    expect(workspace.volumes).toEqual([cache]);
  });

  it('detaches one and keeps the others', async () => {
    const { workspace } = workspaceWith(data, cache);
    await workspace.detachVolume('vol_data');
    expect(workspace.volumes).toEqual([cache]);
    await workspace.detachVolume('vol_cache');
    expect(workspace.volumes).toEqual([]);
  });

  it('says that a volume is not attached and changes nothing', async () => {
    const { workspace, requests } = workspaceWith(data, cache);
    const error = await workspace.detachVolume('vol_other').catch((cause: unknown) => cause);
    expect(error).toBeInstanceOf(KibotosError);
    expect(error).toMatchObject({ message: 'Volume vol_other is not attached to workspace wks_1' });
    expect(requests.map(({ method }) => method)).toEqual(['GET']);
  });
});
