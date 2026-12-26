// The runs of the in-app agent as the pages keep them
// (docs/artifacts/00-overview.md §11): one for a new artifact and one for each
// artifact revised. They outlast the screen that started them; only Cancel
// stops one.

export interface Session {
  /** What is asked for, kept until a run succeeds. */
  text: string;
  running: boolean;
  /** "asking" or "saving", as Go says; "" before it has. */
  stage: string;
  startedAt: number;
  error: string;
}

const IDLE: Session = { text: "", running: false, stage: "", startedAt: 0, error: "" };

/** The key of the run that makes a new artifact. No artifact id has a ":". */
export const NEW_RUN = ":new";

export function createRuns(now: () => number = Date.now) {
  const sessions = new Map<string, Session>();
  const aborts = new Map<string, AbortController>();
  const listeners = new Set<() => void>();
  const get = (key: string): Session => sessions.get(key) ?? IDLE;
  const set = (key: string, session: Session) => {
    sessions.set(key, session);
    for (const listener of listeners) listener();
  };

  return {
    /** The same object until that session changes. */
    get,
    subscribe(listener: () => void): () => void {
      listeners.add(listener);
      return () => void listeners.delete(listener);
    },
    setText(key: string, text: string): void {
      set(key, { ...get(key), text });
    },
    /**
     * Calls with what is typed, unless it is blank or a run of the key is under
     * way. failed is not told of a run that was cancelled.
     */
    start<T>(
      key: string,
      call: (text: string, signal: AbortSignal, onStage: (stage: string) => void) => Promise<T>,
      done: (result: T) => void,
      failed: (message: string) => void,
    ): void {
      const { text, running } = get(key);
      if (running || !text.trim()) return;
      const abort = new AbortController();
      aborts.set(key, abort);
      set(key, { text, running: true, stage: "", startedAt: now(), error: "" });
      // Not what a run that was cancelled still says.
      const current = () => aborts.get(key) === abort;
      call(text, abort.signal, (stage) => {
        if (current() && !abort.signal.aborted) set(key, { ...get(key), stage });
      }).then(
        (result) => {
          // Published, also when Cancel came too late to stop it.
          if (current()) {
            aborts.delete(key);
            set(key, IDLE);
          }
          done(result);
        },
        (error: unknown) => {
          if (!current()) return;
          aborts.delete(key);
          const message = abort.signal.aborted ? "" : error instanceof Error ? error.message : String(error);
          set(key, { ...IDLE, text: get(key).text, error: message });
          if (message) failed(message);
        },
      );
    },
    cancel(key: string): void {
      aborts.get(key)?.abort();
    },
  };
}

/** What is shown while a run is under way, with the time it has taken. */
export function progressLine({ stage, startedAt }: Session, now: number): string {
  const seconds = Math.max(0, Math.floor((now - startedAt) / 1000));
  const time = `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`;
  const doing = stage === "saving" ? "Saving…" : "Claude is writing…";
  return `${doing} ${time}`;
}

/** The message of a finished run, with what the import left out. */
export function doneMessage(revised: boolean, version: number, notes: readonly string[]): string {
  const done = revised ? `Revised: version ${version}. Network is off.` : "Artifact created.";
  return [done, ...notes].join(" ");
}
