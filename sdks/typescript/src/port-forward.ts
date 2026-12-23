import type { AddressInfo, Server, Socket } from 'node:net';
import type { Connection } from './connection';
import { KibotosError } from './errors';
import { loadNet } from './node';

export interface PortForwardOptions {
  /** The local port. Default 0: any free one. */
  localPort?: number;
  /** The local address to listen on. Default `127.0.0.1`: only this machine can connect. */
  host?: string;
}

/** A local port whose connections go to a port of a workspace. */
export class PortForward {
  readonly host: string;
  readonly localPort: number;
  readonly #server: Server;
  readonly #sockets: Set<Socket>;

  /** @internal */
  constructor(server: Server, sockets: Set<Socket>) {
    const { address, port } = server.address() as AddressInfo;
    this.host = address;
    this.localPort = port;
    this.#server = server;
    this.#sockets = sockets;
  }

  /** Stops listening and ends the open connections. */
  async close(): Promise<void> {
    // Nobody can connect from here on. Its callback would wait for all connections, which not every
    // runtime counts right, so they are waited for here.
    this.#server.close();
    await Promise.all(
      [...this.#sockets].map(
        (socket) =>
          new Promise<void>((resolve) => {
            socket.once('close', () => resolve());
            socket.destroy();
          }),
      ),
    );
  }
}

export async function forwardPort(
  connect: (signal: AbortSignal) => Promise<Connection>,
  options: PortForwardOptions,
): Promise<PortForward> {
  const { net } = await loadNet();
  const sockets = new Set<Socket>();
  // Each side can stop sending and still receive.
  const server = net.createServer({ allowHalfOpen: true, pauseOnConnect: true }, (socket) => {
    sockets.add(socket);
    socket.once('close', () => sockets.delete(socket));
    void relay(socket, connect);
  });
  await new Promise<void>((resolve, reject) => {
    server.once('error', (cause) => reject(new KibotosError(`Cannot listen: ${cause.message}`, { cause })));
    server.listen(options.localPort ?? 0, options.host ?? '127.0.0.1', resolve);
  });
  // An error after this, such as too many open files, concerns one connection only.
  server.removeAllListeners('error').on('error', () => {});
  return new PortForward(server, sockets);
}

async function relay(socket: Socket, connect: (signal: AbortSignal) => Promise<Connection>): Promise<void> {
  const gone = new AbortController();
  let connection: Connection | undefined;
  socket.on('error', () => {});
  socket.once('close', () => {
    gone.abort();
    connection?.close();
  });
  try {
    connection = await connect(gone.signal);
    if (socket.destroyed) return connection.close();
    const writer = connection.writable.getWriter();
    writer.closed.catch(() => {});
    socket.setNoDelay(true);
    socket.on('data', (chunk: Uint8Array) => {
      socket.pause();
      writer.write(chunk).then(
        () => socket.resume(),
        () => {},
      );
    });
    socket.once('end', () => writer.close().catch(() => {}));
    socket.resume();

    const reader = connection.readable.getReader();
    while (true) {
      const { done, value } = await reader.read();
      if (done) break;
      await new Promise<void>((resolve, reject) => {
        socket.write(value, (error) => (error ? reject(error) : resolve()));
      });
    }
    socket.end();
  } catch {
    // The local side sees a connection that was reset, as with any broken connection.
    // Deno cannot reset a connection.
    if (typeof socket.resetAndDestroy === 'function') socket.resetAndDestroy();
    else (socket as Socket).destroy();
  }
}
