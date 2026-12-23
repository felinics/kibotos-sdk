import { createScope, sleep, throwIfAborted } from './abort';
import { isUnavailable } from './dataplane';
import {
  ConflictError,
  KibotosAPIError,
  KibotosError,
  NotFoundError,
  RateLimitError,
  createWorkspaceError,
  parseRetryAfterMs,
} from './errors';
import type { ErrorBody, PutResult } from './gen/files/types.gen';
import { USER_AGENT, backoffMs, connectionError } from './http';

/** Where the content of one file goes to or comes from. */
export interface FileAccess {
  /** The URL of the file. The credential is sent to its origin only. */
  readonly url: string;
  readonly credential: string;
  /** The largest request body the URL takes, 0 for no limit. */
  readonly maxRequestBodyBytes: number;
}

/** Runs a call with the current access, and again with a new one if the first was refused. */
export type WithAccess = <T>(call: (access: FileAccess) => Promise<T>, signal?: AbortSignal) => Promise<T>;

export interface TransferOptions {
  fetch: typeof globalThis.fetch;
  maxRetries: number;
  /** How long to wait for an answer, not counting the time the content takes. */
  timeoutMs: number;
  signal?: AbortSignal;
}

/** What is held in memory of a file: one part of this size. */
export const PART_BYTES = 16 * 1024 * 1024;
/** A transfer slower than this is taken for one that hangs. */
const MIN_BYTES_PER_MS = 16;
const RESUME_WINDOW_MS = 30_000;
/** Of the draft of resumable uploads the data plane speaks. */
const UPLOAD_INTEROP_VERSION = '11';

const STATUS_CODES: Record<number, string> = {
  400: 'invalid_argument',
  401: 'unauthenticated',
  403: 'permission_denied',
  404: 'not_found',
  405: 'unimplemented',
  409: 'failed_precondition',
  429: 'resource_exhausted',
  503: 'unavailable',
  504: 'deadline_exceeded',
};

export interface TransferRequest {
  method: 'GET' | 'PUT' | 'POST' | 'PATCH' | 'HEAD' | 'DELETE';
  /** Default: the URL of the file. */
  url?: string;
  headers?: Record<string, string>;
  body?: Uint8Array | ReadableStream<Uint8Array>;
}

/** The error for a response of the plain HTTP endpoints of a workspace. */
export async function toError(
  response: Pick<Response, 'status' | 'headers' | 'text'>,
): Promise<KibotosAPIError> {
  const { status, headers } = response;
  let body: Partial<ErrorBody> | undefined;
  try {
    body = JSON.parse(await response.text()) as Partial<ErrorBody>;
  } catch {
    // The answer to HEAD has no body, and one of a proxy is no JSON.
  }
  const { reason, stage, message, retryable } = body?.detail ?? {};
  return createWorkspaceError({
    code: body?.code ?? STATUS_CODES[status] ?? 'http_error',
    reason,
    stage,
    message: message ?? (body ? undefined : `The workspace answered with status ${status}`),
    // Fields at their default are left out, so a detail without `retryable` says no.
    retryable: body ? (retryable ?? false) : status === 429 || status === 502 || status === 503 || status === 504,
    status,
    retryAfterMs: parseRetryAfterMs(headers.get('Retry-After')),
    headers,
  });
}

/** Sends one request. The body of the response is still to be read. */
export async function sendTransfer(
  access: FileAccess,
  request: TransferRequest,
  opts: TransferOptions,
): Promise<Response> {
  const { signal } = opts;
  throwIfAborted(signal);
  const url = new URL(request.url ?? access.url, access.url);
  if (url.origin !== new URL(access.url).origin) {
    throw new KibotosError('The workspace answered with a location on another origin');
  }
  const { body } = request;
  // How long a stream takes is not known, so it has no limit.
  const streaming = body !== undefined && !(body instanceof Uint8Array);
  const timeoutMs = streaming ? 0 : opts.timeoutMs + (body ? body.byteLength / MIN_BYTES_PER_MS : 0);
  const scope = createScope(signal, timeoutMs);
  let response: Response;
  try {
    const init: RequestInit & { duplex?: 'half' } = {
      method: request.method,
      headers: { ...request.headers, Authorization: `Bearer ${access.credential}`, 'User-Agent': USER_AGENT },
      body: body as BodyInit | undefined,
      signal: scope.signal,
      redirect: 'manual',
    };
    if (streaming) init.duplex = 'half';
    response = await opts.fetch(url.href, init);
    if (!response.ok) throw await toError(response);
  } catch (cause) {
    scope.release();
    throwIfAborted(signal);
    if (cause instanceof KibotosError) throw cause;
    throw connectionError(cause, scope.expired ? timeoutMs : undefined);
  }
  // The body of a download is watched chunk by chunk, where it is read.
  scope.release();
  return response;
}

async function putResult(response: Response): Promise<PutResult> {
  try {
    return (await response.json()) as PutResult;
  } catch (cause) {
    throw connectionError(cause);
  }
}

/** Whether trying again can help: the way there was unavailable, or there were too many transfers. */
export function isPassing(error: unknown): boolean {
  return isUnavailable(error) || (error instanceof RateLimitError && error.retryable);
}

/** Content that is read once, from the beginning to the end, in parts that fit into memory. */
export class PartReader {
  /** The size of the whole content, if it is known. */
  readonly size: number | undefined;
  readonly #chunks: AsyncIterator<Uint8Array>;
  readonly #release: (() => Promise<void>) | undefined;
  #rest: Uint8Array | undefined;

  /** `release` lets go of the source. It is called even if nothing was read, unlike the end of a generator. */
  constructor(chunks: AsyncIterable<Uint8Array>, size?: number, release?: () => Promise<void>) {
    this.#chunks = chunks[Symbol.asyncIterator]();
    this.size = size;
    this.#release = release;
  }

  /** Reads `limit` bytes, or what is left: then `last` is true. */
  async next(limit: number): Promise<{ data: Uint8Array; last: boolean }> {
    const chunks: Uint8Array[] = [];
    let size = 0;
    let last = false;
    while (true) {
      let chunk = this.#rest;
      this.#rest = undefined;
      if (!chunk) {
        const next = await this.#chunks.next();
        if (next.done) {
          last = true;
          break;
        }
        chunk = next.value;
      }
      if (chunk.byteLength === 0) continue;
      const room = limit - size;
      if (room === 0) {
        // One chunk more than fits is read to know whether this is the end.
        this.#rest = chunk;
        break;
      }
      if (chunk.byteLength > room) {
        this.#rest = chunk.subarray(room);
        chunk = chunk.subarray(0, room);
      }
      chunks.push(chunk);
      size += chunk.byteLength;
    }
    if (chunks.length === 1) return { data: chunks[0]!, last };
    const data = new Uint8Array(size);
    let position = 0;
    for (const chunk of chunks) {
      data.set(chunk, position);
      position += chunk.byteLength;
    }
    return { data, last };
  }

  async close(): Promise<void> {
    try {
      await this.#chunks.return?.();
    } finally {
      await this.#release?.();
    }
  }
}

export interface UploadOptions extends TransferOptions {
  /** Fails if the file exists, so an attempt whose answer was lost cannot be repeated. */
  createOnly?: boolean;
}

/** Writes content that is in memory, with one request if the size allows it. */
export async function uploadBytes(withAccess: WithAccess, data: Uint8Array, opts: UploadOptions): Promise<PutResult> {
  const limit = await withAccess(async (access) => access.maxRequestBodyBytes, opts.signal);
  if (limit === 0 || data.byteLength <= limit) return checkSize(await put(withAccess, data, opts), data.byteLength);
  const chunks = (async function* () {
    yield data;
  })();
  return uploadParts(withAccess, new PartReader(chunks, data.byteLength), opts);
}

/**
 * Writes content of any size, holding one part of it in memory. What does not fit into one request
 * goes up as a resumable upload.
 */
export async function uploadParts(
  withAccess: WithAccess,
  reader: PartReader,
  opts: UploadOptions,
): Promise<PutResult> {
  try {
    const limit = await withAccess(async (access) => access.maxRequestBodyBytes, opts.signal);
    const partBytes = limit === 0 ? PART_BYTES : Math.min(limit, PART_BYTES);
    const first = await reader.next(partBytes);
    if (first.last) return checkSize(await put(withAccess, first.data, opts), first.data.byteLength);

    let upload: ResumableUpload;
    try {
      upload = await ResumableUpload.create(withAccess, reader.size, opts);
    } catch (error) {
      // Not every file system of a workspace can hold an unfinished upload. One request can do it,
      // unless the content is known to be too large for that.
      const unsupported =
        error instanceof KibotosAPIError &&
        ['unsupported', 'capability_unavailable'].includes(error.reason ?? '') &&
        (limit === 0 || (reader.size !== undefined && reader.size <= limit));
      if (!unsupported) throw error;
      return await putStream(withAccess, first.data, reader, opts);
    }
    return await upload.run(first, reader, partBytes);
  } finally {
    await reader.close().catch(() => {});
  }
}

function checkSize(result: PutResult, size: number): PutResult {
  if (result.size_bytes !== size) {
    throw new KibotosError(`The workspace wrote ${result.size_bytes} bytes of ${size} to ${result.path}`);
  }
  return result;
}

async function put(withAccess: WithAccess, data: Uint8Array, opts: UploadOptions): Promise<PutResult> {
  for (let attempt = 0; ; attempt += 1) {
    try {
      return await withAccess(
        async (access) => putResult(await sendTransfer(access, { method: 'PUT', body: data }, opts)),
        opts.signal,
      );
    } catch (error) {
      // Too many transfers is said before anything is written; anything else may have been written.
      const repeatable = isPassing(error) && (!opts.createOnly || error instanceof RateLimitError);
      if (!repeatable || attempt >= opts.maxRetries) throw error;
      await sleep(backoffMs(attempt, retryAfter(error)), opts.signal);
    }
  }
}

function retryAfter(error: unknown): number | undefined {
  return error instanceof RateLimitError ? error.retryAfterMs : undefined;
}

async function putStream(
  withAccess: WithAccess,
  first: Uint8Array,
  reader: PartReader,
  opts: UploadOptions,
): Promise<PutResult> {
  let sent = 0;
  let pending: Uint8Array | undefined = first;
  let last = false;
  const body = new ReadableStream<Uint8Array>(
    {
      async pull(controller) {
        const data: Uint8Array = pending ?? (last ? new Uint8Array() : await next());
        pending = undefined;
        if (data.byteLength === 0) return controller.close();
        sent += data.byteLength;
        controller.enqueue(data);
      },
    },
    { highWaterMark: 0 },
  );
  const next = async (): Promise<Uint8Array> => {
    const part = await reader.next(1024 * 1024);
    last = part.last;
    return part.data;
  };
  let started = false;
  const result = await withAccess(async (access) => {
    // What was read of a stream is gone, so it is sent once.
    if (started) throw new KibotosError('The session ended while the file was being written');
    started = true;
    return putResult(await sendTransfer(access, { method: 'PUT', body }, opts));
  }, opts.signal);
  return checkSize(result, sent);
}

/** One upload that goes on after a broken connection from where the workspace got to. */
class ResumableUpload {
  readonly #withAccess: WithAccess;
  readonly #opts: UploadOptions;
  readonly #size: number | undefined;
  /** Path of the upload on the origin of the file. */
  readonly #location: string;
  /** Bytes the workspace has. */
  #offset = 0;

  static async create(
    withAccess: WithAccess,
    size: number | undefined,
    opts: UploadOptions,
  ): Promise<ResumableUpload> {
    for (let attempt = 0; ; attempt += 1) {
      try {
        const response = await withAccess(
          (access) =>
            sendTransfer(
              access,
              {
                method: 'POST',
                headers: {
                  'Upload-Draft-Interop-Version': UPLOAD_INTEROP_VERSION,
                  'Upload-Complete': '?0',
                  ...(size === undefined ? {} : { 'Upload-Length': String(size) }),
                },
              },
              opts,
            ),
          opts.signal,
        );
        await response.body?.cancel();
        const location = response.headers.get('Location');
        if (!location) throw new KibotosError('The workspace did not say where the upload is');
        return new ResumableUpload(withAccess, size, location, opts);
      } catch (error) {
        // An upload nobody continues expires, so creating another one does no harm.
        if (!isPassing(error) || attempt >= opts.maxRetries) throw error;
        await sleep(backoffMs(attempt, retryAfter(error)), opts.signal);
      }
    }
  }

  private constructor(withAccess: WithAccess, size: number | undefined, location: string, opts: UploadOptions) {
    this.#withAccess = withAccess;
    this.#size = size;
    this.#location = location;
    this.#opts = opts;
  }

  async run(first: { data: Uint8Array; last: boolean }, reader: PartReader, partBytes: number): Promise<PutResult> {
    try {
      let part = first;
      while (true) {
        const result = await this.#append(part.data, part.last);
        if (result) return checkSize(result, this.#offset);
        part = await reader.next(partBytes);
      }
    } catch (error) {
      await this.#cancel();
      throw error;
    }
  }

  #send(request: TransferRequest, opts: UploadOptions = this.#opts): Promise<Response> {
    return this.#withAccess(
      (access) =>
        sendTransfer(
          access,
          {
            ...request,
            url: this.#location,
            headers: { 'Upload-Draft-Interop-Version': UPLOAD_INTEROP_VERSION, ...request.headers },
          },
          opts,
        ),
      opts.signal,
    );
  }

  /** Sends one part whole. Returns the result if it was the last one. */
  async #append(data: Uint8Array, last: boolean): Promise<PutResult | undefined> {
    const start = this.#offset;
    const end = start + data.byteLength;
    let failingSince: number | undefined;
    let attempt = 0;
    while (true) {
      try {
        const response = await this.#send({
          method: 'PATCH',
          headers: {
            'Content-Type': 'application/partial-upload',
            'Upload-Offset': String(this.#offset),
            'Upload-Complete': last ? '?1' : '?0',
            ...(this.#size === undefined ? {} : { 'Upload-Length': String(this.#size) }),
          },
          body: data.subarray(this.#offset - start),
        });
        const result = last ? await putResult(response) : undefined;
        await response.body?.cancel().catch(() => {});
        // Anything else that looks like a success, such as an answer that was cut off, proves nothing.
        if (!last && (response.status !== 204 || Number(response.headers.get('Upload-Offset') ?? NaN) !== end)) {
          throw connectionError(new Error('the workspace did not confirm a part of the upload'));
        }
        this.#offset = end;
        return result;
      } catch (error) {
        const moved = error instanceof ConflictError && error.code === 'aborted';
        if (!isPassing(error) && !moved) throw error;
        const now = Date.now();
        failingSince ??= now;
        const delayMs = backoffMs(attempt, retryAfter(error)) / 2;
        attempt += 1;
        if (now + delayMs - failingSince > RESUME_WINDOW_MS) throw error;
        await sleep(delayMs, this.#opts.signal);

        const offset = await this.#currentOffset(start, end);
        if (offset === undefined) continue;
        if (offset > this.#offset) {
          failingSince = undefined;
          attempt = 0;
        }
        this.#offset = offset;
        // The part arrived and only the answer was lost. The last one has an answer that counts:
        // sending nothing at the end of a complete upload gets it again.
        if (offset === end && !last) return undefined;
      }
    }
  }

  /** Asks how far the workspace got, or undefined if it cannot be reached. */
  async #currentOffset(start: number, end: number): Promise<number | undefined> {
    let response: Response;
    try {
      response = await this.#send({ method: 'HEAD' });
    } catch (error) {
      if (error instanceof NotFoundError) {
        throw new ConflictError({
          status: 409,
          code: 'upload_lost',
          message: 'The workspace lost the upload, for example in a restart. Upload the file again.',
          retryable: false,
          cause: error,
        });
      }
      if (isPassing(error)) return undefined;
      throw error;
    }
    const offset = Number(response.headers.get('Upload-Offset') ?? NaN);
    if (!(offset >= start && offset <= end)) {
      throw new KibotosError(`The workspace is at byte ${offset} of the upload, outside of the part from ${start} to ${end}`);
    }
    return offset;
  }

  async #cancel(): Promise<void> {
    try {
      // Also after the caller aborted; so without the caller's signal, but not for long.
      const response = await this.#send({ method: 'DELETE' }, { ...this.#opts, signal: undefined, timeoutMs: 5_000 });
      await response.body?.cancel();
    } catch {
      // Then it expires.
    }
  }
}

export interface ReadRange {
  /** The first byte to read. Default 0. */
  offset?: number;
  /** How many bytes to read. Default: up to the end. */
  length?: number;
}

/** A file that is being read. */
export interface FileStream {
  /** The content, or the part of it that was asked for. */
  readonly body: ReadableStream<Uint8Array>;
  /** The number of bytes that `body` delivers. */
  readonly length: number;
  /** The size of the whole file in bytes, also when only a part is read. */
  readonly size: number;
  /** Another one means that the file has other content. */
  readonly etag?: string;
}

/**
 * Reads a file or a part of it. A broken connection is resumed where it broke, as long as the file
 * is still the same.
 */
export async function download(withAccess: WithAccess, range: ReadRange, opts: TransferOptions): Promise<FileStream> {
  const { offset = 0, length } = range;
  if (!Number.isSafeInteger(offset) || offset < 0 || (length !== undefined && !(Number.isSafeInteger(length) && length >= 0))) {
    throw new KibotosError('offset and length have to be whole numbers, 0 or more');
  }

  let etag: string | undefined;
  let position = offset;
  /** Where the content ends; known after the first response. */
  let end = length === undefined ? Infinity : offset + length;

  const get = async (): Promise<Response> => {
    // There is no range of 0 bytes. The whole file tells its size and tag as well, without being read.
    const partial = length !== 0 && (position > 0 || end !== Infinity);
    const headers: Record<string, string> = { 'Accept-Encoding': 'identity' };
    if (partial) headers['Range'] = `bytes=${position}-${end === Infinity ? '' : end - 1}`;
    if (partial && etag) headers['If-Range'] = etag;
    const response = await withAccess((access) => sendTransfer(access, { method: 'GET', headers }, opts), opts.signal);
    if (!partial) return response;
    if (response.status === 206 && contentRange(response)?.start === position) return response;
    await response.body?.cancel();
    throw etag && response.status === 200
      ? new ConflictError({
          status: 409,
          code: 'file_changed',
          message: 'The file changed while it was being read',
          retryable: false,
        })
      : new KibotosError('The workspace did not answer with the part of the file that was asked for');
  };

  const getWithRetries = async (attempt = 0): Promise<Response> => {
    for (; ; attempt += 1) {
      try {
        return await get();
      } catch (error) {
        if (!isPassing(error) || attempt >= opts.maxRetries) throw error;
        await sleep(backoffMs(attempt, retryAfter(error)), opts.signal);
      }
    }
  };

  let response = await getWithRetries();
  etag = response.headers.get('ETag') ?? undefined;
  const contentLength = response.headers.get('Content-Length');
  const size = response.status === 206 ? contentRange(response)!.size : Number(contentLength);
  if (contentLength === null) {
    await response.body?.cancel();
    throw new KibotosError('The workspace did not say how large the file is');
  }
  const file = { size, ...(etag === undefined ? {} : { etag }) };
  if (length === 0) {
    await response.body?.cancel();
    return { ...file, length, body: new ReadableStream({ start: (controller) => controller.close() }) };
  }
  end = position + Number(contentLength);
  const delivered = end - position;
  let reader = response.body?.getReader();
  let failures = 0;

  const body = new ReadableStream<Uint8Array>(
    {
      async pull(controller) {
        while (true) {
          if (position >= end) {
            controller.close();
            return;
          }
          let error: unknown;
          try {
            const chunk = await readChunk(reader, opts);
            if (chunk) {
              failures = 0;
              position += chunk.byteLength;
              controller.enqueue(chunk);
              return;
            }
            error = connectionError(new Error('the content ended early'));
          } catch (cause) {
            error = connectionError(cause);
          }
          reader?.cancel().catch(() => {});
          throwIfAborted(opts.signal);
          // Without a tag the rest could be of another version of the file.
          if (!etag || failures >= opts.maxRetries) throw error;
          await sleep(backoffMs(failures), opts.signal);
          failures += 1;
          response = await getWithRetries(failures);
          reader = response.body?.getReader();
        }
      },
      async cancel(reason) {
        await reader?.cancel(reason);
      },
    },
    { highWaterMark: 0 },
  );
  return { ...file, length: delivered, body };
}

/** Where the content of a 206 starts, and the size of the whole file. */
function contentRange({ headers }: Response): { start: number; size: number } | undefined {
  const [, start, size] = /^bytes (\d+)-\d+\/(\d+)$/.exec(headers.get('Content-Range') ?? '') ?? [];
  return start === undefined ? undefined : { start: Number(start), size: Number(size) };
}

/** One chunk, or undefined at the end. Nothing for `timeoutMs` counts as a broken connection. */
async function readChunk(
  reader: ReadableStreamDefaultReader<Uint8Array> | undefined,
  opts: TransferOptions,
): Promise<Uint8Array | undefined> {
  if (!reader) return undefined;
  const scope = createScope(opts.signal, opts.timeoutMs);
  const aborted = new Promise<never>((_, reject) => {
    scope.signal.addEventListener('abort', () => reject(scope.signal.reason), { once: true });
  });
  aborted.catch(() => {});
  try {
    const { done, value } = await Promise.race([reader.read(), aborted]);
    return done ? undefined : value;
  } finally {
    scope.release();
  }
}

/** Reads a whole download into memory. */
export async function readAll({ length, body }: FileStream): Promise<Uint8Array> {
  const bytes = new Uint8Array(length);
  const reader = body.getReader();
  let position = 0;
  while (true) {
    const { done, value } = await reader.read();
    if (done) return bytes;
    bytes.set(value, position);
    position += value.byteLength;
  }
}
