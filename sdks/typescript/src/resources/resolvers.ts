import {
  createResolver,
  deleteResolver,
  getResolver,
  listResolvers,
  replaceResolver,
  updateResolver,
} from '../gen/v1/sdk.gen';
import type { HttpClient } from '../http';
import type { RequestOptions } from '../options';
import { PageIterator, labelQuery } from '../pagination';
import type {
  CreateResolverRequest,
  MultiZonePage,
  PaginationParams,
  ReplaceResolverRequest,
  Resolver,
  UpdateResolverRequest,
} from '../types';

export interface ListResolversParams extends PaginationParams {
  zone?: string;
  labels?: Record<string, string>;
}

/** DNS servers that workspaces can use instead of the default. */
export class ResolversResource {
  readonly #http: HttpClient;

  /** @internal */
  constructor(http: HttpClient) {
    this.#http = http;
  }

  create(body: CreateResolverRequest, opts?: RequestOptions): Promise<Resolver> {
    return this.#http.call((base) => createResolver({ ...base, body }), opts);
  }

  list(params: ListResolversParams = {}, opts?: RequestOptions): Promise<MultiZonePage<Resolver>> {
    const { labels, ...query } = params;
    return this.#http.call((base) => listResolvers({ ...base, query: { ...query, ...labelQuery(labels) } }), opts);
  }

  iterate(params?: ListResolversParams, opts?: RequestOptions): PageIterator<Resolver> {
    return new PageIterator((page_token) => this.list({ ...params, page_token }, opts), params?.page_token);
  }

  get(id: string, opts?: RequestOptions): Promise<Resolver> {
    return this.#http.call((base) => getResolver({ ...base, path: { id } }), opts);
  }

  /** Replaces the protocol and address. */
  replace(id: string, body: ReplaceResolverRequest, opts?: RequestOptions): Promise<Resolver> {
    return this.#http.call((base) => replaceResolver({ ...base, path: { id }, body }), opts);
  }

  /** Changes the name and labels. A `null` clears the name or removes the label. */
  update(id: string, body: UpdateResolverRequest, opts?: RequestOptions): Promise<Resolver> {
    return this.#http.call((base) => updateResolver({ ...base, path: { id }, body }), opts);
  }

  /** Fails with `resource_in_use` while the network policy of a workspace refers to it. */
  async delete(id: string, opts?: RequestOptions): Promise<void> {
    await this.#http.call((base) => deleteResolver({ ...base, path: { id } }), opts);
  }
}
