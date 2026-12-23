import { createHash, randomBytes } from 'node:crypto';
import { createServer, type IncomingMessage, type Server } from 'node:http';
import { connect, type AddressInfo, type Socket } from 'node:net';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { FrameParser, closeError, encodeFrame } from '../src/connection';
import { APIConnectionError, KibotosError, NotFoundError, RateLimitError, type Connection } from '../src/index';
import { FakeWorkspace, errorBody } from './fake-workspace';

const DATA = 0;
const HALF_CLOSE = 1;
const EOF = 2;

/** A frame as a server sends it: not masked. */
function frame(opcode: number, payload: Uint8Array, final = true): Buffer {
  const { length } = payload;
  const header = length < 126 ? Buffer.from([0, length]) : Buffer.from([0, 126, length >> 8, length & 0xff]);
  header[0] = (final ? 0x80 : 0) | opcode;
  return Buffer.concat([header, payload]);
}

/** The side of the workspace of one connection. */
class Peer {
  readonly query: URLSearchParams;
  /** The frames of the client, without the pings and pongs. */
  readonly received: { opcode: number; payload: Buffer }[] = [];
  readonly pongs: Buffer[] = [];
  onMessage: (opcode: number, data: Buffer) => void = () => {};
  closed = false;
  #buffer = Buffer.alloc(0);

  constructor(
    readonly socket: Socket,
    readonly request: IncomingMessage,
  ) {
    this.query = new URL(request.url!, 'http://localhost').searchParams;
    socket.on('data', (chunk) => this.#receive(chunk));
    socket.on('end', () => {
      this.closed = true;
      socket.end();
    });
    socket.on('close', () => (this.closed = true));
    socket.on('error', () => {});
  }

  data(text: string | Uint8Array): void {
    this.socket.write(frame(2, Buffer.concat([Buffer.from([DATA]), Buffer.from(text as Uint8Array)])));
  }

  eof(): void {
    this.socket.write(frame(2, Buffer.from([EOF])));
  }

  close(code = 1000, reason = ''): void {
    this.socket.write(frame(8, Buffer.concat([Buffer.from([code >> 8, code & 0xff]), Buffer.from(reason)])));
  }

  #receive(chunk: Buffer): void {
    this.#buffer = Buffer.concat([this.#buffer, chunk]);
    while (this.#buffer.length >= 6) {
      expect(this.#buffer[1]! & 0x80, 'frames of a client are masked').toBe(0x80);
      let length = this.#buffer[1]! & 0x7f;
      let start = 2;
      if (length === 126) {
        length = this.#buffer.readUInt16BE(2);
        start = 4;
      }
      if (this.#buffer.length < start + 4 + length) return;
      const mask = this.#buffer.subarray(start, start + 4);
      const payload = Buffer.from(this.#buffer.subarray(start + 4, start + 4 + length));
      payload.forEach((byte, index) => (payload[index] = byte ^ mask[index % 4]!));
      const opcode = this.#buffer[0]! & 0x0f;
      this.#buffer = this.#buffer.subarray(start + 4 + length);
      if (opcode === 10) {
        this.pongs.push(payload);
        continue;
      }
      this.received.push({ opcode, payload });
      if (opcode === 2) this.onMessage(payload[0]!, payload.subarray(1));
    }
  }
}

let server: Server;
let workspace: FakeWorkspace;
let accept: (peer: Peer) => void;
let refuse: ((request: IncomingMessage) => Response) | undefined;
const peers: Peer[] = [];

/** Answers like `cat`: everything comes back, and the end as well. */
const echo = (peer: Peer): void => {
  peer.onMessage = (opcode, data) => {
    if (opcode === DATA) peer.data(data);
    if (opcode === HALF_CLOSE) {
      peer.eof();
      peer.close();
    }
  };
};

beforeEach(async () => {
  accept = echo;
  refuse = undefined;
  server = createServer();
  server.on('upgrade', async (request: IncomingMessage, socket: Socket) => {
    if (refuse) {
      const response = refuse(request);
      const body = await response.text();
      const headers = [...response.headers].map(([name, value]) => `${name}: ${value}\r\n`).join('');
      socket.end(`HTTP/1.1 ${response.status} No\r\n${headers}Content-Length: ${Buffer.byteLength(body)}\r\n\r\n${body}`);
      return;
    }
    const key = request.headers['sec-websocket-key']!;
    const value = createHash('sha1').update(`${key}258EAFA5-E914-47DA-95CA-C5AB0DC85B11`).digest('base64');
    socket.write(`HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: ${value}\r\n\r\n`);
    const peer = new Peer(socket, request);
    peers.push(peer);
    accept(peer);
  });
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  workspace = new FakeWorkspace();
  workspace.origin = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
});

afterEach(() => {
  for (const { socket } of peers.splice(0)) socket.destroy();
  server.close();
});

const text = async ({ readable }: Connection) => new Response(readable).text();

describe('frames', () => {
  it.each([0, 1, 124, 125, 126, 32_767, 32_768])('are read as they were written with %d bytes', (size) => {
    const data = new Uint8Array(randomBytes(size));
    const bytes = encodeFrame(2, DATA, data);
    // The parser reads frames of a server, so the mask is taken off here.
    const start = size + 1 < 126 ? 2 : 4;
    const mask = bytes.subarray(start, start + 4);
    const payload = bytes.slice(start + 4).map((byte, index) => byte ^ mask[index % 4]!);
    expect(payload).toEqual(new Uint8Array([DATA, ...data]));
    const plain = frame(2, payload);
    const parser = new FrameParser();
    const frames = [];
    // Cut anywhere, also within the header.
    for (let position = 0; position < plain.length; position += 977) {
      frames.push(...parser.push(new Uint8Array(plain.subarray(position, position + 977))));
    }
    frames.push(...parser.push(new Uint8Array(plain.subarray(0, 1))), ...parser.push(new Uint8Array(plain.subarray(1))));
    expect(frames.map(({ payload }) => new Uint8Array(payload))).toEqual([payload, payload]);
  });

  it('that no node sends are refused', () => {
    expect(() => [...new FrameParser().push(new Uint8Array([0x82, 0x81, 0, 0, 0, 0, 0]))]).toThrow(KibotosError);
    expect(() => [...new FrameParser().push(new Uint8Array([0x82, 126, 0xff, 0xff]))]).toThrow('too large');
  });

  it('of the end carry the error', () => {
    expect(closeError(1008, 'resource_exhausted: too many connections')).toBeInstanceOf(RateLimitError);
    expect(closeError(1011, 'unavailable: gone')).toMatchObject({ code: 'unavailable', message: 'gone' });
    expect(closeError(1001, '')).toMatchObject({ message: 'The connection was closed with code 1001' });
  });
});

describe('a connection', () => {
  it('carries data both ways and ends when both sides are done', async () => {
    const connection = await workspace.workspace.connect(5432);
    const writer = connection.writable.getWriter();
    const data = new Uint8Array(randomBytes(100_000));
    void writer.write(data);
    void writer.close();
    expect(new Uint8Array(await new Response(connection.readable).arrayBuffer())).toEqual(data);
    const [peer] = peers;
    expect(Object.fromEntries(peer!.query)).toEqual({ tcp_family: 'ipv4', tcp_port: '5432' });
    expect(peer!.request.headers.authorization).toBe('Bearer secret-1');
    await expect.poll(() => peer!.closed).toBe(true);
    // 100,000 bytes in messages of 32 KiB at most, then the half close and the end.
    expect(peer!.received.map(({ opcode, payload }) => [opcode, payload.length])).toEqual([
      [2, 32_769],
      [2, 32_769],
      [2, 32_769],
      [2, 1_697],
      [2, 1],
      [8, 2],
    ]);
  });

  it('names a socket and the other address family', async () => {
    const { workspace: ws } = workspace;
    (await ws.connect(80, { family: 'ipv6' })).close();
    (await ws.connectSocket('/run/kibotos/services/app.sock')).close();
    expect(peers.map(({ query }) => Object.fromEntries(query))).toEqual([
      { tcp_family: 'ipv6', tcp_port: '80' },
      { unix_path: '/run/kibotos/services/app.sock' },
    ]);
  });

  it('still receives after it has finished sending, and the other way round', async () => {
    accept = (peer) => {
      peer.data('early');
      peer.eof();
      peer.onMessage = (opcode) => {
        if (opcode === HALF_CLOSE) peer.close();
      };
    };
    const connection = await workspace.workspace.connect(1);
    expect(await text(connection)).toBe('early');
    const writer = connection.writable.getWriter();
    await writer.write(new TextEncoder().encode('late'));
    await writer.close();
    await expect.poll(() => peers[0]!.closed).toBe(true);
    expect(peers[0]!.received[0]!.payload.toString()).toBe('\0late');
  });

  it('answers pings and joins messages that come in pieces', async () => {
    accept = (peer) => {
      peer.socket.write(frame(9, Buffer.from('ping')));
      peer.socket.write(frame(2, Buffer.from('\0one '), false));
      peer.socket.write(frame(9, Buffer.from('pong')));
      peer.socket.write(frame(0, Buffer.from('message')));
      peer.eof();
      peer.close();
    };
    expect(await text(await workspace.workspace.connect(1))).toBe('one message');
    await expect.poll(() => peers[0]!.pongs.map(String)).toEqual(['ping', 'pong']);
  });

  it.each([
    ['breaks', (peer: Peer) => peer.socket.destroy(), APIConnectionError],
    ['is closed with an error', (peer: Peer) => peer.close(1011, 'unavailable: the workspace stopped'), KibotosError],
    ['speaks nonsense', (peer: Peer) => peer.socket.write(frame(2, Buffer.from([7]))), KibotosError],
  ])('does not take it for the end when it %s', async (_, end, type) => {
    accept = (peer) => {
      peer.data('half of ');
      setTimeout(() => end(peer), 20);
    };
    const connection = await workspace.workspace.connect(1);
    await expect(text(connection)).rejects.toBeInstanceOf(type);
    await expect(connection.writable.getWriter().write(new Uint8Array(1))).rejects.toBeInstanceOf(type);
  });

  it('does not take in more than is read', async () => {
    let sent = 0;
    accept = (peer) => {
      const chunk = new Uint8Array(32_768);
      const send = () => {
        while (sent < 64 * 1024 * 1024) {
          sent += chunk.length;
          if (!peer.socket.write(frame(2, Buffer.concat([Buffer.from([DATA]), chunk])))) {
            peer.socket.once('drain', send);
            return;
          }
        }
        peer.eof();
        peer.close();
      };
      send();
    };
    const connection = await workspace.workspace.connect(1);
    await new Promise((resolve) => setTimeout(resolve, 200));
    expect(sent).toBeLessThan(16 * 1024 * 1024);
    let size = 0;
    const reader = connection.readable.getReader();
    for (let next = await reader.read(); !next.done; next = await reader.read()) size += next.value.byteLength;
    expect(size).toBe(64 * 1024 * 1024);
  });

  it('says why it was refused', async () => {
    refuse = () => errorBody(404, 'not_found', 'FAILURE_REASON_NOT_FOUND', { headers: { 'X-Request-Id': 'r1' } });
    const error = await workspace.workspace.connect(81).catch((e: unknown) => e);
    expect(error).toBeInstanceOf(NotFoundError);
    expect(error).toMatchObject({ status: 404, reason: 'not_found' });
  });

  it('gets a new session when the old one has expired', async () => {
    refuse = ({ headers }) => {
      if (headers.authorization === 'Bearer secret-1') refuse = undefined;
      return errorBody(401, 'unauthenticated', 'FAILURE_REASON_SESSION_EXPIRED');
    };
    (await workspace.workspace.connect(1)).close();
    expect(peers[0]!.request.headers.authorization).toBe('Bearer secret-2');
  });

  it('can be given up while it is being opened', async () => {
    server.removeAllListeners('upgrade').on('upgrade', (_, socket: Socket) => void peers.push(new Peer(socket, _)));
    const controller = new AbortController();
    const opening = workspace.workspace.connect(1, { signal: controller.signal });
    await expect.poll(() => peers.length).toBe(1);
    controller.abort(new Error('enough'));
    await expect(opening).rejects.toThrow('enough');
    await expect.poll(() => peers[0]!.closed).toBe(true);
  });
});

describe('forwardPort', () => {
  const dial = async (port: number): Promise<Socket> => {
    const socket = connect({ port, host: '127.0.0.1', allowHalfOpen: true });
    await new Promise((resolve, reject) => socket.once('connect', resolve).once('error', reject));
    return socket;
  };
  const drain = (socket: Socket) =>
    new Promise<Buffer>((resolve, reject) => {
      const chunks: Buffer[] = [];
      socket.on('data', (chunk) => chunks.push(chunk));
      socket.once('end', () => resolve(Buffer.concat(chunks)));
      socket.once('error', reject);
    });

  it('relays connections with their two ends', async () => {
    const tunnel = await workspace.workspace.forwardPort(5432);
    expect(tunnel).toMatchObject({ host: '127.0.0.1' });
    const data = randomBytes(3 * 1024 * 1024);
    const sockets = await Promise.all([dial(tunnel.localPort), dial(tunnel.localPort)]);
    const answers = sockets.map(drain);
    for (const socket of sockets) socket.end(data);
    for (const answer of answers) expect((await answers[0]!).equals(data) && (await answer).equals(data)).toBe(true);
    await tunnel.close();
    await expect(dial(tunnel.localPort)).rejects.toThrow('ECONNREFUSED');
  });

  it('resets a local connection whose service is not there', async () => {
    refuse = () => errorBody(503, 'unavailable', 'FAILURE_REASON_UNAVAILABLE');
    const tunnel = await workspace.workspace.forwardPort(5432);
    await expect(drain(await dial(tunnel.localPort))).rejects.toThrow('ECONNRESET');
    // The next one works, and is ended by close().
    refuse = undefined;
    const socket = await dial(tunnel.localPort);
    socket.on('error', () => {});
    await expect.poll(() => peers.length).toBe(1);
    await tunnel.close();
    await expect.poll(() => peers[0]!.closed).toBe(true);
  });

  it('says that the port is taken', async () => {
    const { port } = server.address() as AddressInfo;
    await expect(workspace.workspace.forwardPort(1, { localPort: port })).rejects.toThrow('EADDRINUSE');
  });
});
