import { HttpClient } from './http';
import type { KibotosClientOptions, RequestOptions } from './options';
import { BuildsResource } from './resources/builds';
import { EgressesResource } from './resources/egresses';
import { ExposuresResource } from './resources/exposures';
import { PacksResource } from './resources/packs';
import { RegistryResource } from './resources/registry';
import { ResolversResource } from './resources/resolvers';
import { TemplatesResource } from './resources/templates';
import { VolumesResource } from './resources/volumes';
import { WorkspacesResource } from './resources/workspaces';
import { ZonesResource } from './resources/zones';

/** A function of `@kibotos/sdk/api`. */
export type Operation = (options: never) => Promise<{ data: unknown }>;
/** What an operation takes: `path`, `query` and `body`, as far as it has them. */
export type OperationInput<T extends Operation> = Pick<
  NonNullable<Parameters<T>[0]>,
  Extract<keyof NonNullable<Parameters<T>[0]>, 'path' | 'query' | 'body'>
>;
/** What an operation answers with. */
export type OperationOutput<T extends Operation> = Exclude<Awaited<ReturnType<T>>['data'], undefined>;

/**
 * The client of the Kibotos API.
 *
 * @example
 * ```ts
 * import { Kibotos } from '@kibotos/sdk'
 *
 * const kibotos = new Kibotos() // reads KIBOTOS_API_KEY
 * const workspace = await kibotos.workspaces.create({ template: 'kibotos-coding' })
 * const { stdout } = await workspace.exec(['python3', '--version'])
 * await workspace.delete()
 * ```
 */
export class Kibotos {
  readonly workspaces: WorkspacesResource;
  readonly volumes: VolumesResource;
  readonly templates: TemplatesResource;
  readonly packs: PacksResource;
  readonly builds: BuildsResource;
  readonly exposures: ExposuresResource;
  readonly egresses: EgressesResource;
  readonly resolvers: ResolversResource;
  readonly zones: ZonesResource;
  readonly registry: RegistryResource;

  /** The URL of the API, ending in `/v1`. */
  readonly baseUrl: string;

  readonly #http: HttpClient;

  constructor(options: KibotosClientOptions = {}) {
    const http = new HttpClient(options);
    this.#http = http;
    this.baseUrl = http.baseUrl;
    this.workspaces = new WorkspacesResource(http);
    this.volumes = new VolumesResource(http);
    this.builds = new BuildsResource(http);
    this.templates = new TemplatesResource(http, this.builds);
    this.packs = new PacksResource(http, this.builds);
    this.exposures = new ExposuresResource(http);
    this.egresses = new EgressesResource(http);
    this.resolvers = new ResolversResource(http);
    this.zones = new ZonesResource(http);
    this.registry = new RegistryResource(http);
  }
  /**
   * Calls an operation of the API directly, for what has no method here yet, with the key, retries,
   * time limits and errors of this client. The operations and their types are in `@kibotos/sdk/api`.
   *
   * @example
   * ```ts
   * import { getVolume } from '@kibotos/sdk/api'
   *
   * const volume = await kibotos.call(getVolume, { path: { id: 'vol_...' } })
   * ```
   */
  call<T extends Operation>(operation: T, input: OperationInput<T>, opts?: RequestOptions): Promise<OperationOutput<T>> {
    return this.#http.call((base) => operation({ ...input, ...base } as never) as never, opts);
  }
}
