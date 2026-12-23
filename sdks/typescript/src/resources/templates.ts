import {
  createTemplate,
  createTemplateRevision,
  deleteTemplate,
  deleteTemplateRevision,
  deleteTemplateTag,
  getTemplate,
  getTemplateRevision,
  listTemplateRevisions,
  listTemplates,
  setTemplateTag,
} from '../gen/v1/sdk.gen';
import type { HttpClient } from '../http';
import type { RequestOptions } from '../options';
import { PageIterator } from '../pagination';
import type {
  CatalogOwner,
  CreateTemplateRequest,
  CreateTemplateRevisionRequest,
  MultiZonePage,
  Page,
  PaginationParams,
  SetTemplateTagRequest,
  Template,
  TemplateRevision,
  TemplateTag,
  TemplateWithRevision,
} from '../types';
import type { BuildOptions, BuildParams, BuildsResource } from './builds';

export interface ListTemplatesParams extends PaginationParams {
  /** Templates of the platform, or those of the organization. */
  owner?: CatalogOwner;
  zone?: string;
}

/** The images workspaces start from. */
export class TemplatesResource {
  readonly #http: HttpClient;
  readonly #builds: BuildsResource;

  /** @internal */
  constructor(http: HttpClient, builds: BuildsResource) {
    this.#http = http;
    this.#builds = builds;
  }

  /**
   * Builds a template from a directory with a Containerfile, an archive of one, or an image, and
   * registers it. Give `revision_of` to add a revision to a template there is. If the build fails,
   * an {@link UnexpectedStatusError} says why.
   */
  async build(params: BuildParams, opts: BuildOptions = {}): Promise<TemplateWithRevision> {
    const { result } = await this.#builds.run('template', params, opts);
    const { id, revision } = result!;
    const [template, templateRevision] = await Promise.all([
      this.get(id, { signal: opts.signal }),
      this.getRevision(id, revision, { signal: opts.signal }),
    ]);
    return { ...template, revision: templateRevision };
  }

  /** Registers an image that is in the registry, together with a first revision. */
  create(body: CreateTemplateRequest, opts?: RequestOptions): Promise<TemplateWithRevision> {
    return this.#http.call((base) => createTemplate({ ...base, body }), opts);
  }

  list(params?: ListTemplatesParams, opts?: RequestOptions): Promise<MultiZonePage<Template>> {
    return this.#http.call((base) => listTemplates({ ...base, query: params }), opts);
  }

  iterate(params?: ListTemplatesParams, opts?: RequestOptions): PageIterator<Template> {
    return new PageIterator((page_token) => this.list({ ...params, page_token }, opts), params?.page_token);
  }

  get(id: string, opts?: RequestOptions): Promise<Template> {
    return this.#http.call((base) => getTemplate({ ...base, path: { id } }), opts);
  }

  /** Deletes the template. Its revisions have to be deleted before. */
  async delete(id: string, opts?: RequestOptions): Promise<void> {
    await this.#http.call((base) => deleteTemplate({ ...base, path: { id } }), opts);
  }

  /** Registers another image as a new revision and moves the tags to it. */
  createRevision(id: string, body: CreateTemplateRevisionRequest, opts?: RequestOptions): Promise<TemplateRevision> {
    return this.#http.call((base) => createTemplateRevision({ ...base, path: { id }, body }), opts);
  }

  listRevisions(id: string, params?: PaginationParams, opts?: RequestOptions): Promise<Page<TemplateRevision>> {
    return this.#http.call((base) => listTemplateRevisions({ ...base, path: { id }, query: params }), opts);
  }

  iterateRevisions(id: string, params?: PaginationParams, opts?: RequestOptions): PageIterator<TemplateRevision> {
    return new PageIterator(
      (page_token) => this.listRevisions(id, { ...params, page_token }, opts),
      params?.page_token,
    );
  }

  getRevision(id: string, revisionId: string, opts?: RequestOptions): Promise<TemplateRevision> {
    return this.#http.call(
      (base) => getTemplateRevision({ ...base, path: { id, revision_id: revisionId } }),
      opts,
    );
  }

  /** Deletes a revision that no tag and no workspace refers to. */
  async deleteRevision(id: string, revisionId: string, opts?: RequestOptions): Promise<void> {
    await this.#http.call(
      (base) => deleteTemplateRevision({ ...base, path: { id, revision_id: revisionId } }),
      opts,
    );
  }

  /** Creates the tag with `expect_absent`, or moves it with `expected_revision`. */
  setTag(id: string, tag: string, body: SetTemplateTagRequest, opts?: RequestOptions): Promise<TemplateTag> {
    return this.#http.call((base) => setTemplateTag({ ...base, path: { id, tag }, body }), opts);
  }

  /** Deletes the tag if it still points to `expectedRevision`. */
  async deleteTag(id: string, tag: string, expectedRevision: string, opts?: RequestOptions): Promise<void> {
    await this.#http.call(
      (base) => deleteTemplateTag({ ...base, path: { id, tag }, query: { expected_revision: expectedRevision } }),
      opts,
    );
  }
}
