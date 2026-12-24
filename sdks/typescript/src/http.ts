import { version } from '../package.json';
import { createScope, sleep, throwIfAborted, abortReason } from './abort';
import {
  APIConnectionError,
  KibotosAPIError,
  KibotosError,
  RateLimitError,
  createAPIError,
  parseRetryAfterMs,
} from './errors';
import { createClient, createConfig, type Client } from './gen/v1/client';
import type { KibotosClientOptions, RequestOptions } from './options';

export const DEFAULT_BASE_URL = 'https://api.kibo.to/v1';
export const DEFAULT_MAX_RETRIES = 3;
export const DEFAULT_TIMEOUT_MS = 30_000;
export const SDK_VERSION: string = version;
export const USER_AGENT = `@kibotos/sdk/${SDK_VERSION}`;

const INITIAL_RETRY_DELAY_MS = 500;
const MAX_RETRY_DELAY_MS = 8_000;

/** How `wait()` bounds a request together with its retries. */
export interface WaitBudget {
  /**
   * Wall-clock deadline (epoch ms). A retry whose backoff would end at or after it is abandoned
   * with {@link RetryDeadlineError}, so retried failures cannot outlast the wait.
   */
  deadlineMs: number;
  /** The limit of this request including its retries. Retried attempts get what is left of it. */
  requestLimitMs: number;
}

/** Internal: a retry was abandoned because its backoff would pass the wait budget. */
export class RetryDeadlineError extends Error {
  /**
   * `budget`: the wait budget is spent or the next sleep would pass it. `request`: only the limit
   * of this request ran out; budget remains, so the wait loop polls again.
   */
  constructor(
    readonly lastError: unknown,
    readonly reason: 'budget' | 'request' = 'budget',
  ) {
    super('Retry abandoned: the wait budget would be exceeded');
    this.name = 'RetryDeadlineError';
  }
}

/** What every generated v1 call takes. The `fetch` in it does the retries. */
export interface CallBase {
  client: Client;
  throwOnError: true;
  parseAs: 'json';
  fetch: typeof globalThis.fetch;
}

/** Reads an environment variable where there is a `process`; Workers and browsers have none. */
export function readEnv(name: string): string | undefined {
  try {
    const value = (globalThis as { process?: { env?: Record<string, string | undefined> } }).process?.env?.[name];
    return typeof value === 'string' && value.length > 0 ? value : undefined;
  } catch {
    return undefined;
  }
}

/** Accepts the API's URL with or without the trailing `/v1`. */
export function normalizeBaseUrl(rawUrl: string): string {
  const trimmed = rawUrl.trim().replace(/\/+$/, '');
  if (trimmed.length === 0) return DEFAULT_BASE_URL;
  return trimmed.endsWith('/v1') ? trimmed : `${trimmed}/v1`;
}

/** Exponential backoff with jitter, unless the server said how long to wait. */
export function backoffMs(attempt: number, retryAfterMs?: number): number {
  if (retryAfterMs !== undefined && Number.isFinite(retryAfterMs) && retryAfterMs >= 0) return retryAfterMs;
  const delay = Math.min(INITIAL_RETRY_DELAY_MS * 2 ** attempt, MAX_RETRY_DELAY_MS);
  return Math.round(delay * (0.5 + Math.random() * 0.5));
}

export function connectionError(cause: unknown, timedOutAfterMs?: number): APIConnectionError {
  if (cause instanceof APIConnectionError) return cause;
  if (timedOutAfterMs !== undefined) {
    return new APIConnectionError(`Request timed out after ${timedOutAfterMs}ms`, { cause, timedOut: true });
  }
  // Node hides the reason of "fetch failed" in the cause.
  const inner = cause instanceof Error && cause.cause instanceof Error ? cause.cause.message : '';
  const outer = cause instanceof Error ? cause.message : String(cause);
  const detail = inner && inner !== outer ? `${outer}: ${inner}` : outer;
  return new APIConnectionError(detail ? `Network error: ${detail}` : 'Network error', { cause });
}

/** A path segment that would make the URL name another resource. */
function checkPath(path: Record<string, unknown> | undefined): void {
  for (const [name, value] of Object.entries(path ?? {})) {
    if (typeof value !== 'string' || value === '' || value === '.' || value === '..') {
      throw new KibotosError(`Invalid ${name}: ${JSON.stringify(value)}`);
    }
  }
}

/**
 * A generated client that does not see the option it was chosen by. It would pass `client` on to
 * `new Request()`, where Deno takes it for one of its own options and fails.
 */
function withoutClientOption(config: Parameters<typeof createClient>[0]): Client {
  const client = createClient(config);
  const wrap = (method: 'get' | 'post' | 'put' | 'patch' | 'delete') => {
    const send = client[method] as (options: object) => unknown;
    return (options: object) => send({ ...options, client: undefined });
  };
  return {
    ...client,
    get: wrap('get'),
    post: wrap('post'),
    put: wrap('put'),
    patch: wrap('patch'),
    delete: wrap('delete'),
  } as Client;
}

/** Sends the calls of the generated v1 client: authentication, retries, timeouts and errors. */
export class HttpClient {
  /** Always ends in `/v1`. */
  readonly baseUrl: string;
  readonly maxRetries: number;
  readonly timeoutMs: number;
  readonly fetch: typeof globalThis.fetch;
  private readonly headers: Headers;
  private readonly client: Client;

  constructor(options: KibotosClientOptions = {}) {
    this.baseUrl = normalizeBaseUrl(options.baseUrl ?? readEnv('KIBOTOS_API_URL') ?? DEFAULT_BASE_URL);
    this.maxRetries = Math.max(0, options.maxRetries ?? DEFAULT_MAX_RETRIES);
    this.timeoutMs = options.timeoutMs ?? DEFAULT_TIMEOUT_MS;

    const fetchImpl = options.fetch ?? globalThis.fetch;
    if (typeof fetchImpl !== 'function') {
      throw new KibotosError('This runtime has no global fetch. Pass one in the `fetch` option.');
    }
    // Called without a receiver: some runtimes refuse a fetch that is called as a method.
    this.fetch = (input, init) => fetchImpl(input, init);

    const headers = new Headers({ Accept: 'application/json', 'User-Agent': USER_AGENT });
    const apiKey = options.apiKey ?? readEnv('KIBOTOS_API_KEY');
    if (apiKey) headers.set('Authorization', `Bearer ${apiKey}`);
    if (options.organization) headers.set('X-Kibotos-Organization', options.organization);
    for (const [name, value] of Object.entries(options.defaultHeaders ?? {})) headers.set(name, value);
    this.headers = headers;

    this.client = withoutClientOption(
      createConfig({
        // The paths of the generated calls start with /v1.
        baseUrl: this.baseUrl.slice(0, -'/v1'.length),
        requestValidator: async (request) => checkPath((request as { path?: Record<string, unknown> }).path),
      }),
    );
  }

  /** Runs one generated v1 call and returns the decoded body. */
  async call<T>(
    operation: (base: CallBase) => Promise<{ data: T; response: Response }>,
    opts?: RequestOptions,
    budget?: WaitBudget,
  ): Promise<T> {
    return (await this.callWithResponse(operation, opts, budget)).data;
  }

  /** Like {@link call}, for the callers that need a header or the status. */
  callWithResponse<T>(
    operation: (base: CallBase) => Promise<{ data: T; response: Response }>,
    opts?: RequestOptions,
    budget?: WaitBudget,
  ): Promise<{ data: T; response: Response }> {
    return operation({
      client: this.client,
      throwOnError: true,
      parseAs: 'json',
      fetch: (request) => this.send(request as Request, opts, budget),
    });
  }

  private async send(request: Request, opts: RequestOptions = {}, budget?: WaitBudget): Promise<Response> {
    const { method } = request;
    const timeoutMs = opts.timeoutMs ?? this.timeoutMs;
    const startedAt = Date.now();
    const body = method === 'GET' ? undefined : (await request.text()) || undefined;

    // Built once, so every attempt carries the same Idempotency-Key.
    const headers = new Headers(this.headers);
    request.headers.forEach((value, name) => headers.set(name, value));
    for (const [name, value] of Object.entries(opts.headers ?? {})) headers.set(name, value);
    if (opts.idempotencyKey) headers.set('Idempotency-Key', opts.idempotencyKey);
    else if (method !== 'GET' && !headers.has('Idempotency-Key')) headers.set('Idempotency-Key', crypto.randomUUID());

    let url = request.url;
    let attemptMs = timeoutMs;
    for (let attempt = 0; ; attempt += 1) {
      let error: APIConnectionError | KibotosAPIError;
      let retryAfterMs: number | undefined;
      try {
        return await this.attempt(url, { method, headers, body }, attemptMs, opts.signal);
      } catch (caught) {
        if (caught instanceof APIConnectionError) {
          // The wait loop repeats a timed out request itself, within its budget.
          if (budget && caught.timedOut) throw caught;
          error = caught;
        } else if (caught instanceof KibotosAPIError && caught.retryable) {
          if (budget && caught.status === 408) throw caught;
          retryAfterMs =
            caught instanceof RateLimitError
              ? caught.retryAfterMs
              : parseRetryAfterMs(caught.headers?.get('Retry-After'));
          error = caught;
        } else {
          throw caught;
        }
      }
      if (attempt >= this.maxRetries) throw error;

      const delayMs = backoffMs(attempt, retryAfterMs);
      if (budget && Date.now() + delayMs >= budget.deadlineMs) throw new RetryDeadlineError(error);
      await sleep(delayMs, opts.signal);

      if (budget) {
        const now = Date.now();
        const budgetLeftMs = budget.deadlineMs - now;
        const requestLeftMs = startedAt + budget.requestLimitMs - now;
        if (budgetLeftMs <= 0) throw new RetryDeadlineError(error, 'budget');
        if (requestLeftMs <= 0) throw new RetryDeadlineError(error, 'request');
        attemptMs = Math.min(timeoutMs, requestLeftMs);
        const retryUrl = new URL(url);
        retryUrl.searchParams.set('timeout', String(Math.min(60, Math.max(1, Math.ceil(budgetLeftMs / 1000)))));
        url = retryUrl.toString();
      }
    }
  }

  /** One attempt: a response whose body is complete, or an error of this SDK. */
  private async attempt(
    url: string,
    init: RequestInit,
    timeoutMs: number,
    signal: AbortSignal | undefined,
  ): Promise<Response> {
    throwIfAborted(signal);
    const scope = createScope(signal, timeoutMs);
    let response: Response | undefined;
    let text = '';
    try {
      // Redirects are not followed: the API sends none, and one would carry the key elsewhere.
      response = await this.fetch(url, { ...init, redirect: 'manual', signal: scope.signal });
      text = await response.text();
    } catch (cause) {
      if (signal?.aborted) throw abortReason(signal);
      // The status alone settles these two; a retry would not change the answer.
      if (response?.status !== 507 && response?.status !== 501) {
        throw connectionError(cause, scope.expired ? timeoutMs : undefined);
      }
    } finally {
      scope.release();
    }

    const { status, statusText, headers } = response!;
    let decoded: unknown;
    let valid = true;
    if (text) {
      try {
        decoded = JSON.parse(text);
      } catch {
        valid = false;
      }
    }
    if (!response!.ok) throw createAPIError(status, headers, decoded, statusText || undefined);
    if (!valid) {
      throw new KibotosAPIError({
        status,
        code: 'invalid_response',
        message: 'The API answered with something that is not JSON. Check the base URL.',
        requestId: headers.get('Request-Id') ?? undefined,
        retryable: false,
        headers,
      });
    }
    return new Response(text || null, { status, headers });
  }
}
