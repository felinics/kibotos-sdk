import { fileURLToPath } from 'node:url';
import { defineConfig } from 'vitest/config';

/** `KIBOTOS_E2E_BUILD=1` tests what `pnpm build` made instead of the source. */
const entry = process.env['KIBOTOS_E2E_BUILD'] ? 'dist/index.js' : 'src/index.ts';

export default defineConfig({
  resolve: {
    alias: { '@kibotos/sdk': fileURLToPath(new URL(entry, import.meta.url)) },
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
