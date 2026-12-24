import { execFile } from 'node:child_process';
import { chmod, mkdir, mkdtemp, readFile, readlink, readdir, rm, stat, symlink, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { inspect, promisify } from 'node:util';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { archiveDirectory, isIgnored, parseIgnoreFile } from '../src/build-context';
import { Kibotos, UnexpectedStatusError, type Build, type BuildOptions } from '../src/index';
import { tarHeader } from '../src/tar';
import { createMockFetch, errorResponse, jsonResponse } from './helpers';

const run = promisify(execFile);
let directory: string;

beforeEach(async () => {
  directory = await mkdtemp(join(tmpdir(), 'kibotos-sdk-'));
});

afterEach(() => rm(directory, { recursive: true, force: true }));

async function create(files: Record<string, string>): Promise<void> {
  for (const [name, content] of Object.entries(files)) {
    await mkdir(dirname(join(directory, name)), { recursive: true });
    await writeFile(join(directory, name), content);
  }
}

/** Unpacks an archive with the tar of the system and lists what is in it. */
async function unpack(chunks: AsyncIterable<Uint8Array>): Promise<{ target: string; names: string[] }> {
  const parts: Uint8Array[] = [];
  for await (const chunk of chunks) parts.push(chunk);
  const target = join(directory, '..', `${directory.split('/').at(-1)}-unpacked`);
  await rm(target, { recursive: true, force: true });
  await mkdir(target);
  await writeFile(`${target}.tar`, Buffer.concat(parts));
  await run('tar', ['-xpf', `${target}.tar`, '-C', target]);
  await rm(`${target}.tar`);
  return { target, names: await list(target) };
}

/** Everything below a directory. The tar of macOS writes `ü` in two characters. */
async function list(path: string): Promise<string[]> {
  return (await readdir(path, { recursive: true })).map((name) => name.normalize('NFC')).sort();
}

describe('the ignore file', () => {
  it.each<[string, string[], string[]]>([
    ['node_modules', ['node_modules', 'node_modules/a/b'], ['src/node_modules', 'node_modules2']],
    ['**/node_modules', ['node_modules', 'src/a/node_modules/b'], ['src/node_modules2']],
    ['*.log', ['a.log'], ['logs/a.log', 'a.log2']],
    ['**/*.log', ['a.log', 'logs/x/a.log'], ['a.txt']],
    ['/dist/', ['dist', 'dist/a'], ['src/dist']],
    ['a?c', ['abc'], ['ac', 'a/c']],
    ['src/[ab].ts', ['src/a.ts'], ['src/c.ts']],
    ['docs/**', ['docs/a', 'docs/a/b'], ['docs']],
    ['*\n!README.md\n!src', ['a', 'b/c'], ['README.md', 'src/a']],
    ['# a\n\n  b  ', ['b'], ['a', '# a']],
    ['a.b+c', ['a.b+c'], ['axb+c', 'a.bbc']],
  ])('%j', (content, ignored, kept) => {
    const rules = parseIgnoreFile(content);
    for (const path of ignored) expect(isIgnored(path, rules), path).toBe(true);
    for (const path of kept) expect(isIgnored(path, rules), path).toBe(false);
  });
});

describe('the archive of a directory', () => {
  it('is what tar unpacks to the same files', async () => {
    const long = `${'long-directory-name/'.repeat(8)}file-ü.txt`;
    await create({ Containerfile: 'FROM alpine', 'src/run.sh': '#!/bin/sh', 'src/empty': '', [long]: 'x'.repeat(700) });
    await chmod(join(directory, 'src/run.sh'), 0o755);
    await symlink('src/run.sh', join(directory, 'link'));
    await symlink('a/'.repeat(80), join(directory, 'long-link'));
    await mkdir(join(directory, 'empty-directory'));

    const { target, names } = await unpack(archiveDirectory(directory));
    expect(names).toEqual(await list(directory));
    expect(await readFile(join(target, long), 'utf8')).toBe('x'.repeat(700));
    expect((await stat(join(target, 'src/run.sh'))).mode & 0o777).toBe(0o755);
    expect(await readlink(join(target, 'link'))).toBe('src/run.sh');
    expect(await readlink(join(target, 'long-link'))).toBe('a/'.repeat(80));
    await rm(target, { recursive: true });
  });

  it('leaves out what is ignored, but not what the build itself needs', async () => {
    await create({
      '.dockerignore': '*\n!src/keep.ts\n',
      'build/Containerfile.prod': '',
      Dockerfile: '',
      'src/keep.ts': '',
      'src/drop.ts': '',
      'other/a': '',
    });
    const { target, names } = await unpack(archiveDirectory(directory, './build/Containerfile.prod'));
    expect(names).toEqual(['.dockerignore', 'Dockerfile', 'build', 'build/Containerfile.prod', 'src', 'src/keep.ts']);
    await rm(target, { recursive: true });
  });

  // The SDKs for Python and Go have the same test.
  it.each<[string, Record<string, string>, string | undefined, string[]]>([
    [
      'the one of the Containerfile',
      { 'deploy/app': '', 'deploy/app.dockerignore': 'a', '.containerignore': 'b', '.dockerignore': 'c' },
      'deploy/app',
      ['a'],
    ],
    [
      'the one of the default Containerfile',
      {
        Containerfile: '',
        Dockerfile: '',
        'Containerfile.dockerignore': 'a',
        'Dockerfile.dockerignore': 'b',
        '.containerignore': 'c',
      },
      undefined,
      ['a'],
    ],
    [
      'the one of the default Dockerfile',
      { Dockerfile: '', 'Dockerfile.dockerignore': 'a', '.containerignore': 'b', '.dockerignore': 'c' },
      undefined,
      ['a'],
    ],
    [
      'not the one of another Containerfile',
      { 'deploy/app': '', Dockerfile: '', 'Dockerfile.dockerignore': 'a', '.containerignore': 'b' },
      'deploy/app',
      ['b'],
    ],
    ['.containerignore', { Dockerfile: '', '.containerignore': 'b', '.dockerignore': 'c' }, undefined, ['b']],
    ['.dockerignore', { Dockerfile: '', '.dockerignore': 'c' }, undefined, ['c']],
    ['an empty one', { Dockerfile: '', '.containerignore': '', '.dockerignore': 'c' }, undefined, []],
    ['what the build needs', { 'deploy/app': '', 'deploy/app.dockerignore': '*' }, './deploy/app', ['a', 'b', 'c']],
  ])('uses the ignore file: %s', async (_, files, containerfile, leftOut) => {
    await create({ a: '', b: '', c: '', ...files });
    const { target, names } = await unpack(archiveDirectory(directory, containerfile));
    const want = ['a', 'b', 'c', ...Object.keys(files)].filter((name) => !leftOut.includes(name));
    expect(names.filter((name) => name !== 'deploy')).toEqual(want.sort());
    await rm(target, { recursive: true });
  });

  it('is refused for a file', async () => {
    await create({ a: '' });
    await expect(archiveDirectory(join(directory, 'a')).next()).rejects.toThrow('is not a directory');
  });

  it('holds files larger than the size field', () => {
    const blocks = [...tarHeader({ name: 'a', type: 'file', mode: 0o644, mtime: 0, size: 9 * 1024 ** 3 })];
    expect(new TextDecoder().decode(blocks[1])).toBe(`${19} size=${9 * 1024 ** 3}\n`);
    expect(blocks.every(({ byteLength }, index) => index === 1 || byteLength === 512 || index === 2)).toBe(true);
    expect((blocks[1]!.byteLength + blocks[2]!.byteLength) % 512).toBe(0);
  });
});

describe('builds', () => {
  const build = (status: string, extra: Partial<Build> = {}) => jsonResponse({ id: 'bld_1', kind: 'template', status, ...extra });

  interface Script {
    ended?: Response;
    uploads?: Response[];
    starts?: Response[];
    /** What the API says about the build when it is read. */
    current?: Response;
  }

  /** The API and the storage for one build. */
  function fake({ ended, uploads = [], starts = [], current }: Script = {}) {
    const archive: Uint8Array[] = [];
    const mock = createMockFetch(async ({ method, parsedUrl, init, headers }) => {
      const path = parsedUrl.pathname;
      if (parsedUrl.hostname === 'storage.example.com') {
        expect(headers.get('Authorization')).toBe('Bearer upload-secret');
        archive.push(new Uint8Array(await new Response(init!.body).arrayBuffer()));
        return jsonResponse({ path: '/a', size_bytes: archive.at(-1)!.byteLength, sha256: '' });
      }
      expect(headers.get('Authorization')).toBe('Bearer kb_test');
      if (path === '/v1/builds' && method === 'POST') return build('preparing');
      if (path === '/v1/builds/bld_1' && method === 'GET') return current?.clone() ?? build('preparing');
      if (path.endsWith('/upload')) {
        return (
          uploads.shift() ??
          jsonResponse({
            url: 'https://storage.example.com/upload?path=context',
            credential: 'upload-secret',
            expires_at: '2030-01-01T00:00:00Z',
            max_request_body_bytes: 0,
          })
        );
      }
      if (path.endsWith('/start')) return starts.shift() ?? build('building');
      if (path.endsWith('/cancel')) return build('canceled');
      if (path.endsWith('/logs')) {
        const offset = Number(parsedUrl.searchParams.get('offset') ?? 0);
        const log = 'step 1\nstep 2\n';
        const data = log.slice(offset, offset + 7);
        return jsonResponse({ data, next_offset: offset + data.length, complete: offset + data.length >= log.length });
      }
      if (path.endsWith('/wait')) {
        return ended?.clone() ?? build('succeeded', { result: { id: 'tpl_1', revision: 'rev_1' } } as Partial<Build>);
      }
      return jsonResponse({ id: path.split('/').at(-1), name: 'tools' });
    });
    const kibotos = new Kibotos({ apiKey: 'kb_test', baseUrl: 'https://api.example.com', fetch: mock.fetch });
    const calls = () => mock.requests.map(({ method, parsedUrl }) => `${method} ${parsedUrl.pathname}`);
    return { ...mock, kibotos, archive, calls };
  }

  it('go from a directory to a template', async () => {
    await create({ Containerfile: 'FROM alpine' });
    const { kibotos, archive, calls, requests } = fake();
    const log: string[] = [];
    const template = await kibotos.templates.build(
      { directory, name: 'tools', build_args: { A: '1' }, target: 'final', secrets: { token: 'hunter22' } } as never,
      { onLog: (text) => log.push(text), onBuild: ({ id, status }) => log.push(`${id} ${status}`) },
    );
    expect(template).toMatchObject({ id: 'tpl_1', name: 'tools', revision: { id: 'rev_1' } });
    expect(log).toEqual(['bld_1 preparing', 'step 1\n', 'step 2\n']);
    expect(calls()).toEqual([
      'POST /v1/builds',
      'POST /v1/builds/bld_1/upload',
      'PUT /upload',
      'POST /v1/builds/bld_1/start',
      'GET /v1/builds/bld_1/logs',
      'GET /v1/builds/bld_1/logs',
      'GET /v1/builds/bld_1/wait',
      'GET /v1/templates/tpl_1',
      'GET /v1/templates/tpl_1/revisions/rev_1',
    ]);
    expect(requests[0]!.body).toEqual({
      kind: 'template',
      name: 'tools',
      source: { type: 'archive', build_args: { A: '1' }, target: 'final' },
    });
    expect(requests[3]!.body).toEqual({ secrets: { token: 'hunter22' } });
    const { names, target } = await unpack((async function* () { yield archive[0]!; })());
    expect(names).toEqual(['Containerfile']);
    await rm(target, { recursive: true });
  });

  it('from an image need no upload', async () => {
    const { kibotos, calls, requests } = fake();
    const registry_logins = [{ registry: 'ghcr.io', username: 'octocat', password: 'hunter22' }];
    await kibotos.packs.build({ image: 'alpine:3', name: 'tools', registry_logins } as never);
    expect(requests[0]!.body).toEqual({ kind: 'pack', name: 'tools', source: { type: 'image', image: 'alpine:3' } });
    expect(requests[1]!.body).toEqual({ registry_logins });
    expect(calls().slice(1)).toEqual([
      'POST /v1/builds/bld_1/start',
      'GET /v1/builds/bld_1/wait',
      'GET /v1/packs/tpl_1',
      'GET /v1/packs/tpl_1/revisions/rev_1',
    ]);
  });

  it('from an image leave it to the API to refuse what is for a Containerfile', async () => {
    const { kibotos, requests } = fake();
    const source = { image: 'alpine:3', containerfile: 'a', target: 'b', build_args: { C: 'd' } };
    await kibotos.packs.build({ ...source, name: 'tools' } as never);
    expect(requests[0]!.body).toEqual({ kind: 'pack', name: 'tools', source: { type: 'image', ...source } });
  });

  it('wait until they are ready for the archive and the start', async () => {
    vi.useFakeTimers();
    try {
      // More often than a request is repeated.
      const notReady = () => Array.from({ length: 6 }, () => errorResponse(408, 'wait_timeout', 'Not ready'));
      const { kibotos, archive, calls } = fake({ uploads: notReady(), starts: notReady() });
      const uploading = kibotos.builds.upload('bld_1', new Blob(['archive']));
      await vi.advanceTimersByTimeAsync(60_000);
      await uploading;
      expect(calls()).toEqual([...Array<string>(7).fill('POST /v1/builds/bld_1/upload'), 'PUT /upload']);
      expect(new TextDecoder().decode(archive[0])).toBe('archive');
      const starting = kibotos.builds.start('bld_1');
      await vi.advanceTimersByTimeAsync(60_000);
      expect((await starting).status).toBe('building');
      expect(calls().slice(8)).toEqual(Array(7).fill('POST /v1/builds/bld_1/start'));
    } finally {
      vi.useRealTimers();
    }
  });

  it('say why they failed', async () => {
    const failure = { code: 'build_failed', message: 'RUN make exited with 2', retryable: false };
    const { kibotos } = fake({ ended: build('failed', { failure } as Partial<Build>) });
    const error = await kibotos.templates.build({ archive: new Blob(['x']) } as never).catch((e: unknown) => e);
    expect(error).toBeInstanceOf(UnexpectedStatusError);
    expect((error as UnexpectedStatusError).message).toBe('Build bld_1 failed (build_failed): RUN make exited with 2');
    expect((error as UnexpectedStatusError).resource).toMatchObject({ kind: 'build', build: { id: 'bld_1', status: 'failed' } });
  });

  describe('that end before they have the archive', () => {
    const refused = () => errorResponse(409, 'invalid_state', 'The build no longer takes an archive.');
    const start = (current: Response | undefined, options?: BuildOptions) => {
      const server = fake({ uploads: [refused()], current });
      const building = server.kibotos.templates.build({ archive: new Blob(['x']) } as never, options);
      return { ...server, error: building.then(() => undefined, (e: unknown) => e as Error) };
    };

    it('say why they failed', async () => {
      const failure = { code: 'capacity_unavailable', message: 'The zone has no capacity', retryable: true };
      const { calls, error } = start(build('failed', { failure } as Partial<Build>));
      expect(await error).toBeInstanceOf(UnexpectedStatusError);
      expect(await error).toMatchObject({
        message: 'Build bld_1 failed (capacity_unavailable): The zone has no capacity',
        retryable: true,
        resource: { kind: 'build', failure },
        cause: { code: 'invalid_state' },
      });
      expect(calls()).toEqual(['POST /v1/builds', 'POST /v1/builds/bld_1/upload', 'GET /v1/builds/bld_1']);
    });

    it('say that they were canceled', async () => {
      expect(await start(build('canceled')).error).toMatchObject({ message: 'Build bld_1 is canceled' });
    });

    it.each([
      ['go on', () => build('preparing')],
      ['cannot be read', () => errorResponse(403, 'permission_denied', 'No')],
    ])('are canceled if they %s', async (_, current) => {
      const { calls, error } = start(current());
      expect(await error).toMatchObject({ code: 'invalid_state' });
      expect(calls().slice(-2)).toEqual(['GET /v1/builds/bld_1', 'POST /v1/builds/bld_1/cancel']);
    });

    it('do not hide an abort or an error of the caller', async () => {
      const controller = new AbortController();
      const aborted = start(build('failed'), {
        signal: controller.signal,
        onBuild: () => controller.abort(new Error('enough')),
      });
      expect(await aborted.error).toMatchObject({ message: 'enough' });
      const thrown = start(build('failed'), {
        onBuild: () => {
          throw new Error('a mistake in the callback');
        },
      });
      expect(await thrown.error).toMatchObject({ message: 'a mistake in the callback' });
      for (const { calls } of [aborted, thrown]) expect(calls()).toEqual(['POST /v1/builds', 'POST /v1/builds/bld_1/cancel']);
    });
  });

  it('do not show the secrets when they cannot start', async () => {
    const { kibotos, calls } = fake({ starts: [errorResponse(400, 'invalid_request', 'A secret is too short')] });
    const error: unknown = await kibotos.templates
      .build({ image: 'a', secrets: { token: 'hunter22' } } as never)
      .catch((error: unknown) => error);
    expect(error).toMatchObject({ code: 'invalid_request' });
    expect(inspect(error, { depth: 20, showHidden: true }) + JSON.stringify(error)).not.toContain('hunter22');
    expect(calls().at(-1)).toBe('POST /v1/builds/bld_1/cancel');
  });

  it('are canceled when the caller aborts or the upload fails', async () => {
    const { kibotos, calls } = fake({ uploads: [errorResponse(409, 'invalid_state', 'Too late')] });
    await expect(kibotos.templates.build({ archive: new Blob(['x']) } as never)).rejects.toThrow('Too late');
    expect(calls().at(-1)).toBe('POST /v1/builds/bld_1/cancel');

    const other = fake();
    const controller = new AbortController();
    await expect(
      other.kibotos.templates.build({ image: 'a' } as never, {
        signal: controller.signal,
        onLog: () => controller.abort(new Error('enough')),
      }),
    ).rejects.toThrow('enough');
    expect(other.calls().at(-1)).toBe('POST /v1/builds/bld_1/cancel');
  });
});
