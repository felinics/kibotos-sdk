import { abortable } from './abort';
import { ConflictError, KibotosAPIError, KibotosError, isConflict } from './errors';
import { createWorkspaceSession } from './gen/v1/sdk.gen';
import type { ServiceTarget, WorkspaceSession } from './gen/v1/types.gen';
import type { HttpClient } from './http';

/** Access to the data plane of one execution of a workspace. */
export interface Access {
  /** What the API returned. */
  readonly data: WorkspaceSession;
  /** The only origin the credential may be sent to. */
  readonly origin: string;
  readonly credential: string;
  /** Counts the executions of the workspace: a restart makes a new one. */
  readonly generation: number;
  /** The largest request body the origin takes, 0 for no limit. */
  readonly maxRequestBodyBytes: number;
  /** From when on a new credential is requested, on the clock of this machine. */
  renewAt: number;
  readonly expiresAt: number;
}

/** The part of the lifetime that is left when a credential is renewed. */
const RENEWAL_MARGIN = 0.2;
/** How long to go on with a credential whose renewal failed before trying again. */
const RENEWAL_RETRY_MS = 5_000;
/** For a credential that seems to have expired already: then a clock is wrong, not the credential. */
const ASSUMED_LIFETIME_MS = 60_000;

interface Slot {
  readonly targets: ServiceTarget[];
  access?: Access;
  pending?: Promise<Access>;
}

/** The origin of an endpoint, which has to be HTTPS except on this machine. */
export function endpointOrigin(endpoint: string): string {
  let url: URL | undefined;
  try {
    url = new URL(endpoint);
  } catch {
    // Reported below.
  }
  const loopback = url !== undefined && /^(localhost|127(\.\d+){3}|\[::1\])$/.test(url.hostname);
  if (!url || (url.protocol !== 'https:' && !(url.protocol === 'http:' && loopback))) {
    throw new KibotosError('The API returned an endpoint that is not an HTTPS origin');
  }
  return url.origin;
}

function toAccess(data: WorkspaceSession, date: string | null): Access {
  // Left out when the object is printed or turned into JSON.
  Object.defineProperty(data, 'credential', { enumerable: false });
  const now = Date.now();
  // Measured on the clock of the API, so that a wrong clock here does not matter.
  const issuedAt = Date.parse(date ?? '');
  const left = Date.parse(data.expires_at) - (Number.isFinite(issuedAt) ? issuedAt : now);
  const lifetime = left > 0 ? left : ASSUMED_LIFETIME_MS;
  return {
    data,
    origin: endpointOrigin(data.endpoint),
    credential: data.credential,
    generation: data.generation,
    maxRequestBodyBytes: data.max_request_body_bytes,
    renewAt: now + lifetime * (1 - RENEWAL_MARGIN),
    expiresAt: now + lifetime,
  };
}

/** Whether the data plane refused the credential, which happens before anything else. */
export function isSessionRefusal(error: unknown): boolean {
  if (!(error instanceof KibotosAPIError)) return false;
  // The answer to a HEAD request has no body, and so no reason.
  if (error.reason === undefined) return error.status === 401 || error.status === 403;
  return ['session_expired', 'session_revoked', 'unauthenticated'].includes(error.reason);
}

/**
 * Whether a renewal was refused because the workspace does not run, and not because it was
 * restarted: the API answers both with `invalid_state`, and says in which state the workspace is.
 */
function isNotRunning(error: unknown): boolean {
  return error instanceof KibotosAPIError && error.code === 'invalid_state' && error.details?.['current_status'] !== 'available';
}

/** What something fails with that belonged to an execution of the workspace that is over. */
export function restarted(what: string): ConflictError {
  return new ConflictError({
    status: 409,
    code: 'workspace_restarted',
    message: `The workspace was restarted, which ended ${what}`,
    retryable: false,
  });
}

/** The credentials of one session: one, and one more for each service that is connected to. */
export class Credentials {
  readonly #http: HttpClient;
  readonly #workspaceId: string;
  readonly #pinned: boolean;
  readonly #slots = new Map<string, Slot>();
  /** The execution a pinned session is for, once it is known. */
  #generation: number | undefined;

  /** With `pinned`, they are all for the execution of the first one. Otherwise they follow a restart. */
  constructor(http: HttpClient, workspaceId: string, pinned: boolean) {
    this.#http = http;
    this.#workspaceId = workspaceId;
    this.#pinned = pinned;
  }

  /** The current credential. Calls that come at the same time share one request. */
  async get(target?: ServiceTarget, signal?: AbortSignal): Promise<Access> {
    const slot = this.#slot(target);
    const { access } = slot;
    if (access && Date.now() < access.renewAt) return access;
    try {
      return await this.renew(target, signal);
    } catch (error) {
      if (!access || signal?.aborted || slot.access !== access || Date.now() >= access.expiresAt) throw error;
      access.renewAt = Date.now() + RENEWAL_RETRY_MS;
      return access;
    }
  }

  /** A new credential, whatever is left of the current one. */
  renew(target?: ServiceTarget, signal?: AbortSignal): Promise<Access> {
    const slot = this.#slot(target);
    if (!slot.pending) {
      const pending = this.#renew(slot).finally(() => {
        if (slot.pending === pending) slot.pending = undefined;
      });
      slot.pending = pending;
    }
    return abortable(slot.pending, signal);
  }

  /** A credential other than `refused`, which the data plane does not accept any more. */
  replace(refused: Access, target?: ServiceTarget, signal?: AbortSignal): Promise<Access> {
    const slot = this.#slot(target);
    if (slot.access === refused) slot.access = undefined;
    return this.get(target, signal);
  }

  /** Forgets all credentials, after something that ends the execution they are for. */
  clear(): void {
    this.#slots.clear();
  }

  #slot(target: ServiceTarget | undefined): Slot {
    const key = target ? JSON.stringify(target) : '';
    let slot = this.#slots.get(key);
    if (!slot) {
      slot = { targets: target ? [target] : [] };
      this.#slots.set(key, slot);
    }
    return slot;
  }

  async #renew(slot: Slot): Promise<Access> {
    const generation = this.#pinned ? this.#generation : slot.access?.generation;
    try {
      slot.access = await this.#request(slot.targets, generation);
    } catch (error) {
      if (generation === undefined || !isConflict(error)) throw error;
      // The execution is over, and with it the old credential.
      slot.access = undefined;
      if (this.#pinned) {
        throw isNotRunning(error) ? error : restarted('this session. Open a new one with openSession()');
      }
      slot.access = await this.#request(slot.targets);
    }
    this.#generation ??= slot.access.generation;
    return slot.access;
  }

  async #request(targets: ServiceTarget[], generation?: number): Promise<Access> {
    const { data, response } = await this.#http.callWithResponse((base) =>
      createWorkspaceSession({
        ...base,
        path: { id: this.#workspaceId },
        body: {
          ...(generation === undefined ? {} : { expected_generation: generation }),
          ...(targets.length === 0 ? {} : { service_targets: targets }),
        },
      }),
    );
    return toAccess(data, response.headers.get('Date'));
  }
}
