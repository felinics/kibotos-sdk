/** What the end-to-end tests know about the deployment they run against. */
import {
  BuildsResource,
  EgressesResource,
  ExposuresResource,
  FileWatcher,
  Kibotos,
  PacksResource,
  PageIterator,
  PortForward,
  Process,
  RegistryResource,
  ResolversResource,
  Session,
  TemplatesResource,
  VolumesResource,
  Workspace,
  WorkspaceDesktop,
  WorkspaceFiles,
  WorkspacesResource,
  ZonesResource,
  isNotFound,
} from '@kibotos/sdk';
import type { TestContext } from 'vitest';

const { env } = process;

if (!env['KIBOTOS_API_URL'] || !env['KIBOTOS_API_KEY']) {
  throw new Error('Set KIBOTOS_API_URL and KIBOTOS_API_KEY, or run `pnpm test:conformance`');
}

/** The control API of the conformance server; a real deployment has none. */
export const controlUrl = env['KIBOTOS_CONTROL_URL'];

export const settings = {
  template: env['KIBOTOS_E2E_TEMPLATE'] ?? 'kibotos-coding',
  /** An image in the registry of the default zone for a template, as `<repository>@sha256:<digest>`. */
  templateImage: env['KIBOTOS_E2E_TEMPLATE_IMAGE'] ?? (controlUrl ? `prefix/app@sha256:${'ab'.repeat(32)}` : undefined),
  /**
   * The same for a Pack. It needs the label `app.kibotos.pack.schema=v1`, with which an image is
   * refused as a template.
   */
  packImage: env['KIBOTOS_E2E_PACK_IMAGE'] ?? (controlUrl ? `prefix/pack@sha256:${'cd'.repeat(32)}` : undefined),
  /** The reference of an image for a Pack that a build can pull. */
  packSource: env['KIBOTOS_E2E_PACK_SOURCE'] ?? (controlUrl ? 'registry.example.com/pack:1' : undefined),
};

export const kibotos = new Kibotos({ apiKey: env['KIBOTOS_API_KEY'], baseUrl: env['KIBOTOS_API_URL'] });

/** Everything the tests create has this in its name or labels. */
export const run = `sdk-ts-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 6)}`;
export const labels = { 'kibotos-sdk-e2e': run };

export const log = (message: string): void => {
  process.stderr.write(`[e2e] ${message}\n`);
};

// --- Cleaning up ---

const cleanups: { name: string; run: () => Promise<unknown> }[] = [];

/** Removes something at the end, also after a failure. What is gone already is fine. */
export function atTheEnd(name: string, run: () => Promise<unknown>): void {
  cleanups.push({ name, run });
}

/** Deletes a template or Pack of the organization with its tags and revisions, which have to go first. */
export async function removeCatalogItem(kind: 'templates' | 'packs', id: string): Promise<void> {
  const resource = kibotos[kind];
  const { tags } = await resource.get(id);
  for (const [tag, revision] of Object.entries(tags)) await resource.deleteTag(id, tag, revision);
  const revisions = new Set(Object.values(tags));
  if (kind === 'templates') for await (const revision of kibotos.templates.iterateRevisions(id)) revisions.add(revision.id);
  for (const revision of revisions) await resource.deleteRevision(id, revision);
  await resource.delete(id);
}

/** Cancels a build, unless it has ended. */
export async function cancelBuild(id: string): Promise<void> {
  const { status } = await kibotos.builds.get(id);
  if (!['succeeded', 'failed', 'canceled'].includes(status)) await kibotos.builds.cancel(id);
}

/** Tries again while something else still uses it. */
export async function removeWhenFree(remove: () => Promise<unknown>): Promise<void> {
  // The API says at once that something is in use, and a workspace is gone in less than a minute.
  const deadline = Date.now() + (controlUrl ? 5_000 : 90_000);
  for (let delay = 200; ; delay = Math.min(delay * 2, 5_000)) {
    try {
      await remove();
      return;
    } catch (error) {
      if (isNotFound(error)) return;
      if (Date.now() > deadline) throw error;
      await new Promise((resolve) => setTimeout(resolve, delay));
    }
  }
}

export async function cleanUp(): Promise<void> {
  const left: string[] = [];
  // The last thing first: it may use the ones before.
  for (const { name, run } of cleanups.splice(0).reverse()) {
    await removeWhenFree(run).catch((error: unknown) => left.push(`${name}: ${String(error)}`));
  }
  // What a test created and did not get to know, for example because the answer was lost.
  for await (const workspace of kibotos.workspaces.iterate({ labels })) {
    if (['deleting', 'deleted'].includes(workspace.status)) continue;
    await removeWhenFree(() => workspace.delete()).catch((error: unknown) => left.push(`${workspace.id}: ${String(error)}`));
  }
  if (left.length > 0) throw new Error(`Not removed:\n${left.join('\n')}`);
}

// --- Every public method ---

const CLASSES = {
  BuildsResource,
  EgressesResource,
  ExposuresResource,
  FileWatcher,
  PacksResource,
  PageIterator,
  PortForward,
  Process,
  RegistryResource,
  ResolversResource,
  Session,
  TemplatesResource,
  VolumesResource,
  Workspace,
  WorkspaceDesktop,
  WorkspaceFiles,
  WorkspacesResource,
  ZonesResource,
};
/** Not public, although other files of the SDK call them. */
const INTERNAL = new Set(['BuildsResource.run', 'Workspace.settle']);

const methods = new Set<string>();
const called = new Set<string>();
const excused = new Map<string, string>();

for (const [className, type] of Object.entries(CLASSES)) {
  const prototype = type.prototype as object;
  for (const [name, descriptor] of Object.entries(Object.getOwnPropertyDescriptors(prototype))) {
    const id = `${className}.${name}`;
    const original = descriptor.value as unknown;
    if (name === 'constructor' || typeof original !== 'function' || INTERNAL.has(id)) continue;
    methods.add(id);
    Object.defineProperty(prototype, name, {
      ...descriptor,
      value(this: unknown, ...args: unknown[]): unknown {
        called.add(id);
        return Reflect.apply(original, this, args) as unknown;
      },
    });
  }
}

/** The methods no test has called, except those of skipped tests. */
export function missedMethods(): string[] {
  return [...methods].filter((name) => !called.has(name) && !excused.has(name));
}

export function reportMethods(): void {
  const skipped = [...excused].filter(([name]) => !called.has(name));
  log(`${[...methods].filter((name) => called.has(name)).length} of ${methods.size} public methods called`);
  for (const [name, reason] of skipped) log(`not called: ${name}: ${reason}`);
}

/** Skips a test and says why. `without` names the methods that stay untested because of it. */
export function skip(context: TestContext, reason: string, without: string[] = []): never {
  for (const name of without) {
    const names = name.endsWith('.*') ? [...methods].filter((method) => method.startsWith(name.slice(0, -1))) : [name];
    for (const method of names) {
      if (!methods.has(method)) throw new Error(`There is no method ${method}`);
      excused.set(method, reason);
    }
  }
  log(`SKIPPED: ${context.task.name}: ${reason}`);
  return context.skip(reason);
}
