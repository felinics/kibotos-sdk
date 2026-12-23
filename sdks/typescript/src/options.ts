/** Options of a {@link Kibotos} client. */
export interface KibotosClientOptions {
  /** API key (`kb_...`). Defaults to the environment variable `KIBOTOS_API_KEY`. */
  apiKey?: string;

  /**
   * URL of the API, with or without the trailing `/v1`. Defaults to the environment variable
   * `KIBOTOS_API_URL`, then to `https://api.kibo.to/v1`.
   */
  baseUrl?: string;

  /**
   * The organization to act for. Only a session token of a user needs it; an API key belongs to
   * one organization.
   */
  organization?: string;

  /** How often a request that failed in a way that can pass is repeated. Default 3, 0 for never. */
  maxRetries?: number;

  /** The time limit of one attempt in milliseconds. Default 30000. */
  timeoutMs?: number;

  /** Used instead of the global `fetch`, for the API and for the data plane of workspaces. */
  fetch?: typeof globalThis.fetch;

  /** Headers for every request to the API. They are not sent to the data plane of workspaces. */
  defaultHeaders?: Record<string, string>;
}

/** Options every method takes. */
export interface CallOptions {
  /** Cancels the call, a delay before a retry included. */
  signal?: AbortSignal;

  /** The time limit of one attempt in milliseconds, instead of that of the client. */
  timeoutMs?: number;
}

/** Options every method that calls the API takes. */
export interface RequestOptions extends CallOptions {
  /**
   * The `Idempotency-Key` of a write (1 to 255 characters). By default the SDK makes one up and
   * uses it for every attempt of the call.
   */
  idempotencyKey?: string;

  /** Additional headers of this request. */
  headers?: Record<string, string>;
}
