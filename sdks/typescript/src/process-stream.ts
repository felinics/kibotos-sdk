import type { MessageInitShape } from '@bufbuild/protobuf';
import { createScope, sleep, type Scope } from './abort';
import { type Clients, type DataPlane, isUnavailable, rpcError } from './dataplane';
import { APIConnectionError, ConflictError, KibotosAPIError, KibotosError } from './errors';
import {
  OutputStream,
  ProcessTerminationReason,
  type AttachRequestSchema,
  type AttachResponse,
  type ProcessAttachedEvent,
  type ProcessExitedEvent,
  type SendInputRequestSchema,
  type StartRequestSchema,
  type StartResponse,
} from './gen/rpc/kibotos/ctrl/v1/process_service_pb';
import type { OutputChunk, ProcessResult } from './process';
import { isSessionRefusal } from './session';

/** How long a broken stream or input keeps trying to get through. */
const RESUME_WINDOW_MS = 120_000;
const INITIAL_BACKOFF_MS = 200;
const MAX_BACKOFF_MS = 2_000;
/** A stream sends heartbeats far more often than this, so one that is silent for so long is dead. */
const SILENCE_MS = 45_000;
/** Output that waits here for a reader. */
const MAX_BUFFERED_BYTES = 16 * 1024 * 1024;
/** Roughly what a chunk takes besides its data, so that many small ones count as well. */
const CHUNK_OVERHEAD_BYTES = 256;
const MAX_INPUT_BYTES = 64 * 1024;

type StartInit = MessageInitShape<typeof StartRequestSchema>;
type AttachInit = MessageInitShape<typeof AttachRequestSchema>;
type Event = StartResponse['event'] | AttachResponse['event'];

/** A stream that has begun. */
interface Upstream {
  attached: ProcessAttachedEvent;
  events: AsyncIterator<{ event: Event }>;
  scope: Scope;
  generation: number;
}

export interface OpenOptions {
  signal?: AbortSignal;
  timeoutMs?: number;
}

function restarted(): ConflictError {
  return new ConflictError({
    status: 409,
    code: 'workspace_restarted',
    message: 'The workspace was restarted, which ended the process',
    retryable: false,
  });
}

/** Whether something was refused because the process has exited. */
export function isExited(error: unknown): boolean {
  return (
    error instanceof ConflictError &&
    error.code === 'failed_precondition' &&
    error.details?.['stage'] === 'using_process' &&
    error.details['input_offset'] === undefined
  );
}

function backoff(attempt: number): number {
  return Math.min(INITIAL_BACKOFF_MS * 2 ** attempt, MAX_BACKOFF_MS);
}

/** Starts a stream and waits until it says which process it is for. */
async function open(
  dataPlane: DataPlane,
  call: (clients: Clients, options: { signal: AbortSignal }) => AsyncIterable<{ event: Event }>,
  opts: OpenOptions,
  generation?: number,
): Promise<Upstream> {
  const timeoutMs = opts.timeoutMs ?? dataPlane.http.timeoutMs;
  return dataPlane.run(async (session) => {
    if (generation !== undefined && session.generation !== generation) throw restarted();
    const scope = createScope(opts.signal, timeoutMs);
    try {
      const events = call(dataPlane.clients(session), { signal: scope.signal })[Symbol.asyncIterator]();
      while (true) {
        const next = await events.next();
        if (next.done) throw new APIConnectionError('The process stream ended before it began');
        const { event } = next.value;
        if (event.case !== 'attached') continue;
        scope.expire(0);
        // From here on the stream ends by detach() only.
        scope.release();
        return { attached: event.value, events, scope, generation: session.generation };
      }
    } catch (cause) {
      const error = scope.expired
        ? new APIConnectionError(`Request timed out after ${timeoutMs}ms`, { timedOut: true })
        : rpcError(cause, opts.signal);
      scope.abort();
      scope.release();
      throw error;
    }
  }, opts.signal);
}

function terminationReason(reason: ProcessTerminationReason): string {
  // A value from a newer server has a number only.
  return ProcessTerminationReason[reason]?.toLowerCase() ?? `unknown_${reason}`;
}

const CHANNELS = new Map<OutputStream, OutputChunk['stream']>([
  [OutputStream.STDOUT, 'stdout'],
  [OutputStream.STDERR, 'stderr'],
  [OutputStream.PTY, 'stdout'],
]);

/** The output and the result of one process, kept whole across broken connections. */
export class ProcessStream {
  readonly id: string;
  readonly pid: number;
  readonly dataPlane: DataPlane;
  readonly #generation: number;

  /** Where the output of each channel goes on. */
  readonly #offsets = new Map<OutputStream, bigint>();
  /** Where the output that nobody has read yet starts. */
  readonly delivered = { stdout: 0, stderr: 0 };
  readonly #queue: OutputChunk[] = [];
  #buffered = 0;
  #readers = 0;
  /** Called when there is something to look at: output, room, or the end. */
  readonly #waiting = new Set<() => void>();

  #ended = false;
  #error: unknown;
  readonly #result: Promise<ProcessResult>;
  readonly #detached = new AbortController();
  #upstream: Upstream;

  #failingSince: number | undefined;
  #attempt = 0;

  #input: Promise<unknown> = Promise.resolve();
  /** Counts the input of this stream alone, where the process can. */
  readonly #writer: { id: string; offset: bigint } | undefined;
  /** Counts the input of everybody. */
  #inputOffset: bigint | undefined;

  static async start(dataPlane: DataPlane, request: StartInit, opts: OpenOptions): Promise<ProcessStream> {
    // Never repeated: a start that was not answered may have started the process.
    return new ProcessStream(
      dataPlane,
      await open(dataPlane, (clients, options) => clients.process.start(request, options), opts),
    );
  }

  static async attach(
    dataPlane: DataPlane,
    execId: string,
    resumeFrom: { stdout?: number; stderr?: number } | undefined,
    opts: OpenOptions,
  ): Promise<ProcessStream> {
    const attach = (request: AttachInit, generation?: number): Promise<Upstream> =>
      open(dataPlane, (clients, options) => clients.process.attach(request, options), opts, generation);
    let upstream = await attach({ execId });
    if (resumeFrom) {
      // The first answer tells which channels the process has; asking for another one is an error.
      const channels = upstream.attached.channels.flatMap(({ channel }) => {
        const offset = resumeFrom[CHANNELS.get(channel) ?? 'stdout'];
        return CHANNELS.has(channel) && offset !== undefined ? [{ channel, offset: BigInt(offset) }] : [];
      });
      upstream.scope.abort();
      upstream = await attach({ execId, resumeFrom: channels }, upstream.generation);
    }
    return new ProcessStream(dataPlane, upstream);
  }

  private constructor(dataPlane: DataPlane, upstream: Upstream) {
    const { attached } = upstream;
    this.dataPlane = dataPlane;
    this.id = attached.execId;
    this.pid = attached.pid;
    this.#generation = upstream.generation;
    this.#upstream = upstream;
    for (const { channel, start, offset } of attached.channels) {
      this.#offsets.set(channel, start ?? offset);
      const stream = CHANNELS.get(channel);
      if (stream) this.delivered[stream] = Number(start ?? offset);
    }
    if (attached.inputWriters) {
      const id = crypto.getRandomValues(new Uint8Array(8));
      this.#writer = { id: Array.from(id, (byte) => byte.toString(16).padStart(2, '0')).join(''), offset: 0n };
    }
    this.#inputOffset = attached.inputOffset;
    this.#result = this.#follow().then(
      (exited) => {
        this.#end();
        return {
          exitCode: exited.exitCode,
          signal: exited.signal || null,
          terminationReason: terminationReason(exited.terminationReason),
        };
      },
      (error: unknown) => {
        this.#end(error);
        throw error;
      },
    );
    // Reported by wait() and by the output, not as an unhandled rejection.
    this.#result.catch(() => {});
  }

  get result(): Promise<ProcessResult> {
    return this.#result;
  }

  detach(): void {
    this.#detached.abort(new KibotosError('The process was detached'));
    this.#upstream.scope.abort(this.#detached.signal.reason);
  }

  /** The chunks that wait and those to come. Each one is delivered once. */
  async *output(): AsyncGenerator<OutputChunk, void, undefined> {
    this.#readers += 1;
    try {
      while (true) {
        const chunk = this.#queue.shift();
        if (chunk) {
          this.#buffered -= chunk.data.byteLength + CHUNK_OVERHEAD_BYTES;
          this.delivered[chunk.stream] = chunk.offset + chunk.data.byteLength;
          this.#wake();
          yield chunk;
        } else if (!this.#ended) {
          await this.#change();
        } else if (this.#error !== undefined && !this.#detached.signal.aborted) {
          throw this.#error;
        } else {
          return;
        }
      }
    } finally {
      this.#readers -= 1;
      this.#wake();
    }
  }

  #wake(): void {
    const waiting = [...this.#waiting];
    this.#waiting.clear();
    for (const resolve of waiting) resolve();
  }

  #change(): Promise<void> {
    return new Promise((resolve) => this.#waiting.add(resolve));
  }

  #end(error?: unknown): void {
    this.#ended = true;
    this.#error = error;
    this.#wake();
  }

  /** Reads until the process has exited, attaching again whenever the stream breaks. */
  async #follow(): Promise<ProcessExitedEvent> {
    while (true) {
      let error: unknown;
      try {
        return await this.#read(this.#upstream);
      } catch (cause) {
        error = this.#upstream.scope.expired
          ? new APIConnectionError('The process stream fell silent', { timedOut: true })
          : rpcError(cause, this.#detached.signal);
      }
      this.#upstream.scope.abort();
      this.#upstream = await this.#resume(error);
      if (this.#detached.signal.aborted) {
        this.#upstream.scope.abort();
        throw this.#detached.signal.reason;
      }
    }
  }

  async #read({ events, scope }: Upstream): Promise<ProcessExitedEvent> {
    while (true) {
      scope.expire(SILENCE_MS);
      const next = await events.next();
      scope.expire(0);
      if (next.done) throw new APIConnectionError('The process stream ended before the process');
      const { event } = next.value;
      // The stream works, so the next failure is a new one.
      this.#failingSince = undefined;
      this.#attempt = 0;
      if (event.case === 'exited') {
        // Reads the end of the response, so that the connection can be used again.
        scope.expire(1_000);
        void events.next().then(() => {}, () => {}).then(() => scope.expire(0));
        return event.value;
      }
      if (event.case === 'output') {
        this.#push(event.value.channel, event.value.offset, event.value.data);
        await this.#room();
      }
    }
  }

  #push(channel: OutputStream, offset: bigint, bytes: Uint8Array): void {
    const expected = this.#offsets.get(channel) ?? 0n;
    const end = offset + BigInt(bytes.byteLength);
    if (end <= expected) return;
    this.#offsets.set(channel, end);
    const stream = CHANNELS.get(channel);
    if (!stream) return;
    const data = offset < expected ? bytes.subarray(Number(expected - offset)) : bytes;
    this.#queue.push({ stream, data, offset: Number(end) - data.byteLength });
    this.#buffered += data.byteLength + CHUNK_OVERHEAD_BYTES;
    this.#wake();
  }

  /** Waits while a reader is behind. Without a reader the oldest output goes. */
  async #room(): Promise<void> {
    while (this.#buffered > MAX_BUFFERED_BYTES && !this.#detached.signal.aborted) {
      if (this.#readers > 0) await this.#change();
      else this.#buffered -= this.#queue.shift()!.data.byteLength + CHUNK_OVERHEAD_BYTES;
    }
  }

  async #resume(error: unknown): Promise<Upstream> {
    const { signal } = this.#detached;
    while (true) {
      if (signal.aborted) throw signal.reason;
      const behind =
        error instanceof KibotosAPIError && error.reason === 'resource_exhausted' && error.retryable;
      if (!isUnavailable(error) && !isSessionRefusal(error) && !behind) throw error;
      if (this.#failingSince === undefined) {
        this.#failingSince = Date.now();
      } else {
        const delayMs = backoff(this.#attempt);
        this.#attempt += 1;
        if (Date.now() + delayMs - this.#failingSince > RESUME_WINDOW_MS) throw error;
        await sleep(delayMs, signal);
      }
      const resumeFrom = [...this.#offsets].map(([channel, offset]) => ({ channel, offset }));
      try {
        return await open(
          this.dataPlane,
          (clients, options) => clients.process.attach({ execId: this.id, resumeFrom }, options),
          { signal },
          this.#generation,
        );
      } catch (cause) {
        error = cause;
      }
    }
  }

  /** Runs calls that change the input one after another. */
  #inOrder<T>(call: () => Promise<T>): Promise<T> {
    const run = this.#input.then(call, call);
    this.#input = run.catch(() => {});
    return run;
  }

  /** Writes `data` whole and once, also when the connection breaks in between. */
  write(data: Uint8Array, opts: OpenOptions = {}): Promise<void> {
    return this.#inOrder(async () => {
      for (let sent = 0; sent < data.byteLength; ) {
        sent += await this.#send(data.subarray(sent, sent + MAX_INPUT_BYTES), opts);
      }
    });
  }

  async #send(data: Uint8Array, opts: OpenOptions): Promise<number> {
    const writer = this.#writer;
    const request: MessageInitShape<typeof SendInputRequestSchema> = { execId: this.id, data };
    if (writer) request.writer = { ...writer };
    else if (this.#inputOffset !== undefined) request.inputOffset = this.#inputOffset;
    // With a position the process skips what it already has, so the request can be sent again.
    const repeatable = writer !== undefined || this.#inputOffset !== undefined;

    const accept = (count: number): number => {
      if (writer) writer.offset += BigInt(count);
      else if (this.#inputOffset !== undefined) this.#inputOffset += BigInt(count);
      return count;
    };

    let failingSince: number | undefined;
    for (let attempt = 0; ; ) {
      try {
        await this.dataPlane.unary('write', (clients, options) => clients.process.sendInput(request, options), opts);
        return accept(data.byteLength);
      } catch (error) {
        if (error instanceof KibotosAPIError && error.reason === 'resource_exhausted' && error.retryable) {
          // The process does not read its input at the moment. Like a pipe, wait for it.
          const accepted = Number(error.details?.['accepted_bytes'] ?? 0);
          await sleep(INITIAL_BACKOFF_MS, opts.signal);
          if (accepted > 0) return accept(accepted);
          failingSince = undefined;
          attempt = 0;
          continue;
        }
        failingSince ??= Date.now();
        const delayMs = backoff(attempt);
        attempt += 1;
        if (!repeatable || !isUnavailable(error) || Date.now() + delayMs - failingSince > RESUME_WINDOW_MS) throw error;
        await sleep(delayMs, opts.signal);
      }
    }
  }

  closeStdin(opts: OpenOptions = {}): Promise<void> {
    return this.#inOrder(async () => {
      const startedAt = Date.now();
      for (let attempt = 0; ; attempt += 1) {
        try {
          await this.dataPlane.unary(
            'write',
            (clients, options) => clients.process.closeStdin({ execId: this.id }, options),
            opts,
          );
          return;
        } catch (error) {
          if (isExited(error)) return;
          // An earlier attempt whose answer was lost has closed it.
          if (attempt > 0 && error instanceof KibotosAPIError && error.reason === 'unsupported') return;
          const delayMs = backoff(attempt);
          if (!isUnavailable(error) || Date.now() + delayMs - startedAt > RESUME_WINDOW_MS) throw error;
          await sleep(delayMs, opts.signal);
        }
      }
    });
  }
}
