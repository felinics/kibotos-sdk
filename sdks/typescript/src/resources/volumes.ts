import {
  createVolume,
  deleteVolume,
  getVolume,
  listVolumes,
  resizeVolume,
  updateVolume,
  waitVolume,
} from '../gen/v1/sdk.gen';
import type { HttpClient } from '../http';
import type { RequestOptions } from '../options';
import { PageIterator, labelQuery } from '../pagination';
import type {
  CreateVolumeRequest,
  MultiZonePage,
  PaginationParams,
  ResizeVolumeRequest,
  UpdateVolumeRequest,
  Volume,
  VolumeStatus,
} from '../types';
import { waitForStatus, type WaitParams } from '../wait';

export interface ListVolumesParams extends PaginationParams {
  zone?: string;
  /** Only volumes that are attached to a workspace, or only those that are not. */
  attached?: boolean;
  labels?: Record<string, string>;
}

export type WaitVolumeParams = WaitParams<VolumeStatus>;

/** Storage that outlives the workspaces it is attached to. */
export class VolumesResource {
  readonly #http: HttpClient;

  /** @internal */
  constructor(http: HttpClient) {
    this.#http = http;
  }

  /** Returns while the volume is still being created; {@link wait} until it is `available`. */
  create(body: CreateVolumeRequest, opts?: RequestOptions): Promise<Volume> {
    return this.#http.call((base) => createVolume({ ...base, body }), opts);
  }

  list(params: ListVolumesParams = {}, opts?: RequestOptions): Promise<MultiZonePage<Volume>> {
    const { labels, ...query } = params;
    return this.#http.call((base) => listVolumes({ ...base, query: { ...query, ...labelQuery(labels) } }), opts);
  }

  iterate(params?: ListVolumesParams, opts?: RequestOptions): PageIterator<Volume> {
    return new PageIterator((page_token) => this.list({ ...params, page_token }, opts), params?.page_token);
  }

  get(id: string, opts?: RequestOptions): Promise<Volume> {
    return this.#http.call((base) => getVolume({ ...base, path: { id } }), opts);
  }

  /** Changes the name and labels. A `null` clears the name or removes the label. */
  update(id: string, body: UpdateVolumeRequest, opts?: RequestOptions): Promise<Volume> {
    return this.#http.call((base) => updateVolume({ ...base, path: { id }, body }), opts);
  }

  /** Grows the volume. {@link wait} until it is `available` again. */
  resize(id: string, body: ResizeVolumeRequest, opts?: RequestOptions): Promise<Volume> {
    return this.#http.call((base) => resizeVolume({ ...base, path: { id }, body }), opts);
  }

  /** Deletes the volume and its data. It must not be attached to a workspace. */
  delete(id: string, opts?: RequestOptions): Promise<Volume> {
    return this.#http.call((base) => deleteVolume({ ...base, path: { id } }), opts);
  }

  /** Waits until the volume has one of the statuses. */
  wait(id: string, params: WaitVolumeParams, opts?: RequestOptions): Promise<Volume> {
    return waitForStatus('volume', id, params, opts, (query, callOpts, budget) =>
      this.#http.call((base) => waitVolume({ ...base, path: { id }, query }), callOpts, budget),
    );
  }
}
