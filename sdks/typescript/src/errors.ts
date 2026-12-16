import type { ErrorEnvelope, Failure, Volume, Workspace } from './types';

export interface KibotosAPIErrorInit {
  status: number;
  code: string;
  message: string;
  requestId?: string;
  retryable: boolean;
  details?: Record<string, unknown>;
  headers?: Headers;
  cause?: unknown;
}

/**
 * Base error class for all errors thrown by `@kibotos/sdk`.
 */
export class KibotosError extends Error {
  constructor(message: string, options?: { cause?: unknown }) {
    super(message, options);
    this.name = new.target.name;
    Object.setPrototypeOf(this, new.target.prototype);
  }
}

/**
 * Thrown when a request fails to reach the Kibotos API due to network errors or timeouts.
 */
export class APIConnectionError extends KibotosError {
  /** True when the failure was the per-request client-side timeout elapsing. */
  readonly timedOut: boolean;

  constructor(
    message = 'Failed to connect to the Kibotos API',
    options?: { cause?: unknown; timedOut?: boolean },
  ) {
    super(message, options?.cause !== undefined ? { cause: options.cause } : undefined);
    this.timedOut = options?.timedOut ?? false;
  }
}

export type ResourceKind = 'workspace' | 'volume';

/**
 * Resource state embedded in an error's `details` (for example a 409 `unexpected_status`
 * or a wait timeout).
 */
export interface ResourceSnapshot {
  kind: ResourceKind;
  id: string;
  status: string;
  zone: string;
  failure: Failure | null;
  workspace?: Workspace;
  volume?: Volume;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function snapshotFromDetails(details: Record<string, unknown> | undefined): ResourceSnapshot | undefined {
  if (!details) {
    return undefined;
  }
  const ws = details['workspace'];
  if (isRecord(ws)) {
    const workspace = ws as unknown as Workspace;
    return {
      kind: 'workspace',
      id: workspace.id ?? '',
      status: workspace.status ?? '',
      zone: workspace.zone ?? '',
      failure: workspace.failure ?? null,
      workspace,
    };
  }
  const vol = details['volume'];
  if (isRecord(vol)) {
    const volume = vol as unknown as Volume;
    return {
      kind: 'volume',
      id: volume.id ?? '',
      status: volume.status ?? '',
      zone: volume.zone ?? '',
      failure: volume.failure ?? null,
      volume,
    };
  }
  return undefined;
}

/**
 * Thrown when the Kibotos API returns a non-2xx HTTP response.
 */
export class KibotosAPIError extends KibotosError {
  readonly status: number;
  readonly code: string;
  readonly requestId: string | undefined;
  readonly retryable: boolean;
  readonly details: Record<string, unknown> | undefined;
  readonly headers: Headers | undefined;

  constructor(init: KibotosAPIErrorInit) {
    super(init.message, init.cause !== undefined ? { cause: init.cause } : undefined);
    this.status = init.status;
    this.code = init.code;
    this.requestId = init.requestId;
    this.retryable = init.retryable;
    this.details = init.details;
    this.headers = init.headers;
  }
}

/**
 * Thrown on HTTP 401 responses (e.g. `unauthenticated`).
 */
export class AuthenticationError extends KibotosAPIError {}

/**
 * Thrown on HTTP 403 responses (e.g. `permission_denied`, `zone_not_permitted`, `quota_exceeded`).
 */
export class PermissionDeniedError extends KibotosAPIError {}

/**
 * Thrown on HTTP 404 responses (e.g. `workspace_not_found`, `volume_not_found`).
 */
export class NotFoundError extends KibotosAPIError {}

export interface WaitTimeoutErrorInit extends KibotosAPIErrorInit {
  resourceKind?: ResourceKind;
  resourceId?: string;
  targetStatuses?: string[];
  lastStatus?: string;
  timeoutSeconds?: number;
}

/**
 * Thrown on HTTP 408 responses (e.g. `wait_timeout`), and by `wait()` when its time budget
 * is exhausted. In the latter case `cause` is the last 408 from the server, if any.
 */
export class WaitTimeoutError extends KibotosAPIError {
  readonly resourceKind: ResourceKind | undefined;
  readonly resourceId: string | undefined;
  readonly targetStatuses: string[];
  readonly lastStatus: string;
  readonly timeoutSeconds: number | undefined;

  constructor(init: WaitTimeoutErrorInit) {
    super(init);
    this.resourceKind = init.resourceKind;
    this.resourceId = init.resourceId;
    this.targetStatuses = init.targetStatuses ?? [];
    this.lastStatus = init.lastStatus ?? '';
    this.timeoutSeconds = init.timeoutSeconds;
  }

  /** The resource snapshot carried in `details`, if any. */
  get resource(): ResourceSnapshot | undefined {
    return snapshotFromDetails(this.details);
  }
}

/**
 * Thrown on HTTP 409 responses (e.g. `invalid_state`, `operation_in_progress`, `volume_attached`).
 */
export class ConflictError extends KibotosAPIError {}

/**
 * Thrown on HTTP 409 responses with error code `unexpected_status` during `wait()` calls.
 */
export class UnexpectedStatusError extends ConflictError {
  /** The resource snapshot carried in `details`, if any. */
  get resource(): ResourceSnapshot | undefined {
    return snapshotFromDetails(this.details);
  }
}

/**
 * Thrown on HTTP 429 responses (`rate_limited`).
 */
export class RateLimitError extends KibotosAPIError {
  /** Parsed `Retry-After` delay in milliseconds, if provided by the server. */
  readonly retryAfterMs: number | undefined;

  constructor(init: KibotosAPIErrorInit & { retryAfterMs?: number }) {
    super(init);
    this.retryAfterMs = init.retryAfterMs;
  }
}

export class StorageFullError extends KibotosAPIError {}

export class CapabilityUnavailableError extends KibotosAPIError {}

const DEFAULT_RETRYABLE_STATUSES = new Set([429, 500, 502, 503, 504]);

/**
 * Parses an HTTP `Retry-After` header (delta-seconds or HTTP-date) into milliseconds.
 * Returns `undefined` if the header is missing or unparseable.
 */
export function parseRetryAfterMs(headerValue: string | null | undefined, nowMs = Date.now()): number | undefined {
  if (!headerValue) {
    return undefined;
  }
  const trimmed = headerValue.trim();
  if (trimmed.length === 0) {
    return undefined;
  }

  // Delta-seconds format (e.g. "2" or "1.5")
  const seconds = Number(trimmed);
  if (Number.isFinite(seconds) && seconds >= 0) {
    return Math.round(seconds * 1000);
  }

  // HTTP-date format (e.g. "Wed, 21 Oct 2026 07:28:00 GMT")
  const dateMs = Date.parse(trimmed);
  if (!Number.isNaN(dateMs)) {
    return Math.max(0, dateMs - nowMs);
  }

  return undefined;
}

function isErrorEnvelope(value: unknown): value is ErrorEnvelope {
  if (typeof value !== 'object' || value === null) {
    return false;
  }
  const err = (value as { error?: unknown }).error;
  return typeof err === 'object' && err !== null;
}

/**
 * Constructs the most specific {@link KibotosAPIError} subclass from a failed HTTP response.
 */
export function createAPIError(
  status: number,
  headers: Headers,
  body: unknown,
  fallbackMessage?: string,
): KibotosAPIError {
  const headerRequestId = headers.get('Request-Id') ?? undefined;
  let code = 'http_error';
  let message = fallbackMessage || `Kibotos API request failed with status ${status}`;
  let requestId = headerRequestId;
  let retryable = DEFAULT_RETRYABLE_STATUSES.has(status);
  let details: Record<string, unknown> | undefined;

  if (isErrorEnvelope(body)) {
    const err = body.error;
    if (typeof err.code === 'string' && err.code.length > 0) {
      code = err.code;
    }
    if (typeof err.message === 'string' && err.message.length > 0) {
      message = err.message;
    }
    if (typeof err.request_id === 'string' && err.request_id.length > 0) {
      requestId = err.request_id;
    }
    if (typeof err.retryable === 'boolean') {
      retryable = err.retryable;
    }
    if (typeof err.details === 'object' && err.details !== null && !Array.isArray(err.details)) {
      details = err.details;
    }
  }

  const init: KibotosAPIErrorInit = {
    status,
    code,
    message,
    requestId,
    retryable,
    details,
    headers,
  };

  if (status === 507 || code === 'storage_full') {
    return new StorageFullError({ ...init, retryable: false });
  }
  if (status === 501 || code === 'capability_unavailable') {
    return new CapabilityUnavailableError({ ...init, retryable: false });
  }
  if (status === 401) {
    return new AuthenticationError(init);
  }
  if (status === 403) {
    return new PermissionDeniedError(init);
  }
  if (status === 404) {
    return new NotFoundError(init);
  }
  if (status === 408) {
    return new WaitTimeoutError(init);
  }
  if (status === 409) {
    if (code === 'unexpected_status') {
      return new UnexpectedStatusError(init);
    }
    if (['template_unavailable', 'pack_unavailable', 'resource_exhausted'].includes(code)) {
      return new ConflictError({ ...init, retryable: false });
    }
    return new ConflictError(init);
  }
  if (status === 429) {
    const retryAfterMs = parseRetryAfterMs(headers.get('Retry-After'));
    return new RateLimitError({ ...init, retryAfterMs });
  }

  return new KibotosAPIError(init);
}

const MAX_CAUSE_DEPTH = 32;

/** Finds the first error in the `cause` chain (including `err` itself) matching `match`. */
function findInChain<T>(err: unknown, match: (e: unknown) => e is T): T | undefined {
  let cur: unknown = err;
  for (let i = 0; i < MAX_CAUSE_DEPTH && cur !== undefined && cur !== null; i++) {
    if (match(cur)) {
      return cur;
    }
    cur = (cur as { cause?: unknown }).cause;
  }
  return undefined;
}

function findAPIError(err: unknown): KibotosAPIError | undefined {
  return findInChain(err, (e): e is KibotosAPIError => e instanceof KibotosAPIError);
}

/**
 * Extracts the workspace or volume snapshot carried in an error's `details`
 * (for example a 409 `unexpected_status` or a wait timeout). Works on wrapped errors.
 */
export function resourceFromError(err: unknown): ResourceSnapshot | undefined {
  return snapshotFromDetails(findAPIError(err)?.details);
}

/** Reports whether `err` (or an error in its `cause` chain) is an API error with one of `codes`. */
export function hasErrorCode(err: unknown, ...codes: string[]): boolean {
  const api = findAPIError(err);
  return api !== undefined && codes.includes(api.code);
}

const NOT_FOUND_CODES = [
  'not_found',
  'workspace_not_found',
  'volume_not_found',
  'exposure_not_found',
  'template_not_found',
  'template_revision_not_found',
  'pack_not_found',
  'egress_not_found',
  'resolver_not_found',
  'file_not_found',
];

export function isNotFound(err: unknown): boolean {
  const api = findAPIError(err);
  return api !== undefined && (api.status === 404 || NOT_FOUND_CODES.includes(api.code));
}

export function isRetryable(err: unknown): boolean {
  return findAPIError(err)?.retryable ?? false;
}

export function isRateLimited(err: unknown): boolean {
  const api = findAPIError(err);
  return api !== undefined && (api.status === 429 || api.code === 'rate_limited');
}

export function isWaitTimeout(err: unknown): boolean {
  if (findInChain(err, (e): e is WaitTimeoutError => e instanceof WaitTimeoutError)) {
    return true;
  }
  const api = findAPIError(err);
  return api !== undefined && (api.code === 'wait_timeout' || api.status === 408);
}

export function isUnauthenticated(err: unknown): boolean {
  const api = findAPIError(err);
  return api !== undefined && (api.status === 401 || api.code === 'unauthenticated');
}

export function isUnexpectedStatus(err: unknown): boolean {
  return hasErrorCode(err, 'unexpected_status');
}

export function isStorageFull(err: unknown): boolean {
  const api = findAPIError(err);
  return api !== undefined && (api.status === 507 || api.code === 'storage_full');
}

export function isCapabilityUnavailable(err: unknown): boolean {
  const api = findAPIError(err);
  return api !== undefined && (api.status === 501 || api.code === 'capability_unavailable');
}

export function isTemplateUnavailable(err: unknown): boolean {
  return hasErrorCode(err, 'template_unavailable');
}

export function isPackUnavailable(err: unknown): boolean {
  return hasErrorCode(err, 'pack_unavailable');
}

export function isResourceInUse(err: unknown): boolean {
  return hasErrorCode(err, 'resource_in_use');
}

export function isInvalidState(err: unknown): boolean {
  return hasErrorCode(err, 'invalid_state');
}

export function isResourceExhausted(err: unknown): boolean {
  return hasErrorCode(err, 'resource_exhausted');
}

export function isOperationInProgress(err: unknown): boolean {
  return hasErrorCode(err, 'operation_in_progress');
}

export function isCapacityUnavailable(err: unknown): boolean {
  return hasErrorCode(err, 'capacity_unavailable');
}

export function isPermissionDenied(err: unknown): boolean {
  const api = findAPIError(err);
  return api !== undefined && (api.status === 403 || api.code === 'permission_denied');
}

export function isConflict(err: unknown): boolean {
  return findAPIError(err)?.status === 409;
}
