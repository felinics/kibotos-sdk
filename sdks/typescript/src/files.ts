import { createScope, type Scope } from './abort';
import { rpcError, type DataPlane } from './dataplane';
import { APIConnectionError, KibotosError, isNotFound } from './errors';
import type { PutResult, WriteFileData } from './gen/files/types.gen';
import {
  EntryType,
  FilesystemEventType,
  type EntryInfo,
  type WatchDirResponse,
} from './gen/rpc/kibotos/ctrl/v1/filesystem_service_pb';
import { loadFileSystem } from './node';
import type { CallOptions } from './options';
import {
  PartReader,
  download,
  readAll,
  uploadBytes,
  uploadParts,
  type FileStream,
  type UploadOptions,
  type WithAccess,
} from './transfer';

export interface FileOptions extends CallOptions {
  /** The account that accesses the file: the one of the template by default, or `root`. */
  user?: string;
}

export interface ReadStreamOptions extends FileOptions {
  /** The first byte to read. Default 0. */
  offset?: number;
  /** How many bytes to read. Default: up to the end. */
  length?: number;
}

export interface WriteFileOptions extends FileOptions {
  /** The permissions of the file, such as `0o755`. Default `0o600`. */
  mode?: number;
  /** Fail with a {@link ConflictError} if the file exists, instead of replacing it. */
  createOnly?: boolean;
}

export interface MakeDirOptions extends FileOptions {
  /** The permissions of the directory. Default `0o755`. */
  mode?: number;
}

export interface ListFilesOptions extends FileOptions {
  /** How many levels to list, at most 64. Default 1: what is directly in the directory. */
  depth?: number;
}

/** What {@link WorkspaceFiles.upload} takes: the path of a local file, or content. */
export type UploadSource = string | URL | Blob | ReadableStream<Uint8Array> | AsyncIterable<Uint8Array>;

/** Newer servers may return other values. */
export type FileType = 'file' | 'directory' | 'symlink' | 'other' | (string & {});

export interface FileEntry {
  /** The absolute path. */
  path: string;
  name: string;
  type: FileType;
  /** The size in bytes, for regular files. */
  size: number;
  /** The permission bits. */
  mode: number;
  modifiedAt: Date;
  uid: number;
  gid: number;
  /** Where a symbolic link points to. */
  symlinkTarget?: string;
}

export interface WrittenFile {
  /** The absolute path. */
  path: string;
  size: number;
  /** SHA-256 of the content, in hexadecimal. */
  sha256: string;
}

export interface FileEvent {
  /** What may have happened. Newer servers may return other values. */
  type: 'create' | 'write' | 'remove' | 'rename' | 'chmod' | (string & {});
  /** The absolute path of what changed. For a rename, the old path. */
  path: string;
  /** The state after the change, unless it is gone. */
  entry?: FileEntry;
}

function enumName(values: Record<number, string>, value: number): string {
  // A value from a newer server has a number only.
  return values[value]?.toLowerCase() ?? `unknown_${value}`;
}

function toEntry(entry: EntryInfo | undefined): FileEntry {
  if (!entry) throw new KibotosError('The workspace answered without the file');
  const { seconds = 0n, nanos = 0 } = entry.modifiedAt ?? {};
  return {
    path: entry.path,
    name: entry.name,
    type: enumName(EntryType, entry.type),
    size: Number(entry.sizeBytes),
    mode: entry.mode,
    modifiedAt: new Date(Number(seconds) * 1000 + nanos / 1e6),
    uid: entry.uid,
    gid: entry.gid,
    ...(entry.symlinkTarget ? { symlinkTarget: entry.symlinkTarget } : {}),
  };
}

function toWrittenFile(result: PutResult): WrittenFile {
  return { path: result.path, size: result.size_bytes, sha256: result.sha256 };
}

/** The content of a local file, read as it is needed. */
async function readLocalFile(path: string | URL): Promise<PartReader> {
  const { fs } = await loadFileSystem();
  const file = await fs.open(path);
  try {
    const stat = await file.stat();
    if (stat.isDirectory()) throw new KibotosError(`${String(path)} is a directory`);
    const chunks = async function* (): AsyncGenerator<Uint8Array> {
      while (true) {
        const buffer = new Uint8Array(1024 * 1024);
        const { bytesRead } = await file.read(buffer, 0, buffer.byteLength, null);
        if (bytesRead === 0) return;
        yield buffer.subarray(0, bytesRead);
      }
    };
    // Pipes and devices have no size.
    return new PartReader(chunks(), stat.isFile() ? stat.size : undefined, () => file.close());
  } catch (error) {
    await file.close();
    throw error;
  }
}

async function* readStream(stream: ReadableStream<Uint8Array>): AsyncGenerator<Uint8Array> {
  // Not every runtime can iterate over a stream.
  const reader = stream.getReader();
  let done = false;
  try {
    while (true) {
      const next = await reader.read();
      done = next.done;
      if (next.done) return;
      yield next.value;
    }
  } finally {
    if (!done) await reader.cancel();
  }
}

/** @internal */
export async function toPartReader(source: UploadSource): Promise<PartReader> {
  if (typeof source === 'string' || source instanceof URL) return readLocalFile(source);
  if (source instanceof Blob) return new PartReader(readStream(source.stream()), source.size);
  if ('getReader' in source) {
    // Once reading has begun the stream is locked, and `readStream` cancels it.
    return new PartReader(readStream(source), undefined, async () => {
      if (!source.locked) await source.cancel();
    });
  }
  if (Symbol.asyncIterator in source) return new PartReader(source);
  throw new KibotosError('Pass the path of a local file, a Blob or a stream');
}

const MAX_DEPTH = 64;

/** The files of a workspace. A path without a `/` in front starts at the home directory of the user. */
export class WorkspaceFiles {
  readonly #dataPlane: DataPlane;

  /** @internal */
  constructor(dataPlane: DataPlane) {
    this.#dataPlane = dataPlane;
  }

  /** Reads a whole file into memory. */
  async read(path: string, opts?: FileOptions): Promise<Uint8Array> {
    return readAll(await download(this.#access(path, opts), {}, this.#transfer(opts)));
  }

  /** Reads a whole file as UTF-8. */
  async readText(path: string, opts?: FileOptions): Promise<string> {
    return new TextDecoder('utf-8', { ignoreBOM: true }).decode(await this.read(path, opts));
  }

  /**
   * Reads a file, or a part of it, as it arrives:
   * `for await (const chunk of (await files.stream(path)).body)`.
   */
  stream(path: string, opts: ReadStreamOptions = {}): Promise<FileStream> {
    return download(this.#access(path, opts), opts, this.#transfer(opts));
  }

  /** Creates or replaces a file and the directories it is in. */
  async write(
    path: string,
    data: string | Uint8Array | ArrayBuffer,
    opts?: WriteFileOptions,
  ): Promise<WrittenFile> {
    const bytes =
      typeof data === 'string' ? new TextEncoder().encode(data) : data instanceof Uint8Array ? data : new Uint8Array(data);
    return toWrittenFile(await uploadBytes(this.#access(path, opts), bytes, this.#transfer(opts)));
  }

  /**
   * Copies a local file, a Blob or a stream to the workspace. Content of any size goes: it is not
   * held in memory, and a broken connection does not start it over.
   */
  async upload(source: UploadSource, path: string, opts?: WriteFileOptions): Promise<WrittenFile> {
    const reader = await toPartReader(source);
    return toWrittenFile(await uploadParts(this.#access(path, opts), reader, this.#transfer(opts)));
  }

  /** Copies a file of the workspace to a local path. The local file appears when it is complete. */
  async download(path: string, localPath: string | URL, opts?: FileOptions): Promise<void> {
    const { fs, path: paths, url } = await loadFileSystem();
    const { body } = await download(this.#access(path, opts), {}, this.#transfer(opts));
    let local = localPath instanceof URL ? url.fileURLToPath(localPath) : localPath;
    let mode: number | undefined;
    let temporary: string | undefined;
    try {
      // Through a symbolic link, to the file it points to.
      const existing = await fs.stat(local).catch(() => undefined);
      if (existing) {
        local = await fs.realpath(local);
        mode = existing.mode;
      }
      if (!existing || existing.isFile()) {
        temporary = paths.join(paths.dirname(local), `.${paths.basename(local)}.${crypto.randomUUID()}.tmp`);
      }
      const file = await fs.open(temporary ?? local, 'w', mode);
      try {
        for await (const chunk of readStream(body)) await file.writeFile(chunk);
      } finally {
        await file.close();
      }
      if (temporary) await fs.rename(temporary, local);
    } catch (error) {
      await body.cancel().catch(() => {});
      if (temporary) await fs.rm(temporary, { force: true });
      throw error;
    }
  }

  /** Lists a directory, sorted by path. */
  async list(path: string, opts: ListFilesOptions = {}): Promise<FileEntry[]> {
    const { depth = 1, user = '' } = opts;
    if (!Number.isInteger(depth) || depth < 1 || depth > MAX_DEPTH) {
      throw new KibotosError(`depth has to be from 1 to ${MAX_DEPTH}, not ${depth}`);
    }
    const { entries } = await this.#dataPlane.unary(
      'read',
      (clients, options) => clients.filesystem.listDir({ path, depth, user }, options),
      opts,
    );
    return entries.map(toEntry);
  }

  /** Describes a file or directory. A symbolic link is described itself, not where it points to. */
  async stat(path: string, opts: FileOptions = {}): Promise<FileEntry> {
    const { entry } = await this.#dataPlane.unary(
      'read',
      (clients, options) => clients.filesystem.stat({ path, user: opts.user ?? '' }, options),
      opts,
    );
    return toEntry(entry);
  }

  async exists(path: string, opts?: FileOptions): Promise<boolean> {
    try {
      await this.stat(path, opts);
      return true;
    } catch (error) {
      if (isNotFound(error)) return false;
      throw error;
    }
  }

  /** Creates a directory. */
  async makeDir(path: string, opts: MakeDirOptions = {}): Promise<FileEntry> {
    const { mode = 0, user = '' } = opts;
    const { entry } = await this.#dataPlane.unary(
      'write',
      (clients, options) => clients.filesystem.makeDir({ path, mode, user }, options),
      opts,
    );
    return toEntry(entry);
  }

  /** Moves or renames a file or directory. */
  async move(source: string, destination: string, opts: FileOptions = {}): Promise<FileEntry> {
    const { entry } = await this.#dataPlane.unary(
      'write',
      (clients, options) =>
        clients.filesystem.move({ source, destination, user: opts.user ?? '' }, options),
      opts,
    );
    return toEntry(entry);
  }

  /** Removes a file, or a directory with everything in it. */
  async remove(path: string, opts: FileOptions = {}): Promise<void> {
    await this.#dataPlane.unary(
      'write',
      (clients, options) => clients.filesystem.remove({ path, user: opts.user ?? '' }, options),
      opts,
    );
  }

  /**
   * Reports changes directly in a directory, but not in the directories below it. Watching starts
   * at once; wait for `ready` to be sure not to miss a change. The loop ends with an error when the
   * connection is lost: list the directory and watch it again.
   */
  watch(path: string, opts: Pick<FileOptions, 'user' | 'signal'> = {}): FileWatcher {
    return new FileWatcher(this.#dataPlane, path, opts);
  }

  #access(path: string, opts: WriteFileOptions = {}): WithAccess {
    const query: WriteFileData['query'] = { path };
    if (opts.user) query.user = opts.user;
    if (opts.mode !== undefined) query.mode = opts.mode.toString(8).padStart(4, '0');
    if (opts.createOnly) query.create_only = 'true';
    const file = `/v1/files?${new URLSearchParams(Object.entries(query))}`;
    return (call, signal) =>
      this.#dataPlane.run(
        ({ origin, credential, maxRequestBodyBytes }) =>
          call({ url: origin + file, credential, maxRequestBodyBytes }),
        signal,
      );
  }

  #transfer(opts: WriteFileOptions = {}): UploadOptions {
    const { http } = this.#dataPlane;
    return {
      fetch: http.fetch,
      maxRetries: http.maxRetries,
      timeoutMs: opts.timeoutMs ?? http.timeoutMs,
      signal: opts.signal,
      createOnly: opts.createOnly,
    };
  }
}

/** A stream that sent a heartbeat once is dead when it is silent for this long. */
const SILENCE_MS = 45_000;

/** The changes in one directory, for one `for await` loop. */
export class FileWatcher implements AsyncIterable<FileEvent> {
  /** Resolves when every change from then on is reported. */
  readonly ready: Promise<void>;

  readonly #events: Promise<AsyncIterator<WatchDirResponse>>;
  readonly #scope: Scope;
  #closed = false;

  /** @internal */
  constructor(dataPlane: DataPlane, path: string, opts: Pick<FileOptions, 'user' | 'signal'>) {
    this.#scope = createScope(opts.signal);
    const { signal } = this.#scope;
    this.#events = dataPlane.run(async (session) => {
      this.#scope.expire(dataPlane.http.timeoutMs);
      const request = { path, user: opts.user ?? '', includeEntry: true };
      const events = dataPlane.clients(session).filesystem.watchDir(request, { signal })[Symbol.asyncIterator]();
      try {
        while (true) {
          const next = await events.next();
          if (next.done) throw new APIConnectionError('The watch ended before it began');
          if (next.value.event.case === 'started') return events;
        }
      } catch (cause) {
        throw this.#error(cause);
      } finally {
        this.#scope.expire(0);
      }
    }, signal);
    this.ready = this.#events.then(() => {});
    // Reported by the loop.
    this.ready.catch(() => {});
  }

  async *[Symbol.asyncIterator](): AsyncGenerator<FileEvent, void, undefined> {
    try {
      const events = await this.#events;
      let silence = 0;
      while (true) {
        this.#scope.expire(silence);
        const next = await events.next();
        this.#scope.expire(0);
        if (next.done) throw new APIConnectionError('The watch ended');
        const { event } = next.value;
        if (event.case === 'heartbeat') silence = SILENCE_MS;
        if (event.case !== 'filesystem') continue;
        const { type, path, entry } = event.value;
        yield { type: enumName(FilesystemEventType, type), path, ...(entry ? { entry: toEntry(entry) } : {}) };
      }
    } catch (cause) {
      if (!this.#closed) throw this.#error(cause);
    } finally {
      this.close();
    }
  }

  /** Stops watching and ends the loop. */
  close(): void {
    this.#closed = true;
    this.#scope.abort();
    this.#scope.release();
  }

  #error(cause: unknown): unknown {
    if (this.#scope.expired) return new APIConnectionError('The watch fell silent', { cause, timedOut: true });
    return rpcError(cause, this.#scope.signal);
  }
}
