import { createRegistryCredential } from '../gen/v1/sdk.gen';
import type { HttpClient } from '../http';
import type { RequestOptions } from '../options';
import type { CreateRegistryCredentialRequest, RegistryCredential } from '../types';

/** The registry that holds the images of an organization's own templates and Packs. */
export class RegistryResource {
  readonly #http: HttpClient;

  /** @internal */
  constructor(http: HttpClient) {
    this.#http = http;
  }

  /** Issues a short-lived login that can push to one repository. */
  createCredential(body: CreateRegistryCredentialRequest, opts?: RequestOptions): Promise<RegistryCredential> {
    return this.#http.call((base) => createRegistryCredential({ ...base, body }), opts);
  }
}
