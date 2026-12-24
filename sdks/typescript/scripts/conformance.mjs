// Runs the end-to-end tests against the conformance server of this repository and checks that they
// reached every operation of the contracts, with every parameter. Arguments go to vitest.
import { spawn, spawnSync } from 'node:child_process';
import { existsSync, mkdtempSync, readFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = fileURLToPath(new URL('../../../', import.meta.url));
const directory = mkdtempSync(join(tmpdir(), 'kibotos-conformance-'));
const binary = join(directory, 'conformance');
const readyFile = join(directory, 'ready.json');
const args = process.argv.slice(2);

function run(command, commandArgs, options = {}) {
  const { status, error } = spawnSync(command, commandArgs, { stdio: 'inherit', ...options });
  if (error) throw error;
  return status ?? 1;
}

let status = run('go', ['build', '-o', binary, '.'], { cwd: join(root, 'conformance') });
if (status === 0) {
  // The server ends with this process, because its standard input is closed then.
  const server = spawn(binary, ['--ready-file', readyFile, '--exit-on-stdin-close', '--contracts', join(root, 'contracts')], {
    stdio: ['pipe', 'ignore', 'inherit'],
  });
  for (let waited = 0; !existsSync(readyFile); waited += 50) {
    if (server.exitCode !== null || waited > 30_000) throw new Error('The conformance server did not start');
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
  const { api_url, api_key, control_url } = JSON.parse(readFileSync(readyFile, 'utf8'));
  status = run('pnpm', ['exec', 'vitest', 'run', '--config', 'vitest.e2e.config.ts', ...args], {
    cwd: fileURLToPath(new URL('../', import.meta.url)),
    env: { ...process.env, KIBOTOS_API_URL: api_url, KIBOTOS_API_KEY: api_key, KIBOTOS_CONTROL_URL: control_url },
  });
  // Two return the contract itself. The other two replace or remove all volumes of a workspace;
  // attachVolume and detachVolume change one of them, with setWorkspaceVolumes.
  const leftOut = ['getOpenAPIJSON', 'getOpenAPIYAML', 'attachWorkspaceVolume', 'detachWorkspaceVolume'];
  const report = ['report', '--url', control_url, '--allow', leftOut.join(',')];
  // With arguments, only some of the tests may have run.
  if (args.length === 0) report.push('--require-all');
  status = run(binary, report) || status;
  server.stdin.end();
}
rmSync(directory, { recursive: true, force: true });
process.exitCode = status;
