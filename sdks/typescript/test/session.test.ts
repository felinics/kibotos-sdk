import type { MessageInitShape } from '@bufbuild/protobuf';
import { Code } from '@connectrpc/connect';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { APIConnectionError, ConflictError, KibotosAPIError, KibotosError, PermissionDeniedError } from '../src/index';
import { EntryType, FilesystemEventType, FilesystemService, type WatchDirResponseSchema } from '../src/rpc';
import { FakeWorkspace, ORIGIN, errorBody, failure, type FakeWorkspaceOptions } from './fake-workspace';
import { errorResponse, jsonResponse } from './helpers';

const STAT = '/kibotos.ctrl.v1.FilesystemService/Stat';

function fake(stat?: () => void): FakeWorkspace {
  return new FakeWorkspace({
    rpc: (router) =>
      router.service(FilesystemService, {
        stat: ({ path }) => {
          stat?.();
          return { entry: { path, name: 'a', type: EntryType.FILE } };
        },
      }),
  });
}

afterEach(() => {
  vi.useRealTimers();
});

describe('sessions', () => {
  it('shares one session between calls, also when they start at the same time', async () => {
    const server = fake();
    const { files } = server.workspace;
    await Promise.all([files.stat('/a'), files.stat('/b'), files.stat('/c')]);
    await files.stat('/d');
    expect(server.sessionRequests).toEqual([{}]);
    expect(server.credentials(STAT)).toEqual(Array(4).fill('Bearer secret-1'));
  });

  it('renews a session before it expires, naming its generation', async () => {
    vi.useFakeTimers();
    const server = fake();
    const { files } = server.workspace;
    await files.stat('/a');
    vi.advanceTimersByTime(200_000);
    await files.stat('/a');
    expect(server.sessionRequests).toHaveLength(1);
    vi.advanceTimersByTime(50_000);
    await Promise.all([files.stat('/a'), files.stat('/a')]);
    expect(server.sessionRequests).toEqual([{}, { expected_generation: 7 }]);
    expect(server.credentials(STAT).slice(-2)).toEqual(['Bearer secret-2', 'Bearer secret-2']);
    const keys = server.requests
      .filter(({ url }) => url.pathname.endsWith('/sessions'))
      .map(({ headers }) => headers.get('Idempotency-Key'));
    expect(new Set(keys).size).toBe(2);
  });

  it('gets a new session when the workspace was restarted before the renewal', async () => {
    vi.useFakeTimers();
    const server = fake();
    const { files } = server.workspace;
    await files.stat('/a');
    server.generation = 8;
    vi.advanceTimersByTime(250_000);
    await files.stat('/a');
    expect(server.sessionRequests).toEqual([{}, { expected_generation: 7 }, {}]);
  });

  it('measures the lifetime on the clock of the API', async () => {
    const server = fake();
    server.lifetimeMs = -3_600_000; // This machine is an hour ahead.
    const { files } = server.workspace;
    await files.stat('/a');
    await files.stat('/a');
    expect(server.sessionRequests).toHaveLength(1);
  });

  it.each([
    ['SESSION_EXPIRED', Code.Unauthenticated],
    ['UNAUTHENTICATED', Code.Unauthenticated],
    ['SESSION_REVOKED', Code.PermissionDenied],
  ] as const)('replaces a session refused with %s once and repeats the call', async (reason, code) => {
    let calls = 0;
    const server = fake(() => (calls += 1));
    const { files } = server.workspace;
    await files.stat('/a');
    server.validFrom = 2;
    server.refusal = () => failure(code, reason);
    expect((await files.stat('/a')).path).toBe('/a');
    expect(calls).toBe(2);
    expect(server.sessionRequests).toEqual([{}, {}]);

    // Refused again: the error is shown instead of asking for ever.
    server.validFrom = 99;
    await expect(files.stat('/a')).rejects.toBeInstanceOf(KibotosError);
    expect(server.sessionRequests).toHaveLength(3);
  });

  it('does not take a missing permission for a refused session', async () => {
    const server = new FakeWorkspace({
      rpc: (router) =>
        router.service(FilesystemService, {
          stat: () => {
            throw failure(Code.PermissionDenied, 'PERMISSION_DENIED', { stage: 'INSPECTING_FILE' });
          },
        }),
    });
    const error = await server.workspace.files.stat('/root/a').catch((e: unknown) => e);
    expect(error).toBeInstanceOf(PermissionDeniedError);
    expect(error).toMatchObject({ reason: 'permission_denied', status: 403, details: { stage: 'inspecting_file' } });
    expect(server.sessionRequests).toHaveLength(1);
  });

  it('goes on with a session that still works when the renewal fails', async () => {
    vi.useFakeTimers();
    const server = new FakeWorkspace({
      client: { maxRetries: 0 },
      rpc: (router) => router.service(FilesystemService, { stat: ({ path }) => ({ entry: { path } }) }),
    });
    const { files } = server.workspace;
    await files.stat('/a');
    server.sessionError = () => errorResponse(503, 'unavailable', 'Try later', { retryable: true });
    vi.advanceTimersByTime(250_000);
    await files.stat('/a');
    expect(server.credentials(STAT)).toEqual(['Bearer secret-1', 'Bearer secret-1']);
    server.sessionError = undefined;
    vi.advanceTimersByTime(10_000);
    await files.stat('/a');
    expect(server.credentials(STAT).at(-1)).toBe('Bearer secret-2');
  });

  it('refuses an endpoint that would send the credential in the clear', async () => {
    const server = fake();
    server.origin = 'http://node.example.com';
    await expect(server.workspace.files.stat('/a')).rejects.toThrow('not an HTTPS origin');
    expect(server.credentials(STAT)).toEqual([]);
  });

  it('keeps the credential out of errors and of what is printed', async () => {
    const server = fake(() => {
      throw failure(Code.NotFound, 'NOT_FOUND');
    });
    const { workspace } = server;
    const error = (await workspace.files.stat('/a').catch((e: unknown) => e)) as Error;
    const { inspect } = await import('node:util');
    const printed = [inspect(error, { depth: 9, showHidden: true }), JSON.stringify(error), inspect(workspace, { depth: 9 })];
    expect(printed.join()).not.toContain('secret-');
    expect(printed.join()).not.toContain('kb_test');
  });

  it('stops waiting for a session when the caller aborts, without ending it for others', async () => {
    const server = fake();
    const { files } = server.workspace;
    const controller = new AbortController();
    const aborted = files.stat('/a', { signal: controller.signal });
    const other = files.stat('/b');
    controller.abort(new Error('enough'));
    await expect(aborted).rejects.toThrow('enough');
    expect((await other).path).toBe('/b');
    expect(server.sessionRequests).toHaveLength(1);
  });

  it('shows the error of the API when there is no session to be had', async () => {
    const server = fake();
    const { workspace } = server;
    await workspace.files.stat('/a');
    server.sessionError = () => errorResponse(409, 'invalid_state', 'The workspace is stopped');
    server.validFrom = 99;
    const error = await workspace.files.stat('/a').catch((e: unknown) => e);
    expect(error).toBeInstanceOf(ConflictError);
    expect(error).toMatchObject({ code: 'invalid_state', message: 'The workspace is stopped' });
  });
});

describe('a session object', () => {
  const WATCH = '/kibotos.ctrl.v1.FilesystemService/WatchDir';

  function server(options: FakeWorkspaceOptions = {}): FakeWorkspace {
    return new FakeWorkspace({
      rpc: (router) =>
        router.service(FilesystemService, {
          stat: ({ path }) => {
            if (path === '/missing') throw failure(Code.NotFound, 'NOT_FOUND');
            return { entry: { path, type: EntryType.FILE } };
          },
          async *watchDir(): AsyncGenerator<MessageInitShape<typeof WatchDirResponseSchema>> {
            yield { event: { case: 'started', value: {} } };
            yield { event: { case: 'filesystem', value: { path: '/a', type: FilesystemEventType.CREATE } } };
          },
        }),
      http: ({ url, method }) => jsonResponse({ path: url.pathname, method }),
      ...options,
    });
  }

  /** A new execution, whose data plane refuses what was for the one before. */
  function restart(fake: FakeWorkspace): void {
    fake.generation += 1;
    fake.validFrom = fake.sessionRequests.length + 1;
    fake.refusal = () => failure(Code.PermissionDenied, 'SESSION_REVOKED');
  }

  it('is the one its workspace uses, and is opened when it is needed', async () => {
    const fake = server();
    const { workspace } = fake;
    expect(workspace.session).toBe(workspace.session);
    expect(workspace.files).toBe(workspace.session.files);
    expect(workspace.desktop).toBe(workspace.session.desktop);
    expect(fake.sessionRequests).toEqual([]);
    await workspace.files.stat('/a');
    expect((await workspace.session.credential()).credential).toBe('secret-1');
    expect(fake.sessionRequests).toHaveLength(1);
  });

  it('is independent when it was opened by itself', async () => {
    const fake = server();
    const { workspace } = fake;
    await workspace.files.stat('/a');
    const opened = await workspace.openSession();
    expect(fake.sessionRequests).toEqual([{}, {}]); // At once, not when it is used.
    const other = await workspace.openSession();
    await opened.files.stat('/a');
    await workspace.files.stat('/a');
    await other.files.stat('/a');
    expect(fake.credentials(STAT)).toEqual([1, 2, 1, 3].map((number) => `Bearer secret-${number}`));
  });

  it('goes on after a restart if it is the one of the workspace, and ends if it was opened', async () => {
    const fake = server();
    const { workspace } = fake;
    const opened = await workspace.openSession();
    await workspace.files.stat('/a');
    await opened.credential({ tcp_family: 'ipv4', tcp_port: 80 });
    restart(fake);

    expect((await workspace.files.stat('/a')).path).toBe('/a');
    expect((await workspace.session.credential()).generation).toBe(8);

    const ended = { code: 'workspace_restarted', message: expect.stringContaining('openSession()') as string };
    for (const call of [
      () => opened.files.stat('/a'),
      () => opened.files.stat('/a'),
      () => opened.fetch('/v1/other'),
      () => opened.rpc.filesystem.stat({ path: '/a' }),
      () => opened.credential({ tcp_family: 'ipv4', tcp_port: 81 }),
      () => opened.renew(),
    ]) {
      const error = await call().catch((e: unknown) => e);
      expect(error).toBeInstanceOf(ConflictError);
      expect(error).toMatchObject(ended);
    }
    expect((await (await workspace.openSession()).files.stat('/a')).path).toBe('/a');
  });

  it('says that the workspace is stopped, and not that it was restarted', async () => {
    const fake = server();
    const opened = await fake.workspace.openSession();
    fake.validFrom = 99;
    const refuse = (status: string) => () =>
      errorResponse(409, 'invalid_state', 'The workspace state does not allow this operation.', {
        details: { current_status: status },
      });
    fake.sessionError = refuse('stopped');
    await expect(opened.files.stat('/a')).rejects.toMatchObject({ code: 'invalid_state' });
    // With the same code for a workspace that runs, the API says that the execution is another one.
    fake.sessionError = refuse('available');
    await expect(opened.files.stat('/a')).rejects.toMatchObject({ code: 'workspace_restarted' });
    fake.sessionError = undefined;
    fake.generation = 8;
    await expect(opened.files.stat('/a')).rejects.toMatchObject({ code: 'workspace_restarted' });
  });

  it('renews its credential by age, after a refusal, and when asked to', async () => {
    vi.useFakeTimers();
    const fake = server();
    const session = await fake.workspace.openSession();
    const first = await session.credential();
    expect(await session.credential()).toBe(first);
    vi.advanceTimersByTime(250_000);
    expect((await session.credential()).credential).toBe('secret-2');

    fake.validFrom = 3;
    await session.files.stat('/a');
    expect(fake.credentials(STAT)).toEqual(['Bearer secret-2', 'Bearer secret-3']);

    const renewed = await session.renew();
    expect(renewed.credential).toBe('secret-4');
    expect(await session.credential()).toBe(renewed);
    expect(fake.sessionRequests).toEqual([{}, ...Array<object>(3).fill({ expected_generation: 7 })]);
  });

  it('keeps the credential when it cannot be renewed, and says so to who asked', async () => {
    const fake = server({ client: { maxRetries: 0 } });
    const { session } = fake.workspace;
    await session.credential();
    fake.sessionError = () => errorResponse(503, 'unavailable', 'Try later', { retryable: true });
    await expect(session.renew()).rejects.toMatchObject({ status: 503 });
    expect((await session.credential()).credential).toBe('secret-1');
  });

  it('has the data of the API, and one credential more for each service', async () => {
    const fake = server();
    const session = await fake.workspace.openSession();
    expect(await session.credential()).toMatchObject({
      id: 'ses_1',
      workspace_id: 'wks_123',
      endpoint: ORIGIN,
      credential: 'secret-1',
      generation: 7,
      scopes: expect.arrayContaining(['files:read']) as string[],
    });
    const port = { tcp_family: 'ipv4', tcp_port: 8080 } as const;
    expect((await session.credential(port)).credential).toBe('secret-2');
    expect((await session.credential(port)).credential).toBe('secret-2');
    expect((await session.credential()).credential).toBe('secret-1');
    expect(fake.sessionRequests).toEqual([{}, { expected_generation: 7, service_targets: [port] }]);
  });

  it('does not show the credential when it is printed', async () => {
    const fake = server();
    const session = await fake.workspace.openSession();
    const data = await session.credential();
    const { inspect } = await import('node:util');
    const failed = await session.rpc.filesystem.stat({ path: '/missing' }).catch((e: unknown) => e);
    const printed = [session, data, failed, fake.workspace].flatMap((value) => [
      inspect(value, { depth: 9 }),
      JSON.stringify(value),
      String(value),
    ]);
    expect(printed.join()).toContain('ses_1');
    expect(printed.join()).not.toContain('secret-');
  });

  describe('fetch', () => {
    it('sends the credential, once more after a refusal, and returns every answer', async () => {
      const fake = server({
        http: ({ url, headers, body }) =>
          jsonResponse(
            { path: url.pathname + url.search, own: headers.get('X-Own'), body: new TextDecoder().decode(body) },
            { status: url.pathname === '/teapot' ? 418 : 200 },
          ),
      });
      const session = await fake.workspace.openSession();
      fake.validFrom = 2;
      const init = { method: 'POST', body: 'text', headers: { 'X-Own': 'yes', Authorization: 'Bearer mine' } };
      const response = await session.fetch('/v1/other?a=1', init);
      expect(await response.json()).toEqual({ path: '/v1/other?a=1', own: 'yes', body: 'text' });
      expect(fake.credentials('/v1/other')).toEqual(['Bearer secret-1', 'Bearer secret-2']);
      expect((await session.fetch('/teapot')).status).toBe(418);
    });

    it('returns a refusal that is not about the credential with its body', async () => {
      const fake = server({ http: () => errorBody(403, 'permission_denied', 'FAILURE_REASON_PERMISSION_DENIED') });
      const session = await fake.workspace.openSession();
      const response = await session.fetch('/v1/files?path=/root');
      expect([response.status, await response.json()]).toMatchObject([403, { code: 'permission_denied' }]);
      expect(fake.sessionRequests).toHaveLength(1);
    });

    it('returns a second refusal, and gets a new credential after one of a stream', async () => {
      const fake = server();
      const session = await fake.workspace.openSession();
      fake.validFrom = 99;
      expect((await session.fetch('/v1/other')).status).toBe(401);
      expect(fake.credentials('/v1/other')).toHaveLength(2);
      const body = new Blob(['a']).stream();
      expect((await session.fetch('/v1/stream', { method: 'PUT', body, duplex: 'half' } as RequestInit)).status).toBe(401);
      expect(fake.credentials('/v1/stream')).toEqual(['Bearer secret-2']);
      expect((await session.credential()).credential).toBe('secret-3');
    });

    it.each(['https://evil.example.com/', '//evil.example.com/a', 'http://node.example.com/a', 'https://node.example.com:8443/'])(
      'does not send anything to %s',
      async (url) => {
        const fake = server();
        const session = await fake.workspace.openSession();
        const before = fake.requests.length;
        await expect(session.fetch(url)).rejects.toThrow('only sends requests to its own endpoint');
        expect(fake.requests).toHaveLength(before);
      },
    );

    it('does not follow redirects, whatever the caller wants', async () => {
      const fake = server({
        http: () => new Response(null, { status: 302, headers: { Location: 'https://evil.example.com/' } }),
      });
      const session = await fake.workspace.openSession();
      // The fake refuses requests that would follow them.
      expect((await session.fetch('/v1/other', { redirect: 'follow' })).status).toBe(302);
    });

    it('fails with the errors of this SDK', async () => {
      const fake = server();
      const session = await fake.workspace.openSession();
      fake.before = () => {
        throw new TypeError('fetch failed');
      };
      await expect(session.fetch('/a')).rejects.toBeInstanceOf(APIConnectionError);
      await expect(session.fetch('/a', { signal: AbortSignal.abort(new Error('enough')) })).rejects.toThrow('enough');
    });
  });

  describe('rpc', () => {
    it('calls a service with the credential, once more after a refusal', async () => {
      const fake = server();
      const session = await fake.workspace.openSession();
      expect((await session.rpc.filesystem.stat({ path: '/a' })).entry).toMatchObject({ path: '/a', type: EntryType.FILE });
      fake.validFrom = 2;
      await session.rpc.filesystem.stat({ path: '/a' });
      expect(fake.credentials(STAT)).toEqual(['Bearer secret-1', 'Bearer secret-1', 'Bearer secret-2']);
    });

    it('streams, also when the first attempt is refused', async () => {
      const fake = server();
      const session = await fake.workspace.openSession();
      fake.validFrom = 2;
      const events: (string | undefined)[] = [];
      for await (const { event } of session.rpc.filesystem.watchDir({ path: '/' })) events.push(event.case);
      expect(events).toEqual(['started', 'filesystem']);
      expect(fake.credentials(WATCH)).toEqual(['Bearer secret-1', 'Bearer secret-2']);
    });

    it('ends the request when the caller stops reading', async () => {
      let ended = false;
      const fake = server({
        rpc: (router) =>
          router.service(FilesystemService, {
            async *watchDir(_, { signal }) {
              yield { event: { case: 'started', value: {} } };
              await new Promise((resolve) => signal.addEventListener('abort', resolve));
              ended = true;
            },
          }),
      });
      const session = await fake.workspace.openSession();
      for await (const { event } of session.rpc.filesystem.watchDir({ path: '/' })) if (event.case === 'started') break;
      await vi.waitFor(() => expect(ended).toBe(true));
    });

    it('fails with the errors of this SDK', async () => {
      const fake = server();
      const session = await fake.workspace.openSession();
      const error = await session.rpc.filesystem.stat({ path: '/missing' }).catch((e: unknown) => e);
      expect(error).toBeInstanceOf(KibotosAPIError);
      expect(error).toMatchObject({ status: 404, reason: 'not_found' });
    });
  });
});
