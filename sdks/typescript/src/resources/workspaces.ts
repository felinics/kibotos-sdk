import { createWorkspace, getWorkspace, listWorkspaces } from '../gen/v1/sdk.gen';
import type { HttpClient } from '../http';
import type { RequestOptions } from '../options';
import { PageIterator, labelQuery } from '../pagination';
import type {
  CreateWorkspaceRequest,
  GuestCondition,
  MultiZonePage,
  PaginationParams,
  WorkspaceData,
  WorkspaceStatus,
} from '../types';
import { Workspace, type WorkspaceWaitOptions } from '../workspace';

export interface ListWorkspacesParams extends PaginationParams {
  status?: WorkspaceStatus;
  guest_condition?: GuestCondition;
  zone?: string;
  labels?: Record<string, string>;
}

/** Creates and finds workspaces. What can be done with one is on {@link Workspace}. */
export class WorkspacesResource {
  readonly #http: HttpClient;

  /** @internal */
  constructor(http: HttpClient) {
    this.#http = http;
  }

  /**
   * Creates a workspace and waits until it is available. If it fails, an
   * {@link UnexpectedStatusError} says why.
   */
  async create(body: CreateWorkspaceRequest, opts?: WorkspaceWaitOptions): Promise<Workspace> {
    const template = typeof body.template === 'string' ? { id: body.template } : body.template;
    const data = await this.#http.call((base) => createWorkspace({ ...base, body: { ...body, template } }), opts);
    return this.#handle(data).settle('available', opts);
  }

  async list(params: ListWorkspacesParams = {}, opts?: RequestOptions): Promise<MultiZonePage<Workspace>> {
    const { labels, ...query } = params;
    const page = await this.#http.call(
      (base) => listWorkspaces({ ...base, query: { ...query, ...labelQuery(labels) } }),
      opts,
    );
    return { ...page, data: page.data.map((data) => this.#handle(data)) };
  }

  iterate(params?: ListWorkspacesParams, opts?: RequestOptions): PageIterator<Workspace> {
    return new PageIterator((page_token) => this.list({ ...params, page_token }, opts), params?.page_token);
  }

  async get(id: string, opts?: RequestOptions): Promise<Workspace> {
    return this.#handle(await this.#http.call((base) => getWorkspace({ ...base, path: { id } }), opts));
  }

  /**
   * A workspace by its ID without a request. All methods work; the fields can be read after
   * `refresh()`.
   */
  ref(id: string): Workspace {
    return new Workspace(this.#http, id);
  }

  #handle(data: WorkspaceData): Workspace {
    return new Workspace(this.#http, data.id, data);
  }
}
