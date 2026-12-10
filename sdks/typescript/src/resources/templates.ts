import type { HttpClient } from '../http';
import { buildQueryParams, paginate } from '../pagination';
import type {
  CreateTemplateRequest,
  CreateTemplateResponse,
  CreateTemplateRevisionRequest,
  SetTemplateTagRequest,
  TemplateTag,
  ListTemplateRevisionsParams,
  ListTemplatesParams,
  MultiZonePage,
  Page,
  RequestOptions,
  Template,
  TemplateRevision,
} from '../types';

export class TemplatesResource {
  constructor(private readonly http: HttpClient) {}

  /**
   * Lists templates across zones.
   * `GET /v1/templates`
   */
  list(params?: ListTemplatesParams, opts?: RequestOptions): Promise<MultiZonePage<Template>> {
    return this.http.request<MultiZonePage<Template>>({
      method: 'GET',
      path: '/templates',
      query: buildQueryParams({
        owner: params?.owner,
        zone: params?.zone,
        limit: params?.limit,
        page_token: params?.page_token,
      }),
      opts,
    });
  }

  /**
   * Auto-paginates across all templates matching `params`.
   */
  iterate(params?: ListTemplatesParams, opts?: RequestOptions): AsyncIterable<Template> {
    return paginate(
      (pageToken) =>
        this.list(
          {
            ...params,
            page_token: pageToken,
          },
          opts,
        ),
      params?.page_token,
    );
  }

  /**
   * Retrieves a template by ID.
   * `GET /v1/templates/{id}`
   */
  get(id: string, opts?: RequestOptions): Promise<Template> {
    return this.http.request<Template>({
      method: 'GET',
      path: `/templates/${encodeURIComponent(id)}`,
      opts,
    });
  }

  /**
   * Lists revisions for a template.
   * `GET /v1/templates/{id}/revisions`
   */
  listRevisions(
    id: string,
    params?: ListTemplateRevisionsParams,
    opts?: RequestOptions,
  ): Promise<Page<TemplateRevision>> {
    return this.http.request<Page<TemplateRevision>>({
      method: 'GET',
      path: `/templates/${encodeURIComponent(id)}/revisions`,
      query: buildQueryParams({
        limit: params?.limit,
        page_token: params?.page_token,
      }),
      opts,
    });
  }

  /**
   * Retrieves a specific template revision.
   * `GET /v1/templates/{id}/revisions/{revision_id}`
   */
  getRevision(id: string, revisionId: string, opts?: RequestOptions): Promise<TemplateRevision> {
    return this.http.request<TemplateRevision>({
      method: 'GET',
      path: `/templates/${encodeURIComponent(id)}/revisions/${encodeURIComponent(revisionId)}`,
      opts,
    });
  }

  create(body: CreateTemplateRequest, opts?: RequestOptions): Promise<CreateTemplateResponse> {
    return this.http.request({ method: 'POST', path: '/templates', body, opts });
  }

  delete(id: string, opts?: RequestOptions): Promise<void> {
    return this.http.request({ method: 'DELETE', generateIdempotencyKey: true, path: `/templates/${encodeURIComponent(id)}`, opts });
  }

  createRevision(id: string, body: CreateTemplateRevisionRequest, opts?: RequestOptions): Promise<TemplateRevision> {
    return this.http.request({ method: 'POST', path: `/templates/${encodeURIComponent(id)}/revisions`, body, opts });
  }

  deleteRevision(id: string, revisionId: string, opts?: RequestOptions): Promise<void> {
    const path = `/templates/${encodeURIComponent(id)}/revisions/${encodeURIComponent(revisionId)}`;
    return this.http.request({ method: 'DELETE', generateIdempotencyKey: true, path, opts });
  }

  setTag(id: string, tag: string, body: SetTemplateTagRequest, opts?: RequestOptions): Promise<TemplateTag> {
    const path = `/templates/${encodeURIComponent(id)}/tags/${encodeURIComponent(tag)}`;
    return this.http.request({ method: 'PUT', generateIdempotencyKey: true, path, body, opts });
  }

  deleteTag(id: string, tag: string, expectedRevision: string, opts?: RequestOptions): Promise<void> {
    const path = `/templates/${encodeURIComponent(id)}/tags/${encodeURIComponent(tag)}`;
    return this.http.request({ method: 'DELETE', generateIdempotencyKey: true, path, query: buildQueryParams({ expected_revision: expectedRevision }), opts });
  }
}
