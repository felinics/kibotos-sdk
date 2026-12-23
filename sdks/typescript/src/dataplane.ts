import { Code, ConnectError, createClient, type Client } from '@connectrpc/connect';
import { createConnectTransport } from '@connectrpc/connect-web';
import { abortReason, sleep, throwIfAborted } from './abort';
import { APIConnectionError, KibotosAPIError, KibotosError, createWorkspaceError } from './errors';
import { DesktopService } from './gen/rpc/kibotos/ctrl/v1/desktop_service_pb';
import { FilesystemService } from './gen/rpc/kibotos/ctrl/v1/filesystem_service_pb';
import { ProcessService } from './gen/rpc/kibotos/ctrl/v1/process_service_pb';
import { ErrorDetailSchema, FailureReason, FailureStage } from './gen/rpc/kibotos/ctrl/v1/types_pb';
import type { ServiceTarget } from './gen/v1/types.gen';
import { USER_AGENT, backoffMs, connectionError, type HttpClient } from './http';
import type { CallOptions } from './options';
import { Sessions, isSessionRefusal, type Session } from './session';

/** The RPC services of a workspace. */
export interface Clients {
  process: Client<typeof ProcessService>;
  filesystem: Client<typeof FilesystemService>;
  desktop: Client<typeof DesktopService>;
}

/** Turns what an RPC failed with into an error of this SDK. */
export function rpcError(cause: unknown, signal?: AbortSignal): unknown {
  if (signal?.aborted) return abortReason(signal);
  if (cause instanceof KibotosError) return cause;
  const error = ConnectError.from(cause);
  const [detail] = error.findDetails(ErrorDetailSchema);
  if (!detail) {
    if (error.code === Code.DeadlineExceeded) return new APIConnectionError('Request timed out', { timedOut: true });
    // A failure the workspace answered with has no cause; one of the connection has.
    if (error.cause !== undefined || error.rawMessage.startsWith('protocol error:')) {
      return connectionError(error.cause ?? new Error(error.rawMessage));
    }
  }
  return createWorkspaceError({
    code: Code[error.code].replace(/(?!^)[A-Z]/g, '_$&').toLowerCase(),
    reason: detail && FailureReason[detail.reason],
    stage: detail && FailureStage[detail.stage],
    message: detail?.message || error.rawMessage,
    retryable: detail?.retryable,
    details: detail && {
      accepted_bytes: Number(detail.acceptedBytes),
      ...(detail.inputOffset === undefined ? {} : { input_offset: Number(detail.inputOffset) }),
      ...(detail.packId ? { pack_id: detail.packId } : {}),
    },
    headers: error.metadata,
  });
}

/** Whether the workspace or the way to it was unavailable, as opposed to a refusal. */
export function isUnavailable(error: unknown): boolean {
  if (error instanceof APIConnectionError) return true;
  return error instanceof KibotosAPIError && error.retryable && error.status >= 500;
}

/** Calls the data plane of one workspace with a session that is looked after here. */
export class DataPlane {
  readonly http: HttpClient;
  readonly sessions: Sessions;
  readonly #clients = new WeakMap<Session, Clients>();

  constructor(http: HttpClient, workspaceId: string) {
    this.http = http;
    this.sessions = new Sessions(http, workspaceId);
  }

  /** Runs `call`, and once more with a new session if the data plane refused the first one. */
  async run<T>(call: (session: Session) => Promise<T>, signal?: AbortSignal, target?: ServiceTarget): Promise<T> {
    throwIfAborted(signal);
    const session = await this.sessions.get(target, signal);
    try {
      return await call(session);
    } catch (error) {
      if (!isSessionRefusal(error)) throw error;
      return call(await this.sessions.replace(session, target, signal));
    }
  }

  clients(session: Session): Clients {
    let clients = this.#clients.get(session);
    if (!clients) {
      const transport = createConnectTransport({
        baseUrl: session.origin,
        // Enum values this SDK does not know survive the binary format only.
        useBinaryFormat: true,
        // Not followed: a redirect would carry the credential elsewhere.
        fetch: (input, init) => this.http.fetch(input, { ...init, redirect: 'manual' }),
        interceptors: [
          (next) => (request) => {
            request.header.set('Authorization', `Bearer ${session.credential}`);
            request.header.set('User-Agent', USER_AGENT);
            return next(request);
          },
        ],
      });
      clients = {
        process: createClient(ProcessService, transport),
        filesystem: createClient(FilesystemService, transport),
        desktop: createClient(DesktopService, transport),
      };
      this.#clients.set(session, clients);
    }
    return clients;
  }

  /**
   * One RPC with one answer. Only a `read` is repeated when the workspace could not be reached:
   * anything else may have taken effect.
   */
  async unary<T>(
    kind: 'read' | 'write',
    call: (clients: Clients, options: { signal?: AbortSignal; timeoutMs: number }) => Promise<T>,
    opts: CallOptions = {},
  ): Promise<T> {
    const { signal } = opts;
    const timeoutMs = opts.timeoutMs ?? this.http.timeoutMs;
    for (let attempt = 0; ; attempt += 1) {
      try {
        return await this.run(async (session) => {
          try {
            return await call(this.clients(session), { signal, timeoutMs });
          } catch (cause) {
            throw rpcError(cause, signal);
          }
        }, signal);
      } catch (error) {
        if (kind !== 'read' || !isUnavailable(error) || attempt >= this.http.maxRetries) throw error;
        await sleep(backoffMs(attempt), signal);
      }
    }
  }
}
