import type { DataPlane } from './dataplane';
import { DataPlane as WorkspaceDataPlane, isUnavailable } from './dataplane';
import { WorkspaceDesktop } from './desktop';
import { KibotosError, unexpectedStatusError } from './errors';
import { openConnection, type Connection } from './connection';
import { WorkspaceFiles } from './files';
import {
  createExposure,
  deleteWorkspace,
  getWorkspace,
  getWorkspaceMetrics,
  setWorkspaceDirectories,
  setWorkspaceNetwork,
  setWorkspacePacks,
  setWorkspaceTimeout,
  setWorkspaceVolumes,
  startWorkspace,
  stopWorkspace,
  updateWorkspace,
  waitWorkspace,
} from './gen/v1/sdk.gen';
import type { ServiceTargetQuery } from './gen/service';
import { backoffMs, type CallBase, type HttpClient } from './http';
import type { CallOptions, RequestOptions } from './options';
import { forwardPort, type PortForward, type PortForwardOptions } from './port-forward';
import { attach, exec, spawn } from './process';
import type { AttachOptions, ExecOptions, ExecResult, Process, SpawnOptions } from './process';
import { ExposuresResource } from './resources/exposures';
import { sleep } from './abort';
import type {
  Exposure,
  StartWorkspaceRequest,
  StopWorkspaceRequest,
  UpdateWorkspaceRequest,
  WorkspaceData,
  WorkspaceMetrics,
  WorkspaceNetworkInput,
  WorkspacePackSelectorInput,
  WorkspaceStatus,
  WorkspaceTimeoutInput,
  WorkspaceVolumeInput,
} from './types';
import { DEFAULT_WAIT_TIMEOUT_SECONDS, waitForStatus, type WaitParams } from './wait';

export type WaitWorkspaceParams = WaitParams<WorkspaceStatus>;

/** For the methods that start or stop a workspace. */
export interface WorkspaceWaitOptions extends RequestOptions {
  /** Wait until the workspace is there. Default true. */
  wait?: boolean;
  /** How long to wait. Default 300. */
  waitTimeoutSeconds?: number;
}

export interface ExposeOptions extends RequestOptions {
  /** How long the address works. The API has a default and a limit. */
  ttlSeconds?: number;
}

export interface SetDirectoriesOptions extends RequestOptions {
  /**
   * Fail if the directories changed since this `directories_revision`. Default: the one this
   * object has.
   */
  expectedRevision?: number;
}

export interface WorkspaceMetricsParams {
  start?: Date | string;
  end?: Date | string;
}

export interface ConnectPortOptions extends CallOptions {
  /** Which loopback address the service listens on: `ipv4` (127.0.0.1, the default) or `ipv6` (::1). */
  family?: 'ipv4' | 'ipv6';
}

/** Every field of the API, checked by the compiler, for the properties of {@link Workspace}. */
const FIELDS = {
  created_at: true,
  directories: true,
  directories_revision: true,
  directory_observations: true,
  failure: true,
  guest_observation: true,
  id: true,
  labels: true,
  last_stop: true,
  name: true,
  network: true,
  packs: true,
  resources: true,
  status: true,
  storage_observations: true,
  template: true,
  timeout: true,
  updated_at: true,
  volume: true,
  volumes: true,
  zone: true,
} satisfies Record<keyof WorkspaceData, true>;

/** The fields of the workspace as of the last answer of the API; {@link Workspace.refresh} updates them. */
// eslint-disable-next-line @typescript-eslint/no-unsafe-declaration-merging
export interface Workspace extends Readonly<WorkspaceData> {}

/** A workspace: its fields, and everything that can be done with it. */
export class Workspace {
  /** The files of the workspace. */
  readonly files: WorkspaceFiles;

  /** The desktop of the workspace, if it has a Pack with one. */
  readonly desktop: WorkspaceDesktop;

  readonly #http: HttpClient;
  readonly #dataPlane: DataPlane;
  readonly #id: string;
  #data: WorkspaceData | undefined;

  /** @internal */
  constructor(http: HttpClient, id: string, data?: WorkspaceData) {
    this.#http = http;
    this.#id = id;
    this.#data = data;
    this.#dataPlane = new WorkspaceDataPlane(http, id);
    this.files = new WorkspaceFiles(this.#dataPlane);
    this.desktop = new WorkspaceDesktop(this.#dataPlane);
  }

  static {
    for (const field of Object.keys(FIELDS) as (keyof WorkspaceData)[]) {
      Object.defineProperty(this.prototype, field, {
        configurable: true,
        enumerable: true,
        get(this: Workspace) {
          if (field === 'id') return this.#id;
          if (this.#data) return this.#data[field];
          throw new KibotosError(`Workspace ${this.#id} was made by ref() and has no data yet. Call refresh() first.`);
        },
      });
    }
  }

  /** The fields as the API returned them, or the ID alone. */
  toJSON(): WorkspaceData | { id: string } {
    return this.#data ?? { id: this.#id };
  }

  /** What `console.log` shows in Node.js. */
  [Symbol.for('nodejs.util.inspect.custom')](_depth: number, options: object, inspect?: (value: unknown, options: object) => string): unknown {
    return inspect ? `Workspace ${inspect(this.toJSON(), options)}` : this.toJSON();
  }

  // --- State ---

  /** Gets the current fields. */
  refresh(opts?: RequestOptions): Promise<this> {
    return this.#update((base) => getWorkspace({ ...base, path: { id: this.#id } }), opts);
  }

  /** Waits until the workspace has one of the statuses. */
  async wait(params: WaitWorkspaceParams, opts?: RequestOptions): Promise<this> {
    this.#data = await waitForStatus('workspace', this.#id, params, opts, (query, callOpts, budget) =>
      this.#http.call((base) => waitWorkspace({ ...base, path: { id: this.#id }, query }), callOpts, budget),
    );
    return this;
  }

  /** Starts the workspace and waits until it is available. */
  async start(params: StartWorkspaceRequest = {}, opts?: WorkspaceWaitOptions): Promise<this> {
    await this.#update((base) => startWorkspace({ ...base, path: { id: this.#id }, body: params }), opts);
    // Processes and sessions belong to one run of a workspace.
    this.#dataPlane.sessions.clear();
    return this.settle('available', opts);
  }

  /** Stops the workspace and waits until it is stopped. Its files stay. */
  async stop(params: StopWorkspaceRequest = {}, opts?: WorkspaceWaitOptions): Promise<this> {
    await this.#update((base) => stopWorkspace({ ...base, path: { id: this.#id }, body: params }), opts);
    this.#dataPlane.sessions.clear();
    return this.settle('stopped', opts);
  }

  /** Deletes the workspace and its files. Does not wait until it is gone. */
  async delete(opts?: RequestOptions): Promise<void> {
    await this.#update((base) => deleteWorkspace({ ...base, path: { id: this.#id } }), opts);
    this.#dataPlane.sessions.clear();
  }

  /** @internal Waits for the status a change leads to, unless the options say otherwise. */
  async settle(status: WorkspaceStatus, opts: WorkspaceWaitOptions = {}): Promise<this> {
    const { wait = true, waitTimeoutSeconds = DEFAULT_WAIT_TIMEOUT_SECONDS, signal, headers } = opts;
    if (!wait || this.status === status) return this;
    if (this.status !== 'failed') {
      await this.wait({ status: [status, 'failed'], timeoutSeconds: waitTimeoutSeconds }, { signal, headers });
    }
    if (this.status === 'failed') throw unexpectedStatusError({ workspace: this.toJSON() });
    return this;
  }

  // --- Configuration ---

  /** Changes the name, labels or resources. A `null` clears the name or removes the label. */
  update(body: UpdateWorkspaceRequest, opts?: RequestOptions): Promise<this> {
    return this.#update((base) => updateWorkspace({ ...base, path: { id: this.#id }, body }), opts);
  }

  /** Sets when the workspace ends by itself, from now on. `{ seconds: 0 }` for never. */
  setTimeout(timeout: WorkspaceTimeoutInput, opts?: RequestOptions): Promise<this> {
    return this.#update((base) => setWorkspaceTimeout({ ...base, path: { id: this.#id }, body: timeout }), opts);
  }

  /** Replaces the network policy. */
  setNetwork(network: WorkspaceNetworkInput, opts?: RequestOptions): Promise<this> {
    return this.#update((base) => setWorkspaceNetwork({ ...base, path: { id: this.#id }, body: network }), opts);
  }

  /** Replaces the Packs. */
  setPacks(packs: WorkspacePackSelectorInput[], opts?: RequestOptions): Promise<this> {
    return this.#update((base) => setWorkspacePacks({ ...base, path: { id: this.#id }, body: { packs } }), opts);
  }

  /** Replaces the volumes. */
  setVolumes(volumes: WorkspaceVolumeInput[], opts?: RequestOptions): Promise<this> {
    return this.#update((base) => setWorkspaceVolumes({ ...base, path: { id: this.#id }, body: { volumes } }), opts);
  }

  /**
   * Attaches a volume next to those the workspace has. One that is attached already gets the mount
   * path and options given here.
   */
  attachVolume(volume: WorkspaceVolumeInput, opts?: RequestOptions): Promise<this> {
    return this.#changeVolumes((volumes) => {
      const attached = volumes.some(({ id }) => id === volume.id);
      return attached ? volumes.map((other) => (other.id === volume.id ? volume : other)) : [...volumes, volume];
    }, opts);
  }

  /** Detaches one volume. The others stay attached. */
  detachVolume(volumeId: string, opts?: RequestOptions): Promise<this> {
    return this.#changeVolumes((volumes) => {
      const others = volumes.filter(({ id }) => id !== volumeId);
      if (others.length < volumes.length) return others;
      throw new KibotosError(`Volume ${volumeId} is not attached to workspace ${this.#id}`);
    }, opts);
  }

  /** The API can only replace the whole list, so this starts from the current one. */
  async #changeVolumes(
    change: (volumes: WorkspaceVolumeInput[]) => WorkspaceVolumeInput[],
    opts: RequestOptions = {},
  ): Promise<this> {
    const { signal, timeoutMs, headers } = opts;
    await this.refresh({ signal, timeoutMs, headers });
    const volumes = this.volumes.map(({ id, mount_path, delete_with_workspace }) => ({
      id,
      mount_path,
      delete_with_workspace,
    }));
    return this.setVolumes(change(volumes), opts);
  }

  /** Replaces the directories that a start mounts from the writable layer, as `VOLUME` does in an image. */
  async setDirectories(directories: string[], opts: SetDirectoriesOptions = {}): Promise<this> {
    if (opts.expectedRevision === undefined && !this.#data) await this.refresh({ signal: opts.signal });
    const expected_directories_revision = opts.expectedRevision ?? this.directories_revision;
    return this.#update(
      (base) =>
        setWorkspaceDirectories({
          ...base,
          path: { id: this.#id },
          body: { directories, expected_directories_revision },
        }),
      opts,
    );
  }

  /** The use of CPU, memory, disk and network over time. */
  metrics(params: WorkspaceMetricsParams = {}, opts?: RequestOptions): Promise<WorkspaceMetrics> {
    const time = (value: Date | string | undefined): string | undefined =>
      value instanceof Date ? value.toISOString() : value;
    const query = { start: time(params.start), end: time(params.end) };
    return this.#http.call((base) => getWorkspaceMetrics({ ...base, path: { id: this.#id }, query }), opts);
  }

  // --- Ports and sockets ---

  /** Gives a port a public HTTPS address: `const { url } = await workspace.expose(8080)`. */
  expose(port: number, opts: ExposeOptions = {}): Promise<Exposure> {
    const body = { port, ...(opts.ttlSeconds === undefined ? {} : { ttl_seconds: opts.ttlSeconds }) };
    return this.#http.call((base) => createExposure({ ...base, path: { id: this.#id }, body }), opts);
  }

  /** All public addresses of the workspace that work. */
  async exposures(opts?: RequestOptions): Promise<Exposure[]> {
    const exposures: Exposure[] = [];
    for await (const exposure of new ExposuresResource(this.#http).iterate(this.#id, { limit: 100 }, opts)) {
      exposures.push(exposure);
    }
    return exposures;
  }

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
    const { signal, timeoutMs = this.#http.timeoutMs } = opts;
    for (let attempt = 0; ; attempt += 1) {
      try {
        return await this.#dataPlane.run(
          (session) => openConnection(session, target, { signal, timeoutMs }),
          signal,
          target,
        );
      } catch (error) {
        // Nothing was sent yet, so it can be tried again.
        if (!isUnavailable(error) || attempt >= this.#http.maxRetries) throw error;
        await sleep(backoffMs(attempt), signal);
      }
    }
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

  async #update(
    operation: (base: CallBase) => Promise<{ data: WorkspaceData; response: Response }>,
    opts?: RequestOptions,
  ): Promise<this> {
    this.#data = await this.#http.call(operation, opts);
    return this;
  }
}
