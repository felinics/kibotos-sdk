/** Every public method of the SDK against a deployment. See `deployment.ts` for its settings. */
import { createHash, randomBytes } from 'node:crypto';
import { mkdir, mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { connect } from 'node:net';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import {
  CommandError,
  ConflictError,
  KibotosError,
  NotFoundError,
  PermissionDeniedError,
  UnexpectedStatusError,
  Workspace,
  isNotFound,
  type Build,
  type Connection,
  type OutputChunk,
  type Process,
} from '@kibotos/sdk';
import { getWorkspace, listWorkspaces } from '@kibotos/sdk/api';
import { EntryType } from '@kibotos/sdk/rpc';
import { afterAll, beforeAll, describe, expect, it, type TestContext } from 'vitest';
import {
  atTheEnd,
  cancelBuild,
  cleanUp,
  controlUrl,
  kibotos,
  labels,
  log,
  missedMethods,
  removeCatalogItem,
  removeWhenFree,
  reportMethods,
  run,
  settings,
  skip,
} from './deployment';
import { startServices, type Services } from './services';

const MiB = 1024 * 1024;
const sha256 = (data: Uint8Array) => createHash('sha256').update(data).digest('hex');
const sh = (script: string): string[] => ['sh', '-c', script];
const text = (chunks: OutputChunk[]) => new TextDecoder().decode(Buffer.concat(chunks.map(({ data }) => data)));

let ws: Workspace;
let local: string;
let services: Services | undefined;

beforeAll(async () => {
  local = await mkdtemp(join(tmpdir(), 'kibotos-e2e-'));
  ws = await kibotos.workspaces.create({
    name: run,
    labels,
    template: settings.template,
    resources: { vcpus: 2, memory_mib: 4096 },
    timeout: { seconds: 3600, action: 'stop' },
  });
  atTheEnd(`workspace ${ws.id}`, () => ws.delete());
  services = await startServices(ws);
});

afterAll(async () => {
  await rm(local, { recursive: true, force: true });
  await cleanUp();
  reportMethods();
});

/** Reads output until it contains something. */
async function readUntil(process: Process, wanted: string): Promise<string> {
  const chunks: OutputChunk[] = [];
  for await (const chunk of process.output) {
    chunks.push(chunk);
    if (text(chunks).includes(wanted)) return text(chunks);
  }
  throw new Error(`${JSON.stringify(wanted)} is not in ${JSON.stringify(text(chunks))}`);
}

describe.concurrent('processes', () => {
  it('exec returns what a command wrote and how it ended', async () => {
    const result = await ws.exec(sh('echo "grüße $MODE"; pwd; echo oops >&2; exit 3'), { cwd: '/tmp', env: { MODE: 'test' } });
    expect(result).toMatchObject({
      stdout: 'grüße test\n/tmp\n',
      stderr: 'oops\n',
      exitCode: 3,
      signal: null,
      terminationReason: 'exited',
      truncated: false,
    });
    expect((await ws.exec(['id', '-u'], { user: 'root' })).stdout).toBe('0\n');
    // A directory without a slash in front is one in the home directory.
    const { path: home } = await ws.files.makeDir(`${run}-cwd`);
    expect((await ws.exec(['pwd'], { cwd: `${run}-cwd` })).stdout).toBe(`${home}\n`);
    await expect(ws.exec(sh('echo broken >&2; exit 4'), { check: true })).rejects.toThrow(CommandError);
  });

  it('exec moves much data both ways', async () => {
    const input = randomBytes(3 * MiB);
    const { stdoutBytes, truncated } = await ws.exec(['cat'], { stdin: input });
    expect(truncated).toBe(false);
    expect(sha256(stdoutBytes)).toBe(sha256(input));
    const cut = await ws.exec(['head', '-c', '100000', '/dev/zero'], { maxOutputBytes: 1000 });
    expect([cut.stdoutBytes.byteLength, cut.truncated, cut.exitCode]).toEqual([1000, true, 0]);
  });

  it('exec ends a command that takes too long', async () => {
    const result = await ws.exec(['sleep', '60'], { timeoutMs: 500 });
    expect(result.terminationReason).toBe('timed_out');
    const controller = new AbortController();
    setTimeout(() => controller.abort(new Error('enough')), 500);
    await expect(ws.exec(['sleep', '60'], { signal: controller.signal })).rejects.toThrow('enough');
  });

  it('spawn streams output and takes input', async () => {
    const cat = await ws.spawn(['cat'], { stdin: true });
    expect(cat.pid).toBeGreaterThan(0);
    await cat.write('one\n');
    expect(await readUntil(cat, 'one\n')).toBe('one\n');
    await cat.write(new TextEncoder().encode('two\n'));
    await cat.closeStdin();
    const rest: OutputChunk[] = [];
    for await (const chunk of cat.output) rest.push(chunk);
    expect(text(rest)).toBe('two\n');
    expect(rest[0]).toMatchObject({ stream: 'stdout', offset: 4 });
    expect(await cat.wait()).toEqual({ exitCode: 0, signal: null, terminationReason: 'exited' });
    expect(cat.offsets).toEqual({ stdout: 8, stderr: 0 });
  });

  it('spawn keeps the two streams apart and in order', async () => {
    const process = await ws.spawn(sh('echo a; echo b >&2; sleep 0.1; echo c'));
    const chunks: OutputChunk[] = [];
    for await (const chunk of process.output) chunks.push(chunk);
    expect(text(chunks.filter(({ stream }) => stream === 'stdout'))).toBe('a\nc\n');
    expect(text(chunks.filter(({ stream }) => stream === 'stderr'))).toBe('b\n');
  });

  it('spawn with a terminal can be resized', async () => {
    const shell = await ws.spawn(['sh'], { pty: { rows: 24, columns: 80 } });
    await shell.write('stty size\n');
    await readUntil(shell, '24 80');
    await shell.resize({ rows: 40, columns: 120 });
    await shell.write('stty size\n');
    await readUntil(shell, '40 120');
    await shell.write('exit 5\n');
    expect((await shell.wait()).exitCode).toBe(5);
  });

  it('signals end a process', async () => {
    const polite = await ws.spawn(['sleep', '60']);
    await polite.signal('SIGTERM');
    expect(await polite.wait()).toMatchObject({ signal: 15, terminationReason: 'signaled' });
    const stubborn = await ws.spawn(sh("trap '' TERM; echo ready; sleep 60; sleep 60"));
    await readUntil(stubborn, 'ready');
    await stubborn.kill();
    expect(await stubborn.wait()).toMatchObject({ signal: 9 });
    // Whoever is late does no harm.
    await stubborn.kill();
  });

  it('a process goes on without its client, and another one can take over', async () => {
    const first = await ws.spawn(sh('echo before; cat'), { stdin: true });
    await readUntil(first, 'before\n');
    const { id, pid, offsets } = first;
    first.detach();

    const other = kibotos.workspaces.ref(ws.id);
    const second = await other.attach(id, { resumeFrom: offsets });
    expect(second.pid).toBe(pid);
    await second.write('after\n');
    expect(await readUntil(second, 'after\n')).toBe('after\n');

    // A third one, by the PID and from the beginning. The second one is told.
    const third = await other.attach(pid, { resumeFrom: { stdout: 0, stderr: 0 } });
    await expect(second.wait()).rejects.toBeInstanceOf(ConflictError);
    expect(await readUntil(third, 'after\n')).toBe('before\nafter\n');
    await third.closeStdin();
    expect((await third.wait()).exitCode).toBe(0);
    await expect(other.attach('00000000000000ff')).rejects.toBeInstanceOf(NotFoundError);
  });
});

describe.concurrent('files', () => {
  it('are written and read', async () => {
    const path = `/tmp/${run}/a/config.json`;
    const written = await ws.files.write(path, '{"debug": true}', { mode: 0o640 });
    expect(written).toEqual({ path, size: 15, sha256: sha256(Buffer.from('{"debug": true}')) });
    expect(await ws.files.readText(path)).toBe('{"debug": true}');
    expect(new TextDecoder().decode(await ws.files.read(path))).toBe('{"debug": true}');
    const part = await ws.files.stream(path, { offset: 2, length: 5 });
    expect(part).toMatchObject({ length: 5, size: 15, etag: expect.any(String) });
    expect(await new Response(part.body).text()).toBe('debug');
    expect((await ws.files.stream(path)).etag).toBe(part.etag);
    const entry = await ws.files.stat(path);
    expect(entry).toMatchObject({ path, name: 'config.json', type: 'file', size: 15, mode: 0o640 });
    expect(Math.abs(entry.modifiedAt.getTime() - Date.now())).toBeLessThan(10 * 60_000);
    await expect(ws.files.write(path, 'x', { createOnly: true })).rejects.toBeInstanceOf(ConflictError);
    await expect(ws.files.read('/tmp/there-is-no-such-file')).rejects.toBeInstanceOf(NotFoundError);
  });

  it('belong to the user who writes them', async () => {
    const path = `/tmp/${run}-root.txt`;
    await ws.files.write(path, 'root', { user: 'root' });
    expect((await ws.files.stat(path)).uid).toBe(0);
    await ws.files.remove(path, { user: 'root' });
    expect(await ws.files.exists(path)).toBe(false);
    // Without a slash in front, a path starts at the home directory.
    const { path: home } = await ws.files.write(`${run}.txt`, 'home');
    expect(await ws.files.exists(home)).toBe(true);
    expect((await ws.exec(sh(`cat ~/${run}.txt || cat ${home}`))).stdout).toBe('home');
  });

  it('directories are made, listed, moved and removed', async () => {
    const root = `/tmp/${run}-tree`;
    expect(await ws.files.makeDir(`${root}/a/b`, { mode: 0o700 })).toMatchObject({ type: 'directory', mode: 0o700 });
    await ws.files.write(`${root}/a/b/c.txt`, 'c');
    const paths = async (depth?: number) => (await ws.files.list(root, { depth })).map(({ path }) => path.slice(root.length));
    expect(await paths()).toEqual(['/a']);
    expect(await paths(3)).toEqual(['/a', '/a/b', '/a/b/c.txt']);
    expect((await ws.files.move(`${root}/a/b/c.txt`, `${root}/d.txt`)).path).toBe(`${root}/d.txt`);
    expect(await paths(3)).toEqual(['/a', '/a/b', '/d.txt']);
    await ws.files.remove(root);
    expect(await ws.files.exists(root)).toBe(false);
  });

  it('large ones go up and down', async () => {
    const content = randomBytes(24 * MiB + 11);
    const source = join(local, 'model.bin');
    const target = join(local, 'copy.bin');
    const remote = `/tmp/${run}-model.bin`;
    await writeFile(source, content);
    expect(await ws.files.upload(source, remote)).toEqual({ path: remote, size: content.length, sha256: sha256(content) });
    await ws.files.download(remote, target, { user: 'root' });
    expect(sha256(await readFile(target))).toBe(sha256(content));
    // From a stream whose length nobody knows.
    const chunks = async function* () {
      for (let start = 0; start < content.length; start += 700_001) yield content.subarray(start, start + 700_001);
    };
    expect((await ws.files.upload(chunks(), `${remote}-root`, { user: 'root', mode: 0o600, createOnly: true })).sha256).toBe(sha256(content));
    expect((await ws.files.upload(new Blob([content.subarray(0, 5 * MiB)]), remote)).size).toBe(5 * MiB);
    // From memory, above what one request may carry in many deployments.
    expect((await ws.files.write(remote, content)).sha256).toBe(sha256(content));
    await ws.files.remove(remote);
  });

  it('changes are reported', async () => {
    const directory = `/tmp/${run}-watched`;
    await ws.files.makeDir(directory);
    const watcher = ws.files.watch(directory);
    await watcher.ready;
    await ws.files.write(`${directory}/new.txt`, 'new');
    const seen = [];
    for await (const event of watcher) {
      seen.push(event);
      if (event.path === `${directory}/new.txt`) break;
    }
    expect(['create', 'rename', 'write', 'chmod']).toContain(seen.at(-1)!.type);

    const other = ws.files.watch(directory);
    await other.ready;
    other.close();
    for await (const _ of other) throw new Error('closed watchers report nothing');
  });
});

describe.concurrent('sessions', () => {
  it('can be opened next to the one of the workspace', async () => {
    const session = await ws.openSession();
    const own = await ws.session.credential();
    const opened = await session.credential();
    expect(opened).toMatchObject({ workspace_id: ws.id, generation: own.generation });
    expect(opened.id).not.toBe(own.id);
    expect(new Date(opened.expires_at).getTime()).toBeGreaterThan(Date.now());

    expect((await session.exec(['echo', 'hello'])).stdout).toBe('hello\n');
    await session.files.write('session/a.txt', 'from a session');
    expect(await ws.files.readText('session/a.txt')).toBe('from a session');

    const renewed = await session.renew();
    expect(renewed.id).not.toBe(opened.id);
    expect(await session.credential()).toBe(renewed);
    expect(await ws.session.credential()).toBe(own);
  });

  it('send requests of the caller', async () => {
    await ws.files.write('/tmp/session-fetch/a.txt', 'content');
    const path = `/v1/files?${new URLSearchParams({ path: '/tmp/session-fetch/a.txt' })}`;
    const response = await ws.session.fetch(path, { headers: { Range: 'bytes=0-2' } });
    expect([response.status, await response.text()]).toEqual([206, 'con']);
    expect((await ws.session.fetch(`${path}.missing`)).status).toBe(404);
  });

  it('call the services of the platform', async () => {
    const session = await ws.openSession();
    await ws.files.write('/tmp/session-rpc/a.txt', 'content');
    const { entries } = await session.rpc.filesystem.listDir({ path: '/tmp/session-rpc', depth: 1 });
    expect(entries.map(({ name, type }) => [name, type])).toEqual([['a.txt', EntryType.FILE]]);
    const output: Uint8Array[] = [];
    for await (const { event } of session.rpc.processes.start({ argv: ['echo', 'hello'], mode: { case: 'pipe', value: {} } })) {
      if (event.case === 'output') output.push(event.value.data);
    }
    expect(Buffer.concat(output).toString()).toBe('hello\n');
  });

  it('have a credential for each service', async () => {
    const target = { tcp_family: 'ipv4', tcp_port: 8080 } as const;
    const forPort = await ws.session.credential(target);
    expect(forPort.scopes).toContain('services:connect');
    expect(forPort.credential).not.toBe((await ws.session.credential()).credential);
  });
});

it('operations of the API can be called directly', async () => {
  const workspace = await kibotos.call(getWorkspace, { path: { id: ws.id } });
  expect(workspace.id).toBe(ws.id);
  const page = await kibotos.call(listWorkspaces, { query: { limit: 1 } });
  expect(page.data).toHaveLength(1);
  await expect(kibotos.call(getWorkspace, { path: { id: `${ws.id}x` } })).rejects.toBeInstanceOf(KibotosError);
});

describe.concurrent('services', () => {
  const needServices = (context: TestContext, methods: string[]): Services =>
    services ?? skip(context, 'nothing listens in the workspace, and it has no python3 to start something', methods);

  /** Sends something to an echo service and expects it back. */
  const expectEcho = async (connection: Connection): Promise<void> => {
    const data = randomBytes(2 * MiB);
    const received = new Response(connection.readable).arrayBuffer();
    const writer = connection.writable.getWriter();
    await writer.write(data);
    await writer.close();
    expect(sha256(new Uint8Array(await received))).toBe(sha256(data));
  };

  it('connect reaches a port', async (context) => {
    const { echo } = needServices(context, ['Workspace.connect']);
    await expectEcho(await ws.connect(echo));
    await expect(ws.connect(64999)).rejects.toThrow();
  });

  it('connectSocket reaches a socket of the system', async (context) => {
    const { socket } = needServices(context, []);
    if ('problem' in socket) skip(context, socket.problem);
    else await expectEcho(await ws.connectSocket(socket.path));
  });

  it('connectSocket reaches no other socket', async () => {
    await expect(ws.connectSocket('/tmp/other.sock')).rejects.toBeInstanceOf(PermissionDeniedError);
  });

  it('forwardPort makes a port a local one', async (context) => {
    const { http, echo } = needServices(context, ['Workspace.forwardPort', 'PortForward.close']);
    const tunnel = await ws.forwardPort(http);
    try {
      const answers = await Promise.all([1, 2, 3].map(() => fetch(`http://${tunnel.host}:${tunnel.localPort}/`)));
      for (const answer of answers) expect(await answer.text()).toMatch(/^hello/);
    } finally {
      await tunnel.close();
    }
    await expect(fetch(`http://127.0.0.1:${tunnel.localPort}/`)).rejects.toThrow();

    // One side can end before the other, as in `echo hi | nc`.
    const raw = await ws.forwardPort(echo);
    const socket = connect({ port: raw.localPort, host: '127.0.0.1', allowHalfOpen: true });
    socket.end('hello');
    const chunks: Buffer[] = [];
    for await (const chunk of socket) chunks.push(chunk as Buffer);
    expect(Buffer.concat(chunks).toString()).toBe('hello');
    await raw.close();
  });

  it('expose gives a port a public address', async (context) => {
    const { http } = needServices(context, ['Workspace.expose', 'Workspace.exposures', 'ExposuresResource.*']);
    const exposure = await ws.expose(http, { ttlSeconds: 600 });
    expect(exposure).toMatchObject({ workspace_id: ws.id, port: http, url: expect.stringMatching(/^https?:\/\//) });
    const second = await ws.expose(http, { ttlSeconds: 300 });
    const ids = [exposure.id, second.id].sort();
    expect((await ws.exposures()).map(({ id }) => id).sort()).toEqual(ids);
    const listed: string[] = [];
    for await (const { id } of kibotos.exposures.iterate(ws.id, { limit: 1 })) listed.push(id);
    expect(listed.sort()).toEqual(ids);
    expect((await kibotos.exposures.list(ws.id)).data.length).toBeGreaterThan(0);
    expect((await kibotos.exposures.get(ws.id, exposure.id)).url).toBe(exposure.url);
    if (controlUrl) {
      log('SKIPPED: opening the public address: the conformance server has none');
    } else {
      await expect.poll(async () => (await fetch(exposure.url)).status, { timeout: 60_000, interval: 1_000 }).toBe(200);
    }
    await kibotos.exposures.revoke(ws.id, exposure.id);
    expect((await kibotos.exposures.get(ws.id, exposure.id)).status).toBe('revoked');
  });
});

describe.concurrent('the desktop', () => {
  it('shows and does things', async (context) => {
    let pack: string | undefined;
    for await (const { id, provided_capabilities } of kibotos.packs.iterate()) {
      if (provided_capabilities.includes('desktop.v1')) pack = id;
    }
    if (!pack) skip(context, 'the deployment has no Pack with a desktop', ['WorkspaceDesktop.*']);
    const { desktop, id } = await kibotos.workspaces.create({
      name: `${run}-desktop`,
      labels,
      template: settings.template,
      resources: { vcpus: 2, memory_mib: 4096 },
      packs: [pack!],
      timeout: { seconds: 1800 },
    });
    atTheEnd(`workspace ${id}`, () => kibotos.workspaces.ref(id).delete());

    const { image, width, height } = await desktop.screenshot();
    expect([...image.subarray(0, 8)]).toEqual([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]);
    // The size in the header of the PNG.
    expect([Buffer.from(image).readUInt32BE(16), Buffer.from(image).readUInt32BE(20)]).toEqual([width, height]);

    await desktop.click(320, 180);
    await desktop.click(320, 180, { button: 'right' });
    await desktop.press('escape');
    await desktop.doubleClick(300, 200);
    await desktop.move(10, 20);
    await desktop.drag({ x: 100, y: 100 }, { x: 200, y: 150 });
    await desktop.scroll('down', { amount: 3, x: 300, y: 300 });
    await desktop.type('echo hello');
    await desktop.press('enter');
    // More than one request can type before the platform ends it.
    await desktop.type('ü'.repeat(700));
    await desktop.type('a'.repeat(4096));
    await desktop.scroll('up', { amount: 20 });
    await desktop.wait(2100);
    await desktop.writeClipboard('from the clipboard');
    await desktop.press('ctrl', 'v');
    await desktop.wait(50);
    const pointer = await desktop.perform([
      { type: 'move', x: 40, y: 50 },
      { type: 'pointerDown' },
      { type: 'move', x: 60, y: 70 },
      { type: 'pointerUp' },
      { type: 'click', count: 2 },
      { type: 'wait', durationMs: 10 },
    ]);
    expect(pointer).toEqual({ x: 60, y: 70 });
  }, 360_000);
});

describe.concurrent('workspaces', () => {
  it('go through their life', async () => {
    const labelsOfThis = { ...labels, part: 'life' };
    const created = await kibotos.workspaces.create(
      { name: `${run}-life`, labels: labelsOfThis, template: { id: settings.template }, timeout: { seconds: 1800 } },
      { wait: false },
    );
    atTheEnd(`workspace ${created.id}`, () => created.delete());
    expect(created).toBeInstanceOf(Workspace);
    expect(created.name).toBe(`${run}-life`);
    await created.wait({ status: 'available', timeoutSeconds: 300 });
    expect(created.status).toBe('available');

    // Found by its ID and by its labels.
    expect((await kibotos.workspaces.get(created.id)).id).toBe(created.id);
    const { data } = await kibotos.workspaces.list({ labels: labelsOfThis });
    expect(data.map(({ id }) => id)).toEqual([created.id]);
    const found: string[] = [];
    for await (const { id } of kibotos.workspaces.iterate({ labels, limit: 1 })) found.push(id);
    expect(found).toContain(created.id);
    expect(found).toContain(ws.id);

    const other = kibotos.workspaces.ref(created.id);
    expect(() => other.status).toThrow('refresh()');
    await other.refresh();
    expect(JSON.parse(JSON.stringify(other))).toMatchObject({ id: created.id, labels: labelsOfThis });

    await created.update({ name: `${run}-renamed`, labels: { part: null, extra: 'yes' } } as never);
    expect(created.name).toBe(`${run}-renamed`);
    expect(created.labels).toEqual({ ...labels, extra: 'yes' });
    await created.setTimeout({ seconds: 3000, action: 'stop' });
    expect(created.timeout).toMatchObject({ action: 'stop' });
    await created.setNetwork({ mode: 'public_internet', deny: ['203.0.113.0/24'] });
    expect(created.network.deny).toEqual(['203.0.113.0/24']);
    await created.setDirectories(['/srv/data']);
    expect(created.directories).toContain('/srv/data');
    await created.setPacks([]);
    expect(created.packs).toEqual([]);
    const metrics = await created.metrics({ start: new Date(Date.now() - 600_000), end: new Date() });
    expect(metrics).toBeTypeOf('object');

    await created.files.write('kept.txt', 'kept');
    const opened = await created.openSession();
    await created.stop();
    await expect(opened.files.readText('kept.txt')).rejects.toBeInstanceOf(ConflictError);
    expect(created.status).toBe('stopped');
    await created.start({ timeout: { seconds: 1800 } });
    expect(created.status).toBe('available');
    // The session of the workspace goes on with the new execution. The other one was for the last.
    expect(await created.files.readText('kept.txt')).toBe('kept');
    await expect(opened.exec(['true'])).rejects.toMatchObject({ code: 'workspace_restarted' });

    await created.delete();
    await expect.poll(() => kibotos.workspaces.get(created.id).then(({ status }) => status, (error: unknown) => isNotFound(error) && 'deleted'), {
      timeout: 120_000,
      interval: 500,
    }).toBe('deleted');
  });

  it('that fail say why', async (context) => {
    if (!controlUrl) skip(context, 'a real deployment has no template that never starts');
    const error = await kibotos.workspaces
      .create({ name: `${run}-broken`, labels, template: 'broken' })
      .catch((error: unknown) => error);
    expect(error).toBeInstanceOf(UnexpectedStatusError);
    const { message, resource } = error as UnexpectedStatusError;
    expect(resource).toMatchObject({ kind: 'workspace', status: 'failed' });
    expect(message).toBe(`Workspace ${resource!.id} failed (${resource!.failure!.code}): ${resource!.failure!.message}`);
  });

  it('take volumes', async () => {
    const volume = await kibotos.volumes.create({ name: `${run}-data`, size_gib: 1, labels });
    // Removed after the workspace that uses it.
    atTheEnd(`volume ${volume.id}`, () => kibotos.volumes.delete(volume.id));
    expect((await kibotos.volumes.wait(volume.id, { status: 'available', timeoutSeconds: 120 })).status).toBe('available');
    expect((await kibotos.volumes.get(volume.id)).name).toBe(`${run}-data`);
    expect((await kibotos.volumes.update(volume.id, { name: `${run}-renamed` })).name).toBe(`${run}-renamed`);
    await kibotos.volumes.resize(volume.id, { size_gib: 2 });
    await kibotos.volumes.wait(volume.id, { status: 'available', timeoutSeconds: 120 });
    expect((await kibotos.volumes.get(volume.id)).size_gib).toBe(2);
    expect((await kibotos.volumes.list({ labels })).data.map(({ id }) => id)).toEqual([volume.id]);
    const found: string[] = [];
    for await (const { id } of kibotos.volumes.iterate({ limit: 1 })) found.push(id);
    expect(found).toContain(volume.id);

    const second = await kibotos.volumes.create({ name: `${run}-second`, size_gib: 1, labels });
    atTheEnd(`volume ${second.id}`, () => kibotos.volumes.delete(second.id));
    await kibotos.volumes.wait(second.id, { status: 'available', timeoutSeconds: 120 });

    const workspace = await kibotos.workspaces.create({
      name: `${run}-volume`,
      labels,
      template: settings.template,
      volumes: [{ id: volume.id, mount_path: '/data' }],
      timeout: { seconds: 1800 },
    });
    atTheEnd(`workspace ${workspace.id}`, () => workspace.delete());
    expect(workspace.volumes).toMatchObject([{ id: volume.id, mount_path: '/data' }]);
    await workspace.stop({ force: true });
    await workspace.setVolumes([]);
    expect(workspace.volumes).toEqual([]);
    await workspace.attachVolume({ id: volume.id, mount_path: '/data' });
    await workspace.attachVolume({ id: second.id, mount_path: '/second' });
    const attached = () => workspace.volumes.map(({ id, mount_path }) => [id, mount_path]).sort();
    expect(attached()).toEqual([[volume.id, '/data'], [second.id, '/second']].sort());
    // Again, which moves it and leaves the other one alone.
    await workspace.attachVolume({ id: second.id, mount_path: '/moved' });
    expect(attached()).toEqual([[volume.id, '/data'], [second.id, '/moved']].sort());
    await workspace.detachVolume(volume.id);
    expect(attached()).toEqual([[second.id, '/moved']]);
    await expect(workspace.detachVolume(volume.id)).rejects.toThrow(`Volume ${volume.id} is not attached`);
    await workspace.detachVolume(second.id);
    expect(workspace.volumes).toEqual([]);
    await workspace.delete();
    await removeWhenFree(() => kibotos.volumes.delete(volume.id));
    await removeWhenFree(() => kibotos.volumes.delete(second.id));
    await expect.poll(() => kibotos.volumes.get(volume.id).then(({ status }) => status, (error: unknown) => isNotFound(error) && 'deleted'), {
      timeout: 120_000,
      interval: 500,
    }).toBe('deleted');
  });
});

describe.concurrent('the network', () => {
  it('has egresses', async () => {
    const { egresses } = kibotos;
    const created = await egresses.create({
      name: `${run}-exit`,
      labels,
      protocol: 'socks5',
      socks5: { address: 'proxy.example.com:1080', username: 'user', password: 'secret' },
    });
    atTheEnd(`egress ${created.id}`, () => egresses.delete(created.id));
    expect(JSON.stringify(created)).not.toContain('secret');
    expect((await egresses.get(created.id)).protocol).toBe('socks5');
    expect((await egresses.update(created.id, { name: `${run}-renamed` })).name).toBe(`${run}-renamed`);
    const replaced = await egresses.replace(created.id, { protocol: 'socks5', socks5: { address: 'proxy.example.com:1081' } });
    expect(replaced.socks5?.address).toBe('proxy.example.com:1081');
    expect((await egresses.list({ labels })).data.map(({ id }) => id)).toEqual([created.id]);
    const found: string[] = [];
    for await (const { id } of egresses.iterate({ limit: 1 })) found.push(id);
    expect(found).toContain(created.id);
    await egresses.delete(created.id);
    await expect(egresses.get(created.id)).rejects.toBeInstanceOf(NotFoundError);
  });

  it('has resolvers', async () => {
    const { resolvers } = kibotos;
    const created = await resolvers.create({ name: `${run}-dns`, labels, protocol: 'udp', udp: { address: '9.9.9.9:53' } });
    atTheEnd(`resolver ${created.id}`, () => resolvers.delete(created.id));
    expect((await resolvers.get(created.id)).protocol).toBe('udp');
    expect((await resolvers.update(created.id, { name: `${run}-renamed` })).name).toBe(`${run}-renamed`);
    const replaced = await resolvers.replace(created.id, { protocol: 'tls', tls: { address: '9.9.9.9:853' } });
    expect(replaced.tls?.address).toBe('9.9.9.9:853');
    expect((await resolvers.list({ labels })).data.map(({ id }) => id)).toEqual([created.id]);
    const found: string[] = [];
    for await (const { id } of resolvers.iterate({ limit: 1 })) found.push(id);
    expect(found).toContain(created.id);
    await resolvers.delete(created.id);
    await expect(resolvers.get(created.id)).rejects.toBeInstanceOf(NotFoundError);
  });

  it('spans zones', async () => {
    const { data } = await kibotos.zones.list();
    expect(data.length).toBeGreaterThan(0);
    const zones = [];
    for await (const zone of kibotos.zones.iterate({ limit: 1 })) zones.push(zone);
    expect(zones.filter((zone) => zone.default)).toHaveLength(1);
  });
});

describe.concurrent('templates and Packs', () => {
  it('of the platform can be read', async () => {
    const template = await kibotos.templates.get(settings.template);
    expect(template.owner).toBe('platform');
    const found: string[] = [];
    for await (const { id } of kibotos.templates.iterate({ owner: 'platform', limit: 1 })) found.push(id);
    expect(found).toContain(template.id);
    expect((await kibotos.templates.list({ owner: 'platform' })).data.length).toBeGreaterThan(0);
    const { data } = await kibotos.templates.listRevisions(template.id);
    expect((await kibotos.templates.getRevision(template.id, data[0]!.id)).template_id).toBe(template.id);
    const revisions: string[] = [];
    for await (const { id } of kibotos.templates.iterateRevisions(template.id, { limit: 1 })) revisions.push(id);
    expect(revisions).toContain(data[0]!.id);

    const packs = await kibotos.packs.list();
    const [pack] = packs.data;
    if (!pack) return log('SKIPPED: reading a Pack of the platform: there is none');
    expect((await kibotos.packs.get(pack.id)).id).toBe(pack.id);
    if (pack.default_revision) expect((await kibotos.packs.getRevision(pack.id, pack.default_revision)).pack_id).toBe(pack.id);
  });

  /** What to register for an image that is given as `<repository>@<digest>`. */
  const registration = (image: string) => {
    const [repository, digest] = image.split('@') as [string, string];
    return { repository, digest, display_name: run, description: 'Made by a test of the SDK' };
  };

  it('can be registered from an image', async (context) => {
    if (!settings.templateImage) {
      skip(context, 'KIBOTOS_E2E_TEMPLATE_IMAGE is not set', ['TemplatesResource.create', 'TemplatesResource.createRevision']);
    }
    const { templates } = kibotos;
    const image = registration(settings.templateImage!);
    const { id } = await templates.create(image);
    atTheEnd(`template ${id}`, () => removeCatalogItem('templates', id));
    const revision = await templates.createRevision(id, { repository: image.repository, digest: image.digest });
    expect(revision.template_id).toBe(id);
  });

  it('can be registered from an image as Packs', async (context) => {
    if (!settings.packImage) {
      skip(context, 'KIBOTOS_E2E_PACK_IMAGE is not set', ['PacksResource.create', 'PacksResource.createRevision']);
    }
    const { packs } = kibotos;
    const image = registration(settings.packImage!);
    const { pack_id } = await packs.create(image);
    atTheEnd(`pack ${pack_id}`, () => removeCatalogItem('packs', pack_id));
    const revision = await packs.createRevision(pack_id, { repository: image.repository, digest: image.digest });
    expect(revision.pack_id).toBe(pack_id);
    await packs.deleteRevision(pack_id, revision.id);
  });

  it('need credentials to push', async (context) => {
    try {
      const credential = await kibotos.registry.createCredential({ repository: run });
      expect(credential).toMatchObject({ registry: expect.any(String), username: expect.any(String), password: expect.any(String) });
    } catch (error) {
      if (!isNotFound(error)) throw error;
      skip(context, 'the deployment has no registry', ['RegistryResource.createCredential']);
    }
  });
});

describe.concurrent('builds', () => {
  let context: string;

  beforeAll(async () => {
    context = join(local, 'context');
    await mkdir(join(context, 'secrets'), { recursive: true });
    await writeFile(join(context, 'Containerfile'), 'FROM debian:13-slim\nARG GREETING\nCOPY hello.txt /hello.txt\nRUN echo "building $GREETING"\n');
    await writeFile(join(context, 'hello.txt'), 'hello');
    await writeFile(join(context, 'secrets/key.txt'), 'do not send');
    await writeFile(join(context, '.dockerignore'), 'secrets\n');
  });

  it('make a template from a directory, with revisions and tags', async () => {
    const { templates } = kibotos;
    let output = '';
    const template = await templates.build(
      { directory: context, display_name: run, description: 'Made by a test of the SDK', add_user: true, build_args: { GREETING: run } },
      { onLog: (text) => (output += text) },
    );
    atTheEnd(`template ${template.id}`, () => removeCatalogItem('templates', template.id));
    expect(template.owner).toBe('organization');
    expect(output).toContain(`building ${run}`);
    const listed: string[] = [];
    for await (const { id } of templates.iterate({ owner: 'organization' })) listed.push(id);
    expect(listed).toContain(template.id);

    const { revision } = await templates.build({ directory: context, revision_of: template.id, add_user: true });
    await templates.setTag(template.id, 'beta', { revision: revision.id, expect_absent: true });
    expect((await templates.get(template.id)).tags).toMatchObject({ latest: template.revision.id, beta: revision.id });
    await templates.deleteTag(template.id, 'beta', revision.id);
    await templates.deleteRevision(template.id, revision.id);
    await expect(templates.getRevision(template.id, revision.id)).rejects.toBeInstanceOf(NotFoundError);
    // The one that is left has to go before the template.
    await templates.deleteTag(template.id, 'latest', template.revision.id);
    await templates.deleteRevision(template.id, template.revision.id);
    await templates.delete(template.id);
  });

  it('make a Pack from a directory', async () => {
    const { packs } = kibotos;
    const directory = join(local, 'pack');
    await mkdir(join(directory, 'bin'), { recursive: true });
    await writeFile(join(directory, 'bin/hello'), '#!/bin/sh\necho hello\n', { mode: 0o755 });
    // As in the documentation.
    const labels = ['app.kibotos.pack.schema=v1', 'app.kibotos.pack.mount=my-tools'].map((label) => `LABEL ${label}\n`);
    await writeFile(join(directory, 'Containerfile'), `FROM scratch\n${labels.join('')}COPY bin/ /bin/\n`);
    const pack = await packs.build({ directory, display_name: run, description: 'Made by a test of the SDK' });
    atTheEnd(`pack ${pack.id}`, () => removeCatalogItem('packs', pack.id));
    const { id: revision } = pack.revision;
    await packs.setTag(pack.id, 'beta', { revision, expect_absent: true });
    expect((await packs.get(pack.id)).tags).toMatchObject({ latest: revision, beta: revision });
    await packs.deleteTag(pack.id, 'beta', revision);
    await packs.deleteTag(pack.id, 'latest', revision);
    await packs.deleteRevision(pack.id, revision);
    await packs.delete(pack.id);
    await expect(packs.get(pack.id)).rejects.toBeInstanceOf(NotFoundError);
  });

  it('make a Pack from an image', async (testContext) => {
    if (!settings.packSource) skip(testContext, 'KIBOTOS_E2E_PACK_SOURCE is not set', []);
    const pack = await kibotos.packs.build({
      image: settings.packSource!,
      display_name: `${run}-image`,
      description: 'Made by a test of the SDK',
    });
    atTheEnd(`pack ${pack.id}`, () => removeCatalogItem('packs', pack.id));
    expect(pack.owner).toBe('organization');
  });

  it('can be done step by step', async () => {
    const { builds } = kibotos;
    const build = await builds.create({
      kind: 'template',
      display_name: `${run}-failing`,
      description: 'Made by a test of the SDK',
      source: { type: 'archive' },
    });
    atTheEnd(`build ${build.id}`, () => cancelBuild(build.id));
    expect((await builds.get(build.id)).status).not.toBe('succeeded');

    // A tar archive without any library: one file whose command fails.
    const containerfile = Buffer.from('FROM debian:13-slim\nRUN --mount=type=secret,id=token cat /run/secrets/token && echo\nRUN false\n');
    const header = Buffer.alloc(512);
    header.write('Containerfile', 0);
    header.write('0000644\0' + '0000000\0' + '0000000\0' + containerfile.length.toString(8).padStart(11, '0') + '\0' + '00000000000\0', 100);
    header.write(' '.repeat(8) + '0', 148);
    header.write('ustar\0' + '00', 257);
    header.write(header.reduce((sum, byte) => sum + byte, 0).toString(8).padStart(6, '0') + '\0 ', 148);
    const archive = Buffer.concat([header, containerfile, Buffer.alloc(512 - containerfile.length), Buffer.alloc(1024)]);

    await builds.upload(build.id, new Blob([archive]));
    await builds.start(build.id, { secrets: { token: 'hunter22' } });
    let output = '';
    for await (const text of builds.followLogs(build.id)) output += text;
    expect(output).toContain('false');
    expect(output).toContain('********\n');
    expect(output).not.toContain('hunter22');
    expect((await builds.logs(build.id, { offset: 0 })).data.length).toBeGreaterThan(0);
    const ended: Build = await builds.wait(build.id, { status: ['failed', 'succeeded'], timeoutSeconds: 600 });
    expect(ended.failure?.code).toBe('build_failed');
    const failed: string[] = [];
    for await (const { id } of builds.iterate({ status: 'failed' })) failed.push(id);
    expect(failed).toContain(build.id);
  });

  it('can be canceled', async () => {
    const { builds } = kibotos;
    const build = await builds.create({
      kind: 'template',
      display_name: `${run}-canceled`,
      description: 'Made by a test of the SDK',
      source: { type: 'archive' },
    });
    atTheEnd(`build ${build.id}`, () => cancelBuild(build.id));
    expect((await builds.cancel(build.id)).status).toBe('canceled');
    const found: string[] = [];
    for await (const { id } of builds.iterate({ kind: 'template', limit: 1 })) {
      found.push(id);
      if (id === build.id) break;
    }
    expect(found).toContain(build.id);
  });
});

it('calls every public method', () => {
  expect(missedMethods()).toEqual([]);
});
