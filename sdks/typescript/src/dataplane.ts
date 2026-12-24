import type { DescMessage, MessageInitShape, MessageShape } from '@bufbuild/protobuf';
import type { GenService, GenServiceMethods } from '@bufbuild/protobuf/codegenv2';
import { Code, ConnectError, createClient, type Client, type Transport } from '@connectrpc/connect';
import { createConnectTransport } from '@connectrpc/connect-web';
import { abortReason, createScope, sleep, throwIfAborted, type Scope } from './abort';
import { Credentials, isSessionRefusal, type Access } from './credentials';
import { APIConnectionError, KibotosAPIError, KibotosError, createWorkspaceError } from './errors';
import { DesktopService } from './gen/rpc/kibotos/ctrl/v1/desktop_service_pb';
import { FilesystemService } from './gen/rpc/kibotos/ctrl/v1/filesystem_service_pb';
import { ProcessService } from './gen/rpc/kibotos/ctrl/v1/process_service_pb';
import { ErrorDetailSchema, FailureReason, FailureStage } from './gen/rpc/kibotos/ctrl/v1/types_pb';
import type { ServiceTarget } from './gen/v1/types.gen';
import { USER_AGENT, backoffMs, connectionError, type HttpClient } from './http';
import type { CallOptions } from './options';

/** The RPC services of a workspace. */
export interface Clients {
  process: Client<typeof ProcessService>;
  filesystem: Client<typeof FilesystemService>;
  desktop: Client<typeof DesktopService>;
}

/** The methods of a service as the contract defines them: one answer, or a stream of them. */
export type RpcClient<T extends GenService<GenServiceMethods>> = {
  readonly [Name in keyof T['method']]: T['method'][Name] extends {
    methodKind: infer Kind;
    input: infer Input extends DescMessage;
    output: infer Output extends DescMessage;
  }
    ? (
        request: MessageInitShape<Input>,
        options?: CallOptions,
      ) => Kind extends 'unary' ? Promise<MessageShape<Output>> : AsyncIterable<MessageShape<Output>>
    : never;
};

/** The services inside a workspace. */
export interface RpcClients {
  readonly processes: RpcClient<typeof ProcessService>;
  readonly filesystem: RpcClient<typeof FilesystemService>;
  readonly desktop: RpcClient<typeof DesktopService>;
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

async function* toIterable<T>(items: T[]): AsyncGenerator<T> {
  yield* items;
}

/** The rest of a stream whose first message was read. Ends the request when nobody reads on. */
async function* goOn<T>(
  first: IteratorResult<T>,
  events: AsyncIterator<T>,
  scope: Scope,
  signal: AbortSignal | undefined,
): AsyncGenerator<T> {
  try {
    for (let next = first; !next.done; next = await events.next()) yield next.value;
  } catch (cause) {
    throw rpcError(cause, signal);
  } finally {
    scope.abort();
    scope.release();
  }
}

/** Calls the data plane of one workspace with credentials that are looked after here. */
export class DataPlane {
  readonly http: HttpClient;
  readonly credentials: Credentials;
  readonly #clients = new WeakMap<Access, Clients>();

  constructor(http: HttpClient, workspaceId: string, pinned: boolean) {
    this.http = http;
    this.credentials = new Credentials(http, workspaceId, pinned);
  }

  /** Runs `call`, and once more with a new credential if the data plane refused the first one. */
  async run<T>(call: (access: Access) => Promise<T>, signal?: AbortSignal, target?: ServiceTarget): Promise<T> {
    throwIfAborted(signal);
    const access = await this.credentials.get(target, signal);
    try {
      return await call(access);
    } catch (error) {
      if (!isSessionRefusal(error)) throw error;
      return call(await this.credentials.replace(access, target, signal));
    }
  }

  clients(access: Access): Clients {
    let clients = this.#clients.get(access);
    if (!clients) {
      const transport = this.#transport(access);
      clients = {
        process: createClient(ProcessService, transport),
        filesystem: createClient(FilesystemService, transport),
        desktop: createClient(DesktopService, transport),
      };
      this.#clients.set(access, clients);
    }
    return clients;
  }

  /** Clients that find the credential for every call by themselves, and throw the errors of this SDK. */
  rpc(): RpcClients {
    const transport: Transport = {
      unary: (method, signal, timeoutMs = this.http.timeoutMs, ...rest) =>
        this.run(async (access) => {
          try {
            return await this.#transport(access).unary(method, signal, timeoutMs, ...rest);
          } catch (cause) {
            throw rpcError(cause, signal);
          }
        }, signal),
      stream: async (method, signal, timeoutMs, header, input, ...rest) => {
        // Kept, because the request is sent again when the credential is refused.
        const messages: MessageInitShape<typeof method.input>[] = [];
        for await (const message of input) messages.push(message);
        return this.run(async (access) => {
          const scope = createScope(signal);
          const call = this.#transport(access).stream(method, scope.signal, timeoutMs, header, toIterable(messages), ...rest);
          try {
            const response = await call;
            const events = response.message[Symbol.asyncIterator]();
            // A refusal comes in the place of the first message.
            const first = await events.next();
            return { ...response, message: goOn(first, events, scope, signal) };
          } catch (cause) {
            scope.release();
            throw rpcError(cause, signal);
          }
        }, signal);
      },
    };
    return {
      processes: createClient(ProcessService, transport),
      filesystem: createClient(FilesystemService, transport),
      desktop: createClient(DesktopService, transport),
    };
  }

  #transport(access: Access): Transport {
    return createConnectTransport({
      baseUrl: access.origin,
      // Enum values this SDK does not know survive the binary format only.
      useBinaryFormat: true,
      // Not followed: a redirect would carry the credential elsewhere.
      fetch: (input, init) => this.http.fetch(input, { ...init, redirect: 'manual' }),
      interceptors: [
        (next) => (request) => {
          request.header.set('Authorization', `Bearer ${access.credential}`);
          request.header.set('User-Agent', USER_AGENT);
          return next(request);
        },
      ],
    });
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
        return await this.run(async (access) => {
          try {
            return await call(this.clients(access), { signal, timeoutMs });
          } catch (cause) {
            throw rpcError(cause, signal);
          }
        }, signal);
      } catch (error) {
        if (kind !== 'read' || !isUnavailable(error) || attempt >= this.http.maxRetries) throw error;
        await sleep(backoffMs(attempt, error), signal);
      }
    }
  }
}
