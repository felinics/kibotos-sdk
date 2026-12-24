import { KibotosError } from './errors';
import { loadFileSystem } from './node';
import { TAR_END, tarHeader, tarPadding, type TarEntry } from './tar';

interface IgnoreRule {
  negated: boolean;
  pattern: RegExp;
}

/** Reads the rules of an ignore file. */
export function parseIgnoreFile(content: string): IgnoreRule[] {
  const rules: IgnoreRule[] = [];
  for (const line of content.replace(/^\uFEFF/, '').split(/\r?\n/)) {
    if (line.startsWith('#')) continue;
    let text = line.trim();
    const negated = text.startsWith('!');
    if (negated) text = text.slice(1).trim();
    // `./a/`, `/a` and `a` are the same.
    text = text
      .split('/')
      .filter((part) => part !== '' && part !== '.')
      .join('/');
    if (text) rules.push({ negated, pattern: toRegExp(text) });
  }
  return rules;
}

function toRegExp(glob: string): RegExp {
  let source = '';
  for (let index = 0; index < glob.length; index += 1) {
    const character = glob[index]!;
    if (character === '*') {
      if (glob[index + 1] !== '*') {
        source += '[^/]*';
        continue;
      }
      index += 1;
      if (glob[index + 1] === '/') {
        // `**/a` also matches `a`.
        index += 1;
        source += '(?:.*/)?';
      } else {
        source += '.*';
      }
    } else if (character === '?') {
      source += '[^/]';
    } else if (character === '[' && glob.indexOf(']', index + 2) > 0) {
      const end = glob.indexOf(']', index + 2);
      source += `[${glob.slice(index + 1, end).replaceAll('\\', '\\\\')}]`;
      index = end;
    } else {
      const literal = character === '\\' && index + 1 < glob.length ? glob[(index += 1)]! : character;
      source += literal.replace(/[\\^$.*+?()[\]{}|/]/g, '\\$&');
    }
  }
  return new RegExp(`^${source}$`, 's');
}

/** Whether the rules leave a path out. A rule for a directory covers what is in it; the last rule that applies wins. */
export function isIgnored(path: string, rules: IgnoreRule[]): boolean {
  const parts = path.split('/');
  const paths = parts.map((_, index) => parts.slice(0, index + 1).join('/'));
  let ignored = false;
  for (const { negated, pattern } of rules) {
    if (ignored === negated && paths.some((candidate) => pattern.test(candidate))) ignored = !negated;
  }
  return ignored;
}

/** The files a build needs even if they are ignored, which only keeps them out of `COPY`. */
const ALWAYS = ['Containerfile', 'Dockerfile', '.containerignore', '.dockerignore'];

/**
 * A tar archive of a local directory, without what its ignore file names. That is the first that
 * exists of `<containerfile>.dockerignore`, `.containerignore` and `.dockerignore`.
 */
export async function* archiveDirectory(
  directory: string | URL,
  containerfile?: string,
): AsyncGenerator<Uint8Array, void, undefined> {
  const { fs, path: paths, url } = await loadFileSystem();
  const root = directory instanceof URL ? url.fileURLToPath(directory) : directory;
  if (!(await fs.stat(root)).isDirectory()) throw new KibotosError(`${root} is not a directory`);

  let main = containerfile && paths.posix.normalize(containerfile);
  if (!main) {
    const names = await fs.readdir(root);
    main = ['Containerfile', 'Dockerfile'].find((name) => names.includes(name));
  }
  const always = new Set(main ? [...ALWAYS, main] : ALWAYS);
  let rules: IgnoreRule[] = [];
  for (const name of [...(main ? [`${main}.dockerignore`] : []), '.containerignore', '.dockerignore']) {
    const content = await fs.readFile(paths.join(root, name), 'utf8').catch((error: NodeJS.ErrnoException) => {
      if (error.code === 'ENOENT' || error.code === 'ENOTDIR') return undefined;
      throw error;
    });
    if (content !== undefined) {
      rules = parseIgnoreFile(content);
      always.add(name);
      break;
    }
  }
  const exceptions = rules.some((rule) => rule.negated);
  const included = (name: string): boolean => always.has(name) || !isIgnored(name, rules);

  async function* walk(parent: string, pending: TarEntry[]): AsyncGenerator<Uint8Array, void, undefined> {
    const names = await fs.readdir(paths.join(root, parent));
    // Sorted, so that the same directory makes the same archive.
    for (const base of names.sort()) {
      const name = parent ? `${parent}/${base}` : base;
      const local = paths.join(root, name);
      const stat = await fs.lstat(local);
      const entry = {
        name,
        // Windows has no permission bits that say what can be run.
        mode: paths.sep === '\\' ? 0o755 : stat.mode & 0o7777,
        mtime: Math.floor(stat.mtimeMs / 1000),
      };
      if (stat.isDirectory()) {
        const directoryEntry: TarEntry = { ...entry, type: 'directory' };
        if (included(name)) {
          yield* flush(pending);
          yield* tarHeader(directoryEntry);
          yield* walk(name, []);
        } else if (exceptions || [...always].some((path) => path.startsWith(`${name}/`))) {
          // Something in it may be included; then the directory is as well.
          yield* walk(name, [...pending, directoryEntry]);
        }
        continue;
      }
      if (!included(name)) continue;
      if (stat.isSymbolicLink()) {
        yield* flush(pending);
        yield* tarHeader({ ...entry, type: 'symlink', linkName: (await fs.readlink(local)).replaceAll(paths.sep, '/') });
      } else if (stat.isFile()) {
        yield* flush(pending);
        yield* tarFile({ ...entry, type: 'file' }, local);
      }
    }
  }

  function* flush(pending: TarEntry[]): Generator<Uint8Array, void, undefined> {
    for (const entry of pending.splice(0)) yield* tarHeader(entry);
  }

  async function* tarFile(entry: TarEntry, local: string): AsyncGenerator<Uint8Array, void, undefined> {
    const file = await fs.open(local);
    try {
      const { size } = await file.stat();
      yield* tarHeader({ ...entry, size });
      let left = size;
      while (left > 0) {
        const buffer = new Uint8Array(Math.min(left, 1024 * 1024));
        const { bytesRead } = await file.read(buffer, 0, buffer.byteLength, null);
        if (bytesRead === 0) throw new KibotosError(`${local} became shorter while it was being read`);
        yield buffer.subarray(0, bytesRead);
        left -= bytesRead;
      }
      yield tarPadding(size);
    } finally {
      await file.close();
    }
  }

  yield* walk('', []);
  yield TAR_END;
}
