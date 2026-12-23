import { listZones } from '../gen/v1/sdk.gen';
import type { HttpClient } from '../http';
import type { RequestOptions } from '../options';
import { PageIterator } from '../pagination';
import type { Page, PaginationParams, Zone } from '../types';

export type ListZonesParams = PaginationParams;

/** The zones the organization can use. */
export class ZonesResource {
  readonly #http: HttpClient;

  /** @internal */
  constructor(http: HttpClient) {
    this.#http = http;
  }

  list(params?: ListZonesParams, opts?: RequestOptions): Promise<Page<Zone>> {
    return this.#http.call((base) => listZones({ ...base, query: params }), opts);
  }

  iterate(params?: ListZonesParams, opts?: RequestOptions): PageIterator<Zone> {
    return new PageIterator((page_token) => this.list({ ...params, page_token }, opts), params?.page_token);
  }
}
