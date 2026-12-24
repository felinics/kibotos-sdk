import { createHash } from 'node:crypto';
import { mkdtemp, readFile, readdir, rm, stat, symlink, writeFile, chmod } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { Code } from '@connectrpc/connect';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  EntryType,
  FilesystemEventType,
  FilesystemService,
  type WatchDirRequest,
} from '../src/gen/rpc/kibotos/ctrl/v1/filesystem_service_pb';
import { APIConnectionError, ConflictError, KibotosError, NotFoundError, StorageFullError } from '../src/index';
import { FakeWorkspace, errorBody, failure, type FakeRequest } from './fake-workspace';
import { jsonResponse } from './helpers';

const MiB = 1024 * 1024;

/** Content where every position looks different, so a wrong offset is noticed. */
function content(size: number): Uint8Array {
  const bytes = new Uint8Array(size);
  const view = new DataView(bytes.buffer);
  for (let index = 0; index + 4 <= size; index += 4) view.setUint32(index, (index * 2654435761) >>> 0);
  return bytes;
}

const sha256 = (bytes: Uint8Array) => createHash('sha256').update(bytes).digest('hex');

/** The file API with resumable uploads, over a map of files. */
class FakeFiles {
  readonly files = new Map<string, Uint8Array>();
  readonly uploads = new Map<string, { path: string; data: Uint8Array; length?: number; done?: Response }>();
  resumable = true;
  created = 0;

  readonly handle = async (request: FakeRequest): Promise<Response> => {
    const { method, url, headers, body } = request;
    if (url.pathname.startsWith('/v1/files/uploads/')) return this.#upload(request);
    const path = url.searchParams.get('path')!;
    switch (method) {
      case 'PUT':
        if (url.searchParams.has('create_only') && this.files.has(path)) {
          return errorBody(409, 'already_exists', 'FAILURE_REASON_CONFLICT');
        }
        return this.#write(path, body);
      case 'POST': {
        if (!this.resumable) return errorBody(501, 'unimplemented', 'FAILURE_REASON_CAPABILITY_UNAVAILABLE');
        expect(headers.get('Upload-Draft-Interop-Version')).toBe('11');
        const length = headers.get('Upload-Length');
        const id = String((this.created += 1));
        this.uploads.set(id, { path, data: new Uint8Array(), ...(length ? { length: Number(length) } : {}) });
        return new Response(null, { status: 201, headers: { Location: `/v1/files/uploads/${id}` } });
      }
      case 'GET': {
        const file = this.files.get(path);
        if (!file) return errorBody(404, 'not_found', 'FAILURE_REASON_NOT_FOUND');
        const etag = `"${sha256(file).slice(0, 16)}"`;
        const [, from, to] = /^bytes=(\d+)-(\d*)$/.exec(headers.get('Range') ?? '') ?? [];
        const current = !headers.has('If-Range') || headers.get('If-Range') === etag;
        const partial = from !== undefined && current;
        if (partial && Number(from) >= file.byteLength) return errorBody(416, 'out_of_range', 'FAILURE_REASON_INVALID_REQUEST');
        const data = partial ? file.subarray(Number(from), to ? Number(to) + 1 : undefined) : file;
        return new Response(data as BodyInit, {
          status: partial ? 206 : 200,
          headers: {
            ETag: etag,
            'Content-Length': String(data.byteLength),
            ...(partial
              ? { 'Content-Range': `bytes ${from}-${Number(from) + data.byteLength - 1}/${file.byteLength}` }
              : {}),
          },
        });
      }
    }
    return new Response(null, { status: 405 });
  };

  #write(path: string, data: Uint8Array): Response {
    this.files.set(path, data);
    return jsonResponse({ path: `/home/user/${path}`, size_bytes: data.byteLength, sha256: sha256(data) });
  }

  #upload({ method, url, headers, body }: FakeRequest): Response {
    const id = url.pathname.split('/').at(-1)!;
    const upload = this.uploads.get(id);
    if (!upload) return errorBody(404, 'not_found', 'FAILURE_REASON_NOT_FOUND');
    if (method === 'DELETE') {
      this.uploads.delete(id);
      return new Response(null, { status: 204 });
    }
    if (method === 'HEAD') {
      return new Response(null, {
        status: 204,
        headers: { 'Upload-Offset': String(upload.data.byteLength), 'Upload-Complete': upload.done ? '?1' : '?0' },
      });
    }
    expect(method).toBe('PATCH');
    expect(headers.get('Content-Type')).toBe('application/partial-upload');
    if (Number(headers.get('Upload-Offset')) !== upload.data.byteLength) {
      return errorBody(409, 'aborted', 'FAILURE_REASON_CONFLICT');
    }
    if (upload.done && body.byteLength === 0) return upload.done.clone();
    this.append(upload, body);
    if (headers.get('Upload-Complete') !== '?1') {
      return new Response(null, { status: 204, headers: { 'Upload-Offset': String(upload.data.byteLength) } });
    }
    if (upload.length !== undefined) expect(upload.data.byteLength).toBe(upload.length);
    upload.done = this.#write(upload.path, upload.data);
    return upload.done.clone();
  }

  append(upload: { data: Uint8Array }, body: Uint8Array): void {
    const data = new Uint8Array(upload.data.byteLength + body.byteLength);
    data.set(upload.data);
    data.set(body, upload.data.byteLength);
    upload.data = data;
  }
}

function fake(api = new FakeFiles()): { api: FakeFiles; server: FakeWorkspace } {
  return { api, server: new FakeWorkspace({ http: api.handle }) };
}

const methods = (server: FakeWorkspace) =>
  server.requests.filter(({ url }) => url.pathname.startsWith('/v1/files')).map(({ method }) => method);

let directory: string;

beforeEach(async () => {
  directory = await mkdtemp(join(tmpdir(), 'kibotos-sdk-'));
  // Retries are to be tested, not their delays.
  vi.spyOn(Math, 'random').mockReturnValue(0);
});

afterEach(async () => {
  vi.restoreAllMocks();
  await rm(directory, { recursive: true, force: true });
});

describe('small files', () => {
  it('are written and read as text and as bytes', async () => {
    const { server } = fake();
    const { files } = server.workspace;
    const written = await files.write('a ü&b.txt', 'grüße');
    expect(written).toEqual({ path: '/home/user/a ü&b.txt', size: 7, sha256: sha256(new TextEncoder().encode('grüße')) });
    expect(await files.readText('a ü&b.txt')).toBe('grüße');
    expect(await files.read('a ü&b.txt')).toEqual(new TextEncoder().encode('grüße'));
    await files.write('empty', new ArrayBuffer(0));
    expect(await files.readText('empty')).toBe('');
  });

  it('send mode, user and create_only', async () => {
    const { server } = fake();
    const { files } = server.workspace;
    await files.write('run.sh', 'x', { mode: 0o755, user: 'root', createOnly: true });
    const { searchParams } = server.requests.at(-1)!.url;
    expect(Object.fromEntries(searchParams)).toEqual({ path: 'run.sh', mode: '0755', user: 'root', create_only: 'true' });
    await expect(files.write('run.sh', 'y', { createOnly: true })).rejects.toBeInstanceOf(ConflictError);
  });

  it('are written again after a lost answer, unless they must not exist', async () => {
    const { api, server } = fake();
    const { files } = server.workspace;
    let lost = 1;
    server.after = (response, { method }) => {
      if (method === 'PUT' && lost-- > 0) throw new TypeError('fetch failed');
      return response;
    };
    await files.write('a', '1');
    expect(methods(server)).toEqual(['PUT', 'PUT']);
    lost = 1;
    await expect(files.write('b', '1', { createOnly: true })).rejects.toBeInstanceOf(APIConnectionError);
    expect(api.files.has('b')).toBe(true);
  });

  it('report a full disk and a missing file', async () => {
    const server = new FakeWorkspace({ http: () => errorBody(507, 'resource_exhausted', 'FAILURE_REASON_STORAGE_FULL') });
    await expect(server.workspace.files.write('a', 'x')).rejects.toBeInstanceOf(StorageFullError);
    await expect(fake().server.workspace.files.read('nope')).rejects.toBeInstanceOf(NotFoundError);
  });

  it('are read from an offset', async () => {
    const { api, server } = fake();
    api.files.set('a', content(1000));
    const { files } = server.workspace;
    const read = async (opts: object) => {
      const { body, length, size, etag } = await files.stream('a', opts);
      expect({ size, etag }).toEqual({ size: 1000, etag: expect.stringMatching(/^"\w+"$/) });
      const bytes = new Uint8Array(await new Response(body).arrayBuffer());
      expect(bytes.byteLength).toBe(length);
      return bytes;
    };
    expect(await read({})).toEqual(content(1000));
    expect(await read({ offset: 100, length: 50 })).toEqual(content(1000).subarray(100, 150));
    expect(await read({ offset: 990 })).toEqual(content(1000).subarray(990));
    expect(await read({ offset: 990, length: 500 })).toEqual(content(1000).subarray(990));
    expect(await read({ length: 0 })).toEqual(new Uint8Array());
    api.files.set('empty', content(0));
    expect(await files.stream('empty', { length: 0 })).toMatchObject({ size: 0, length: 0 });
    await expect(files.stream('nope', { length: 0 })).rejects.toBeInstanceOf(NotFoundError);
    await expect(files.stream('a', { offset: -1 })).rejects.toBeInstanceOf(KibotosError);
  });
});

describe('downloads', () => {
  /** Breaks each response after `bytes` bytes. */
  const breaking = (bytes: number) => (response: Response) => {
    const { headers, status, body } = response;
    if (!body || !response.ok) return response;
    let left = bytes;
    const reader = body.getReader();
    return new Response(
      new ReadableStream<Uint8Array>({
        async pull(controller) {
          if (left <= 0) return controller.error(new TypeError('terminated'));
          const { done, value } = await reader.read();
          if (done) return controller.close();
          controller.enqueue(value.subarray(0, left));
          left -= value.byteLength;
        },
      }, { highWaterMark: 0 }),
      { headers, status },
    );
  };

  it('go on where the connection broke', async () => {
    const { api, server } = fake();
    api.files.set('a', content(10_000));
    server.after = breaking(3_000);
    expect(await server.workspace.files.read('a')).toEqual(content(10_000));
    const ranges = server.requests.filter(({ method }) => method === 'GET').map(({ headers }) => headers.get('Range'));
    expect(ranges).toEqual([null, 'bytes=3000-9999', 'bytes=6000-9999', 'bytes=9000-9999']);
  });

  it('fail when the file changed in the meantime', async () => {
    const { api, server } = fake();
    api.files.set('a', content(10_000));
    server.after = (response) => {
      api.files.set('a', content(9_000));
      return breaking(3_000)(response);
    };
    await expect(server.workspace.files.read('a')).rejects.toMatchObject({ code: 'file_changed' });
  });

  it('give up when nothing arrives any more', async () => {
    const { api, server } = fake();
    api.files.set('a', content(10_000));
    server.after = breaking(0);
    await expect(server.workspace.files.read('a')).rejects.toBeInstanceOf(APIConnectionError);
    expect(methods(server).length).toBeLessThanOrEqual(5);
  });

  it('appear at the local path when they are complete, and keep its mode', async () => {
    const { api, server } = fake();
    api.files.set('a', content(5 * MiB));
    const target = join(directory, 'target');
    const link = join(directory, 'link');
    await writeFile(target, 'old');
    await chmod(target, 0o640);
    await symlink(target, link);
    await server.workspace.files.download('a', link);
    expect(sha256(await readFile(target))).toBe(sha256(content(5 * MiB)));
    expect((await stat(target)).mode & 0o777).toBe(0o640);
    expect((await readdir(directory)).sort()).toEqual(['link', 'target']);

    server.after = breaking(0);
    await expect(server.workspace.files.download('a', target)).rejects.toBeInstanceOf(APIConnectionError);
    expect((await readdir(directory)).sort()).toEqual(['link', 'target']);
    expect((await stat(target)).size).toBe(5 * MiB);
  });
});

describe('uploads', () => {
  const size = 40 * MiB + 123;

  it('go up in parts from a local file', async () => {
    const { api, server } = fake();
    const local = join(directory, 'model.bin');
    await writeFile(local, content(size));
    const written = await server.workspace.files.upload(local, 'model.bin');
    expect(written.sha256).toBe(sha256(content(size)));
    expect(methods(server)).toEqual(['POST', 'PATCH', 'PATCH', 'PATCH']);
    expect(api.uploads.get('1')?.length).toBe(size);
    // A file: URL is a path as well, and small files need no upload.
    await writeFile(local, 'small');
    await server.workspace.files.upload(new URL(`file://${local}`), 'small');
    expect(api.files.get('small')).toEqual(new Uint8Array(Buffer.from('small')));
    expect(methods(server).at(-1)).toBe('PUT');
  });

  it('take a Blob, a stream and a generator', async () => {
    const { api, server } = fake();
    const { files } = server.workspace;
    server.maxRequestBodyBytes = 3000;
    const data = content(10_000);
    const chunks = async function* () {
      for (let start = 0; start < data.byteLength; start += 700) yield data.subarray(start, start + 700);
    };
    const generator = chunks();
    await files.upload(new Blob([data as BlobPart]), 'blob');
    await files.upload(new Blob([data as BlobPart]).stream(), 'stream');
    await files.upload(generator, 'generator');
    for (const name of ['blob', 'stream', 'generator']) expect(api.files.get(name)).toEqual(data);
    expect([...api.uploads.values()].map(({ length }) => length)).toEqual([10_000, undefined, undefined]);
    // Content in memory that is too large for one request goes the same way.
    await files.write('bytes', data);
    expect(api.files.get('bytes')).toEqual(data);
    expect(api.uploads.size).toBe(4);
  });

  it('ask how far they got after a broken connection, and send only the rest', async () => {
    const { api, server } = fake();
    const { files } = server.workspace;
    server.maxRequestBodyBytes = 4000;
    let patches = 0;
    const sent: number[] = [];
    server.before = ({ method, body, url }) => {
      if (method !== 'PATCH') return;
      patches += 1;
      sent.push(body.byteLength);
      if (patches === 2) {
        // A part of the second one arrives.
        api.append(api.uploads.get(url.pathname.split('/').at(-1)!)!, body.subarray(0, 1500));
        throw new TypeError('fetch failed');
      }
    };
    server.after = (response, { method }) => {
      // The answers to the third and to the last one are lost.
      if (method === 'PATCH' && (patches === 3 || patches === 4)) throw new TypeError('fetch failed');
      return response;
    };
    const written = await files.upload(new Blob([content(10_000) as BlobPart]), 'a');
    expect(written.sha256).toBe(sha256(content(10_000)));
    expect(sent).toEqual([4000, 4000, 2500, 2000, 0]);
  });

  it('do not take an answer that was cut off for a success', async () => {
    const { server } = fake();
    server.maxRequestBodyBytes = 4000;
    let patches = 0;
    server.before = async ({ method }) => {
      if (method === 'PATCH') patches += 1;
    };
    server.after = (response, { method }) => (method === 'PATCH' && patches === 1 ? new Response(null) : response);
    const written = await server.workspace.files.upload(new Blob([content(10_000) as BlobPart]), 'a');
    expect(written.sha256).toBe(sha256(content(10_000)));
    expect(methods(server)).toEqual(['POST', 'PATCH', 'HEAD', 'PATCH', 'PATCH']);
  });

  it('survive a session that expires on the way', async () => {
    const { server } = fake();
    server.maxRequestBodyBytes = 4000;
    let patches = 0;
    server.before = ({ method }) => {
      if (method === 'PATCH' && ++patches === 2) server.validFrom = 2;
    };
    const written = await server.workspace.files.upload(new Blob([content(10_000) as BlobPart]), 'a');
    expect(written.sha256).toBe(sha256(content(10_000)));
    expect(server.sessionRequests).toHaveLength(2);
  });

  it('are given up cleanly', async () => {
    const { api, server } = fake();
    server.maxRequestBodyBytes = 4000;
    const controller = new AbortController();
    server.before = ({ method }) => {
      if (method === 'PATCH') controller.abort(new Error('enough'));
    };
    const cancel = vi.fn();
    const source = new ReadableStream<Uint8Array>({ pull: (c) => c.enqueue(content(5000)), cancel });
    await expect(server.workspace.files.upload(source, 'a', { signal: controller.signal })).rejects.toThrow('enough');
    expect(methods(server)).toEqual(['POST', 'PATCH', 'DELETE']);
    expect(api.uploads.size).toBe(0);
    expect(cancel).toHaveBeenCalledOnce();
  });

  it('let go of the source when there is no session', async () => {
    const { server } = fake();
    server.sessionError = () => errorBody(409, 'invalid_state', 'x');
    const cancel = vi.fn();
    await expect(server.workspace.files.upload(new ReadableStream({ cancel }), 'a')).rejects.toBeInstanceOf(ConflictError);
    expect(cancel).toHaveBeenCalledOnce();
  });

  it('say so when the workspace lost what it had', async () => {
    const { api, server } = fake();
    server.maxRequestBodyBytes = 4000;
    server.before = ({ method }) => {
      if (method !== 'PATCH') return;
      api.uploads.clear();
      throw new TypeError('fetch failed');
    };
    await expect(
      server.workspace.files.upload(new Blob([content(10_000) as BlobPart]), 'a'),
    ).rejects.toMatchObject({ code: 'upload_lost' });
  });

  it('go in one stream where parts are not possible', async () => {
    const { api, server } = fake();
    api.resumable = false;
    const local = join(directory, 'large');
    await writeFile(local, content(size));
    const written = await server.workspace.files.upload(local, 'large');
    expect(written.sha256).toBe(sha256(content(size)));
    expect(methods(server)).toEqual(['POST', 'PUT']);
    // Not possible with a limit it does not fit into.
    server.maxRequestBodyBytes = 1000;
    server.validFrom = 2;
    await expect(server.workspace.files.upload(local, 'large')).rejects.toMatchObject({ reason: 'capability_unavailable' });
  });

  it('refuse a directory and a missing file', async () => {
    const { server } = fake();
    await expect(server.workspace.files.upload(directory, 'a')).rejects.toThrow('is a directory');
    await expect(server.workspace.files.upload(join(directory, 'nope'), 'a')).rejects.toThrow('ENOENT');
  });

  it('do not send the credential to another origin', async () => {
    const server = new FakeWorkspace({
      http: () => new Response(null, { status: 201, headers: { Location: 'https://evil.example/v1/files/uploads/1' } }),
    });
    server.maxRequestBodyBytes = 10;
    await expect(server.workspace.files.upload(new Blob(['x'.repeat(100)]), 'a')).rejects.toThrow('another origin');
    expect(server.requests.some(({ url }) => url.hostname === 'evil.example')).toBe(false);
  });
});

describe('Retry-After', () => {
  /** Answers the first request for each path with a refusal that asks to try again at once. */
  function busy(server: FakeWorkspace) {
    const seen = new Set<string>();
    server.after = (response, { method, url }) => {
      const call = `${method} ${url.pathname}`;
      if (method === 'HEAD' || seen.has(call)) return response;
      seen.add(call);
      const refusal = errorBody(503, 'unavailable', 'FAILURE_REASON_UNAVAILABLE', { retryable: true });
      refusal.headers.set('Retry-After', '0');
      return refusal;
    };
    return seen;
  }

  it('is honored inside a workspace, too', async () => {
    const api = new FakeFiles();
    const server = new FakeWorkspace({
      http: api.handle,
      rpc: (router) => router.service(FilesystemService, { stat: () => ({ entry: {} }) }),
    });
    server.maxRequestBodyBytes = 4000;
    const seen = busy(server);
    const timers = vi.spyOn(globalThis, 'setTimeout');
    await server.workspace.files.stat('/a');
    await server.workspace.files.write('small', 'a');
    await server.workspace.files.write('large', content(10_000));
    await server.workspace.files.read('small');
    // Without the header, the pause would be 125 to 500 ms.
    expect(timers.mock.calls.filter(([, ms = 0]) => ms > 0 && ms <= 500)).toEqual([]);
    timers.mockRestore();
    expect([...seen].map((call) => call.split(' ')[0])).toEqual(['POST', 'PUT', 'POST', 'PATCH', 'GET']);
  });
});

describe('directories', () => {
  const modifiedAt = { seconds: 1_800_000_000n, nanos: 250_000_000 };

  it('are listed, described, made, moved and removed', async () => {
    const calls: unknown[] = [];
    const entry = { path: '/app/a', name: 'a', type: EntryType.FILE, sizeBytes: 5n, mode: 0o644, uid: 1000, gid: 1000, modifiedAt };
    const link = { ...entry, path: '/app/b', name: 'b', type: EntryType.SYMLINK, symlinkTarget: 'a' };
    const server = new FakeWorkspace({
      rpc: (router) =>
        router.service(FilesystemService, {
          listDir: ({ path, depth, user }) => {
            calls.push(['list', path, depth, user]);
            return { entries: [entry, link, { ...entry, type: 42 as EntryType }] };
          },
          stat: ({ path }) => {
            if (path === 'nope') throw failure(Code.NotFound, 'NOT_FOUND');
            if (path === '/root') throw failure(Code.PermissionDenied, 'PERMISSION_DENIED');
            return { entry };
          },
          makeDir: ({ path, mode }) => {
            calls.push(['mkdir', path, mode]);
            return { entry: { ...entry, type: EntryType.DIRECTORY } };
          },
          move: ({ source, destination }) => {
            calls.push(['move', source, destination]);
            return { entry };
          },
          remove: ({ path, user }) => {
            calls.push(['remove', path, user]);
            return {};
          },
        }),
    });
    const { files } = server.workspace;
    const listed = await files.list('/app', { depth: 2, user: 'root' });
    expect(listed[0]).toEqual({
      path: '/app/a',
      name: 'a',
      type: 'file',
      size: 5,
      mode: 0o644,
      uid: 1000,
      gid: 1000,
      modifiedAt: new Date(1_800_000_000_250),
    });
    expect(listed[1]).toMatchObject({ type: 'symlink', symlinkTarget: 'a' });
    expect(listed[2]?.type).toBe('unknown_42');
    for (const depth of [0, 65, 1.5]) await expect(files.list('/app', { depth })).rejects.toThrow('from 1 to 64');
    expect(await files.exists('/app/a')).toBe(true);
    expect(await files.exists('nope')).toBe(false);
    await expect(files.exists('/root')).rejects.toMatchObject({ reason: 'permission_denied' });
    expect((await files.makeDir('/app/d', { mode: 0o700 })).type).toBe('directory');
    await files.move('/a', '/b');
    await files.remove('/b', { user: 'root' });
    expect(calls).toEqual([
      ['list', '/app', 2, 'root'],
      ['mkdir', '/app/d', 0o700],
      ['move', '/a', '/b'],
      ['remove', '/b', 'root'],
    ]);
  });

  it('are read again after a broken connection, but not changed again', async () => {
    let calls = 0;
    const server = new FakeWorkspace({
      rpc: (router) => router.service(FilesystemService, { stat: () => ({ entry: {} }), remove: () => ({}) }),
    });
    server.after = (response) => {
      if (calls++ % 2 === 0) throw new TypeError('fetch failed');
      return response;
    };
    await server.workspace.files.stat('/a');
    expect(calls).toBe(2);
    await expect(server.workspace.files.remove('/a')).rejects.toBeInstanceOf(APIConnectionError);
    expect(calls).toBe(3);
  });
});

describe('watch', () => {
  type WatchEvent =
    | { case: 'started'; value: object }
    | { case: 'heartbeat'; value: object }
    | { case: 'filesystem'; value: { type: FilesystemEventType; path: string } };

  const watching = (watchDir: (request: WatchDirRequest) => AsyncIterable<{ event: WatchEvent }>) =>
    new FakeWorkspace({ rpc: (router) => router.service(FilesystemService, { watchDir }) });

  it('reports changes until the loop is left', async () => {
    const server = watching(async function* ({ path, includeEntry }) {
      expect({ path, includeEntry }).toEqual({ path: '/app', includeEntry: true });
      yield { event: { case: 'started', value: {} } };
      yield { event: { case: 'heartbeat', value: {} } };
      yield { event: { case: 'filesystem', value: { type: FilesystemEventType.CREATE, path: '/app/a' } } };
      yield { event: { case: 'filesystem', value: { type: 99 as FilesystemEventType, path: '/app/b' } } };
      await new Promise(() => {});
    });
    const watcher = server.workspace.files.watch('/app');
    await watcher.ready;
    const events = [];
    for await (const event of watcher) {
      events.push(event);
      if (events.length === 2) break;
    }
    expect(events).toEqual([{ type: 'create', path: '/app/a' }, { type: 'unknown_99', path: '/app/b' }]);
  });

  it('ends quietly on close and loudly when the connection is lost', async () => {
    let end = () => {};
    const server = watching(async function* () {
      yield { event: { case: 'started', value: {} } };
      await new Promise<void>((resolve) => (end = resolve));
    });
    const watcher = server.workspace.files.watch('/app');
    await watcher.ready;
    setTimeout(() => watcher.close(), 10);
    for await (const _ of watcher) throw new Error('nothing happened');

    const other = server.workspace.files.watch('/app');
    await other.ready;
    setTimeout(() => end(), 10);
    await expect((async () => {
      for await (const _ of other) throw new Error('nothing happened');
    })()).rejects.toBeInstanceOf(APIConnectionError);
  });

  it('fails for a directory that does not exist', async () => {
    const server = watching(async function* () {
      throw failure(Code.NotFound, 'NOT_FOUND');
    });
    const watcher = server.workspace.files.watch('/nope');
    await expect(watcher.ready).rejects.toBeInstanceOf(NotFoundError);
    await expect((async () => {
      for await (const _ of watcher);
    })()).rejects.toBeInstanceOf(NotFoundError);
  });
});
