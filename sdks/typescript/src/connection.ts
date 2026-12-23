import type { Socket } from 'node:net';
import { createScope, throwIfAborted } from './abort';
import { APIConnectionError, KibotosError, createWorkspaceError } from './errors';
import { Limits, Opcode, PATH, type ServiceTargetQuery } from './gen/service';
import { USER_AGENT, connectionError } from './http';
import { loadNet } from './node';
import { toError } from './transfer';

/** A connection to a port or socket in a workspace. */
export interface Connection {
  /** What the service sends. Fails if the connection breaks before the service is done. */
  readonly readable: ReadableStream<Uint8Array>;
  /** What the service receives. Closing it tells the service that no more comes; it can still answer. */
  readonly writable: WritableStream<Uint8Array>;
  /** Ends both directions at once. */
  close(): void;
}

/*
 * A small WebSocket client over a plain socket. The one that runtimes have built in cannot stop the
 * other side from sending more than is read, and hides why a connection was refused; and the HTTP
 * client of Node.js cannot hand over a connection in Bun.
 */

const Frame = { Continuation: 0, Text: 1, Binary: 2, Close: 8, Ping: 9, Pong: 10 } as const;
/** An opcode byte and the data, for messages the other side splits. */
const MAX_MESSAGE_BYTES = 1 + Limits.maxDataPayloadBytes;
/** Received data that waits to be read before the socket is paused. */
const RECEIVE_BUFFER_BYTES = 1024 * 1024;

const WEBSOCKET_GUID = '258EAFA5-E914-47DA-95CA-C5AB0DC85B11';

function toBase64(bytes: Uint8Array): string {
  return btoa(String.fromCharCode(...bytes));
}

async function acceptValue(key: string): Promise<string> {
  const digest = await crypto.subtle.digest('SHA-1', new TextEncoder().encode(key + WEBSOCKET_GUID));
  return toBase64(new Uint8Array(digest));
}

/** One whole frame from a client, whose payload is masked. */
export function encodeFrame(opcode: number, prefix: number | undefined, data: Uint8Array): Uint8Array {
  const prefixBytes = prefix === undefined ? 0 : 1;
  const length = prefixBytes + data.byteLength;
  const lengthBytes = length < 126 ? 0 : length < 65536 ? 2 : 8;
  const start = 2 + lengthBytes + 4;
  const frame = new Uint8Array(start + length);
  const view = new DataView(frame.buffer);
  frame[0] = 0x80 | opcode;
  if (lengthBytes === 0) {
    frame[1] = 0x80 | length;
  } else if (lengthBytes === 2) {
    frame[1] = 0x80 | 126;
    view.setUint16(2, length);
  } else {
    frame[1] = 0x80 | 127;
    view.setBigUint64(2, BigInt(length));
  }
  const mask = crypto.getRandomValues(frame.subarray(start - 4, start));
  if (prefix !== undefined) frame[start] = prefix;
  frame.set(data, start + prefixBytes);
  for (let index = 0; index < length; index += 1) frame[start + index]! ^= mask[index & 3]!;
  return frame;
}

export interface ReceivedFrame {
  final: boolean;
  opcode: number;
  payload: Uint8Array;
}

/** Cuts what arrives into frames. */
export class FrameParser {
  #buffer: Uint8Array = new Uint8Array();

  *push(chunk: Uint8Array): Generator<ReceivedFrame, void, undefined> {
    if (this.#buffer.byteLength === 0) {
      this.#buffer = chunk;
    } else {
      const joined = new Uint8Array(this.#buffer.byteLength + chunk.byteLength);
      joined.set(this.#buffer);
      joined.set(chunk, this.#buffer.byteLength);
      this.#buffer = joined;
    }
    while (true) {
      const buffer = this.#buffer;
      if (buffer.byteLength < 2) return;
      const [first, second] = [buffer[0]!, buffer[1]!];
      if ((first & 0x70) !== 0 || (second & 0x80) !== 0) {
        throw new KibotosError('The workspace sent an invalid WebSocket frame');
      }
      const view = new DataView(buffer.buffer, buffer.byteOffset, buffer.byteLength);
      let length = second & 0x7f;
      let start = 2;
      if (length === 126) {
        if (buffer.byteLength < 4) return;
        length = view.getUint16(2);
        start = 4;
      } else if (length === 127) {
        if (buffer.byteLength < 10) return;
        length = Number(view.getBigUint64(2));
        start = 10;
      }
      if (length > MAX_MESSAGE_BYTES) throw new KibotosError('The workspace sent a WebSocket frame that is too large');
      if (buffer.byteLength < start + length) return;
      this.#buffer = buffer.subarray(start + length);
      yield { final: (first & 0x80) !== 0, opcode: first & 0x0f, payload: buffer.subarray(start, start + length) };
    }
  }
}

/** The error for a close frame other than 1000: `code: message`, as the data plane writes it. */
export function closeError(code: number, reason: string): Error {
  const [, connectCode, message] = /^([a-z_]+)(?:: (.*))?$/s.exec(reason) ?? [];
  return createWorkspaceError({
    code: connectCode ?? (code === 1009 ? 'resource_exhausted' : 'unavailable'),
    message: message || reason || `The connection was closed with code ${code}`,
    retryable: false,
    details: { close_code: code },
  });
}

export interface ConnectOptions {
  signal?: AbortSignal;
  timeoutMs: number;
}

/** Opens a connection. When this resolves, the service in the workspace has accepted it. */
export async function openConnection(
  access: { origin: string; credential: string },
  target: ServiceTargetQuery,
  opts: ConnectOptions,
): Promise<Connection> {
  const { net, tls } = await loadNet();
  const { signal, timeoutMs } = opts;
  throwIfAborted(signal);
  // It is written into the head of the request as it is.
  if (!/^[\x21-\x7e]+$/.test(access.credential)) throw new KibotosError('The API returned an invalid credential');
  const url = new URL(PATH, access.origin);
  for (const [name, value] of Object.entries(target)) url.searchParams.set(name, String(value));
  const key = toBase64(crypto.getRandomValues(new Uint8Array(16)));
  const accept = await acceptValue(key);

  const secure = url.protocol === 'https:';
  // An IPv6 address has brackets in a URL only.
  const host = url.hostname.replace(/^\[(.*)\]$/, '$1');
  const port = Number(url.port) || (secure ? 443 : 80);
  const scope = createScope(signal, timeoutMs);
  let socket: Socket | undefined;
  try {
    // A name is needed to find the right certificate, but an address must not be sent as one.
    socket = secure
      ? tls.connect({ host, port, ALPNProtocols: ['http/1.1'], ...(net.isIP(host) ? {} : { servername: host }) })
      : net.connect({ host, port });
    const answer = readAnswer(socket, scope.signal);
    socket.write(
      [
        `GET ${url.pathname}${url.search} HTTP/1.1`,
        `Host: ${url.host}`,
        `Authorization: Bearer ${access.credential}`,
        'Connection: Upgrade',
        'Upgrade: websocket',
        `Sec-WebSocket-Key: ${key}`,
        'Sec-WebSocket-Version: 13',
        `User-Agent: ${USER_AGENT}`,
        '\r\n',
      ].join('\r\n'),
    );
    const { status, headers, rest } = await answer;
    if (status !== 101) throw await toError({ status, headers, text: async () => new TextDecoder().decode(rest) });
    if (headers.get('Sec-WebSocket-Accept') !== accept) {
      throw new KibotosError('The workspace did not answer the WebSocket handshake');
    }
    return new WebSocketConnection(socket, rest);
  } catch (cause) {
    socket?.destroy();
    throwIfAborted(signal);
    if (cause instanceof KibotosError) throw cause;
    throw connectionError(cause, scope.expired ? timeoutMs : undefined);
  } finally {
    scope.release();
  }
}

interface Answer {
  status: number;
  headers: Headers;
  /** The body of a refusal, or what came after the head of an upgrade. */
  rest: Uint8Array;
}

const MAX_ANSWER_BYTES = 64 * 1024;

/** Reads the answer to the handshake. After an upgrade the socket is paused, so that nothing is lost. */
function readAnswer(socket: Socket, signal: AbortSignal): Promise<Answer> {
  return new Promise((resolve, reject) => {
    let received: Uint8Array = new Uint8Array();
    const done = (error?: unknown, answer?: Answer): void => {
      socket.off('data', onData).off('end', onEnd).off('close', onEnd).off('error', done);
      signal.removeEventListener('abort', onAbort);
      if (answer) resolve(answer);
      else reject(error);
    };
    const onAbort = (): void => done(signal.reason);
    const onEnd = (): void => {
      const answer = parseAnswer(received, true);
      done(new Error('the connection ended during the handshake'), answer);
    };
    const onData = (chunk: Uint8Array): void => {
      const joined = new Uint8Array(received.byteLength + chunk.byteLength);
      joined.set(received);
      joined.set(chunk, received.byteLength);
      received = joined;
      try {
        const answer = parseAnswer(received, false);
        if (!answer && received.byteLength > MAX_ANSWER_BYTES) throw new Error('the answer to the handshake is too long');
        if (!answer) return;
        socket.pause();
        done(undefined, answer);
      } catch (error) {
        done(error);
      }
    };
    if (signal.aborted) return onAbort();
    signal.addEventListener('abort', onAbort, { once: true });
    socket.on('data', onData).on('end', onEnd).on('close', onEnd).on('error', done);
    // An error after this one has nobody else to report it to.
    socket.on('error', () => {});
  });
}

/** An HTTP answer, or undefined while a part of it is missing. */
export function parseAnswer(received: Uint8Array, ended: boolean): Answer | undefined {
  // One character for each byte, so that positions are the same.
  const text = Array.from(received, (byte) => String.fromCharCode(byte)).join('');
  const headEnd = text.indexOf('\r\n\r\n');
  if (headEnd < 0) return undefined;
  const [statusLine = '', ...lines] = text.slice(0, headEnd).split('\r\n');
  const status = Number(/^HTTP\/1\.[01] (\d{3})(?: |$)/.exec(statusLine)?.[1]);
  if (!status) throw new Error('the workspace did not answer with HTTP');
  const headers = new Headers();
  for (const line of lines) {
    const colon = line.indexOf(':');
    if (colon > 0) headers.append(line.slice(0, colon), line.slice(colon + 1).trim());
  }
  const rest = received.subarray(headEnd + 4);
  if (status === 101) return { status, headers, rest };

  if (headers.get('Transfer-Encoding')?.toLowerCase().endsWith('chunked')) {
    const body = joinChunks(text.slice(headEnd + 4));
    if (body === undefined && !ended) return undefined;
    return { status, headers, rest: Uint8Array.from(body ?? '', (character) => character.charCodeAt(0)) };
  }
  const length = headers.get('Content-Length');
  // Without a length, the body goes on until the connection ends.
  if (!ended && (length === null || rest.byteLength < Number(length))) return undefined;
  return { status, headers, rest };
}

/** The content of a chunked body, or undefined while a part of it is missing. */
function joinChunks(body: string): string | undefined {
  let content = '';
  let position = 0;
  while (true) {
    const lineEnd = body.indexOf('\r\n', position);
    if (lineEnd < 0) return undefined;
    const size = Number.parseInt(body.slice(position, lineEnd), 16);
    if (Number.isNaN(size)) throw new Error('the workspace did not answer with HTTP');
    if (size === 0) return content;
    if (body.length < lineEnd + 2 + size + 2) return undefined;
    content += body.slice(lineEnd + 2, lineEnd + 2 + size);
    position = lineEnd + 2 + size + 2;
  }
}

class WebSocketConnection implements Connection {
  readonly readable: ReadableStream<Uint8Array>;
  readonly writable: WritableStream<Uint8Array>;

  readonly #socket: Socket;
  readonly #parser = new FrameParser();
  /** The start of a message that comes in several frames. */
  #message: Uint8Array | undefined;
  #reader!: ReadableStreamDefaultController<Uint8Array>;
  #writer!: WritableStreamDefaultController;
  #readDone = false;
  #writeDone = false;
  #closed = false;

  constructor(socket: Socket, head: Uint8Array | undefined) {
    this.#socket = socket;
    this.readable = new ReadableStream<Uint8Array>(
      {
        start: (controller) => {
          this.#reader = controller;
        },
        pull: () => {
          socket.resume();
        },
        cancel: () => this.close(),
      },
      { highWaterMark: RECEIVE_BUFFER_BYTES, size: (chunk) => chunk.byteLength },
    );
    this.writable = new WritableStream<Uint8Array>({
      start: (controller) => {
        this.#writer = controller;
      },
      write: async (chunk) => {
        for (let start = 0; start < chunk.byteLength; start += Limits.maxDataPayloadBytes) {
          await this.#send(Frame.Binary, Opcode.Data, chunk.subarray(start, start + Limits.maxDataPayloadBytes));
        }
      },
      close: async () => {
        this.#writeDone = true;
        await this.#send(Frame.Binary, Opcode.HalfClose);
      },
      abort: () => this.close(),
    });

    socket.setTimeout(0);
    socket.setNoDelay(true);
    socket.on('data', (chunk: Uint8Array) => this.#receive(chunk));
    socket.on('error', (cause) => this.#fail(connectionError(cause)));
    socket.on('close', () => this.#fail(new APIConnectionError('The connection to the workspace broke')));
    if (head && head.byteLength > 0) this.#receive(head);
  }

  close(): void {
    if (this.#closed) return;
    this.#send(Frame.Close, undefined, new Uint8Array([1000 >> 8, 1000 & 0xff])).catch(() => {});
    this.#finish(new KibotosError('The connection was closed'), true);
  }

  #send(frame: number, opcode: number | undefined, data: Uint8Array = new Uint8Array()): Promise<void> {
    if (this.#closed) return Promise.reject(new KibotosError('The connection is closed'));
    return new Promise((resolve, reject) => {
      this.#socket.write(encodeFrame(frame, opcode, data), (error) => {
        if (error) reject(connectionError(error));
        else resolve();
      });
    });
  }

  #receive(chunk: Uint8Array): void {
    if (this.#closed) return;
    try {
      for (const frame of this.#parser.push(chunk)) {
        this.#handle(frame);
        if (this.#closed) return;
      }
    } catch (error) {
      this.#fail(error);
      return;
    }
    if (!this.#readDone && (this.#reader.desiredSize ?? 0) <= 0) this.#socket.pause();
  }

  #handle({ final, opcode, payload }: ReceivedFrame): void {
    switch (opcode) {
      case Frame.Ping:
        this.#send(Frame.Pong, undefined, payload).catch(() => {});
        return;
      case Frame.Pong:
        return;
      case Frame.Close: {
        const code = payload.byteLength >= 2 ? (payload[0]! << 8) | payload[1]! : 1005;
        this.#send(Frame.Close, undefined, payload.subarray(0, 2)).catch(() => {});
        if (code === 1000) this.#finish(undefined);
        else this.#fail(closeError(code, new TextDecoder().decode(payload.subarray(2))));
        return;
      }
      case Frame.Binary:
      case Frame.Continuation: {
        if ((opcode === Frame.Continuation) !== (this.#message !== undefined)) break;
        let message = payload;
        if (this.#message) {
          message = new Uint8Array(this.#message.byteLength + payload.byteLength);
          message.set(this.#message);
          message.set(payload, this.#message.byteLength);
          if (message.byteLength > MAX_MESSAGE_BYTES) break;
        }
        this.#message = final ? undefined : message;
        if (final) this.#deliver(message);
        return;
      }
    }
    throw new KibotosError('The workspace broke the WebSocket protocol');
  }

  #deliver(message: Uint8Array): void {
    if (message[0] === Opcode.Data && message.byteLength > 1 && !this.#readDone) {
      this.#reader.enqueue(message.subarray(1));
    } else if (message[0] === Opcode.EOF && message.byteLength === 1) {
      this.#endReading();
    } else {
      throw new KibotosError('The workspace sent a message this SDK does not know');
    }
  }

  #endReading(): void {
    if (this.#readDone) return;
    this.#readDone = true;
    this.#reader.close();
    // The close frame is still to come, even if nobody reads any more.
    this.#socket.resume();
  }

  #fail(error: unknown): void {
    if (!this.#closed) this.#finish(error);
  }

  /** Ends both directions: well, with an error, or because the user wants it. */
  #finish(error: unknown, now = false): void {
    this.#closed = true;
    if (error === undefined) {
      if (!this.#readDone) this.#reader.close();
      if (!this.#writeDone) this.#writer.error(new KibotosError('The service closed the connection'));
    } else {
      if (!this.#readDone) this.#reader.error(error);
      this.#writer.error(error);
    }
    this.#readDone = true;
    this.#socket.end();
    // Do not wait for the other side to end as well.
    if (now || error !== undefined) this.#socket.destroySoon();
    else this.#socket.unref();
  }
}
