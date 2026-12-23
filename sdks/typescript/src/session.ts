import { abortable } from './abort';
import { KibotosAPIError, KibotosError, isConflict } from './errors';
import { createWorkspaceSession } from './gen/v1/sdk.gen';
import type { ServiceTarget, WorkspaceSession } from './gen/v1/types.gen';
import type { HttpClient } from './http';

/** Access to the data plane of one execution of a workspace. Never shown to the user. */
export interface Session {
  /** The only origin the credential may be sent to. */
  readonly origin: string;
  readonly credential: string;
  /** Counts the executions of the workspace: a restart makes a new one. */
  readonly generation: number;
  /** The largest request body the origin takes, 0 for no limit. */
  readonly maxRequestBodyBytes: number;
  /** From when on a new session is requested, on the clock of this machine. */
  renewAt: number;
  readonly expiresAt: number;
}

/** The part of the lifetime that is left when a session is renewed. */
const RENEWAL_MARGIN = 0.2;
/** How long to go on with a session whose renewal failed before trying again. */
const RENEWAL_RETRY_MS = 5_000;
/** For a session that seems to have expired already: then a clock is wrong, not the session. */
const ASSUMED_LIFETIME_MS = 60_000;

interface Slot {
  readonly targets: ServiceTarget[];
  session?: Session;
  pending?: Promise<Session>;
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

function toSession(data: WorkspaceSession, date: string | null): Session {
  const now = Date.now();
  // Measured on the clock of the API, so that a wrong clock here does not matter.
  const issuedAt = Date.parse(date ?? '');
  const left = Date.parse(data.expires_at) - (Number.isFinite(issuedAt) ? issuedAt : now);
  const lifetime = left > 0 ? left : ASSUMED_LIFETIME_MS;
  return {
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

/** The sessions of one workspace handle: one, and one more for each service that is connected to. */
export class Sessions {
  readonly #http: HttpClient;
  readonly #workspaceId: string;
  readonly #slots = new Map<string, Slot>();

  constructor(http: HttpClient, workspaceId: string) {
    this.#http = http;
    this.#workspaceId = workspaceId;
  }

  /** The current session. Calls that come at the same time share one request. */
  async get(target?: ServiceTarget, signal?: AbortSignal): Promise<Session> {
    const slot = this.#slot(target);
    if (slot.session && Date.now() < slot.session.renewAt) return slot.session;
    if (!slot.pending) {
      const pending = this.#renew(slot).finally(() => {
        if (slot.pending === pending) slot.pending = undefined;
      });
      slot.pending = pending;
    }
    return abortable(slot.pending, signal);
  }

  /** A session other than `refused`, which the data plane does not accept any more. */
  replace(refused: Session, target?: ServiceTarget, signal?: AbortSignal): Promise<Session> {
    const slot = this.#slot(target);
    if (slot.session === refused) slot.session = undefined;
    return this.get(target, signal);
  }

  /** Forgets all sessions, after something that ends the execution they are for. */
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

  async #renew(slot: Slot): Promise<Session> {
    const previous = slot.session;
    try {
      slot.session = await this.#request(slot.targets, previous?.generation);
      return slot.session;
    } catch (error) {
      if (previous && isConflict(error)) {
        // The workspace has a new execution, so the old session is of no use.
        slot.session = undefined;
        slot.session = await this.#request(slot.targets);
        return slot.session;
      }
      if (previous && slot.session === previous && Date.now() < previous.expiresAt) {
        previous.renewAt = Date.now() + RENEWAL_RETRY_MS;
        return previous;
      }
      throw error;
    }
  }

  async #request(targets: ServiceTarget[], generation?: number): Promise<Session> {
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
    return toSession(data, response.headers.get('Date'));
  }
}
