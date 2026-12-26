// The import from ccviewer and ccweb: what its page says, and the one run of a
// window, which outlives the page.

import type { MigrateItem } from "../mygo.ts";

const appNames: Record<string, string> = { ccviewer: "CC Viewer", ccweb: "ccweb" };

/** The app a source of the report belongs to. */
export const appName = (source: string): string => appNames[source] ?? source;

/** How many artifacts were imported, skipped and failed. */
export function summaryLine(items: readonly MigrateItem[]): string {
  if (items.length === 0) return "No artifacts to import.";
  const count = (status: string) => items.filter((item) => item.status === status).length;
  return `${count("imported")} imported, ${count("skipped")} skipped, ${count("failed")} failed`;
}

/** What to say of one artifact beside its status. */
export function itemNote(item: MigrateItem): string {
  if (item.status === "failed") return item.error ?? "";
  if (item.status === "skipped") return "Imported before";
  return item.newId !== undefined && item.newId !== item.id ? `The id was taken: now ${item.newId}` : "";
}

export interface RunState<T> {
  running: boolean;
  /** Of the last run that answered. */
  result: T | null;
  /** Why the last run did not answer. */
  error: string;
}

/**
 * Runs call one at a time and keeps what came of it, so that a page left while it
 * runs shows it on return. done is called after every run.
 */
export function createRun<T>(call: () => Promise<T>, describe: (error: unknown) => string, done: () => void = () => {}) {
  let state: RunState<T> = { running: false, result: null, error: "" };
  const listeners = new Set<() => void>();
  const set = (next: RunState<T>) => {
    state = next;
    for (const listener of listeners) listener();
  };
  return {
    /** The same object until something changes. */
    state: (): RunState<T> => state,
    async start(): Promise<void> {
      if (state.running) return;
      set({ running: true, result: null, error: "" });
      try {
        set({ running: false, result: await call(), error: "" });
      } catch (error) {
        set({ running: false, result: null, error: describe(error) });
      }
      done();
    },
    subscribe(listener: () => void): () => void {
      listeners.add(listener);
      return () => void listeners.delete(listener);
    },
  };
}
