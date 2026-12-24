import { readFileSync, readdirSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import ts from 'typescript';
import { describe, expect, it } from 'vitest';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const pages = [
  'README.md',
  'CHANGELOG.md',
  ...readdirSync(join(root, 'docs'))
    .filter((name) => name.endsWith('.mdx'))
    .map((name) => `docs/${name}`),
];

/** What the examples may use without making it: everything else has to be in the block itself. */
const GLOBALS = `
import type { Kibotos, Process, Workspace } from '@kibotos/sdk';
declare global {
  const kibotos: Kibotos;
  const ws: Workspace;
  const proc: Process;
}
`;

interface Block {
  page: string;
  /** The line of the page its first line is on, from 0. */
  line: number;
  code: string;
}

function blocksOf(page: string): Block[] {
  const text = readFileSync(join(root, page), 'utf8');
  return [...text.matchAll(/^```(?:ts|typescript)\b.*\n([\s\S]*?)^```$/gm)].map((match) => ({
    page,
    line: text.slice(0, match.index).split('\n').length,
    code: match[1]!,
  }));
}

function compile(blocks: Block[]): string[] {
  const { config } = ts.readConfigFile(join(root, 'tsconfig.json'), (path) => ts.sys.readFile(path));
  const { options } = ts.parseJsonConfigFileContent(config, ts.sys, root);
  const files = new Map([[join(root, 'docs-globals.ts'), GLOBALS]]);
  const origin = new Map<string, Block>();
  for (const [index, block] of blocks.entries()) {
    const name = join(root, `docs-block-${index}.ts`);
    // Every block is a module of its own.
    files.set(name, `${block.code}\nexport {};\n`);
    origin.set(name, block);
  }
  const host = ts.createCompilerHost(options);
  const { getSourceFile, fileExists, readFile } = host;
  host.fileExists = (name) => files.has(name) || fileExists(name);
  host.readFile = (name) => files.get(name) ?? readFile(name);
  host.getSourceFile = (name, ...rest) => {
    const text = files.get(name);
    return text === undefined ? getSourceFile(name, ...rest) : ts.createSourceFile(name, text, ts.ScriptTarget.ESNext);
  };
  const program = ts.createProgram(
    [...files.keys()],
    // With the libraries a project has by default, so that a stream can be read with a loop.
    { ...options, lib: [...options.lib!, 'lib.dom.asynciterable.d.ts'] },
    host,
  );
  return ts.getPreEmitDiagnostics(program).map((diagnostic) => {
    const message = ts.flattenDiagnosticMessageText(diagnostic.messageText, '\n');
    const block = diagnostic.file && origin.get(diagnostic.file.fileName);
    if (!block) return `${diagnostic.file?.fileName ?? ''}: ${message}`;
    const { line } = diagnostic.file!.getLineAndCharacterOfPosition(diagnostic.start ?? 0);
    return `${block.page}:${block.line + line + 1}: ${message}`;
  });
}

/** The anchor of a heading, as GitHub and the documentation site make it. */
function anchor(heading: string): string {
  return heading
    .toLowerCase()
    .replace(/[^\p{L}\p{N}\s_-]/gu, '')
    .trim()
    .replace(/\s/g, '-');
}

describe('the documentation', () => {
  it('has examples that compile', () => {
    const blocks = pages.flatMap(blocksOf);
    expect(blocks.length).toBeGreaterThan(40);
    expect(compile(blocks)).toEqual([]);
  }, 60_000);

  it('has links that lead somewhere', () => {
    const broken: string[] = [];
    for (const page of pages) {
      const text = readFileSync(join(root, page), 'utf8');
      for (const [, target] of text.matchAll(/\]\((\.\/[^)]+)\)/g)) {
        const [path = '', fragment] = target!.split('#');
        const file = join(root, dirname(page), page.endsWith('.mdx') ? `${path}.mdx` : path);
        let linked: string;
        try {
          linked = path.endsWith('/docs') ? '' : readFileSync(file, 'utf8');
        } catch {
          broken.push(`${page}: ${target}`);
          continue;
        }
        const anchors = [...linked.matchAll(/^#+ (.+)$/gm)].map((match) => anchor(match[1]!));
        if (fragment && !anchors.includes(fragment)) broken.push(`${page}: ${target}`);
      }
    }
    expect(broken).toEqual([]);
  });

  it('names every key the desktop has a name for', () => {
    const source = readFileSync(join(root, 'src/desktop.ts'), 'utf8');
    const names = source.match(/export type KeyName =([\s\S]*?);/)![1]!.match(/'[^']+'/g)!.map((name) => name.slice(1, -1));
    const page = readFileSync(join(root, 'docs/exec-files-and-tunnels.mdx'), 'utf8');
    // F1 to F12 are written as a range.
    expect(names.filter((name) => !/^f\d+$/.test(name) && !page.includes(`\`${name}\``))).toEqual([]);
    expect(page).toContain('`f1` to `f12`');
  });
});
