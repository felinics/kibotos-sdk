import { abortReason } from './abort';
import { APIConnectionError, KibotosError, WaitTimeoutError, type ResourceKind } from './errors';
import { RetryDeadlineError, type WaitBudget } from './http';
import type { RequestOptions } from './options';

export const DEFAULT_WAIT_TIMEOUT_SECONDS = 300;
const MAX_CHUNK_SECONDS = 60;
/** Added to the client-side limit of each request, so that the server's own 408 normally comes first. */
const HTTP_TIMEOUT_BUFFER_SECONDS = 15;

export interface WaitParams<TStatus extends string> {
  /** The status to wait for, or several of them. */
  status: TStatus | TStatus[];
  /** How long to wait altogether. Default 300. */
  timeoutSeconds?: number;
}

function isTimeoutAbort(signal: AbortSignal | undefined): boolean {
  return signal?.aborted === true && (signal.reason as { name?: string } | undefined)?.name === 'TimeoutError';
}

/**
 * Polls a `/wait` endpoint, which answers within 60 seconds, until the resource has one of the
 * statuses. A spent budget throws {@link WaitTimeoutError}; an abort is thrown as it is.
 */
export async function waitForStatus<TResource, TStatus extends string>(
  kind: ResourceKind,
  id: string,
  params: WaitParams<TStatus>,
  opts: RequestOptions | undefined,
  poll: (
    query: { status: TStatus[]; timeout: number },
    opts: RequestOptions,
    budget: WaitBudget,
  ) => Promise<TResource>,
): Promise<TResource> {
  const statuses = Array.isArray(params.status) ? params.status : [params.status];
  if (statuses.length === 0) throw new KibotosError('wait() requires at least one target status');
  const totalSeconds = params.timeoutSeconds ?? DEFAULT_WAIT_TIMEOUT_SECONDS;
  if (!Number.isFinite(totalSeconds) || totalSeconds <= 0) {
    throw new KibotosError('wait() timeoutSeconds must be a positive number');
  }

  const signal = opts?.signal;
  const deadlineMs = Date.now() + totalSeconds * 1000;
  let lastTimeout: WaitTimeoutError | undefined;

  const timedOut = (): WaitTimeoutError => {
    const lastStatus = lastTimeout?.resource?.status ?? '';
    return new WaitTimeoutError({
      status: 408,
      code: 'wait_timeout',
      message:
        `Timed out after ${totalSeconds}s waiting for ${kind} ${id} to reach ${statuses.join(' or ')}` +
        (lastStatus ? ` (last status: ${lastStatus})` : ''),
      requestId: lastTimeout?.requestId,
      retryable: true,
      details: lastTimeout?.details,
      headers: lastTimeout?.headers,
      cause: lastTimeout,
      resourceKind: kind,
      resourceId: id,
      targetStatuses: statuses,
      lastStatus,
      timeoutSeconds: totalSeconds,
    });
  };

  while (true) {
    if (signal?.aborted) throw isTimeoutAbort(signal) ? timedOut() : abortReason(signal);

    // The budget is wall-clock: a 408 does not deduct the requested chunk, only elapsed time counts.
    const remainingSeconds = (deadlineMs - Date.now()) / 1000;
    if (remainingSeconds <= 0) throw timedOut();
    const chunkSeconds = Math.min(MAX_CHUNK_SECONDS, Math.max(1, Math.ceil(remainingSeconds)));
    const limitSeconds = Math.min(chunkSeconds, remainingSeconds);
    const timeoutMs = opts?.timeoutMs ?? Math.ceil((limitSeconds + HTTP_TIMEOUT_BUFFER_SECONDS) * 1000);

    try {
      return await poll(
        { status: statuses, timeout: chunkSeconds },
        { ...opts, timeoutMs },
        { deadlineMs, requestLimitMs: timeoutMs },
      );
    } catch (err) {
      if (isTimeoutAbort(signal)) throw timedOut();
      if (err instanceof RetryDeadlineError) {
        // Only the limit of this request ran out: the head of the loop decides about the rest.
        if (err.reason === 'request') continue;
        throw timedOut();
      }
      if (err instanceof WaitTimeoutError) {
        lastTimeout = err;
        continue;
      }
      if (err instanceof APIConnectionError && err.timedOut) continue;
      throw err;
    }
  }
}
