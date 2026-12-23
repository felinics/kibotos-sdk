import { HttpClient } from './http';
import type { KibotosClientOptions } from './options';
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

/**
 * The client of the Kibotos API.
 *
 * @example
 * ```ts
 * import { Kibotos } from '@kibotos/sdk'
 *
 * const kibotos = new Kibotos() // reads KIBOTOS_API_KEY
 * const workspace = await kibotos.workspaces.create({ template: 'python-3.12' })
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

  constructor(options: KibotosClientOptions = {}) {
    const http = new HttpClient(options);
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
}
