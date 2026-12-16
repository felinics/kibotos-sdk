import {
  APIConnectionError,
  KibotosError,
  WaitTimeoutError,
  type ResourceKind,
} from './errors';
import { RetryDeadlineError, type HttpClient } from './http';
import type { RequestOptions } from './types';

const DEFAULT_WAIT_TIMEOUT_SECONDS = 30;
const MAX_CHUNK_TIMEOUT_SECONDS = 60;
/** Slack added to each wait request's client-side limit so the server's own 408 normally arrives first. */
const HTTP_TIMEOUT_BUFFER_SECONDS = 15;

export interface WaitLoopParams<TStatus extends string> {
  path: string;
  resourceKind: ResourceKind;
  resourceId: string;
  status: TStatus | TStatus[];
  timeoutSeconds?: number;
  opts?: RequestOptions;
}

function isTimeoutAbort(signal: AbortSignal | undefined): boolean {
  return signal?.aborted === true && (signal.reason as { name?: string } | undefined)?.name === 'TimeoutError';
}

/**
 * Executes long-polling `GET .../wait` calls, automatically chunking requests into
 * `<= 60s` server windows when `timeoutSeconds > 60`. Budget exhaustion throws
 * {@link WaitTimeoutError}; a manual abort is re-thrown unchanged.
 */
export async function executeWaitLoop<TResource, TStatus extends string>(
  http: HttpClient,
  params: WaitLoopParams<TStatus>,
): Promise<TResource> {
  const statuses = Array.isArray(params.status) ? params.status : [params.status];
  if (statuses.length === 0) {
    throw new KibotosError('wait() requires at least one target status');
  }

  const totalTimeoutSeconds = params.timeoutSeconds ?? DEFAULT_WAIT_TIMEOUT_SECONDS;
  if (!Number.isFinite(totalTimeoutSeconds) || totalTimeoutSeconds <= 0) {
    throw new KibotosError('wait() timeoutSeconds must be a positive number');
  }

  const signal = params.opts?.signal;
  const deadlineMs = Date.now() + totalTimeoutSeconds * 1000;
  let lastTimeout: WaitTimeoutError | undefined;

  const timedOut = (): WaitTimeoutError => {
    const lastStatus = lastTimeout?.resource?.status ?? '';
    let message = `Timed out after ${totalTimeoutSeconds}s waiting for ${params.resourceKind} ${params.resourceId} to reach ${statuses.join(' or ')}`;
    if (lastStatus !== '') {
      message += ` (last status: ${lastStatus})`;
    }
    return new WaitTimeoutError({
      status: 408,
      code: 'wait_timeout',
      message,
      requestId: lastTimeout?.requestId,
      retryable: true,
      details: lastTimeout?.details,
      headers: lastTimeout?.headers,
      cause: lastTimeout,
      resourceKind: params.resourceKind,
      resourceId: params.resourceId,
      targetStatuses: statuses,
      lastStatus,
      timeoutSeconds: totalTimeoutSeconds,
    });
  };

  while (true) {
    if (signal?.aborted) {
      if (isTimeoutAbort(signal)) {
        throw timedOut();
      }
      throw signal.reason ?? new Error('The operation was aborted.');
    }

    // The budget is wall-clock: a 408 does not deduct the requested chunk, only elapsed time counts.
    const remainingBudgetSeconds = (deadlineMs - Date.now()) / 1000;
    if (remainingBudgetSeconds <= 0) {
      throw timedOut();
    }

    const chunkSeconds = Math.min(
      MAX_CHUNK_TIMEOUT_SECONDS,
      Math.max(1, Math.ceil(remainingBudgetSeconds)),
    );

    const query = new URLSearchParams();
    for (const status of statuses) {
      query.append('status', status);
    }
    query.set('timeout', String(chunkSeconds));

    // The per-request client limit is bound to this chunk (not the overall deadline) plus a
    // grace period, unless the caller explicitly provided opts.timeoutMs.
    const limitSeconds = Math.min(chunkSeconds, remainingBudgetSeconds);
    const effectiveOpts: RequestOptions = {
      ...params.opts,
      timeoutMs:
        params.opts?.timeoutMs ?? Math.ceil((limitSeconds + HTTP_TIMEOUT_BUFFER_SECONDS) * 1000),
    };

    try {
      return await http.request<TResource>({
        method: 'GET',
        path: params.path,
        query,
        opts: effectiveOpts,
        disableWaitTimeoutRetry: true,
        retryDeadlineMs: deadlineMs,
        chunkLimitMs: effectiveOpts.timeoutMs,
      });
    } catch (err) {
      if (isTimeoutAbort(signal)) {
        throw timedOut();
      }
      if (err instanceof RetryDeadlineError) {
        if (err.reason === 'chunk') {
          // Only this chunk's limit ran out; the loop head reports a spent budget, otherwise
          // the next chunk is sized from the remaining wall-clock time (as in Go).
          continue;
        }
        // A retry (5xx, network failure, body-read timeout) would sleep past the budget.
        throw timedOut();
      }
      if (err instanceof WaitTimeoutError) {
        lastTimeout = err;
        continue;
      }
      if (err instanceof APIConnectionError && err.timedOut) {
        // Per-request limit elapsed with no server response; the loop head reports the
        // timeout once the budget is spent, otherwise we poll again.
        continue;
      }
      throw err;
    }
  }
}
