import { getExposure, listExposures, revokeExposure } from '../gen/v1/sdk.gen';
import type { HttpClient } from '../http';
import type { RequestOptions } from '../options';
import { PageIterator } from '../pagination';
import type { Exposure, Page, PaginationParams } from '../types';

export interface ListExposuresParams extends PaginationParams {
  /** Also list exposures that were revoked. */
  include_revoked?: boolean;
}

/** Public HTTPS addresses of workspace ports. `workspace.expose()` creates one. */
export class ExposuresResource {
  readonly #http: HttpClient;

  /** @internal */
  constructor(http: HttpClient) {
    this.#http = http;
  }

  list(workspaceId: string, params?: ListExposuresParams, opts?: RequestOptions): Promise<Page<Exposure>> {
    return this.#http.call((base) => listExposures({ ...base, path: { id: workspaceId }, query: params }), opts);
  }

  iterate(workspaceId: string, params?: ListExposuresParams, opts?: RequestOptions): PageIterator<Exposure> {
    return new PageIterator(
      (page_token) => this.list(workspaceId, { ...params, page_token }, opts),
      params?.page_token,
    );
  }

  get(workspaceId: string, exposureId: string, opts?: RequestOptions): Promise<Exposure> {
    return this.#http.call(
      (base) => getExposure({ ...base, path: { id: workspaceId, exposure_id: exposureId } }),
      opts,
    );
  }

  /** Revoking an exposure again succeeds. */
  revoke(workspaceId: string, exposureId: string, opts?: RequestOptions): Promise<Exposure> {
    return this.#http.call(
      (base) => revokeExposure({ ...base, path: { id: workspaceId, exposure_id: exposureId } }),
      opts,
    );
  }
}
