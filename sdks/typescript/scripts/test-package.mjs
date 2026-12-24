// Installs what `pnpm pack` makes into empty projects, the way a user gets it, and uses it there.
// Runs with the Node.js that runs this script; `KIBOTOS_RUNTIMES=bun,deno` adds others.
import { execFileSync, spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = fileURLToPath(new URL('../', import.meta.url));
const directory = mkdtempSync(join(tmpdir(), 'kibotos-package-'));
const runtimes = (process.env.KIBOTOS_RUNTIMES ?? '').split(',').filter(Boolean);

const run = (cwd, command, ...args) => {
  try {
    return execFileSync(command, args, { cwd, encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] });
  } catch (error) {
    throw new Error(`${command} ${args.join(' ')} failed:\n${error.stdout}${error.stderr}`);
  }
};

/** A workspace that can do just enough. It runs in Node.js, whatever runs the SDK. */
const SERVER = `
const { createServer } = require('node:http')
const { createHash } = require('node:crypto')
const files = new Map()
const server = createServer(async (request, response) => {
  const chunks = []
  for await (const chunk of request) chunks.push(chunk)
  const url = new URL(request.url, 'http://localhost')
  const answer = (status, body, headers = {}) => {
    const data = Buffer.isBuffer(body) ? body : Buffer.from(JSON.stringify(body))
    response.writeHead(status, { 'Content-Type': 'application/json', 'Content-Length': data.length, ...headers }).end(data)
  }
  if (url.pathname.endsWith('/sessions')) {
    return answer(201, {
      endpoint: 'http://127.0.0.1:' + server.address().port,
      credential: 'secret',
      expires_at: new Date(Date.now() + 300_000).toISOString(),
      generation: 1,
      max_request_body_bytes: 0,
    })
  }
  if (url.pathname === '/v1/zones') return answer(200, { data: [{ id: 'global-1' }], next_page_token: null })
  if (url.pathname.endsWith('/MakeDir')) {
    // MakeDirResponse { entry: FilesystemEntry { path: "/a" } } in the binary format.
    return answer(200, Buffer.from([0x0a, 0x04, 0x0a, 0x02, 0x2f, 0x61]), { 'Content-Type': 'application/proto' })
  }
  const path = url.searchParams.get('path')
  if (request.method === 'PUT') {
    files.set(path, Buffer.concat(chunks))
    return answer(200, { path, size_bytes: files.get(path).length, sha256: '' })
  }
  answer(200, files.get(path), { ETag: '"1"' })
})
server.on('upgrade', (request, socket) => {
  const accept = createHash('sha1').update(request.headers['sec-websocket-key'] + '258EAFA5-E914-47DA-95CA-C5AB0DC85B11').digest('base64')
  socket.write('HTTP/1.1 101 Switching Protocols\\r\\nUpgrade: websocket\\r\\nConnection: Upgrade\\r\\nSec-WebSocket-Accept: ' + accept + '\\r\\n\\r\\n')
  // Data "hi", the end, and the close frame with 1000.
  socket.write(Buffer.from([0x82, 3, 0, 0x68, 0x69, 0x82, 1, 2, 0x88, 2, 3, 0xe8]))
})
server.listen(0, '127.0.0.1', () => console.log(server.address().port))
`;

/** Uses each way to talk to a workspace once: the API, RPC, files, and a WebSocket through a local port. */
const PROGRAM = `
async function main() {
  const kibotos = new Kibotos({ apiKey: 'kb_test', baseUrl: 'http://127.0.0.1:' + process.argv[2] })
  const zones = []
  for await (const zone of kibotos.zones.iterate()) zones.push(zone.id)
  const ws = kibotos.workspaces.ref('wks_1')
  const entry = await ws.files.makeDir('/a')
  await ws.files.write('/a/b', 'text')
  const session = await ws.openSession()
  const text = await (await session.fetch('/v1/files?path=/a/b')).text()
  const made = await session.rpc.filesystem.makeDir({ path: '/a' })
  const page = await kibotos.call(listZones, {})
  if (made.entry.type !== EntryType.UNSPECIFIED || page.data.length !== 1) throw new Error('unexpected answers')
  const tunnel = await ws.forwardPort(80)
  const received = await new Promise((resolve, reject) => {
    let data = ''
    NODE_NET.connect(tunnel.localPort, '127.0.0.1').on('data', (chunk) => (data += chunk)).on('end', () => resolve(data)).on('error', reject)
  })
  await tunnel.close()
  const result = JSON.stringify([zones, entry.path, text, received])
  if (result !== '[["global-1"],"/a","text","hi"]') throw new Error('unexpected result: ' + result)
  console.log('ok')
}
main().catch((error) => { console.error(error); process.exit(1) })
`;

const esm = `import { Kibotos } from '@kibotos/sdk'
import { listZones } from '@kibotos/sdk/api'
import { EntryType } from '@kibotos/sdk/rpc'
import * as NODE_NET from 'node:net'
import process from 'node:process'
${PROGRAM}`;
const cjs = `const { Kibotos } = require('@kibotos/sdk')
const { listZones } = require('@kibotos/sdk/api')
const { EntryType } = require('@kibotos/sdk/rpc')
const NODE_NET = require('node:net')
${PROGRAM}`;

const typed = `import { Kibotos, NotFoundError, type CreateWorkspaceRequest, type ExecResult, type FileStream, type Session } from '@kibotos/sdk'
import { getVolume, type Volume } from '@kibotos/sdk/api'
import { EntryType, type StatResponse } from '@kibotos/sdk/rpc'

export async function main(): Promise<void> {
  const kibotos = new Kibotos({ apiKey: 'kb_test' })
  const request: CreateWorkspaceRequest = { template: 'python-3.12', resources: { vcpus: 2, memory_mib: 4096 } }
  const ws = await kibotos.workspaces.create(request)
  const result: ExecResult = await ws.exec(['ls'])
  const code: number = result.exitCode
  const file: FileStream = await ws.files.stream('a')
  const { url }: { url: string } = await ws.expose(8080)
  const session: Session = await ws.openSession()
  const { credential }: { credential: string } = await session.credential({ tcp_family: 'ipv4', tcp_port: 8080 })
  const stat: StatResponse = await session.rpc.filesystem.stat({ path: '/a' })
  const directory: boolean = stat.entry?.type === EntryType.DIRECTORY
  const volume: Volume = await kibotos.call(getVolume, { path: { id: 'vol_1' } })
  // @ts-expect-error The ID is missing.
  await kibotos.call(getVolume, {})
  // @ts-expect-error A path is not a number.
  await session.rpc.filesystem.stat({ path: 1 })
  // @ts-expect-error There is no such field.
  console.log(stat.nothing, credential, directory, volume.id)
  // @ts-expect-error A template is not a number. This fails if the types have become \`any\`.
  await kibotos.workspaces.create({ template: 1 })
  // @ts-expect-error There is no such field.
  console.log(ws.nothing, code, file.size, url, NotFoundError)
}
`;

const project = (name, files, tarball) => {
  const cwd = join(directory, name);
  mkdirSync(cwd);
  for (const [file, content] of Object.entries(files)) {
    writeFileSync(join(cwd, file), typeof content === 'string' ? content : JSON.stringify(content, null, 2));
  }
  run(cwd, 'npm', 'install', '--offline', '--no-audit', '--no-fund', '--ignore-scripts', tarball);
  return cwd;
};

const server = spawn(process.execPath, ['-e', SERVER], { stdio: ['ignore', 'pipe', 'inherit'] });

try {
  const port = String((await once(server.stdout, 'data'))[0]).trim();
  run(root, 'pnpm', 'pack', '--pack-destination', directory);
  const tarball = join(directory, readdirSync(directory).find((name) => name.endsWith('.tgz')));

  for (const [name, type, source] of [['esm', 'module', esm], ['cjs', 'commonjs', cjs]]) {
    const cwd = project(name, { 'package.json': { name, private: true, type }, 'main.js': source }, tarball);
    const installed = readdirSync(join(cwd, 'node_modules')).filter((entry) => !entry.startsWith('.'));
    if (installed.join() !== '@kibotos') throw new Error(`The package brings others with it: ${installed.join(', ')}`);
    const { files } = JSON.parse(readFileSync(join(root, 'package.json'), 'utf8'));
    for (const file of files) readdirSync(join(cwd, 'node_modules/@kibotos/sdk')).includes(file) || fail(`${file} is not in the package`);
    run(cwd, process.execPath, 'main.js', port);
    console.log(`${name}: works with Node.js ${process.version}`);
    for (const runtime of runtimes) {
      if (runtime === 'deno' && name === 'cjs') continue;
      run(cwd, runtime, ...(runtime === 'deno' ? ['run', '--allow-net', '--allow-env'] : []), 'main.js', port);
      console.log(`${name}: works with ${runtime}`);
    }
  }

  const tsc = join(root, 'node_modules/typescript/bin/tsc');
  const nodeTypes = join(root, 'node_modules/@types');
  const base = { strict: true, skipLibCheck: false, noEmit: true, target: 'ES2022', exactOptionalPropertyTypes: true, noUncheckedIndexedAccess: true };
  for (const [name, type, compilerOptions] of [
    ['nodenext-esm', 'module', { module: 'NodeNext', moduleResolution: 'NodeNext' }],
    ['nodenext-cjs', 'commonjs', { module: 'NodeNext', moduleResolution: 'NodeNext' }],
    ['bundler', 'module', { module: 'ESNext', moduleResolution: 'Bundler' }],
  ]) {
    // The types of the platform come from the browser library or from those of Node.js.
    for (const [platform, options] of [
      ['dom', { lib: ['ES2022', 'DOM', 'DOM.Iterable'], types: [] }],
      ['node', { lib: ['ES2022'], types: ['node'], typeRoots: [nodeTypes] }],
    ]) {
      const files = {
        'package.json': { name, private: true, type },
        'main.ts': typed,
        'tsconfig.json': { compilerOptions: { ...base, ...compilerOptions, ...options }, include: ['main.ts'] },
      };
      run(project(`${name}-${platform}`, files, tarball), process.execPath, tsc);
      console.log(`${name}: types are right with the types of ${platform}`);
    }
  }
} finally {
  server.kill();
  rmSync(directory, { recursive: true, force: true });
}

function fail(message) {
  throw new Error(message);
}
