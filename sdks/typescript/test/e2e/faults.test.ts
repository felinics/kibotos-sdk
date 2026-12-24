/** What the SDK does when things go wrong. Needs the control API of the conformance server. */
import { createHash, randomBytes } from 'node:crypto';
import {
  APIConnectionError,
  ConflictError,
  KibotosError,
  UnexpectedStatusError,
  type OutputChunk,
  type Workspace,
} from '@kibotos/sdk';
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { cleanUp, controlUrl, kibotos, labels, log, removeWhenFree, run, atTheEnd, settings } from './deployment';

const sha256 = (data: Uint8Array) => createHash('sha256').update(data).digest('hex');
const text = (chunks: OutputChunk[], stream: string) =>
  Buffer.concat(chunks.filter((chunk) => chunk.stream === stream).map(({ data }) => data)).toString();

if (!controlUrl) log('SKIPPED: fault injection: KIBOTOS_CONTROL_URL is not set');

async function control<T>(method: string, path: string, body?: unknown): Promise<T> {
  const response = await fetch(controlUrl + path, { method, body: body === undefined ? undefined : JSON.stringify(body) });
  const answer = await response.text();
  if (!response.ok) throw new Error(`${method} ${path}: ${answer}`);
  return (answer ? JSON.parse(answer) : undefined) as T;
}

interface SentRequest {
  operation: string;
  method: string;
  url: string;
  status: number;
  headers: Record<string, string>;
}

describe.skipIf(!controlUrl)('with faults', () => {
  let ws: Workspace;

  /** Applies to the next calls of an operation, by default for the workspace of the tests. */
  const fault = (operation: string, effect: object, workspace: { workspace_id?: string } = { workspace_id: ws.id }) =>
    control('POST', '/faults', { operation, ...workspace, ...effect });
  const requests = async (operation: string): Promise<SentRequest[]> => {
    const answer = await control<SentRequest[] | { requests: SentRequest[] }>('GET', '/requests');
    return (Array.isArray(answer) ? answer : answer.requests).filter((request) => request.operation === operation);
  };

  beforeAll(async () => {
    ws = await kibotos.workspaces.create({ name: `${run}-faults`, labels, template: settings.template });
    atTheEnd(`workspace ${ws.id}`, () => ws.delete());
  });

  afterEach(() => control('DELETE', '/faults'));
  afterAll(cleanUp);

  describe('the API', () => {
    it('gets the same request again when it was busy or did not answer', async () => {
      const everywhere = {};
      await fault('createVolume', { times: 1, status: 503, retry_after: '0' }, everywhere);
      // This one has created the volume, but nobody was told.
      await fault('createVolume', { times: 1, disconnect: true, after: true }, everywhere);
      const before = (await requests('createVolume')).length;
      const volume = await kibotos.volumes.create({ name: `${run}-retried`, labels: { retried: run }, size_gib: 1 });
      atTheEnd(`volume ${volume.id}`, () => removeWhenFree(() => kibotos.volumes.delete(volume.id)));
      expect((await kibotos.volumes.list({ labels: { retried: run } })).data).toHaveLength(1);
      const sent = (await requests('createVolume')).slice(before);
      expect(sent).toHaveLength(3);
      expect(new Set(sent.map(({ headers }) => headers['idempotency-key'] ?? headers['Idempotency-Key'])).size).toBe(1);
    });

    it('may answer with what is not JSON', async () => {
      await fault('getWorkspace', { times: 1, status: 502, raw_body: '<html>Bad Gateway</html>' });
      expect((await kibotos.workspaces.get(ws.id)).id).toBe(ws.id);
      await fault('getWorkspace', { times: 1, status: 404, raw_body: '<html>Not Found</html>' });
      await expect(kibotos.workspaces.get(ws.id)).rejects.toMatchObject({ status: 404 });
    });

    it('may answer with what this SDK does not know', async () => {
      await control('PATCH', '/settings', { future: true });
      try {
        await ws.refresh();
        for await (const workspace of kibotos.workspaces.iterate({ labels })) expect(workspace.id).toBeTypeOf('string');
        for await (const pack of kibotos.packs.iterate()) expect(pack.id).toBeTypeOf('string');
        for await (const template of kibotos.templates.iterate()) expect(template.id).toBeTypeOf('string');
        expect((await ws.exec(['echo', 'hi'])).stdout).toBe('hi\n');
        await ws.files.write('/tmp/future/a', 'a');
        expect(await ws.files.readText('/tmp/future/a')).toBe('a');
        expect((await ws.files.list('/tmp/future')).length).toBeGreaterThan(0);
        const watcher = ws.files.watch('/tmp/future');
        await watcher.ready;
        await ws.files.write('/tmp/future/b', 'b');
        for await (const event of watcher) if (event.path === '/tmp/future/b') break;
      } finally {
        await control('PATCH', '/settings', { future: false });
      }
    });

    it('names the zones that did not answer', async () => {
      await control('PATCH', '/settings', { unavailable_zones: ['global-2'] });
      try {
        const volumes = kibotos.volumes.iterate();
        for await (const _ of volumes);
        expect(volumes.unavailableZones).toEqual(['global-2']);
      } finally {
        await control('PATCH', '/settings', { unavailable_zones: [] });
      }
    });

    it('says when a workspace fails while somebody waits', async () => {
      const workspace = await kibotos.workspaces.create({ name: `${run}-failing`, labels, template: settings.template });
      atTheEnd(`workspace ${workspace.id}`, () => workspace.delete());
      await control('POST', `/workspaces/${workspace.id}/fail`, { code: 'out_of_order', message: 'The machine is gone' });
      const error = await workspace.wait({ status: 'stopped', timeoutSeconds: 20 }).catch((error: unknown) => error);
      expect(error).toBeInstanceOf(UnexpectedStatusError);
    });

    it('says why a build failed', async () => {
      let id = '';
      const error = await kibotos.templates
        .build(
          { archive: new Blob(['this is no archive']), display_name: run, description: 'Fails' },
          { onBuild: (build) => (id = build.id) },
        )
        .catch((error: unknown) => error);
      expect(error).toBeInstanceOf(UnexpectedStatusError);
      expect((error as UnexpectedStatusError).resource?.build).toMatchObject({ id, failure: { code: 'source_invalid' } });
    });
  });

  describe('sessions', () => {
    it('are replaced when they have expired or were revoked', async () => {
      await ws.files.write('session.txt', 'content');
      for (const end of ['expire', 'revoke']) {
        const process = await ws.spawn(['cat'], { stdin: true });
        await control('POST', `/sessions/${end}`, { workspace_id: ws.id });
        expect(await ws.files.readText('session.txt')).toBe('content');
        expect((await ws.files.stat('session.txt')).size).toBe(7);
        // What was started before goes on.
        await process.write('still here');
        await process.closeStdin();
        const chunks: OutputChunk[] = [];
        for await (const chunk of process.output) chunks.push(chunk);
        expect(text(chunks, 'stdout')).toBe('still here');
        expect((await process.wait()).exitCode).toBe(0);
      }
    });

    it('end with the execution they are for', async () => {
      const process = await ws.spawn(['sleep', '100']);
      await control('POST', `/workspaces/${ws.id}/restart`);
      const error = await process.wait().catch((error: unknown) => error);
      expect(error).toBeInstanceOf(ConflictError);
      expect(error).toMatchObject({ code: 'workspace_restarted' });
      expect((await ws.exec(['echo', 'again'])).stdout).toBe('again\n');
    });
  });

  describe('sessions that were opened', () => {
    it('are renewed when they have expired or were revoked', async () => {
      const session = await ws.openSession();
      await session.files.write('opened.txt', 'content');
      for (const end of ['expire', 'revoke']) {
        const before = await session.credential();
        await control('POST', `/sessions/${end}`, { workspace_id: ws.id });
        const response = await session.fetch('/v1/files?path=opened.txt');
        expect([response.status, await response.text()]).toEqual([200, 'content']);
        expect((await session.credential()).id).not.toBe(before.id);

        await control('POST', `/sessions/${end}`, { workspace_id: ws.id });
        expect((await session.rpc.filesystem.stat({ path: 'opened.txt' })).entry?.sizeBytes).toBe(7n);

        await control('POST', `/sessions/${end}`, { workspace_id: ws.id });
        for await (const { event } of session.rpc.filesystem.watchDir({ path: '.' })) {
          expect(event.case).toBe('started');
          break;
        }
      }
    });

    it('go on while a command runs for longer than a credential lives', async () => {
      await control('PATCH', '/settings', { session_ttl_seconds: 1 });
      try {
        const session = await ws.openSession();
        const { id } = await session.credential();
        const { stdout } = await session.exec(['lines', '30', '0.1']);
        expect(stdout.trimEnd().split('\n')).toHaveLength(30);
        expect((await session.exec(['echo', 'after'])).stdout).toBe('after\n');
        expect((await session.credential()).id).not.toBe(id);
      } finally {
        await control('PATCH', '/settings', { session_ttl_seconds: 600 });
      }
    });

    it('end with the execution, while the one of the workspace goes on', async () => {
      const session = await ws.openSession();
      const process = await session.spawn(['sleep', '100']);
      await control('POST', `/workspaces/${ws.id}/restart`);
      const ended = { name: 'ConflictError', code: 'workspace_restarted' };
      await expect(process.wait()).rejects.toMatchObject(ended);
      await expect(session.exec(['echo', 'again'])).rejects.toMatchObject(ended);
      await expect(session.fetch('/v1/files?path=opened.txt')).rejects.toMatchObject(ended);
      await expect(session.connect(7)).rejects.toMatchObject(ended);
      expect((await ws.exec(['echo', 'again'])).stdout).toBe('again\n');
      expect((await (await ws.openSession()).exec(['echo', 'again'])).stdout).toBe('again\n');
    });
  });

  describe('processes', () => {
    it('lose no output when the stream breaks again and again', async () => {
      await fault('ProcessService/Start', { break_after_messages: 7 });
      await fault('ProcessService/Attach', { break_after_messages: 9, times: 3 });
      await fault('ProcessService/Attach', { status: 503, times: 1, skip: 3 });
      const process = await ws.spawn(['lines', '60', '0.005']);
      const chunks: OutputChunk[] = [];
      for await (const chunk of process.output) chunks.push(chunk);
      const numbers = Array.from({ length: 60 }, (_, index) => index + 1);
      expect(text(chunks, 'stdout')).toBe(numbers.map((number) => `line ${number}\n`).join(''));
      expect(text(chunks, 'stderr')).toBe(numbers.map((number) => `error ${number}\n`).join(''));
      expect(await process.wait()).toMatchObject({ exitCode: 0 });
    });

    it('get their input once', async () => {
      const process = await ws.spawn(['cat'], { stdin: true });
      await fault('ProcessService/SendInput', { disconnect: true, after: true, times: 2 });
      await process.write('one ');
      await process.write('two ');
      await fault('ProcessService/CloseStdin', { disconnect: true, after: true, times: 1 });
      await process.write('three');
      await process.closeStdin();
      const chunks: OutputChunk[] = [];
      for await (const chunk of process.output) chunks.push(chunk);
      expect(text(chunks, 'stdout')).toBe('one two three');
    });

    it('are not started twice', async () => {
      await fault('ProcessService/Start', { disconnect: true, after: true, times: 1 });
      const before = (await requests('ProcessService/Start')).length;
      await expect(ws.spawn(['sleep', '1'])).rejects.toBeInstanceOf(APIConnectionError);
      expect(await requests('ProcessService/Start')).toHaveLength(before + 1);
    });
  });

  describe('files', () => {
    const content = randomBytes(5 * 1024 * 1024 + 7);

    it('are uploaded from where the connection broke', async () => {
      await fault('createUpload', { status: 503, times: 1 });
      await fault('appendUpload', { break_request_after_bytes: 300_000, times: 1, skip: 1 });
      await fault('appendUpload', { disconnect: true, after: true, times: 1, skip: 3 });
      await fault('getUploadOffset', { status: 503, times: 1 });
      const written = await ws.files.upload(new Blob([content]), 'model.bin');
      expect(written).toMatchObject({ size: content.length, sha256: sha256(content) });
      expect((await requests('getUploadOffset')).length).toBeGreaterThanOrEqual(3);
      // The answer to the last part is lost, and with it the checksum.
      await fault('appendUpload', { disconnect: true, after: true, times: 1, skip: 5 });
      expect((await ws.files.upload(new Blob([content]), 'model.bin')).sha256).toBe(sha256(content));
    });

    it('are downloaded from where the connection broke', async () => {
      await ws.files.upload(new Blob([content]), 'model.bin');
      await fault('readFile', { break_after_bytes: 1_500_000, times: 3 });
      expect(sha256(await ws.files.read('model.bin'))).toBe(sha256(content));
    });

    it('leave nothing behind when an upload is given up', async () => {
      const controller = new AbortController();
      const endless = new ReadableStream<Uint8Array>({
        pull(stream) {
          stream.enqueue(new Uint8Array(1024 * 1024));
          if (controller.signal.aborted) stream.close();
          setTimeout(() => controller.abort(new Error('enough')), 100);
        },
      });
      const before = (await requests('cancelUpload')).length;
      await expect(ws.files.upload(endless, 'endless', { signal: controller.signal })).rejects.toThrow('enough');
      expect(await requests('cancelUpload')).toHaveLength(before + 1);
      expect(await ws.files.exists('endless')).toBe(false);
    });

    // The connection breaks before the workspace has done anything, or after.
    it.each([false, true])('are looked at again, but not changed again (after: %s)', async (after) => {
      const name = `twice-${after}`;
      await ws.files.write(name, '');
      await fault('FilesystemService/Stat', { disconnect: true, after, times: 2 });
      expect(await ws.files.exists(name)).toBe(true);
      await fault('FilesystemService/Remove', { disconnect: true, after, times: 1 });
      await expect(ws.files.remove(name)).rejects.toBeInstanceOf(APIConnectionError);
      expect(await ws.files.exists(name)).toBe(!after);
    });

    it('report when they are no longer watched', async () => {
      await fault('FilesystemService/WatchDir', { break_after_messages: 1 });
      const watcher = ws.files.watch('.');
      await watcher.ready;
      await expect(
        (async () => {
          for await (const _ of watcher);
        })(),
      ).rejects.toBeInstanceOf(APIConnectionError);
    });
  });

  it('builds that fail while they are prepared say why', async () => {
    const failure = { code: 'capacity_unavailable', message: 'The zone has no capacity for the build', retryable: true };
    await control('POST', '/builds/fail', failure);
    const started: string[] = [];
    const error = await kibotos.templates
      .build(
        { archive: new Blob(['not looked at']), display_name: run, description: 'Made by a test of the SDK' },
        { onBuild: ({ id }) => started.push(id) },
      )
      .catch((error: unknown) => error);
    expect(error).toBeInstanceOf(UnexpectedStatusError);
    expect(error).toMatchObject({
      message: `Build ${started[0]} failed (capacity_unavailable): ${failure.message}`,
      retryable: true,
      resource: { kind: 'build', status: 'failed', failure },
    });
    // It has ended, so there is nothing to cancel.
    expect((await requests('cancelBuild')).filter(({ url }) => url.includes(started[0]!))).toEqual([]);
  });

  describe('connections', () => {
    it('do not end like finished ones when they break', async () => {
      await fault('service', { close_code: 1011, close_reason: 'unavailable: the workspace is moving', break_after_messages: 2 });
      const connection = await ws.connect(9002);
      await expect(new Response(connection.readable).arrayBuffer()).rejects.toBeInstanceOf(KibotosError);
    });

    it('are tried again while the service is starting', async () => {
      await fault('service', { status: 503, code: 'unavailable', reason: 'FAILURE_REASON_UNAVAILABLE', retryable: true, times: 2 });
      const connection = await ws.connect(9000);
      expect(await new Response(connection.readable).text()).toBe('hello from the greeter\n');
      connection.close();
    });
  });
});
