import { sleep } from '../abort';
import { archiveDirectory } from '../build-context';
import { endpointOrigin, isSessionRefusal } from '../credentials';
import { KibotosError, WaitTimeoutError, unexpectedStatusError, type UnexpectedStatusError } from '../errors';
import { toPartReader, type UploadSource } from '../files';
import {
  cancelBuild,
  createBuild,
  createBuildUpload,
  getBuild,
  getBuildLogs,
  listBuilds,
  startBuild,
  waitBuild,
} from '../gen/v1/sdk.gen';
import type { CallBase, HttpClient } from '../http';
import type { RequestOptions } from '../options';
import { PageIterator } from '../pagination';
import { PartReader, uploadParts, type FileAccess, type WithAccess } from '../transfer';
import type {
  Build,
  BuildKind,
  BuildLogs,
  BuildSourceInput,
  BuildStatus,
  CreateBuildRequest,
  MultiZonePage,
  PaginationParams,
  StartBuildRequest,
} from '../types';
import { waitForStatus, type WaitParams } from '../wait';

export interface ListBuildsParams extends PaginationParams {
  kind?: BuildKind;
  status?: BuildStatus;
  zone?: string;
}

export type WaitBuildParams = WaitParams<BuildStatus>;

export interface BuildLogsParams {
  /** Where to start, in bytes. Default 0. */
  offset?: number;
  /** How long to wait for new text, at most 60. Default 0. */
  timeoutSeconds?: number;
}

/** Starting or canceling a build twice does the same as once, so these need no key. */
type RepeatableOptions = Omit<RequestOptions, 'idempotencyKey'>;

/** What to build, one of the three. */
export type BuildInput =
  | {
      /**
       * A local directory with a Containerfile or Dockerfile. What its ignore file names is not sent:
       * the first that exists of `<containerfile>.dockerignore`, `.containerignore` and `.dockerignore`.
       */
      directory: string | URL;
      archive?: undefined;
      image?: undefined;
    }
  | {
      /** The same as a tar archive, plain or compressed with gzip, xz or zstd: a local file, a Blob or a stream. */
      archive: UploadSource;
      directory?: undefined;
      image?: undefined;
    }
  | {
      /** An image that exists, to be converted. */
      image: string;
      directory?: undefined;
      archive?: undefined;
    };

export type BuildParams = BuildInput &
  Omit<CreateBuildRequest, 'kind' | 'source'> &
  Omit<BuildSourceInput, 'type' | 'image'> &
  StartBuildRequest;

export interface BuildOptions {
  /** Called once with the new build. With its `id` it can be followed or canceled from elsewhere. */
  onBuild?: (build: Build) => void;
  /** Called with the log of the build as it grows. */
  onLog?: (text: string) => void;
  /** Cancels the build. */
  signal?: AbortSignal;
}

/** How long the preparation of a build may take before an upload or a start is given up. */
const PREPARATION_MS = 10 * 60_000;
/** The API waits up to 30 seconds for the preparation before it answers. */
const PREPARATION_REQUEST_TIMEOUT_MS = 45_000;
const FOLLOW_SECONDS = 30;
/** The API ends every build in the end, so this only has to be longer. */
const BUILD_SECONDS = 24 * 60 * 60;
const ENDED: BuildStatus[] = ['succeeded', 'failed', 'canceled'];

function endedBadly(build: Build, cause?: unknown): UnexpectedStatusError {
  return unexpectedStatusError({ build }, { retryable: build.failure?.retryable ?? false, cause });
}

/**
 * Builds templates and Packs from a Containerfile or an image. `templates.build()` and
 * `packs.build()` do all steps at once.
 */
export class BuildsResource {
  readonly #http: HttpClient;

  /** @internal */
  constructor(http: HttpClient) {
    this.#http = http;
  }

  /**
   * Creates a build. {@link start} it then; one from an archive needs {@link upload} before that.
   */
  create(body: CreateBuildRequest, opts?: RequestOptions): Promise<Build> {
    return this.#http.call((base) => createBuild({ ...base, body }), opts);
  }

  /** Zone by zone, and the oldest builds of a zone first. */
  list(params?: ListBuildsParams, opts?: RequestOptions): Promise<MultiZonePage<Build>> {
    return this.#http.call((base) => listBuilds({ ...base, query: params }), opts);
  }

  iterate(params?: ListBuildsParams, opts?: RequestOptions): PageIterator<Build> {
    return new PageIterator((page_token) => this.list({ ...params, page_token }, opts), params?.page_token);
  }

  get(id: string, opts?: RequestOptions): Promise<Build> {
    return this.#http.call((base) => getBuild({ ...base, path: { id } }), opts);
  }

  /**
   * Sends the archive of a build: a local tar file, a Blob or a stream. Waits until the build is
   * ready for it. Another upload replaces the archive as long as the build has not started.
   */
  async upload(id: string, archive: UploadSource, opts: Pick<RequestOptions, 'signal' | 'timeoutMs'> = {}): Promise<void> {
    await this.#send(id, await toPartReader(archive), opts);
  }

  /**
   * Starts a build, after its archive was uploaded if it has one. Waits until the build is ready
   * for it. The secrets are only for this build. Each needs a line of at least four characters,
   * and the log has a `*` for every character of such lines. A build that was started before is
   * returned as it is, with the secrets it has.
   */
  start(id: string, body: StartBuildRequest = {}, opts?: RepeatableOptions): Promise<Build> {
    return this.#whenPrepared((base) => startBuild({ ...base, path: { id }, body }), opts);
  }

  cancel(id: string, opts?: RepeatableOptions): Promise<Build> {
    return this.#http.call((base) => cancelBuild({ ...base, path: { id } }), opts);
  }

  /** Waits until the build has one of the statuses. */
  wait(id: string, params: WaitBuildParams, opts?: RequestOptions): Promise<Build> {
    return waitForStatus('build', id, params, opts, (query, callOpts, budget) =>
      this.#http.call((base) => waitBuild({ ...base, path: { id }, query }), callOpts, budget),
    );
  }

  /** Reads a part of the log. {@link followLogs} reads all of it, also while it grows. */
  logs(id: string, params: BuildLogsParams = {}, opts?: RequestOptions): Promise<BuildLogs> {
    const query = { offset: params.offset, timeout: params.timeoutSeconds };
    const timeoutMs = opts?.timeoutMs ?? this.#http.timeoutMs + (params.timeoutSeconds ?? 0) * 1000;
    return this.#http.call((base) => getBuildLogs({ ...base, path: { id }, query }), { ...opts, timeoutMs });
  }

  /** The log piece by piece, until the build has ended. */
  async *followLogs(
    id: string,
    params: Pick<BuildLogsParams, 'offset'> = {},
    opts?: RequestOptions,
  ): AsyncGenerator<string, void, undefined> {
    let offset = params.offset ?? 0;
    while (true) {
      const logs = await this.logs(id, { offset, timeoutSeconds: FOLLOW_SECONDS }, opts);
      if (logs.data) yield logs.data;
      if (logs.complete) return;
      offset = logs.next_offset;
    }
  }

  /** @internal All steps of a build, up to its result. */
  async run(kind: BuildKind, params: BuildParams, { onBuild, onLog, signal }: BuildOptions = {}): Promise<Build> {
    const { directory, archive, image, build_args, containerfile, target, secrets, registry_logins, ...rest } =
      params;
    let build = await this.create(
      {
        ...rest,
        kind,
        source:
          image === undefined
            ? { type: 'archive', build_args, containerfile, target }
            : // The API refuses the others for an image, which is better than ignoring them.
              { type: 'image', image, build_args, containerfile, target },
      },
      { signal },
    );
    const { id } = build;
    try {
      onBuild?.(build);
      if (image === undefined) {
        const reader =
          directory === undefined
            ? await toPartReader(archive!)
            : new PartReader(archiveDirectory(directory, containerfile));
        await this.#send(id, reader, { signal });
      }
      await this.start(id, { secrets, registry_logins }, { signal });
      if (onLog) for await (const text of this.followLogs(id, {}, { signal })) onLog(text);
      build = await this.wait(id, { status: ENDED, timeoutSeconds: BUILD_SECONDS }, { signal });
    } catch (error) {
      // A build that has failed takes no archive any more, for example. Why it failed is what matters then.
      if (error instanceof KibotosError && !signal?.aborted) {
        const current = await this.get(id, { signal: AbortSignal.timeout(5_000) }).catch(() => undefined);
        if (current?.status === 'failed' || current?.status === 'canceled') throw endedBadly(current, error);
      }
      // Nobody waits for it any more. If it has ended meanwhile, this does nothing.
      await this.cancel(id, { timeoutMs: 5_000 }).catch(() => {});
      throw error;
    }
    if (build.status === 'succeeded' && build.result) return build;
    throw endedBadly(build);
  }

  async #send(id: string, reader: PartReader, opts: { signal?: AbortSignal; timeoutMs?: number }): Promise<void> {
    let access: FileAccess | undefined;
    const withAccess: WithAccess = async (call, signal) => {
      access ??= await this.#requestUpload(id, signal);
      try {
        return await call(access);
      } catch (error) {
        if (!isSessionRefusal(error)) throw error;
        access = await this.#requestUpload(id, signal);
        return call(access);
      }
    };
    await uploadParts(withAccess, reader, {
      fetch: this.#http.fetch,
      maxRetries: this.#http.maxRetries,
      timeoutMs: opts.timeoutMs ?? this.#http.timeoutMs,
      signal: opts.signal,
    });
  }

  async #requestUpload(id: string, signal: AbortSignal | undefined): Promise<FileAccess> {
    const upload = await this.#whenPrepared((base) => createBuildUpload({ ...base, path: { id } }), { signal });
    // Fails unless it is safe to send the credential there.
    endpointOrigin(upload.url);
    return { url: upload.url, credential: upload.credential, maxRequestBodyBytes: upload.max_request_body_bytes };
  }

  /** Repeats a request until the workspace of the build is ready for it. */
  async #whenPrepared<T>(
    operation: (base: CallBase) => Promise<{ data: T; response: Response }>,
    opts?: RequestOptions,
  ): Promise<T> {
    const deadline = Date.now() + PREPARATION_MS;
    while (true) {
      try {
        return await this.#http.call(operation, { ...opts, timeoutMs: opts?.timeoutMs ?? PREPARATION_REQUEST_TIMEOUT_MS });
      } catch (error) {
        if (!(error instanceof WaitTimeoutError) || Date.now() >= deadline) throw error;
        await sleep(1_000, opts?.signal);
      }
    }
  }
}
