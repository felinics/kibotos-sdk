import { cpSync, readFileSync, rmSync } from 'node:fs';
import { defineConfig } from 'tsup';

/*
 * The types of the messages in `src/rpc.ts` use those of a package that is bundled. Whatever is in
 * `node_modules` stays an import in the declarations, so these are read from a copy.
 */
const name = '@bufbuild/protobuf';
rmSync('.types', { recursive: true, force: true });
cpSync(`node_modules/${name}/dist/esm`, '.types', {
  recursive: true,
  dereference: true,
  filter: (path) => !/\.(js|map)$/.test(path),
});
const { exports } = JSON.parse(readFileSync(`node_modules/${name}/package.json`, 'utf8')) as {
  exports: Record<string, { import: string }>;
};
const paths = Object.fromEntries(
  Object.entries(exports).map(([subpath, { import: file }]) => [
    name + subpath.slice(1),
    [file.replace('./dist/esm', './.types').replace(/\.js$/, '.d.ts')],
  ]),
);

export default defineConfig({
  entry: ['src/index.ts', 'src/api.ts', 'src/rpc.ts'],
  format: ['esm', 'cjs'],
  // Without `stripInternal` the types of the bundled packages would be a part of the public ones.
  dts: { compilerOptions: { stripInternal: true, paths } },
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
