// What the command palette lists for what is typed, and in which order.

import { fold } from "../../../../ccviewer/frontend/src/lib/fold.ts";

export interface Entry {
  /** Unique among every entry of the palette. */
  key: string;
  label: string;
  /** Other text the entry is found by, such as its tags. */
  words?: string;
}

export interface Group<T extends Entry = Entry> {
  name: string;
  items: T[];
}

export interface Candidates<T extends Entry> extends Group<T> {
  /** At most this many are shown. */
  limit?: number;
}

// How well an entry matches, the smaller the better; null when it does not.
// Every word typed has to be there, accents and case aside.
function rank(entry: Entry, words: readonly string[]): number | null {
  const label = fold(entry.label);
  const all = `${label} ${fold(entry.words ?? "")}`;
  if (!words.every((word) => all.includes(word))) return null;
  const typed = words.join(" ");
  if (label.startsWith(typed)) return 0;
  if (words.every((word) => label.startsWith(word) || label.includes(` ${word}`))) return 1;
  return words.every((word) => label.includes(word)) ? 2 : 3;
}

/**
 * The groups to show for query. With nothing typed: every group as given. With
 * something typed: the matches of each, the best first, and the group with the
 * best match first, so that Enter takes it. Empty groups are left out.
 */
export function matching<T extends Entry>(query: string, candidates: readonly Candidates<T>[]): Group<T>[] {
  const words = fold(query).split(/\s+/).filter(Boolean);
  return candidates
    .map(({ name, items, limit }) => {
      const found = items
        .flatMap((item) => {
          const at = words.length ? rank(item, words) : 0;
          return at === null ? [] : [{ item, at }];
        })
        // Stable: equal matches keep the order given.
        .sort((a, b) => a.at - b.at)
        .slice(0, limit);
      return { name, items: found.map((f) => f.item), best: found[0]?.at ?? 0 };
    })
    .filter((group) => group.items.length > 0)
    .sort((a, b) => a.best - b.best)
    .map(({ name, items }) => ({ name, items }));
}

/** The key of the selected entry: the one chosen, or the first when it is not shown. */
export function selected(keys: readonly string[], chosen: string | null): string | null {
  return chosen !== null && keys.includes(chosen) ? chosen : (keys[0] ?? null);
}

/** The key delta places from the selected one, round both ends. */
export function stepped(keys: readonly string[], chosen: string | null, delta: number): string | null {
  const now = selected(keys, chosen);
  if (now === null) return null;
  return keys[(((keys.indexOf(now) + delta) % keys.length) + keys.length) % keys.length]!;
}
