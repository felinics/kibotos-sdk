/**
 * Creates a workspace, runs commands in it, moves files and opens a port.
 *
 * Usage:
 *   export KIBOTOS_API_KEY="kb_..."
 *   npm install @kibotos/sdk tsx
 *   npx tsx quickstart.ts
 */
import { Kibotos } from '@kibotos/sdk';

const kibotos = new Kibotos(); // Reads KIBOTOS_API_KEY.

const ws = await kibotos.workspaces.create({
  name: 'typescript-quickstart',
  template: 'kibotos-coding',
  resources: { vcpus: 2, memory_mib: 4096 },
  timeout: { seconds: 1800, action: 'stop' },
  labels: { example: 'quickstart' },
});
console.log(`Workspace ${ws.id} is ${ws.status}`);

try {
  // Run a command and get its output.
  const version = await ws.exec(['python3', '--version']);
  console.log(version.stdout.trim());

  // Write a program and follow its output while it runs.
  await ws.files.write(
    'count.py',
    ['import time', 'for number in range(3):', '    print(number, flush=True)', '    time.sleep(0.5)', ''].join('\n'),
  );
  const count = await ws.spawn(['python3', 'count.py']);
  for await (const chunk of count.output) process[chunk.stream].write(chunk.data);
  const { exitCode } = await count.wait();
  console.log(`count.py exited with ${exitCode}`);

  for (const file of await ws.files.list('.')) console.log(file.type, file.path);

  // Serve something, and reach it from here and from anywhere.
  const server = await ws.spawn(['python3', '-m', 'http.server', '8080']);
  const tunnel = await ws.forwardPort(8080);
  console.log(`On this machine: http://localhost:${tunnel.localPort}`);
  const { url } = await ws.expose(8080, { ttlSeconds: 600 });
  console.log(`For everybody, for ten minutes: ${url}`);

  await tunnel.close();
  await server.kill();
} finally {
  await ws.delete();
}
