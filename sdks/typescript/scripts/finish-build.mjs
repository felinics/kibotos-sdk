// Checks what tsup has built: the package must work without any other package, in every runtime.
import { readFileSync, readdirSync, rmSync } from 'node:fs';
import { gzipSync } from 'node:zlib';
import ts from 'typescript';

const root = new URL('../', import.meta.url);
const dist = new URL('dist/', root);
const problems = [];

/** Every module a file refers to, and whether it is loaded only when it is needed. */
function findImports(name, text) {
  const source = ts.createSourceFile(name, text, ts.ScriptTarget.Latest, true);
  const imports = [];
  const visit = (node) => {
    let specifier;
    let lazy = false;
    if (ts.isImportDeclaration(node) || ts.isExportDeclaration(node)) specifier = node.moduleSpecifier;
    else if (ts.isImportTypeNode(node)) specifier = node.argument.literal;
    else if (ts.isExternalModuleReference(node)) specifier = node.expression;
    else if (ts.isModuleDeclaration(node) && ts.isStringLiteral(node.name)) specifier = node.name;
    else if (ts.isCallExpression(node)) {
      lazy = node.expression.kind === ts.SyntaxKind.ImportKeyword;
      if (lazy || node.expression.getText(source) === 'require') specifier = node.arguments[0];
    }
    if (specifier) imports.push({ module: ts.isStringLiteralLike(specifier) ? specifier.text : specifier.getText(source), lazy });
    ts.forEachChild(node, visit);
  };
  visit(source);
  for (const { fileName } of [...source.referencedFiles, ...source.typeReferenceDirectives]) {
    imports.push({ module: fileName, lazy: false });
  }
  return imports;
}

const names = readdirSync(dist).filter((name) => !name.endsWith('.json'));
const { exports } = JSON.parse(readFileSync(new URL('package.json', root), 'utf8'));
for (const path of JSON.stringify(exports).match(/\.\/dist\/[^"]+/g)) {
  if (!names.includes(path.slice('./dist/'.length))) problems.push(`package.json exports ${path}, which is missing`);
}
for (const name of names) {
  const text = readFileSync(new URL(name, dist), 'utf8');
  for (const { module, lazy } of findImports(name, text)) {
    // Declarations that several entries share are in files of their own.
    if (name.includes('.d.') && names.includes(module.replace(/^\.\//, '').replace(/\.(c?)js$/, '.d.$1ts'))) continue;
    // Files, sockets and ports need Node.js. Whoever does not use them must not have to have it.
    if (!(lazy && module.startsWith('node:'))) problems.push(`${name} refers to ${module}`);
  }
  // A name without an import would be `any` in the project of a user.
  if (name.includes('.d.') && /@connectrpc|@bufbuild/.test(text)) {
    problems.push(`${name} mentions types of a bundled package`);
  }
}

// The copy that tsup.config.ts made.
rmSync(new URL('.types', root), { recursive: true, force: true });

const licenses = readFileSync(new URL('THIRD_PARTY_LICENSES.md', root), 'utf8');
const bundled = new Set();
for (const name of readdirSync(dist).filter((name) => name.startsWith('metafile-'))) {
  const { inputs } = JSON.parse(readFileSync(new URL(name, dist), 'utf8'));
  for (const path of Object.keys(inputs)) {
    const match = /.*node_modules\/((?:@[^/]+\/)?[^/]+)\//.exec(path);
    if (match) bundled.add(match[1]);
  }
  rmSync(new URL(name, dist));
}
if (bundled.size === 0) problems.push('it is not known which packages were bundled');
for (const name of bundled) {
  if (!licenses.includes(`\`${name}\``)) problems.push(`THIRD_PARTY_LICENSES.md does not name ${name}`);
}

if (problems.length > 0) {
  console.error(`The build is not usable:\n${problems.map((problem) => `- ${problem}`).join('\n')}`);
  process.exit(1);
}
const size = gzipSync(readFileSync(new URL('index.js', dist)), { level: 9 }).byteLength;
console.log(`No dependencies left; bundled: ${[...bundled].join(', ')}; index.js is ${Math.round(size / 1024)} KB with gzip`);
