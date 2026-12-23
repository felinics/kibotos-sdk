import { defineConfig } from 'tsup';

export default defineConfig({
  entry: ['src/index.ts'],
  format: ['esm', 'cjs'],
  // Without `stripInternal` the types of the bundled packages would be a part of the public ones.
  dts: { compilerOptions: { stripInternal: true } },
  // The package has no dependencies: what it needs is in it. `scripts/finish-build.mjs` checks that.
  noExternal: [/^@connectrpc\//, /^@bufbuild\//],
  metafile: true,
  // Deno knows the modules of Node.js by their full names only.
  removeNodeProtocol: false,
  clean: true,
  splitting: false,
  treeshake: true,
  target: 'es2022',
  outDir: 'dist',
});
