import type { HttpClient } from '../http';
import type { CreateRegistryCredentialRequest, RegistryCredential, RequestOptions } from '../types';

export class RegistryResource {
  constructor(private readonly http: HttpClient) {}

  /** Issues a credential that pushes to a single repository. */
  createCredential(body: CreateRegistryCredentialRequest, opts?: RequestOptions): Promise<RegistryCredential> {
    return this.http.request({ method: 'POST', path: '/registry/credentials', body, opts });
  }
}
