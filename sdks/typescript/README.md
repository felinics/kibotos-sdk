# `@kibotos/sdk`

The official TypeScript and JavaScript SDK for **Kibotos**. It creates workspaces and works in them: run commands, move files, reach ports, and control a desktop.

It has no dependencies and runs on Node.js 22 or later, Bun and Deno, as ESM and CommonJS.

```bash
npm install @kibotos/sdk
```

## Quickstart

```ts
import { Kibotos } from '@kibotos/sdk';

const kibotos = new Kibotos(); // Reads KIBOTOS_API_KEY.

// Returns when the workspace is available.
const ws = await kibotos.workspaces.create({
  template: 'kibotos-coding',
  resources: { vcpus: 2, memory_mib: 4096 },
  timeout: { seconds: 3600, action: 'stop' },
});

const result = await ws.exec(['python3', '--version']);
console.log(result.exitCode, result.stdout);

await ws.delete();
```

## What It Does

**Processes**, with their output as it comes:

```ts
const proc = await ws.spawn(['python3', '-u', 'train.py'], { env: { MODE: 'test' } });
for await (const chunk of proc.output) process[chunk.stream].write(chunk.data);
const { exitCode } = await proc.wait();
```

**Terminals:**

```ts
const sh = await ws.spawn(['bash'], { pty: { rows: 24, columns: 80 } });
await sh.write('ls\n');
await sh.resize({ rows: 40, columns: 120 });
```

**Files** of any size:

```ts
// Paths start at the home directory, unless they begin with a slash.
await ws.files.write('project/config.json', '{"debug": true}');
const text = await ws.files.readText('project/config.json');
await ws.files.upload('./model.bin', 'project/model.bin');
for (const file of await ws.files.list('project', { depth: 2 })) console.log(file.type, file.path);
for await (const event of ws.files.watch('project')) console.log(event.type, event.path);
```

**Ports**, for everybody or only for you:

```ts
const { url } = await ws.expose(8080, { ttlSeconds: 3600 }); // A public HTTPS address.
const tunnel = await ws.forwardPort(5432); // localhost, at tunnel.localPort.
```

**A desktop**, in a workspace that has a Pack with one:

```ts
const shot = await ws.desktop.screenshot(); // shot.image is a PNG.
await ws.desktop.click(320, 180);
await ws.desktop.type('echo hello');
await ws.desktop.press('enter');
```

**Templates and Packs** from a Containerfile, built on Kibotos (not available on the platform yet):

```ts
const template = await kibotos.templates.build(
  { directory: './my-template', display_name: 'My template', description: 'With our packages' },
  { onLog: (text) => process.stdout.write(text) },
);
```

**Sessions**, the access behind all of this. `ws.exec`, `ws.files` and the others use `ws.session`, which renews itself. One that you open is independent of it and ends when the workspace restarts:

```ts
const session = await ws.openSession();
await session.exec(['python3', 'job.py']); // Uses this session. ws.exec still uses ws.session.
const { endpoint, credential, expires_at } = await session.credential();
```

**The API itself**, for what has no method yet, with the key, retries and errors of the client:

```ts
import { listVolumes } from '@kibotos/sdk/api';

const page = await kibotos.call(listVolumes, { query: { limit: 10 } });
```

Broken connections are resumed, failed requests are repeated where that is safe, and every failure is a typed error.

## Documentation

- [Getting started and configuration](./docs/index.mdx)
- [Workspaces](./docs/workspaces.mdx), [volumes](./docs/volumes.mdx) and [exposures](./docs/exposures.mdx)
- [Commands, files, ports and the desktop](./docs/exec-files-and-tunnels.mdx)
- [Sessions and direct access](./docs/sessions.mdx)
- [Packs and networking](./docs/packs-and-networking.mdx)
- [Templates, builds and zones](./docs/templates-and-zones.mdx)
- [Errors and retries](./docs/errors-and-retries.mdx)

The same pages are at [docs.kibo.to](https://docs.kibo.to/en/docs/sdk/typescript). [What replaces what since 0.2](./CHANGELOG.md) is in the changelog.

## License

MIT. The package contains code of other projects, whose licenses are in [THIRD_PARTY_LICENSES.md](./THIRD_PARTY_LICENSES.md).
