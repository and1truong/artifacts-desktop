// The snippets of a search are made only for what is shown. What a screen wants
// in one turn is asked for in one call.

import type { Hit, Part } from "../mygo.ts";

type Fetch = (query: string, ids: string[]) => Promise<readonly Hit[] | null>;

interface Waiting {
  id: string;
  resolve(parts: readonly Part[]): void;
  reject(error: unknown): void;
}

export function createSnippets(fetch: Fetch, later: (run: () => void) => void = (run) => setTimeout(run, 0)) {
  // By query.
  let waiting = new Map<string, Waiting[]>();

  const send = () => {
    const batch = waiting;
    waiting = new Map();
    for (const [query, asked] of batch) {
      fetch(query, [...new Set(asked.map((w) => w.id))]).then(
        (hits) => {
          const byId = new Map(hits?.map((hit) => [hit.artifactId, hit.snippet ?? []]));
          for (const w of asked) w.resolve(byId.get(w.id) ?? []);
        },
        (error: unknown) => {
          for (const w of asked) w.reject(error);
        },
      );
    }
  };

  /** The snippet of the artifact id for query, empty when it has none. */
  return (query: string, id: string): Promise<readonly Part[]> =>
    new Promise((resolve, reject) => {
      if (waiting.size === 0) later(send);
      const asked = waiting.get(query) ?? [];
      asked.push({ id, resolve, reject });
      waiting.set(query, asked);
    });
}
