import { fileURLToPath } from 'node:url';
import { defineConfig } from 'vitest/config';

/** `KIBOTOS_E2E_BUILD=1` tests what `pnpm build` made instead of the source. */
const file = process.env['KIBOTOS_E2E_BUILD'] ? 'dist/$1.js' : 'src/$1.ts';
const directory = fileURLToPath(new URL('.', import.meta.url));

export default defineConfig({
  resolve: {
    alias: [
      { find: /^@kibotos\/sdk$/, replacement: directory + file.replace('$1', 'index') },
      { find: /^@kibotos\/sdk\/(\w+)$/, replacement: directory + file },
    ],
  },
  test: {
    environment: 'node',
    include: ['test/e2e/*.test.ts'],
    // The files share a deployment, and the injected faults must not hit the other tests.
    fileParallelism: false,
    maxConcurrency: 4,
    testTimeout: 180_000,
    hookTimeout: 300_000,
  },
});
