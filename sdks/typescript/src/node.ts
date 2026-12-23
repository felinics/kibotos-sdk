/**
 * The modules of Node.js that only some methods need. They are loaded when such a method is called,
 * so that the rest of the SDK works in runtimes without them; the comments keep bundlers for
 * browsers from looking for them.
 */
import { KibotosError } from './errors';

async function load<T>(what: string, load: () => Promise<T>): Promise<T> {
  try {
    return await load();
  } catch (cause) {
    throw new KibotosError(`${what} needs Node.js, Bun or Deno`, { cause });
  }
}

export const loadFileSystem = () =>
  load('Using local files', async () => ({
    fs: await import(/* webpackIgnore: true */ /* @vite-ignore */ 'node:fs/promises'),
    path: await import(/* webpackIgnore: true */ /* @vite-ignore */ 'node:path'),
    url: await import(/* webpackIgnore: true */ /* @vite-ignore */ 'node:url'),
  }));

export const loadNet = (): Promise<{ net: typeof import('node:net'); tls: typeof import('node:tls') }> =>
  load('Using ports and sockets', async () => ({
    net: await import(/* webpackIgnore: true */ /* @vite-ignore */ 'node:net'),
    tls: await import(/* webpackIgnore: true */ /* @vite-ignore */ 'node:tls'),
  }));
