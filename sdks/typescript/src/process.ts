import type { MessageInitShape } from '@bufbuild/protobuf';
import { abortable, throwIfAborted } from './abort';
import type { DataPlane } from './dataplane';
import { CommandError, KibotosError } from './errors';
import { ProcessSignal, type StartRequestSchema } from './gen/rpc/kibotos/ctrl/v1/process_service_pb';
import type { CallOptions } from './options';
import { ProcessStream, isExited } from './process-stream';

/** Options of every process. */
export interface ProcessOptions {
  /** Working directory. Default: the home directory of the user. A relative path starts there. */
  cwd?: string;

  /** Environment variables, added to those of the workspace. */
  env?: Record<string, string>;

  /** The account to run as: the one of the template by default, or `root`. */
  user?: string;

  /** Ends the process after this many milliseconds. Default: no limit. */
  timeoutMs?: number;
}

export interface ExecOptions extends ProcessOptions {
  /** What the command reads from its standard input. */
  stdin?: string | Uint8Array;

  /** How much of stdout and of stderr to keep, in bytes. The rest is dropped. Default 16 MiB. */
  maxOutputBytes?: number;

  /** Throw a {@link CommandError} unless the command exits with 0. */
  check?: boolean;

  /** Kills the command and rejects. */
  signal?: AbortSignal;
}

export interface TerminalSize {
  rows: number;
  columns: number;
}

export interface SpawnOptions extends ProcessOptions {
  /** Run in a terminal of this size. Its output has one stream, `stdout`. */
  pty?: TerminalSize;

  /** Keep the standard input open for {@link Process.write}. A terminal always has it. */
  stdin?: boolean;

  /** Cancels the start. To end a process that has started, use {@link Process.kill}. */
  signal?: AbortSignal;
}

export interface AttachOptions {
  /**
   * Also deliver the output from these offsets on, as far as it is still kept (about 1 MiB of each
   * stream). `{ stdout: 0, stderr: 0 }` asks for everything. By default only new output comes.
   */
  resumeFrom?: { stdout?: number; stderr?: number };

  /** Cancels attaching. */
  signal?: AbortSignal;
}

/** Why a process ended. Newer servers may return other values. */
export type TerminationReason =
  | 'exited'
  | 'signaled'
  | 'timed_out'
  | 'memory_saturated'
  | 'out_of_memory'
  | (string & {});

export interface ProcessResult {
  /** The exit code, or -1 if the process was ended by a signal. */
  exitCode: number;

  /** The number of the signal that ended the process. */
  signal: number | null;

  terminationReason: TerminationReason;
}

export interface ExecResult extends ProcessResult {
  /** The output as text, with U+FFFD for what is not UTF-8. */
  stdout: string;
  stderr: string;
  stdoutBytes: Uint8Array;
  stderrBytes: Uint8Array;

  /** Whether output is missing because there was more than `maxOutputBytes`. */
  truncated: boolean;
}

export interface OutputChunk {
  /** Where the process wrote it. Everything in a terminal is `stdout`. */
  stream: 'stdout' | 'stderr';

  data: Uint8Array;

  /**
   * Where `data` starts in what the process wrote to this stream. More than the end of the chunk
   * before means that output in between was lost.
   */
  offset: number;
}

const DEFAULT_MAX_OUTPUT_BYTES = 16 * 1024 * 1024;

function startRequest(
  argv: readonly string[],
  options: SpawnOptions,
): MessageInitShape<typeof StartRequestSchema> {
  if (!Array.isArray(argv) || argv.length === 0) {
    throw new KibotosError("Pass the command as an array, such as ['ls', '-l'] or ['sh', '-c', 'ls | wc -l']");
  }
  const { cwd, env, user, timeoutMs, pty, stdin } = options;
  return {
    argv: [...argv],
    workingDirectory: cwd ?? '',
    environment: env ?? {},
    user: user ?? '',
    timeoutMillis: BigInt(Math.ceil(timeoutMs ?? 0)),
    mode: pty
      ? { case: 'pty', value: { rows: pty.rows, columns: pty.columns } }
      : { case: 'pipe', value: { stdin: stdin ?? false } },
  };
}

function toBytes(data: string | Uint8Array): Uint8Array {
  return typeof data === 'string' ? new TextEncoder().encode(data) : data;
}

/** A process that runs in a workspace, whether or not anybody is connected to it. */
export class Process {
  /** Names the process for {@link Workspace.attach}. Never used for another process. */
  readonly id: string;

  readonly pid: number;

  readonly #stream: ProcessStream;

  /** @internal */
  constructor(stream: ProcessStream) {
    this.id = stream.id;
    this.pid = stream.pid;
    this.#stream = stream;
  }

  /**
   * The output as it comes, until the process ends. Each chunk is delivered once, so read it in one
   * place. If nobody reads, the newest 16 MiB are kept.
   */
  get output(): AsyncIterable<OutputChunk> {
    return { [Symbol.asyncIterator]: () => this.#stream.output() };
  }

  /**
   * How far {@link output} was read. With `workspace.attach(process.id, { resumeFrom: process.offsets })`
   * another program goes on from there.
   */
  get offsets(): { stdout: number; stderr: number } {
    return { ...this.#stream.delivered };
  }

  /** Writes to the standard input. Resolves when the process, or the pipe to it, has the data. */
  write(data: string | Uint8Array, opts?: CallOptions): Promise<void> {
    return this.#stream.write(toBytes(data), opts);
  }

  /** Ends the standard input. In a terminal, write `'\x04'` instead. */
  closeStdin(opts?: CallOptions): Promise<void> {
    return this.#stream.closeStdin(opts);
  }

  /** Tells the terminal its new size. */
  async resize(size: TerminalSize, opts?: CallOptions): Promise<void> {
    await this.#stream.dataPlane.unary(
      'write',
      (clients, options) =>
        clients.process.resize({ execId: this.id, rows: size.rows, columns: size.columns }, options),
      opts,
    );
  }

  /** Sends a signal to the process and its children. Does nothing if the process has ended. */
  async signal(signal: 'SIGTERM' | 'SIGKILL', opts?: CallOptions): Promise<void> {
    try {
      await this.#stream.dataPlane.unary(
        'write',
        (clients, options) =>
          clients.process.sendSignal({ execId: this.id, signal: ProcessSignal[signal] }, options),
        opts,
      );
    } catch (error) {
      if (!isExited(error)) throw error;
    }
  }

  /** Ends the process at once. */
  kill(opts?: CallOptions): Promise<void> {
    return this.signal('SIGKILL', opts);
  }

  /** Waits until the process ends. */
  wait(opts: { signal?: AbortSignal } = {}): Promise<ProcessResult> {
    return abortable(this.#stream.result, opts.signal);
  }

  /** Stops following the process, which goes on. `workspace.attach(process.id)` finds it again. */
  detach(): void {
    this.#stream.detach();
  }
}

/** What was read of one stream, up to a limit. */
class Collector {
  readonly #limit: number;
  readonly #chunks: Uint8Array[] = [];
  #size = 0;
  #end = 0;
  truncated = false;

  constructor(limit: number) {
    this.#limit = limit;
  }

  add({ data, offset }: OutputChunk): void {
    const room = this.#limit - this.#size;
    if (data.byteLength > room || offset > this.#end) this.truncated = true;
    this.#end = offset + data.byteLength;
    if (room <= 0) return;
    const kept = data.byteLength > room ? data.subarray(0, room) : data;
    this.#chunks.push(kept);
    this.#size += kept.byteLength;
  }

  bytes(): Uint8Array {
    const bytes = new Uint8Array(this.#size);
    let position = 0;
    for (const chunk of this.#chunks) {
      bytes.set(chunk, position);
      position += chunk.byteLength;
    }
    return bytes;
  }
}

/** @internal */
export async function spawn(
  dataPlane: DataPlane,
  argv: readonly string[],
  options: SpawnOptions = {},
): Promise<Process> {
  const request = startRequest(argv, options);
  return new Process(await ProcessStream.start(dataPlane, request, { signal: options.signal }));
}

/** @internal */
export async function attach(
  dataPlane: DataPlane,
  process: string | number,
  options: AttachOptions = {},
): Promise<Process> {
  const { signal, resumeFrom } = options;
  let id = process;
  if (typeof id === 'number') {
    const pid = id;
    const found = await dataPlane.unary('read', (clients, call) => clients.process.lookup({ pid }, call), { signal });
    id = found.execId;
  }
  return new Process(await ProcessStream.attach(dataPlane, id, resumeFrom, { signal }));
}

/** @internal */
export async function exec(
  dataPlane: DataPlane,
  argv: readonly string[],
  options: ExecOptions = {},
): Promise<ExecResult> {
  const { stdin, check, signal, maxOutputBytes = DEFAULT_MAX_OUTPUT_BYTES } = options;
  const process = await spawn(dataPlane, argv, { ...options, pty: undefined, stdin: stdin !== undefined });

  const onAbort = (): void => {
    process.kill().catch(() => {});
    process.detach();
  };
  signal?.addEventListener('abort', onAbort, { once: true });
  if (signal?.aborted) onAbort();

  let inputError: unknown;
  if (stdin !== undefined) {
    const written = stdin.length > 0 ? process.write(stdin, { signal }) : Promise.resolve();
    written
      .then(() => process.closeStdin({ signal }))
      .catch((error: unknown) => {
        // A command need not read all of its input.
        if (isExited(error)) return;
        inputError = error;
        onAbort();
      });
  }

  const stdout = new Collector(maxOutputBytes);
  const stderr = new Collector(maxOutputBytes);
  try {
    for await (const chunk of process.output) (chunk.stream === 'stdout' ? stdout : stderr).add(chunk);
    const ended = await process.wait();
    const stdoutBytes = stdout.bytes();
    const stderrBytes = stderr.bytes();
    const decoder = new TextDecoder();
    const result: ExecResult = {
      ...ended,
      stdout: decoder.decode(stdoutBytes),
      stderr: decoder.decode(stderrBytes),
      stdoutBytes,
      stderrBytes,
      truncated: stdout.truncated || stderr.truncated,
    };
    if (check && (result.exitCode !== 0 || result.terminationReason !== 'exited')) {
      throw new CommandError(argv[0]!, result);
    }
    return result;
  } catch (error) {
    throwIfAborted(signal);
    throw inputError ?? error;
  } finally {
    signal?.removeEventListener('abort', onAbort);
  }
}
