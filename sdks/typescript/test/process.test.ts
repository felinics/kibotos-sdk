import type { MessageInitShape } from '@bufbuild/protobuf';
import { Code, type ServiceImpl } from '@connectrpc/connect';
import { describe, expect, it, onTestFinished, vi } from 'vitest';
import {
  AttachResponseSchema,
  OutputStream,
  ProcessMode,
  ProcessService,
  ProcessSignal,
  ProcessTerminationReason,
  StartResponseSchema,
  type AttachRequest,
  type SendInputRequest,
  type StartRequest,
} from '../src/gen/rpc/kibotos/ctrl/v1/process_service_pb';
import { APIConnectionError, CommandError, ConflictError, KibotosError, type OutputChunk, type Process } from '../src/index';
import { FakeWorkspace, breakAfter, failure } from './fake-workspace';

const EXEC_ID = '00000000000000aa';
const ATTACH = '/kibotos.ctrl.v1.ProcessService/Attach';
const START = '/kibotos.ctrl.v1.ProcessService/Start';
const { STDOUT, STDERR, PTY } = OutputStream;

const encode = (text: string) => new TextEncoder().encode(text);
const decode = (chunks: OutputChunk[]) => chunks.map(({ data }) => new TextDecoder().decode(data)).join('');

type Item = { channel: OutputStream; data: string };
type Event = MessageInitShape<typeof StartResponseSchema>;

/** A process whose output is known in advance, replayed from any offset like the real one. */
class FakeProcess {
  readonly output: Item[];
  readonly channels: OutputStream[];
  readonly starts: StartRequest[] = [];
  readonly attaches: AttachRequest[] = [];
  readonly inputs: SendInputRequest[] = [];
  readonly signals: ProcessSignal[] = [];
  stdinClosed = 0;
  /** The first byte of each channel that can still be replayed. */
  replayFrom = 0n;
  inputWriters = true;
  inputOffset: bigint | undefined = 0n;
  exit = { exitCode: 0, signal: 0, terminationReason: ProcessTerminationReason.EXITED };
  /** Resolves when the process may end. */
  running: Promise<void> = Promise.resolve();
  heartbeats = 0;

  constructor(output: Item[] = [], channels: OutputStream[] = [STDOUT, STDERR]) {
    this.output = output;
    this.channels = channels;
  }

  async *#events(resumeFrom: Map<OutputStream, bigint>): AsyncGenerator<Event> {
    const start = (channel: OutputStream): bigint => {
      const from = resumeFrom.get(channel)!;
      return from < this.replayFrom ? this.replayFrom : from;
    };
    yield {
      event: {
        case: 'attached' as const,
        value: {
          pid: 42,
          execId: EXEC_ID,
          mode: this.channels.includes(PTY) ? ProcessMode.PTY : ProcessMode.PIPE,
          channels: this.channels.map((channel) => ({ channel, offset: 0n, start: start(channel) })),
          inputWriters: this.inputWriters,
          inputOffset: this.inputOffset,
        },
      },
    };
    for (let count = 0; count < this.heartbeats; count += 1) yield { event: { case: 'heartbeat' as const, value: {} } };
    const offsets = new Map(this.channels.map((channel) => [channel, 0n]));
    for (const { channel, data } of this.output) {
      const bytes = encode(data);
      const offset = offsets.get(channel) ?? 0n;
      const end = offset + BigInt(bytes.byteLength);
      offsets.set(channel, end);
      const from = this.channels.includes(channel) ? start(channel) : 0n;
      if (end <= from) continue;
      const skipped = from > offset ? from - offset : 0n;
      yield {
        event: {
          case: 'output' as const,
          value: { channel, offset: offset + skipped, data: bytes.subarray(Number(skipped)) },
        },
      };
    }
    await this.running;
    yield { event: { case: 'exited' as const, value: { ...this.exit, channels: [] } } };
  }

  get service() {
    return {
      start: (request) => {
        this.starts.push(request);
        return this.#events(new Map(this.channels.map((channel) => [channel, 0n])));
      },
      attach: (request) => {
        this.attaches.push(request);
        for (const { channel } of request.resumeFrom) {
          if (!this.channels.includes(channel)) throw failure(Code.InvalidArgument, 'INVALID_REQUEST');
        }
        const asked = new Map(request.resumeFrom.map(({ channel, offset }) => [channel, offset]));
        const events = this.#events(new Map(this.channels.map((channel) => [channel, asked.get(channel) ?? 0n])));
        // The same events, but of another message type.
        return events as AsyncIterable<MessageInitShape<typeof AttachResponseSchema>>;
      },
      lookup: ({ pid }) => {
        if (pid !== 42) throw failure(Code.NotFound, 'NOT_FOUND');
        return { execId: EXEC_ID };
      },
      sendInput: (request) => {
        this.inputs.push(request);
        return { acceptedBytes: BigInt(request.data.byteLength) };
      },
      closeStdin: () => {
        this.stdinClosed += 1;
        return {};
      },
      sendSignal: ({ signal }) => {
        this.signals.push(signal);
        return {};
      },
      resize: () => ({}),
    } satisfies Partial<ServiceImpl<typeof ProcessService>>;
  }
}

function fake(process: FakeProcess): FakeWorkspace {
  return new FakeWorkspace({ rpc: (router) => router.service(ProcessService, process.service) });
}

async function collect(process: Process): Promise<OutputChunk[]> {
  const chunks: OutputChunk[] = [];
  for await (const chunk of process.output) chunks.push(chunk);
  return chunks;
}

const deferred = () => {
  let resolve!: () => void;
  const promise = new Promise<void>((done) => (resolve = done));
  return { promise, resolve };
};

describe('exec', () => {
  it('returns output, exit code and reason, and sends the options', async () => {
    const process = new FakeProcess([
      { channel: STDOUT, data: 'hel' },
      { channel: STDERR, data: 'warning\n' },
      { channel: STDOUT, data: 'lo ü\n' },
    ]);
    process.exit = { exitCode: 3, signal: 0, terminationReason: ProcessTerminationReason.EXITED };
    const result = await fake(process).workspace.exec(['tool', '-v'], {
      cwd: '/app',
      env: { MODE: 'test' },
      user: 'root',
      timeoutMs: 1500,
    });
    expect(result).toMatchObject({
      exitCode: 3,
      signal: null,
      terminationReason: 'exited',
      stdout: 'hello ü\n',
      stderr: 'warning\n',
      truncated: false,
    });
    expect(result.stdoutBytes).toEqual(encode('hello ü\n'));
    expect(process.starts[0]).toMatchObject({
      argv: ['tool', '-v'],
      workingDirectory: '/app',
      environment: { MODE: 'test' },
      user: 'root',
      timeoutMillis: 1500n,
      mode: { case: 'pipe', value: { stdin: false } },
    });
  });

  it('throws for another exit code only if asked to', async () => {
    const process = new FakeProcess([{ channel: STDERR, data: 'no such file\n' }]);
    process.exit.exitCode = 2;
    const error = await fake(process)
      .workspace.exec(['cat', 'x'], { check: true })
      .catch((e: unknown) => e);
    expect(error).toBeInstanceOf(CommandError);
    expect((error as CommandError).message).toBe('cat exited with 2\nno such file');
    expect((error as CommandError).result.exitCode).toBe(2);

    process.exit = { exitCode: -1, signal: 9, terminationReason: ProcessTerminationReason.TIMED_OUT };
    await expect(fake(process).workspace.exec(['sleep'], { check: true })).rejects.toThrow('sleep was ended: timed out');
    expect(await fake(process).workspace.exec(['sleep'])).toMatchObject({ signal: 9, terminationReason: 'timed_out' });
  });

  it('keeps output up to the limit and says that it dropped the rest', async () => {
    const process = new FakeProcess(Array(10).fill({ channel: STDOUT, data: '0123456789' }));
    const result = await fake(process).workspace.exec(['yes'], { maxOutputBytes: 25 });
    expect(result.stdout).toBe('0123456789012345678901234');
    expect(result.truncated).toBe(true);
  });

  it('feeds the input and closes it', async () => {
    const process = new FakeProcess();
    const running = deferred();
    process.running = running.promise;
    const { service } = process;
    const server = new FakeWorkspace({
      rpc: (router) =>
        router.service(ProcessService, {
          ...service,
          closeStdin: () => {
            process.stdinClosed += 1;
            running.resolve();
            return {};
          },
        }),
    });
    await server.workspace.exec(['cat'], { stdin: 'x'.repeat(100_000) });
    expect(process.starts[0]?.mode).toMatchObject({ case: 'pipe', value: { stdin: true } });
    expect(process.inputs.map(({ data }) => data.byteLength)).toEqual([65536, 34464]);
    expect(process.stdinClosed).toBe(1);
  });

  it('does not mind a command that ends without reading its input', async () => {
    const process = new FakeProcess([{ channel: STDOUT, data: 'done' }]);
    const server = new FakeWorkspace({
      rpc: (router) =>
        router.service(ProcessService, {
          ...process.service,
          sendInput: () => {
            throw failure(Code.FailedPrecondition, 'CONFLICT', { stage: 'USING_PROCESS' });
          },
        }),
    });
    expect((await server.workspace.exec(['true'], { stdin: 'ignored' })).stdout).toBe('done');
  });

  it('kills the command when the caller aborts', async () => {
    const process = new FakeProcess();
    process.running = new Promise(() => {});
    const controller = new AbortController();
    const server = fake(process);
    const result = server.workspace.exec(['sleep', '100'], { signal: controller.signal });
    setTimeout(() => controller.abort(new Error('enough')), 20);
    await expect(result).rejects.toThrow('enough');
    await expect.poll(() => process.signals).toEqual([ProcessSignal.SIGKILL]);
  });

  it('says how to pass a command that is a string', async () => {
    await expect(() => new FakeWorkspace().workspace.exec('ls' as never)).rejects.toThrow('as an array');
  });
});

describe('output', () => {
  const numbers = Array.from({ length: 20 }, (_, index) => ({
    channel: index % 3 === 0 ? STDERR : STDOUT,
    data: `${index};`,
  }));
  const text = (channel: OutputStream) => numbers.filter((n) => n.channel === channel).map((n) => n.data).join('');

  it('goes on after a broken connection without losing or repeating anything', async () => {
    const process = new FakeProcess(numbers);
    const server = fake(process);
    let connections = 0;
    server.after = (response, { url }) => {
      if (url.pathname !== START && url.pathname !== ATTACH) return response;
      connections += 1;
      return connections < 4 ? breakAfter(response, 6) : response;
    };
    const running = await server.workspace.spawn(['count']);
    const chunks = await collect(running);
    expect(decode(chunks.filter(({ stream }) => stream === 'stdout'))).toBe(text(STDOUT));
    expect(decode(chunks.filter(({ stream }) => stream === 'stderr'))).toBe(text(STDERR));
    expect(await running.wait()).toEqual({ exitCode: 0, signal: null, terminationReason: 'exited' });
    expect(process.starts).toHaveLength(1);
    expect(process.attaches).toHaveLength(3);
    expect(process.attaches.every(({ execId }) => execId === EXEC_ID)).toBe(true);
    expect(running.offsets).toEqual({ stdout: text(STDOUT).length, stderr: text(STDERR).length });
  });

  it('shows by the offset that output was lost', async () => {
    const process = new FakeProcess([
      { channel: STDOUT, data: 'first' },
      { channel: STDOUT, data: 'lost.' },
      { channel: STDOUT, data: 'last' },
    ]);
    const server = fake(process);
    server.before = ({ url }) => {
      if (url.pathname === ATTACH) process.replayFrom = 10n;
    };
    server.after = (response, { url }) => (url.pathname === START ? breakAfter(response, 2) : response);
    const chunks = await collect(await server.workspace.spawn(['x']));
    expect(chunks.map(({ data, offset }) => [new TextDecoder().decode(data), offset])).toEqual([
      ['first', 0],
      ['last', 10],
    ]);
  });

  it('resumes with a new session when the old one has expired', async () => {
    const process = new FakeProcess(numbers);
    const server = fake(process);
    server.after = (response, { url }) => {
      if (url.pathname !== START) return response;
      server.validFrom = 2;
      return breakAfter(response, 3);
    };
    const chunks = await collect(await server.workspace.spawn(['count']));
    expect(chunks).toHaveLength(numbers.length);
    expect(server.credentials(ATTACH)).toEqual(['Bearer secret-1', 'Bearer secret-2']);
  });

  it.each([
    ['goes on when the connection is back within two minutes', 110_000],
    ['gives up after two minutes without a connection', 130_000],
  ])('%s', async (_, downMs) => {
    vi.useFakeTimers();
    onTestFinished(() => void vi.useRealTimers());
    const process = new FakeProcess(numbers);
    const server = fake(process);
    server.after = (response, { url }) => (url.pathname === START ? breakAfter(response, 3) : response);
    const startedAt = Date.now();
    server.before = ({ url }) => {
      if (url.pathname === ATTACH && Date.now() - startedAt < downMs) throw new TypeError('fetch failed');
    };
    const running = await server.workspace.spawn(['count']);
    const result = collect(running).catch((error: unknown) => error);
    await vi.advanceTimersByTimeAsync(140_000);
    if (downMs < 120_000) {
      expect(await result).toHaveLength(numbers.length);
      expect(await running.wait()).toMatchObject({ exitCode: 0 });
    } else {
      expect(await result).toBeInstanceOf(APIConnectionError);
      expect(process.attaches).toHaveLength(0);
    }
  });

  it('ends with a clear error when the workspace was restarted', async () => {
    const process = new FakeProcess(numbers);
    process.running = new Promise(() => {});
    const server = fake(process);
    server.after = (response, { url }) => {
      if (url.pathname !== START) return response;
      server.validFrom = 2;
      server.generation = 8;
      return breakAfter(response, 3);
    };
    const running = await server.workspace.spawn(['count']);
    const error = await collect(running).catch((e: unknown) => e);
    expect(error).toBeInstanceOf(ConflictError);
    expect(error).toMatchObject({ code: 'workspace_restarted' });
    await expect(running.wait()).rejects.toBe(error);
    expect(process.attaches).toHaveLength(0);
  });

  it('does not fight with somebody else who attaches to the process', async () => {
    const process = new FakeProcess();
    const server = fake(process);
    process.running = Promise.reject(failure(Code.Aborted, 'CONFLICT', { stage: 'STREAMING_PROCESS' }));
    process.running.catch(() => {});
    const running = await server.workspace.spawn(['x']);
    await expect(running.wait()).rejects.toBeInstanceOf(ConflictError);
    expect(process.attaches).toHaveLength(0);
  });

  it('attaches again when it was cut off for reading slowly', async () => {
    const process = new FakeProcess(numbers);
    let cut = true;
    const server = new FakeWorkspace({
      rpc: (router) =>
        router.service(ProcessService, {
          ...process.service,
          async *start(request) {
            let count = 0;
            for await (const event of process.service.start(request)) {
              if (cut && count++ === 5) {
                cut = false;
                throw failure(Code.ResourceExhausted, 'RESOURCE_EXHAUSTED', { stage: 'STREAMING_PROCESS', retryable: true });
              }
              yield event;
            }
          },
        }),
    });
    expect(await collect(await server.workspace.spawn(['x']))).toHaveLength(numbers.length);
    expect(process.attaches).toHaveLength(1);
  });

  it('never starts a process twice', async () => {
    const process = new FakeProcess();
    const server = fake(process);
    server.after = (response) => breakAfter(response, 0);
    await expect(server.workspace.spawn(['x'])).rejects.toBeInstanceOf(APIConnectionError);
    expect(process.starts).toHaveLength(1);
  });

  it('ignores heartbeats and channels it does not know', async () => {
    const process = new FakeProcess([{ channel: 9 as OutputStream, data: '?' }, { channel: STDOUT, data: 'a' }]);
    process.heartbeats = 3;
    process.exit.terminationReason = 77 as ProcessTerminationReason;
    const result = await fake(process).workspace.exec(['x']);
    expect(result).toMatchObject({ stdout: 'a', terminationReason: 'unknown_77' });
  });

  it('keeps the newest output for whoever reads after the end', async () => {
    const process = new FakeProcess(
      Array.from({ length: 600 }, (_, index) => ({ channel: STDOUT, data: String(index % 10).repeat(32_768) })),
    );
    const running = await fake(process).workspace.spawn(['x']);
    await running.wait();
    const chunks = await collect(running);
    const size = chunks.reduce((sum, { data }) => sum + data.byteLength, 0);
    expect(size).toBeLessThanOrEqual(16 * 1024 * 1024);
    expect(size).toBeGreaterThan(15 * 1024 * 1024);
    expect(chunks.at(-1)!.offset + chunks.at(-1)!.data.byteLength).toBe(600 * 32_768);
  });

  it('delivers everything to a slow reader', async () => {
    const process = new FakeProcess(Array(700).fill({ channel: STDOUT, data: 'x'.repeat(32_768) }));
    const running = await fake(process).workspace.spawn(['x']);
    let size = 0;
    let count = 0;
    for await (const { data, offset } of running.output) {
      expect(offset).toBe(size);
      size += data.byteLength;
      if (count++ === 0) await new Promise((resolve) => setTimeout(resolve, 100));
    }
    expect(size).toBe(700 * 32_768);
  });
});

describe('a terminal', () => {
  it('has one stream', async () => {
    const process = new FakeProcess([{ channel: PTY, data: '$ ' }], [PTY]);
    const running = await fake(process).workspace.spawn(['bash'], { pty: { rows: 24, columns: 80 } });
    expect(process.starts[0]?.mode).toMatchObject({ case: 'pty', value: { rows: 24, columns: 80 } });
    expect((await collect(running)).map(({ stream }) => stream)).toEqual(['stdout']);
  });

  it('is attached to again from an offset', async () => {
    const process = new FakeProcess([{ channel: PTY, data: 'hello' }], [PTY]);
    const running = await fake(process).workspace.attach(EXEC_ID, { resumeFrom: { stdout: 2, stderr: 0 } });
    expect(decode(await collect(running))).toBe('llo');
    expect(process.attaches.map(({ resumeFrom }) => resumeFrom.map(({ channel, offset }) => [channel, offset]))).toEqual([
      [],
      [[PTY, 2n]],
    ]);
  });
});

describe('attach', () => {
  it('finds a process by its PID', async () => {
    const process = new FakeProcess();
    const server = fake(process);
    const running = await server.workspace.attach(42);
    expect(running).toMatchObject({ id: EXEC_ID, pid: 42 });
    await expect(server.workspace.attach(43)).rejects.toMatchObject({ reason: 'not_found' });
  });
});

describe('input', () => {
  /** Accepts input like the real process: it skips what it already has from a writer. */
  function reader(process: FakeProcess, received: number[]) {
    const accepted = new Map<string, bigint>();
    return {
      ...process.service,
      sendInput: (request: SendInputRequest) => {
        process.inputs.push(request);
        const { id, offset } = request.writer!;
        const have = accepted.get(id) ?? 0n;
        const fresh = request.data.subarray(Number(have - offset));
        received.push(...fresh);
        accepted.set(id, have + BigInt(fresh.byteLength));
        return { acceptedBytes: BigInt(request.data.byteLength), writerOffset: accepted.get(id)! };
      },
    };
  }

  it('is written once although its answer was lost', async () => {
    const process = new FakeProcess();
    process.running = new Promise(() => {});
    const received: number[] = [];
    const server = new FakeWorkspace({ rpc: (router) => router.service(ProcessService, reader(process, received)) });
    let lost = 0;
    server.after = (response, { url }) => {
      if (url.pathname.endsWith('/SendInput') && lost++ % 2 === 0) throw new TypeError('fetch failed');
      return response;
    };
    const running = await server.workspace.spawn(['cat'], { stdin: true });
    // Not awaited one by one: the order is kept all the same.
    await Promise.all([running.write('one '), running.write('two '), running.write(encode('three'))]);
    expect(new TextDecoder().decode(new Uint8Array(received))).toBe('one two three');
    expect(process.inputs).toHaveLength(6);
    expect(new Set(process.inputs.map(({ writer }) => writer?.id)).size).toBe(1);
    expect(process.inputs[0]?.writer?.id).toMatch(/^[0-9a-f]{16}$/);
    running.detach();
  });

  it('is counted for everybody together where the process has no writers', async () => {
    const process = new FakeProcess();
    process.running = new Promise(() => {});
    process.inputWriters = false;
    process.inputOffset = 5n;
    const running = await fake(process).workspace.spawn(['cat'], { stdin: true });
    await running.write('abc');
    await running.write('d');
    expect(process.inputs.map(({ inputOffset, writer }) => [inputOffset, writer])).toEqual([
      [5n, undefined],
      [8n, undefined],
    ]);
    running.detach();
  });

  it('is not sent again where the process cannot tell', async () => {
    const process = new FakeProcess();
    process.running = new Promise(() => {});
    process.inputWriters = false;
    process.inputOffset = undefined;
    const server = fake(process);
    server.after = (response, { url }) => {
      if (url.pathname.endsWith('/SendInput')) throw new TypeError('fetch failed');
      return response;
    };
    const running = await server.workspace.spawn(['cat'], { stdin: true });
    await expect(running.write('abc')).rejects.toBeInstanceOf(APIConnectionError);
    expect(process.inputs).toHaveLength(1);
    running.detach();
  });

  it('waits for a process that does not read at the moment', async () => {
    const process = new FakeProcess();
    process.running = new Promise(() => {});
    const received: number[] = [];
    let blocked = 2;
    const server = new FakeWorkspace({
      rpc: (router) =>
        router.service(ProcessService, {
          ...process.service,
          sendInput: ({ data }) => {
            const taken = blocked-- > 0 ? 2 : data.byteLength;
            received.push(...data.subarray(0, taken));
            if (taken === data.byteLength) return { acceptedBytes: BigInt(taken) };
            throw failure(Code.ResourceExhausted, 'RESOURCE_EXHAUSTED', {
              stage: 'USING_PROCESS',
              retryable: true,
              acceptedBytes: BigInt(taken),
            });
          },
        }),
    });
    const running = await server.workspace.spawn(['cat'], { stdin: true });
    await running.write('abcdefgh');
    expect(new TextDecoder().decode(new Uint8Array(received))).toBe('abcdefgh');
    running.detach();
  });
});

describe('control', () => {
  const exited = () => {
    throw failure(Code.FailedPrecondition, 'CONFLICT', { stage: 'USING_PROCESS' });
  };

  it('does nothing to a process that has ended', async () => {
    const process = new FakeProcess();
    const server = new FakeWorkspace({
      rpc: (router) =>
        router.service(ProcessService, { ...process.service, sendSignal: exited, closeStdin: exited, sendInput: exited }),
    });
    const running = await server.workspace.spawn(['true']);
    await running.wait();
    await running.kill();
    await running.closeStdin();
    await expect(running.write('x')).rejects.toBeInstanceOf(ConflictError);
  });

  it('lets go of a process without ending it', async () => {
    const process = new FakeProcess([{ channel: STDOUT, data: 'a' }]);
    process.running = new Promise(() => {});
    const running = await fake(process).workspace.spawn(['sleep']);
    const chunks: string[] = [];
    for await (const { data } of running.output) {
      chunks.push(new TextDecoder().decode(data));
      running.detach();
    }
    expect(chunks).toEqual(['a']);
    await expect(running.wait()).rejects.toBeInstanceOf(KibotosError);
    expect(process.signals).toEqual([]);
  });
});
