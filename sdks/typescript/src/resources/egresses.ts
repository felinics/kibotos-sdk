import {
  createEgress,
  deleteEgress,
  getEgress,
  listEgresses,
  replaceEgress,
  updateEgress,
} from '../gen/v1/sdk.gen';
import type { HttpClient } from '../http';
import type { RequestOptions } from '../options';
import { PageIterator, labelQuery } from '../pagination';
import type {
  CreateEgressRequest,
  Egress,
  MultiZonePage,
  PaginationParams,
  ReplaceEgressRequest,
  UpdateEgressRequest,
} from '../types';

export interface ListEgressesParams extends PaginationParams {
  zone?: string;
  labels?: Record<string, string>;
}

/** Outbound proxies that workspaces can send selected traffic through. */
export class EgressesResource {
  readonly #http: HttpClient;

  /** @internal */
  constructor(http: HttpClient) {
    this.#http = http;
  }

  create(body: CreateEgressRequest, opts?: RequestOptions): Promise<Egress> {
    return this.#http.call((base) => createEgress({ ...base, body }), opts);
  }

  list(params: ListEgressesParams = {}, opts?: RequestOptions): Promise<MultiZonePage<Egress>> {
    const { labels, ...query } = params;
    return this.#http.call((base) => listEgresses({ ...base, query: { ...query, ...labelQuery(labels) } }), opts);
  }

  iterate(params?: ListEgressesParams, opts?: RequestOptions): PageIterator<Egress> {
    return new PageIterator((page_token) => this.list({ ...params, page_token }, opts), params?.page_token);
  }

  get(id: string, opts?: RequestOptions): Promise<Egress> {
    return this.#http.call((base) => getEgress({ ...base, path: { id } }), opts);
  }

  /** Replaces the endpoint and its settings. Secrets are never returned, so pass them again. */
  replace(id: string, body: ReplaceEgressRequest, opts?: RequestOptions): Promise<Egress> {
    return this.#http.call((base) => replaceEgress({ ...base, path: { id }, body }), opts);
  }

  /** Changes the name and labels. A `null` clears the name or removes the label. */
  update(id: string, body: UpdateEgressRequest, opts?: RequestOptions): Promise<Egress> {
    return this.#http.call((base) => updateEgress({ ...base, path: { id }, body }), opts);
  }

  /** Fails with `resource_in_use` while the network policy of a workspace refers to it. */
  async delete(id: string, opts?: RequestOptions): Promise<void> {
    await this.#http.call((base) => deleteEgress({ ...base, path: { id } }), opts);
  }
}
