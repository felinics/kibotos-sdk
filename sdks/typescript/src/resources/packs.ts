import {
  createPack,
  createPackRevision,
  deletePack,
  deletePackRevision,
  deletePackTag,
  getPack,
  getPackRevision,
  listPacks,
  setPackTag,
} from '../gen/v1/sdk.gen';
import type { HttpClient } from '../http';
import type { RequestOptions } from '../options';
import { PageIterator } from '../pagination';
import type {
  CreatePackRequest,
  CreatePackRevisionRequest,
  MultiZonePage,
  Pack,
  PackRevision,
  PackTag,
  PaginationParams,
  SetPackTagRequest,
} from '../types';
import type { BuildOptions, BuildParams, BuildsResource } from './builds';

/** A Pack and the revision a build made. */
export interface PackWithRevision extends Pack {
  revision: PackRevision;
}

export interface ListPacksParams extends PaginationParams {
  zone?: string;
}

/** Tools that can be added to a workspace, such as a language runtime or a desktop. */
export class PacksResource {
  readonly #http: HttpClient;
  readonly #builds: BuildsResource;

  /** @internal */
  constructor(http: HttpClient, builds: BuildsResource) {
    this.#http = http;
    this.#builds = builds;
  }

  /**
   * Builds a Pack from a directory with a Containerfile, an archive of one, or an image, and
   * registers it. Give `revision_of` to add a revision to a Pack there is. If the build fails, an
   * {@link UnexpectedStatusError} says why.
   */
  async build(params: BuildParams, opts: BuildOptions = {}): Promise<PackWithRevision> {
    const { result } = await this.#builds.run('pack', params, opts);
    const { id, revision } = result!;
    const [pack, packRevision] = await Promise.all([
      this.get(id, { signal: opts.signal }),
      this.getRevision(id, revision, { signal: opts.signal }),
    ]);
    return { ...pack, revision: packRevision };
  }

  /** Registers an image that is in the registry, together with a first revision. */
  create(body: CreatePackRequest, opts?: RequestOptions): Promise<PackRevision> {
    return this.#http.call((base) => createPack({ ...base, body }), opts);
  }

  list(params?: ListPacksParams, opts?: RequestOptions): Promise<MultiZonePage<Pack>> {
    return this.#http.call((base) => listPacks({ ...base, query: params }), opts);
  }

  iterate(params?: ListPacksParams, opts?: RequestOptions): PageIterator<Pack> {
    return new PageIterator((page_token) => this.list({ ...params, page_token }, opts), params?.page_token);
  }

  get(id: string, opts?: RequestOptions): Promise<Pack> {
    return this.#http.call((base) => getPack({ ...base, path: { id } }), opts);
  }

  /** Deletes the Pack. Its revisions have to be deleted before. */
  async delete(id: string, opts?: RequestOptions): Promise<void> {
    await this.#http.call((base) => deletePack({ ...base, path: { id } }), opts);
  }

  /** Registers another image as a new revision and moves the tags to it. */
  createRevision(id: string, body: CreatePackRevisionRequest, opts?: RequestOptions): Promise<PackRevision> {
    return this.#http.call((base) => createPackRevision({ ...base, path: { id }, body }), opts);
  }

  getRevision(id: string, revisionId: string, opts?: RequestOptions): Promise<PackRevision> {
    return this.#http.call(
      (base) => getPackRevision({ ...base, path: { id, revision_id: revisionId } }),
      opts,
    );
  }

  /** Deletes a revision that no tag and no workspace refers to. */
  async deleteRevision(id: string, revisionId: string, opts?: RequestOptions): Promise<void> {
    await this.#http.call(
      (base) => deletePackRevision({ ...base, path: { id, revision_id: revisionId } }),
      opts,
    );
  }

  /** Creates the tag with `expect_absent`, or moves it with `expected_revision`. */
  setTag(id: string, tag: string, body: SetPackTagRequest, opts?: RequestOptions): Promise<PackTag> {
    return this.#http.call((base) => setPackTag({ ...base, path: { id, tag }, body }), opts);
  }

  /** Deletes the tag if it still points to `expectedRevision`. */
  async deleteTag(id: string, tag: string, expectedRevision: string, opts?: RequestOptions): Promise<void> {
    await this.#http.call(
      (base) => deletePackTag({ ...base, path: { id, tag }, query: { expected_revision: expectedRevision } }),
      opts,
    );
  }
}
