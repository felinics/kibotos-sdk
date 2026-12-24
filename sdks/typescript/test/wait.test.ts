import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  Kibotos,
  KibotosAPIError,
  KibotosError,
  UnexpectedStatusError,
  WaitTimeoutError,
  hasErrorCode,
  isCapacityUnavailable,
  isCapabilityUnavailable,
  isConflict,
  isInvalidState,
  isNotFound,
  isOperationInProgress,
  isPackUnavailable,
  isPermissionDenied,
  isRateLimited,
  isResourceExhausted,
  isResourceInUse,
  isRetryable,
  isStorageFull,
  isTemplateUnavailable,
  isUnauthenticated,
  isUnexpectedStatus,
  isWaitTimeout,
  resourceFromError,
} from '../src/index';
import {
  createMockFetch,
  errorResponse,
  jsonResponse,
  sampleVolume,
  sampleWorkspace,
} from './helpers';

/**
 * Fake only `Date` and make each 408 consume the chunk the server was asked to wait, so
 * wall-clock budget accounting is deterministic without real sleeping.
 */
function useWallClock(): void {
  vi.useFakeTimers({ toFake: ['Date'] });
  vi.setSystemTime(new Date('2026-01-01T00:00:00Z'));
}

function advanceClock(seconds: number): void {
  vi.setSystemTime(Date.now() + seconds * 1000);
}

function chunkSeconds(req: { parsedUrl: URL }): number {
  return Number(req.parsedUrl.searchParams.get('timeout'));
}

afterEach(() => {
  vi.useRealTimers();
});

describe('workspaces.wait() and volumes.wait()', () => {
  it('sends repeatable status query params, and waits for up to 60 seconds at once', async () => {
    const { fetch, requests } = createMockFetch(() => jsonResponse(sampleWorkspace));
    const client = new Kibotos({ apiKey: 'kb_test', fetch });

    const ws = await client.workspaces.ref('wks_123').wait({
      status: ['available', 'failed'],
    });

    expect(ws.status).toBe('available');
    expect(requests).toHaveLength(1);
    expect(requests[0]?.method).toBe('GET');
    expect(requests[0]?.parsedUrl.pathname).toBe('/v1/workspaces/wks_123/wait');
    expect(requests[0]?.parsedUrl.searchParams.getAll('status')).toEqual(['available', 'failed']);
    expect(requests[0]?.parsedUrl.searchParams.get('timeout')).toBe('60');
  });

  it('automatically loops in <=60s chunks when timeoutSeconds > 60 until target status is reached', async () => {
    useWallClock();
    const { fetch, requests } = createMockFetch((req, idx) => {
      if (idx < 2) {
        advanceClock(chunkSeconds(req));
        return errorResponse(408, 'wait_timeout', 'Still creating', {
          retryable: true,
          details: { workspace: { ...sampleWorkspace, status: 'creating' } },
        });
      }
      return jsonResponse({ ...sampleWorkspace, status: 'available' });
    });

    const client = new Kibotos({ apiKey: 'kb_test', fetch, maxRetries: 3 });

    const ws = await client.workspaces.ref('wks_123').wait({
      status: ['available', 'failed'],
      timeoutSeconds: 150,
    });

    expect(ws.status).toBe('available');
    expect(requests).toHaveLength(3);
    expect(requests[0]?.parsedUrl.searchParams.get('timeout')).toBe('60');
    expect(requests[1]?.parsedUrl.searchParams.get('timeout')).toBe('60');
    expect(requests[2]?.parsedUrl.searchParams.get('timeout')).toBe('30');
  });

  it('throws WaitTimeoutError with details once total timeoutSeconds budget is exhausted', async () => {
    useWallClock();
    const { fetch, requests } = createMockFetch((req) => {
      advanceClock(chunkSeconds(req));
      return errorResponse(408, 'wait_timeout', 'Timed out waiting', {
        retryable: true,
        details: { volume: { ...sampleVolume, status: 'creating' } },
      });
    });

    const client = new Kibotos({ apiKey: 'kb_test', fetch, maxRetries: 3 });

    let caught: unknown;
    try {
      await client.volumes.wait('vol_123', { status: 'available', timeoutSeconds: 125 });
    } catch (err) {
      caught = err;
    }

    expect(caught).toBeInstanceOf(WaitTimeoutError);
    const waitErr = caught as WaitTimeoutError;
    expect(waitErr.status).toBe(408);
    expect(waitErr.code).toBe('wait_timeout');
    expect(waitErr.details).toMatchObject({ volume: { id: 'vol_123', status: 'creating' } });

    // 60 + 60 + 5 = 125s across 3 chunks
    expect(requests).toHaveLength(3);
    expect(requests.map((r) => r.parsedUrl.searchParams.get('timeout'))).toEqual(['60', '60', '5']);
  });

  it('immediately stops and throws UnexpectedStatusError on 409 unexpected_status', async () => {
    const { fetch, requests } = createMockFetch(() =>
      errorResponse(409, 'unexpected_status', 'Workspace transitioned to failed', {
        retryable: false,
        details: { workspace: { ...sampleWorkspace, status: 'failed' } },
      }),
    );

    const client = new Kibotos({ apiKey: 'kb_test', fetch, maxRetries: 3 });

    await expect(
      client.workspaces.ref('wks_123').wait({ status: 'available', timeoutSeconds: 180 }),
    ).rejects.toBeInstanceOf(UnexpectedStatusError);
    expect(requests).toHaveLength(1);
  });

  it('waits for five minutes unless told otherwise', async () => {
    useWallClock();
    const { fetch, requests } = createMockFetch((req) => {
      advanceClock(chunkSeconds(req));
      return errorResponse(408, 'wait_timeout', 'Still creating', { retryable: true });
    });
    const client = new Kibotos({ apiKey: 'kb_test', fetch });
    const waits = [
      () => client.workspaces.ref('wks_123').wait({ status: 'available' }),
      () => client.volumes.wait('vol_123', { status: 'available' }),
      () => client.builds.wait('bld_123', { status: 'succeeded' }),
    ];
    for (const wait of waits) {
      requests.length = 0;
      await expect(wait()).rejects.toMatchObject({ timeoutSeconds: 300 });
      expect(requests.map((r) => r.parsedUrl.searchParams.get('timeout'))).toEqual(['60', '60', '60', '60', '60']);
    }
  });

  describe('says what became of', () => {
    const failure = { code: 'capacity_unavailable', message: 'The zone has no capacity', retryable: true };
    const refusal = (details?: Record<string, unknown>) =>
      new Kibotos({
        apiKey: 'kb_test',
        fetch: createMockFetch(() => errorResponse(409, 'unexpected_status', 'It reached another status', { details })).fetch,
      });

    it.each([
      ['a workspace', { workspace: { ...sampleWorkspace, status: 'failed', failure } }, 'Workspace wks_123 failed (capacity_unavailable): The zone has no capacity'],
      ['a volume', { volume: { ...sampleVolume, status: 'failed', failure } }, 'Volume vol_123 failed (capacity_unavailable): The zone has no capacity'],
      ['a volume without a failure', { volume: { ...sampleVolume, status: 'lost', failure: null } }, 'Volume vol_123 is lost'],
      ['a build', { build: { id: 'bld_1', status: 'failed', failure } }, 'Build bld_1 failed (capacity_unavailable): The zone has no capacity'],
      ['something the error does not describe', undefined, 'It reached another status'],
    ])('%s', async (_, details, message) => {
      const error = await refusal(details)
        .volumes.wait('vol_123', { status: 'available' })
        .catch((e: unknown) => e);
      expect(error).toBeInstanceOf(UnexpectedStatusError);
      expect((error as UnexpectedStatusError).message).toBe(message);
      expect((error as UnexpectedStatusError).code).toBe('unexpected_status');
    });

    it.each(['create', 'start'] as const)('a workspace that %s waits for', async (method) => {
      const { fetch } = createMockFetch(({ method }) =>
        jsonResponse({ ...sampleWorkspace, ...(method === 'GET' ? { status: 'failed', failure } : { status: 'creating' }) }),
      );
      const { workspaces } = new Kibotos({ apiKey: 'kb_test', fetch });
      await expect(
        method === 'create' ? workspaces.create({ template: 'python-3.12' }) : workspaces.ref('wks_123').start(),
      ).rejects.toThrow('Workspace wks_123 failed (capacity_unavailable): The zone has no capacity');
    });
  });

  it('supports volume lost status in wait()', async () => {
    const { fetch, requests } = createMockFetch(() =>
      jsonResponse({ ...sampleVolume, status: 'lost' }),
    );
    const client = new Kibotos({ apiKey: 'kb_test', fetch });

    const vol = await client.volumes.wait('vol_123', { status: ['available', 'lost'] });
    expect(vol.status).toBe('lost');
    expect(requests[0]?.parsedUrl.searchParams.getAll('status')).toEqual(['available', 'lost']);
  });

  it('respects AbortSignal across multi-chunk wait()', async () => {
    const controller = new AbortController();

    const { fetch, requests } = createMockFetch((_req, idx) => {
      if (idx === 0) {
        controller.abort(new Error('stop-waiting'));
        return errorResponse(408, 'wait_timeout', 'Chunk 1 timed out', { retryable: true });
      }
      return jsonResponse(sampleWorkspace);
    });

    const client = new Kibotos({ apiKey: 'kb_test', fetch });

    await expect(
      client.workspaces.ref('wks_123').wait(
        { status: 'available', timeoutSeconds: 120 },
        { signal: controller.signal },
      ),
    ).rejects.toThrow('stop-waiting');

    expect(requests).toHaveLength(1);
  });

  it('validates status and timeoutSeconds arguments', async () => {
    const { fetch } = createMockFetch(() => jsonResponse(sampleWorkspace));
    const client = new Kibotos({ apiKey: 'kb_test', fetch });

    await expect(
      client.workspaces.ref('wks_123').wait({ status: [] }),
    ).rejects.toBeInstanceOf(KibotosError);

    await expect(
      client.workspaces.ref('wks_123').wait({ status: 'available', timeoutSeconds: 0 }),
    ).rejects.toBeInstanceOf(KibotosError);
  });
});

function neverReturningFetch(): { fetch: typeof globalThis.fetch; signals: (AbortSignal | null | undefined)[] } {
  const signals: (AbortSignal | null | undefined)[] = [];
  const fetch: typeof globalThis.fetch = (_input, init) =>
    new Promise<Response>((_resolve, reject) => {
      signals.push(init?.signal);
      init?.signal?.addEventListener('abort', () => reject(init.signal?.reason), { once: true });
    });
  return { fetch, signals };
}

function apiError(status: number, code: string, details?: Record<string, unknown>): KibotosAPIError {
  return new KibotosAPIError({ status, code, message: code, retryable: false, details });
}

describe('wait() timeout typing', () => {
  it('throws WaitTimeoutError with resource fields when budget exhausted', async () => {
    useWallClock();
    const { fetch } = createMockFetch((req) => {
      advanceClock(chunkSeconds(req));
      return errorResponse(408, 'wait_timeout', 'Still creating', {
        retryable: true,
        requestId: 'req_last',
        details: { workspace: { ...sampleWorkspace, status: 'creating' } },
      });
    });
    const client = new Kibotos({ apiKey: 'kb_test', fetch });

    const err = (await client.workspaces
      .ref('wks_123')
      .wait({ status: ['available'], timeoutSeconds: 5 })
      .catch((e: unknown) => e)) as WaitTimeoutError;

    expect(err).toBeInstanceOf(WaitTimeoutError);
    expect(err.status).toBe(408);
    expect(err.code).toBe('wait_timeout');
    expect(err.retryable).toBe(true);
    expect(err.resourceKind).toBe('workspace');
    expect(err.resourceId).toBe('wks_123');
    expect(err.lastStatus).toBe('creating');
    expect(err.targetStatuses).toEqual(['available']);
    expect(err.timeoutSeconds).toBe(5);
    expect(err.requestId).toBe('req_last');
    expect(err.resource?.status).toBe('creating');
    expect(err.message).toBe(
      'Timed out after 5s waiting for workspace wks_123 to reach available (last status: creating)',
    );
    expect(err.cause).toBeInstanceOf(WaitTimeoutError);
    expect((err.cause as WaitTimeoutError).message).toBe('Still creating');
  });

  it('omits the last status clause when no resource was seen', async () => {
    useWallClock();
    const { fetch } = createMockFetch((req) => {
      advanceClock(chunkSeconds(req));
      return errorResponse(408, 'wait_timeout', 'x', { retryable: true });
    });
    const client = new Kibotos({ apiKey: 'kb_test', fetch });
    const err = (await client.volumes
      .wait('vol_9', { status: ['available', 'lost'], timeoutSeconds: 3 })
      .catch((e: unknown) => e)) as WaitTimeoutError;
    expect(err.message).toBe('Timed out after 3s waiting for volume vol_9 to reach available or lost');
    expect(err.resourceKind).toBe('volume');
    expect(err.lastStatus).toBe('');
  });

  it('fills volume fields on volume wait timeout', async () => {
    useWallClock();
    const { fetch } = createMockFetch((req) => {
      advanceClock(chunkSeconds(req));
      return errorResponse(408, 'wait_timeout', 'x', {
        retryable: true,
        details: { volume: { ...sampleVolume, status: 'creating' } },
      });
    });
    const client = new Kibotos({ apiKey: 'kb_test', fetch });
    const err = (await client.volumes
      .wait('vol_123', { status: 'available', timeoutSeconds: 2 })
      .catch((e: unknown) => e)) as WaitTimeoutError;
    expect(err.resourceKind).toBe('volume');
    expect(err.lastStatus).toBe('creating');
    expect(resourceFromError(err)?.volume?.id).toBe('vol_123');
  });

  it('maps AbortSignal.timeout to WaitTimeoutError', async () => {
    const { fetch } = neverReturningFetch();
    const client = new Kibotos({ apiKey: 'kb_test', fetch });
    const err = (await client.workspaces
      .ref('wks_123')
      .wait({ status: 'available', timeoutSeconds: 30 }, { signal: AbortSignal.timeout(30) })
      .catch((e: unknown) => e)) as WaitTimeoutError;
    expect(err).toBeInstanceOf(WaitTimeoutError);
    expect(err.resourceId).toBe('wks_123');
    expect(isWaitTimeout(err)).toBe(true);
  });

  it('manual abort stays AbortError', async () => {
    const { fetch } = neverReturningFetch();
    const client = new Kibotos({ apiKey: 'kb_test', fetch });
    const controller = new AbortController();
    setTimeout(() => controller.abort(), 20);
    const err = (await client.workspaces
      .ref('wks_123')
      .wait({ status: 'available', timeoutSeconds: 30 }, { signal: controller.signal })
      .catch((e: unknown) => e)) as Error;
    expect(err).not.toBeInstanceOf(WaitTimeoutError);
    expect(err.name).toBe('AbortError');
  });

  it('re-polls after a per-request client timeout without transport retries, then ends in WaitTimeoutError', async () => {
    vi.useFakeTimers();
    try {
      const { fetch, signals } = neverReturningFetch();
      const client = new Kibotos({ apiKey: 'kb_test', fetch, maxRetries: 3 });
      // A user signal keeps the per-request limit on the (faked) setTimeout path.
      const controller = new AbortController();
      const p = client.workspaces
        .ref('wks_123')
        .wait(
{ status: 'available', timeoutSeconds: 3 },
          { signal: controller.signal, timeoutMs: 1000 },
        )
        .catch((e: unknown) => e);

      await vi.advanceTimersByTimeAsync(1100);
      // (b) the first request timed out client-side and the loop polled again.
      expect(signals).toHaveLength(2);

      await vi.advanceTimersByTimeAsync(5000);
      const err = await p;
      // (c) budget spent -> WaitTimeoutError; (a) one fetch per poll, no transport retries.
      expect(err).toBeInstanceOf(WaitTimeoutError);
      expect((err as WaitTimeoutError).timeoutSeconds).toBe(3);
      expect(signals).toHaveLength(3);
    } finally {
      vi.useRealTimers();
    }
  });
  it.each([
    [2, 17_000],
    [120, 75_000],
  ])('bounds the first request of a %is wait to %ims client-side', async (timeoutSeconds, limitMs) => {
    vi.useFakeTimers();
    try {
      const { fetch, signals } = neverReturningFetch();
      const client = new Kibotos({ apiKey: 'kb_test', fetch, maxRetries: 3 });
      // A user signal keeps the per-request limit on the (faked) setTimeout path.
      const controller = new AbortController();
      const p = client.workspaces
      .ref('wks_123')
      .wait({ status: 'available', timeoutSeconds }, { signal: controller.signal })
        .catch((e: unknown) => e);

      await vi.advanceTimersByTimeAsync(limitMs - 100);
      expect(signals).toHaveLength(1);
      expect(signals[0]?.aborted).toBe(false);

      await vi.advanceTimersByTimeAsync(200);
      expect(signals[0]?.aborted).toBe(true);

      controller.abort();
      await p;
    } finally {
      vi.useRealTimers();
    }
  });
});

describe('wait() budget', () => {
  it('keeps waiting the full wall-clock budget when the server 408s early', async () => {
    useWallClock();
    // The server answers every 60s chunk with a 408 after only 5s.
    const { fetch, requests } = createMockFetch(() => {
      advanceClock(5);
      return errorResponse(408, 'wait_timeout', 'early', { retryable: true });
    });
    const client = new Kibotos({ apiKey: 'kb_test', fetch });

    const err = await client.workspaces
      .ref('wks_123')
      .wait({ status: 'available', timeoutSeconds: 30 })
      .catch((e: unknown) => e);

    expect(err).toBeInstanceOf(WaitTimeoutError);
    expect(requests).toHaveLength(6);
    expect(requests.map((r) => r.parsedUrl.searchParams.get('timeout'))).toEqual([
      '30',
      '25',
      '20',
      '15',
      '10',
      '5',
    ]);
  });

  it('fails with WaitTimeoutError instead of retrying 5xx past the budget', async () => {
    vi.useFakeTimers();
    const startedAt = Date.now();
    const { fetch, requests } = createMockFetch(() =>
      errorResponse(503, 'unavailable', 'try later', { retryable: true }),
    );
    const client = new Kibotos({ apiKey: 'kb_test', fetch, maxRetries: 20 });
    const sleeps: number[] = [];
    let failedAt = Infinity;
    const realSetTimeout = globalThis.setTimeout;
    const spy = vi.spyOn(globalThis, 'setTimeout').mockImplementation(((fn: () => void, ms?: number) => {
      // Longer ones are the time limits of the attempts.
      if ((ms ?? 0) <= 8_000) sleeps.push(ms ?? 0);
      return realSetTimeout(fn, ms);
    }) as typeof setTimeout);

    const p = client.workspaces
      .ref('wks_123')
      .wait({ status: 'available', timeoutSeconds: 2 })
      .catch((e: unknown) => {
        failedAt = Date.now();
        return e;
      });
    await vi.advanceTimersByTimeAsync(60_000);
    const err = await p;
    spy.mockRestore();

    expect(err).toBeInstanceOf(WaitTimeoutError);
    const waitErr = err as WaitTimeoutError;
    expect(waitErr.timeoutSeconds).toBe(2);
    expect(waitErr.code).toBe('wait_timeout');
    // Total elapsed (fake) time stays within budget + one grace period.
    // More than one attempt happened, but no retry sleep ends past the deadline.
    expect(requests.length).toBeGreaterThan(1);
    expect(failedAt - startedAt).toBeLessThanOrEqual(2000);
    expect(sleeps.reduce((a, b) => a + b, 0)).toBeLessThan(2000);
  });
  it('re-polls instead of timing out when only the chunk limit ran out and budget remains', async () => {
    vi.useFakeTimers();
    const { fetch, requests } = createMockFetch((_req, idx) =>
      idx === 0
        ? errorResponse(503, 'unavailable', 'try later', {
            retryable: true,
            headers: { 'Retry-After': '80' },
          })
        : jsonResponse(sampleWorkspace),
    );
    const client = new Kibotos({ apiKey: 'kb_test', fetch, maxRetries: 3 });

    const p = client.workspaces.ref('wks_123').wait({ status: 'available', timeoutSeconds: 300 });
    await vi.advanceTimersByTimeAsync(100_000);
    const ws = await p;

    expect(ws.status).toBe('available');
    expect(requests).toHaveLength(2);
    // The next chunk is sized from the remaining wall-clock budget (~220s, capped at 60).
    expect(requests[1]?.parsedUrl.searchParams.get('timeout')).toBe('60');
  });

  it('bounds a retry inside a chunk by what is left of the chunk and the budget', async () => {
    vi.useFakeTimers();
    const startedAt = Date.now();
    const seen: { timeout: string | null; limit: number }[] = [];
    const fetch: typeof globalThis.fetch = (input, init) => {
      const url = new URL(typeof input === 'string' ? input : input instanceof URL ? input.toString() : input.url);
      const index = seen.length;
      seen.push({ timeout: url.searchParams.get('timeout'), limit: Date.now() - startedAt });
      if (index === 0) {
        return Promise.resolve(
          errorResponse(503, 'unavailable', 'try later', {
            retryable: true,
            headers: { 'Retry-After': '20' },
          }),
        );
      }
      return new Promise<Response>((_resolve, reject) => {
        init?.signal?.addEventListener('abort', () => reject(init.signal?.reason), { once: true });
      });
    };
    const client = new Kibotos({ apiKey: 'kb_test', fetch, maxRetries: 3 });
    const controller = new AbortController();
    let failedAt = Infinity;
    const p = client.workspaces
      .ref('wks_123')
      .wait({ status: 'available', timeoutSeconds: 30 }, { signal: controller.signal })
      .catch((e: unknown) => {
        failedAt = Date.now() - startedAt;
        return e;
      });
    await vi.advanceTimersByTimeAsync(120_000);
    const err = await p;

    expect(err).toBeInstanceOf(WaitTimeoutError);
    // 30s budget + 15s grace, even though the retry began 20s into the chunk.
    expect(failedAt).toBeLessThanOrEqual(45_000);
    // The retry asks for the remaining ~10s instead of the original 30s.
    expect(seen[0]?.timeout).toBe('30');
    expect(seen[1]?.timeout).toBe('10');
  });

  it.each([0, 3])('treats a stalled response body as a client timeout (maxRetries %i)', async (maxRetries) => {
    vi.useFakeTimers();
    const startedAt = Date.now();
    const fetch: typeof globalThis.fetch = (_input, init) => {
      const body = new ReadableStream<Uint8Array>({
        start(controller) {
          controller.enqueue(new TextEncoder().encode('{"id":'));
          init?.signal?.addEventListener('abort', () => controller.error(init.signal?.reason), { once: true });
        },
      });
      return Promise.resolve(new Response(body, { status: 200, headers: { 'Content-Type': 'application/json' } }));
    };
    const client = new Kibotos({ apiKey: 'kb_test', fetch, maxRetries });
    const controller = new AbortController();
    let failedAt = Infinity;
    const p = client.workspaces
      .ref('wks_123')
      .wait({ status: 'available', timeoutSeconds: 30 }, { signal: controller.signal })
      .catch((e: unknown) => {
        failedAt = Date.now() - startedAt;
        return e;
      });
    await vi.advanceTimersByTimeAsync(120_000);
    const err = await p;

    expect(err).toBeInstanceOf(WaitTimeoutError);
    expect(failedAt).toBeLessThanOrEqual(45_000);
  });
});

describe('error predicates', () => {
  const cases: [string, (e: unknown) => boolean, KibotosAPIError, KibotosAPIError][] = [
    ['isNotFound status', isNotFound, apiError(404, 'x'), apiError(400, 'bad')],
    ['isNotFound file_not_found', isNotFound, apiError(400, 'file_not_found'), apiError(400, 'bad')],
    ['isUnauthenticated', isUnauthenticated, apiError(401, 'x'), apiError(403, 'x')],
    ['isRateLimited', isRateLimited, apiError(429, 'x'), apiError(400, 'x')],
    ['isWaitTimeout', isWaitTimeout, apiError(408, 'x'), apiError(400, 'x')],
    ['isUnexpectedStatus', isUnexpectedStatus, apiError(409, 'unexpected_status'), apiError(409, 'x')],
    ['isStorageFull', isStorageFull, apiError(507, 'x'), apiError(400, 'x')],
    ['isCapabilityUnavailable', isCapabilityUnavailable, apiError(501, 'x'), apiError(400, 'x')],
    ['isTemplateUnavailable', isTemplateUnavailable, apiError(409, 'template_unavailable'), apiError(409, 'x')],
    ['isPackUnavailable', isPackUnavailable, apiError(409, 'pack_unavailable'), apiError(409, 'x')],
    ['isResourceInUse', isResourceInUse, apiError(409, 'resource_in_use'), apiError(409, 'x')],
    ['isInvalidState', isInvalidState, apiError(409, 'invalid_state'), apiError(409, 'x')],
    ['isResourceExhausted', isResourceExhausted, apiError(409, 'resource_exhausted'), apiError(409, 'x')],
    ['isOperationInProgress', isOperationInProgress, apiError(409, 'operation_in_progress'), apiError(409, 'x')],
    ['isCapacityUnavailable', isCapacityUnavailable, apiError(503, 'capacity_unavailable'), apiError(503, 'x')],
    ['isPermissionDenied status', isPermissionDenied, apiError(403, 'zone_not_permitted'), apiError(401, 'x')],
    ['isPermissionDenied code', isPermissionDenied, apiError(400, 'permission_denied'), apiError(400, 'x')],
    ['isConflict', isConflict, apiError(409, 'x'), apiError(400, 'x')],
  ];

  it.each(cases)('%s matches directly and through cause chains', (_name, pred, yes, no) => {
    expect(pred(yes)).toBe(true);
    expect(pred(no)).toBe(false);
    expect(pred(new Error('wrapper', { cause: new Error('mid', { cause: yes }) }))).toBe(true);
    expect(pred(new Error('plain'))).toBe(false);
    expect(pred(undefined)).toBe(false);
  });

  it('isRetryable follows the retryable flag and hasErrorCode matches any code', () => {
    const e = new KibotosAPIError({ status: 500, code: 'boom', message: 'm', retryable: true });
    expect(isRetryable(e)).toBe(true);
    expect(isRetryable(apiError(400, 'x'))).toBe(false);
    expect(hasErrorCode(new Error('w', { cause: e }), 'a', 'boom')).toBe(true);
    expect(hasErrorCode(e, 'a')).toBe(false);
  });
});

describe('resourceFromError', () => {
  it('reads workspace and volume details from API errors, including wrapped', async () => {
    const { fetch } = createMockFetch(() =>
      errorResponse(409, 'unexpected_status', 'failed', {
        details: { workspace: { ...sampleWorkspace, status: 'failed', failure: { code: 'oom', message: 'x' } } },
      }),
    );
    const client = new Kibotos({ apiKey: 'kb_test', fetch });
    const err = (await client.workspaces
      .ref('wks_123')
      .wait({ status: 'available' })
      .catch((e: unknown) => e)) as UnexpectedStatusError;

    const snap = resourceFromError(new Error('wrap', { cause: err }));
    expect(snap?.kind).toBe('workspace');
    expect(snap?.id).toBe('wks_123');
    expect(snap?.status).toBe('failed');
    expect(snap?.zone).toBe('global-1');
    expect(snap?.failure).toMatchObject({ code: 'oom' });
    expect(snap?.workspace?.name).toBe('agent-runner');
    expect(err.resource?.id).toBe('wks_123');

    const vol = resourceFromError(apiError(409, 'unexpected_status', { volume: sampleVolume }));
    expect(vol?.kind).toBe('volume');
    expect(vol?.volume?.size_gib).toBe(50);
  });

  it('returns undefined without details or for non-API errors', () => {
    expect(resourceFromError(apiError(409, 'x'))).toBeUndefined();
    expect(resourceFromError(apiError(409, 'x', { other: 1 }))).toBeUndefined();
    expect(resourceFromError(new Error('x'))).toBeUndefined();
    expect(resourceFromError(null)).toBeUndefined();
  });
});
