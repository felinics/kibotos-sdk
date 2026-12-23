/** The longest delay setTimeout takes; a longer one would fire at once. */
const MAX_TIMER_MS = 2 ** 31 - 1;

/** What an aborted signal carries, or a standard AbortError when it carries nothing. */
export function abortReason(signal: AbortSignal): unknown {
  return signal.reason ?? new DOMException('The operation was aborted.', 'AbortError');
}

export function throwIfAborted(signal: AbortSignal | undefined): void {
  if (signal?.aborted) throw abortReason(signal);
}

/** Resolves after `ms`, or rejects as soon as `signal` aborts. */
export function sleep(ms: number, signal?: AbortSignal): Promise<void> {
  if (signal?.aborted) return Promise.reject(abortReason(signal));
  if (ms <= 0) return Promise.resolve();
  return new Promise<void>((resolve, reject) => {
    const onAbort = (): void => {
      clearTimeout(timer);
      reject(abortReason(signal!));
    };
    const timer = setTimeout(() => {
      signal?.removeEventListener('abort', onAbort);
      resolve();
    }, ms);
    signal?.addEventListener('abort', onAbort, { once: true });
  });
}

/** Waits for `promise`, but not past the abort of `signal`. The promise itself goes on. */
export function abortable<T>(promise: Promise<T>, signal?: AbortSignal): Promise<T> {
  if (!signal) return promise;
  if (signal.aborted) {
    promise.catch(() => {});
    return Promise.reject(abortReason(signal));
  }
  return new Promise<T>((resolve, reject) => {
    const onAbort = (): void => reject(abortReason(signal));
    signal.addEventListener('abort', onAbort, { once: true });
    promise.then(resolve, reject).finally(() => signal.removeEventListener('abort', onAbort));
  });
}

/** A signal that aborts with `parent`, by `abort()`, or after a time that `expire` sets. */
export interface Scope {
  readonly signal: AbortSignal;
  /** Aborts after `ms`. Calling it again starts the time anew; 0 stops it. */
  expire(ms: number): void;
  /** Whether the time set by `expire` ran out. */
  readonly expired: boolean;
  abort(reason?: unknown): void;
  /** Forgets the parent and the timer. The signal stays as it is. */
  release(): void;
}

export function createScope(parent?: AbortSignal, timeoutMs = 0): Scope {
  const controller = new AbortController();
  let timer: ReturnType<typeof setTimeout> | undefined;
  let expired = false;
  const onAbort = (): void => controller.abort(abortReason(parent!));
  if (parent?.aborted) onAbort();
  else parent?.addEventListener('abort', onAbort, { once: true });

  const scope: Scope = {
    signal: controller.signal,
    expire(ms) {
      clearTimeout(timer);
      if (!Number.isFinite(ms) || ms <= 0 || controller.signal.aborted) return;
      timer = setTimeout(() => {
        expired = true;
        controller.abort(new DOMException(`Timed out after ${ms}ms`, 'TimeoutError'));
      }, Math.min(ms, MAX_TIMER_MS));
    },
    get expired() {
      return expired;
    },
    abort(reason) {
      controller.abort(reason);
    },
    release() {
      clearTimeout(timer);
      parent?.removeEventListener('abort', onAbort);
    },
  };
  scope.expire(timeoutMs);
  return scope;
}
