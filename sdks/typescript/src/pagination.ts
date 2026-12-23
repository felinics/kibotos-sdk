import { KibotosError } from './errors';
import type { MultiZonePage, Page } from './types';

/** Walks all pages of a list. */
export class PageIterator<T> implements AsyncIterable<T> {
  /**
   * Zones that did not answer so far. What they hold is missing from the items, so check it after
   * the loop when the list has to be complete.
   */
  readonly unavailableZones: string[] = [];

  readonly #fetchPage: (pageToken: string | undefined) => Promise<Page<T> | MultiZonePage<T>>;
  readonly #firstPageToken: string | undefined;

  /** @internal */
  constructor(
    fetchPage: (pageToken: string | undefined) => Promise<Page<T> | MultiZonePage<T>>,
    firstPageToken?: string,
  ) {
    this.#fetchPage = fetchPage;
    this.#firstPageToken = firstPageToken;
  }

  async *[Symbol.asyncIterator](): AsyncIterator<T, void, undefined> {
    const seen = new Set([this.#firstPageToken]);
    let pageToken = this.#firstPageToken;
    while (true) {
      const page = await this.#fetchPage(pageToken);
      for (const zone of 'unavailable_zones' in page ? page.unavailable_zones ?? [] : []) {
        if (!this.unavailableZones.includes(zone)) this.unavailableZones.push(zone);
      }
      yield* page.data;
      const next = page.next_page_token;
      if (!next) return;
      // Also when it is not the last one: A, B, A would never end either.
      if (seen.has(next)) throw new KibotosError('The API returned a page token twice, so the list is incomplete');
      seen.add(next);
      pageToken = next;
    }
  }
}

/** The query of a label filter: `{ team: 'ml' }` is `label.team=ml`. */
export function labelQuery(labels: Record<string, string> | undefined): Record<string, string> {
  return Object.fromEntries(
    Object.entries(labels ?? {}).map(([key, value]) => [`label.${encodeURIComponent(key)}`, value]),
  );
}
