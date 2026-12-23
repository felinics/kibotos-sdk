import { Code } from '@connectrpc/connect';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { EntryType, FilesystemService } from '../src/gen/rpc/kibotos/ctrl/v1/filesystem_service_pb';
import { ConflictError, KibotosError, PermissionDeniedError } from '../src/index';
import { FakeWorkspace, failure } from './fake-workspace';
import { errorResponse } from './helpers';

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
