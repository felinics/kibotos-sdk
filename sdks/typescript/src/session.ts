import { sleep, throwIfAborted } from './abort';
import { openConnection, type Connection } from './connection';
import { isSessionRefusal } from './credentials';
import { isUnavailable, type DataPlane, type RpcClients } from './dataplane';
import { WorkspaceDesktop } from './desktop';
import { KibotosError } from './errors';
import { WorkspaceFiles } from './files';
import type { ServiceTargetQuery } from './gen/service';
import type { ServiceTarget, WorkspaceSession } from './gen/v1/types.gen';
import { USER_AGENT, backoffMs, connectionError } from './http';
import type { CallOptions } from './options';
import { forwardPort, type PortForward, type PortForwardOptions } from './port-forward';
import { attach, exec, spawn } from './process';
import type { AttachOptions, ExecOptions, ExecResult, Process, SpawnOptions } from './process';
import { toError } from './transfer';

export interface ConnectPortOptions extends CallOptions {
  /** Which loopback address the service listens on: `ipv4` (127.0.0.1, the default) or `ipv6` (::1). */
  family?: 'ipv4' | 'ipv6';
}

/**
 * Access to the inside of a workspace. It keeps a credential that works for a few minutes, and
 * renews it for as long as the session is used.
 *
 * `workspace.session` is the one that the methods of the workspace use. It goes on after a restart
 * of the workspace. One from `workspace.openSession()` is for the current execution only: after a
 * restart its methods throw a {@link ConflictError} with the code `workspace_restarted`.
 */
export class Session {
  readonly workspaceId: string;

  /** The files of the workspace. */
  readonly files: WorkspaceFiles;

  /** The desktop of the workspace, if it has a Pack with one. */
  readonly desktop: WorkspaceDesktop;

  /**
   * The services inside the workspace as the platform defines them, for what has no method here.
   * They use the credential of this session, and nothing is repeated after a broken connection.
   * The types of the messages are in `@kibotos/sdk/rpc`.
   */
  readonly rpc: RpcClients;

  readonly #dataPlane: DataPlane;

  /** @internal */
  constructor(dataPlane: DataPlane, workspaceId: string) {
    this.#dataPlane = dataPlane;
    this.workspaceId = workspaceId;
    this.files = new WorkspaceFiles(dataPlane);
    this.desktop = new WorkspaceDesktop(dataPlane);
    this.rpc = dataPlane.rpc();
  }

  // --- The credential ---

  /**
   * The current credential with its endpoint, expiry and generation, renewed first if it is about to
   * expire. `credential` itself is left out when the object is printed or turned into JSON.
   *
   * To connect to a port or socket by other means than {@link connect}, name it as `service`: that
   * takes a credential of its own.
   */
  async credential(service?: ServiceTarget, opts: Pick<CallOptions, 'signal'> = {}): Promise<Readonly<WorkspaceSession>> {
    return (await this.#dataPlane.credentials.get(service, opts.signal)).data;
  }

  /** Replaces the credential now, and returns the new one. The old one works until it expires. */
  async renew(service?: ServiceTarget, opts: Pick<CallOptions, 'signal'> = {}): Promise<Readonly<WorkspaceSession>> {
    return (await this.#dataPlane.credentials.renew(service, opts.signal)).data;
  }

  /**
   * Sends a request of your own with the credential, for what has no method here. Like the global
   * `fetch`, it returns every answer, whatever its status, and has no time limit.
   *
   * `path` is on the endpoint of the session. The credential is never sent elsewhere, so a URL of
   * another origin is an error and redirects are not followed.
   */
  async fetch(path: string | URL, init: RequestInit = {}): Promise<Response> {
    const signal = init.signal ?? undefined;
    // A stream cannot be sent a second time.
    const repeatable = !(init.body instanceof ReadableStream);
    let first = true;
    return this.#dataPlane.run(async (access) => {
      const url = new URL(path, access.origin);
      if (url.origin !== access.origin) throw new KibotosError('A session only sends requests to its own endpoint');
      const headers = new Headers(init.headers);
      headers.set('Authorization', `Bearer ${access.credential}`);
      if (!headers.has('User-Agent')) headers.set('User-Agent', USER_AGENT);
      let response: Response;
      try {
        response = await this.#dataPlane.http.fetch(url, { ...init, headers, redirect: 'manual' });
      } catch (cause) {
        throwIfAborted(signal);
        throw connectionError(cause);
      }
      if (first && (response.status === 401 || response.status === 403)) {
        first = false;
        const error = await toError(response.clone());
        if (isSessionRefusal(error)) {
          if (repeatable) throw error;
          await this.#dataPlane.credentials.replace(access, undefined, signal);
        }
      }
      return response;
    }, signal);
  }

  // --- Processes ---

  /** Runs a command and returns its output when it has ended. */
  exec(argv: readonly string[], options?: ExecOptions): Promise<ExecResult> {
    return exec(this.#dataPlane, argv, options);
  }

  /** Starts a process and returns while it runs. */
  spawn(argv: readonly string[], options?: SpawnOptions): Promise<Process> {
    return spawn(this.#dataPlane, argv, options);
  }

  /**
   * Connects to a process that was started before, by its ID or its PID, while it runs and for a
   * few minutes after. Whoever was connected to it is disconnected.
   */
  attach(process: string | number, options?: AttachOptions): Promise<Process> {
    return attach(this.#dataPlane, process, options);
  }

  // --- Ports and sockets ---

  /**
   * Listens on a local port and forwards every connection to a port of the workspace, until
   * `close()`. Needs Node.js, Bun or Deno.
   */
  forwardPort(port: number, options: PortForwardOptions = {}): Promise<PortForward> {
    return forwardPort((signal) => this.connect(port, { signal }), options);
  }

  /** Connects to a TCP port of the workspace. Needs Node.js, Bun or Deno. */
  connect(port: number, opts: ConnectPortOptions = {}): Promise<Connection> {
    return this.#connect({ tcp_family: opts.family ?? 'ipv4', tcp_port: port }, opts);
  }

  /**
   * Connects to a Unix socket in the workspace. Needs Node.js, Bun or Deno.
   *
   * Only sockets below `/run/kibotos/services` that belong to `root:root` and have the mode `0600`
   * can be reached; for others this throws a {@link PermissionDeniedError}. Programs of your own
   * listen on a TCP port instead, for {@link connect}.
   */
  connectSocket(path: string, opts: CallOptions = {}): Promise<Connection> {
    return this.#connect({ unix_path: path }, opts);
  }

  async #connect(target: ServiceTargetQuery, opts: CallOptions): Promise<Connection> {
    const { http } = this.#dataPlane;
    const { signal, timeoutMs = http.timeoutMs } = opts;
    for (let attempt = 0; ; attempt += 1) {
      try {
        return await this.#dataPlane.run(
          (access) => openConnection(access, target, { signal, timeoutMs }),
          signal,
          target,
        );
      } catch (error) {
        // Nothing was sent yet, so it can be tried again.
        if (!isUnavailable(error) || attempt >= http.maxRetries) throw error;
        await sleep(backoffMs(attempt, error), signal);
      }
    }
  }
}
