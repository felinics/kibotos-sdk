import type { ExecResult } from './process';
import type { Build, BuildFailure, ErrorResponse, Failure, Volume, WorkspaceData } from './types';

export interface KibotosAPIErrorInit {
  status: number;
  code: string;
  message: string;
  /** Why a call to a workspace failed, such as `session_revoked`. */
  reason?: string;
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
 * Thrown when the API or a workspace cannot be reached, or does not answer in time.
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

export type ResourceKind = 'workspace' | 'volume' | 'build';

/**
 * Resource state embedded in an error's `details` (for example a 409 `unexpected_status`
 * or a wait timeout).
 */
export interface ResourceSnapshot {
  kind: ResourceKind;
  id: string;
  status: string;
  zone: string;
  failure: Failure | BuildFailure | null;
  workspace?: WorkspaceData;
  volume?: Volume;
  build?: Build;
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
    const workspace = ws as unknown as WorkspaceData;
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
  const bld = details['build'];
  if (isRecord(bld)) {
    const build = bld as unknown as Build;
    return {
      kind: 'build',
      id: build.id ?? '',
      status: build.status ?? '',
      zone: build.zone ?? '',
      failure: build.failure ?? null,
      build,
    };
  }
  return undefined;
}

/**
 * Thrown when the API or a workspace refuses or fails a request.
 */
export class KibotosAPIError extends KibotosError {
  /** HTTP status. For a failure inside a workspace, the one that corresponds to `code`. */
  readonly status: number;
  readonly code: string;
  /**
   * What went wrong inside a workspace, more precisely than `code`: for example `storage_full`,
   * `session_revoked` or `capability_unavailable`. Undefined for errors of the API.
   */
  readonly reason: string | undefined;
  readonly requestId: string | undefined;
  readonly retryable: boolean;
  readonly details: Record<string, unknown> | undefined;
  readonly headers: Headers | undefined;

  constructor(init: KibotosAPIErrorInit) {
    super(init.message, init.cause !== undefined ? { cause: init.cause } : undefined);
    this.status = init.status;
    this.code = init.code;
    this.reason = init.reason;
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
 * Thrown on HTTP 403 responses (e.g. `permission_denied`, `zone_not_permitted`, `organization_suspended`).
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
 * Thrown on HTTP 409 responses (e.g. `invalid_state`, `volume_attached`, or `resource_exhausted` for a limit of the organization).
 */
export class ConflictError extends KibotosAPIError {}

/**
 * Thrown when a workspace, volume or build did not reach the status that was waited for, and no
 * longer can. The message says why, if the resource has a `failure`.
 */
export class UnexpectedStatusError extends ConflictError {
  /** The resource snapshot carried in `details`, if any. */
  get resource(): ResourceSnapshot | undefined {
    return snapshotFromDetails(this.details);
  }
}

/**
 * Thrown on HTTP 429 responses (`rate_limited`), and when a workspace is at one of its limits, such
 * as the number of processes or transfers at once.
 */
export class RateLimitError extends KibotosAPIError {
  /** Parsed `Retry-After` delay in milliseconds, if provided by the server. */
  readonly retryAfterMs: number | undefined;

  constructor(init: KibotosAPIErrorInit & { retryAfterMs?: number }) {
    super(init);
    this.retryAfterMs = init.retryAfterMs;
  }
}

/** Thrown by `exec` with `check: true` when the command did not exit with 0. */
export class CommandError extends KibotosError {
  /** The result `exec` would have returned. */
  readonly result: ExecResult;

  constructor(command: string, result: ExecResult) {
    const outcome =
      result.terminationReason === 'exited'
        ? `exited with ${result.exitCode}`
        : `was ended: ${result.terminationReason.replaceAll('_', ' ')}`;
    const stderr = result.stderr.trimEnd();
    super(`${command} ${outcome}${stderr ? `\n${stderr.slice(-2000)}` : ''}`);
    this.result = result;
  }
}

/** Thrown when there is no storage left for the request, in the zone or in the workspace. */
export class StorageFullError extends KibotosAPIError {}

/** Thrown when the zone or the workspace does not support what the request needs. */
export class CapabilityUnavailableError extends KibotosAPIError {}

/** What became of a resource: `Workspace wks_1 failed (capacity_unavailable): No capacity`. */
function describeOutcome({ kind, id, status, failure }: ResourceSnapshot): string {
  const name = `${kind[0]!.toUpperCase()}${kind.slice(1)} ${id}`;
  if (!failure) return status === 'failed' ? `${name} failed` : `${name} is ${status}`;
  const outcome = status === 'failed' ? 'failed' : `is ${status}`;
  return `${name} ${outcome} (${failure.code})${failure.message ? `: ${failure.message}` : ''}`;
}

/**
 * The error for a resource that can no longer reach a status. The API only says that this happened;
 * the resource in the details says what and why, so the message is made from it.
 */
export function unexpectedStatusError(
  details: Record<string, unknown> | undefined,
  init: Partial<KibotosAPIErrorInit> = {},
): UnexpectedStatusError {
  const resource = snapshotFromDetails(details);
  return new UnexpectedStatusError({
    status: 409,
    code: 'unexpected_status',
    retryable: false,
    ...init,
    message: resource?.id && resource.status ? describeOutcome(resource) : (init.message ?? 'Unexpected status'),
    details,
  });
}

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

function isErrorEnvelope(value: unknown): value is ErrorResponse {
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
      return unexpectedStatusError(details, init);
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

/** A failure a workspace reported, whichever protocol it came by. */
export interface WorkspaceFailure {
  /** Name of the Connect error code. */
  code: string;
  /** Name of the FailureReason, with or without its prefix. */
  reason?: string;
  /** Name of the FailureStage, with or without its prefix. */
  stage?: string;
  message?: string;
  retryable?: boolean;
  /** HTTP status; by default the one of `code`. */
  status?: number;
  details?: Record<string, unknown>;
  retryAfterMs?: number;
  headers?: Headers;
  cause?: unknown;
}

type APIErrorClass = new (init: KibotosAPIErrorInit & { retryAfterMs?: number }) => KibotosAPIError;

const CLASS_BY_REASON: Record<string, APIErrorClass> = {
  not_found: NotFoundError,
  conflict: ConflictError,
  resource_exhausted: RateLimitError,
  capability_unavailable: CapabilityUnavailableError,
  unsupported: CapabilityUnavailableError,
  unauthenticated: AuthenticationError,
  session_expired: AuthenticationError,
  permission_denied: PermissionDeniedError,
  session_revoked: PermissionDeniedError,
  storage_full: StorageFullError,
};

const STATUS_BY_CODE: Record<string, number> = {
  invalid_argument: 400,
  unauthenticated: 401,
  permission_denied: 403,
  not_found: 404,
  already_exists: 409,
  failed_precondition: 409,
  aborted: 409,
  resource_exhausted: 429,
  canceled: 499,
  unknown: 500,
  out_of_range: 400,
  internal: 500,
  data_loss: 500,
  unimplemented: 501,
  unavailable: 503,
  deadline_exceeded: 504,
};

const CLASS_BY_CODE: Record<string, APIErrorClass> = {
  not_found: NotFoundError,
  already_exists: ConflictError,
  failed_precondition: ConflictError,
  aborted: ConflictError,
  resource_exhausted: RateLimitError,
  unimplemented: CapabilityUnavailableError,
  unauthenticated: AuthenticationError,
  permission_denied: PermissionDeniedError,
};

/** `FAILURE_REASON_NOT_FOUND` is `not_found`. */
function shortName(name: string | undefined, prefix: string): string | undefined {
  const short = name?.replace(prefix, '').toLowerCase();
  return short && short !== 'unspecified' ? short : undefined;
}

/** The error for a failure a workspace reported: chosen by its reason, else by its code. */
export function createWorkspaceError(failure: WorkspaceFailure): KibotosAPIError {
  const { code } = failure;
  const reason = shortName(failure.reason, 'FAILURE_REASON_');
  const stage = shortName(failure.stage, 'FAILURE_STAGE_');
  const ErrorClass = (reason && CLASS_BY_REASON[reason]) || CLASS_BY_CODE[code] || KibotosAPIError;
  return new ErrorClass({
    status: failure.status ?? STATUS_BY_CODE[code] ?? 500,
    code,
    reason,
    message: failure.message || `The workspace refused the request: ${(reason ?? code).replaceAll('_', ' ')}`,
    retryable: failure.retryable ?? (reason === undefined && code === 'unavailable'),
    details: { ...failure.details, ...(stage ? { stage } : {}) },
    retryAfterMs: failure.retryAfterMs,
    requestId: failure.headers?.get('Request-Id') ?? undefined,
    headers: failure.headers,
    cause: failure.cause,
  });
}

/** How long the server asked to wait before another attempt, if it said so. */
export function retryAfterMs(error: unknown): number | undefined {
  if (error instanceof RateLimitError && error.retryAfterMs !== undefined) return error.retryAfterMs;
  return error instanceof KibotosAPIError ? parseRetryAfterMs(error.headers?.get('Retry-After')) : undefined;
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

/**
 * Reports whether `err` (or an error in its `cause` chain) is an API error whose code or reason is
 * one of `codes`.
 */
export function hasErrorCode(err: unknown, ...codes: string[]): boolean {
  const api = findAPIError(err);
  return api !== undefined && (codes.includes(api.code) || (api.reason !== undefined && codes.includes(api.reason)));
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

/** Reports whether something does not exist: a resource of the API, or a file or process. */
export function isNotFound(err: unknown): boolean {
  const api = findAPIError(err);
  return api !== undefined && (api.status === 404 || NOT_FOUND_CODES.includes(api.code));
}

/** Reports whether an API error says that the same request can succeed later. False for an {@link APIConnectionError}. */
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
  return api !== undefined && (api.status === 507 || hasErrorCode(err, 'storage_full'));
}

export function isCapabilityUnavailable(err: unknown): boolean {
  const api = findAPIError(err);
  return api !== undefined && (api.status === 501 || hasErrorCode(err, 'capability_unavailable', 'unsupported', 'unimplemented'));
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
