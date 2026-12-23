import type { HttpClient } from '../http';
import { buildQueryParams } from '../pagination';
import type {
  CreatePackRequest,
  CreatePackRevisionRequest,
  ListPacksParams,
  MultiZonePage,
  Pack,
  PackRevision,
  PackTag,
  RequestOptions,
  SetPackTagRequest,
} from '../types';

export class PacksResource {
  constructor(private readonly http: HttpClient) {}

  list(params?: ListPacksParams, opts?: RequestOptions): Promise<MultiZonePage<Pack>> {
    return this.http.request({ method: 'GET', path: '/packs', query: buildQueryParams({ ...params }), opts });
  }

  get(id: string, opts?: RequestOptions): Promise<Pack> {
    return this.http.request({ method: 'GET', path: `/packs/${encodeURIComponent(id)}`, opts });
  }

  getRevision(id: string, revisionId: string, opts?: RequestOptions): Promise<PackRevision> {
    return this.http.request({
      method: 'GET',
      path: `/packs/${encodeURIComponent(id)}/revisions/${encodeURIComponent(revisionId)}`,
      opts,
    });
  }

  /** Publishes an organization Pack and returns its first revision. The ID of the Pack is in `pack_id`. */
  create(body: CreatePackRequest, opts?: RequestOptions): Promise<PackRevision> {
    return this.http.request({ method: 'POST', path: '/packs', body, opts });
  }

  /** Deletes an organization Pack that has no revisions left. */
  delete(id: string, opts?: RequestOptions): Promise<void> {
    return this.http.request({ method: 'DELETE', generateIdempotencyKey: true, path: `/packs/${encodeURIComponent(id)}`, opts });
  }

  createRevision(id: string, body: CreatePackRevisionRequest, opts?: RequestOptions): Promise<PackRevision> {
    return this.http.request({ method: 'POST', path: `/packs/${encodeURIComponent(id)}/revisions`, body, opts });
  }

  /** Deletes a revision that no tag and no workspace refers to. */
  deleteRevision(id: string, revisionId: string, opts?: RequestOptions): Promise<void> {
    const path = `/packs/${encodeURIComponent(id)}/revisions/${encodeURIComponent(revisionId)}`;
    return this.http.request({ method: 'DELETE', generateIdempotencyKey: true, path, opts });
  }

  setTag(id: string, tag: string, body: SetPackTagRequest, opts?: RequestOptions): Promise<PackTag> {
    const path = `/packs/${encodeURIComponent(id)}/tags/${encodeURIComponent(tag)}`;
    return this.http.request({ method: 'PUT', generateIdempotencyKey: true, path, body, opts });
  }

  deleteTag(id: string, tag: string, expectedRevision: string, opts?: RequestOptions): Promise<void> {
    const path = `/packs/${encodeURIComponent(id)}/tags/${encodeURIComponent(tag)}`;
    return this.http.request({ method: 'DELETE', generateIdempotencyKey: true, path, query: buildQueryParams({ expected_revision: expectedRevision }), opts });
  }
}
