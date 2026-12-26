// What the artifact screens ask of Go, and how they hear of changes.

import { type RefObject, useCallback, useEffect, useState } from "react";
import { createLatest } from "../../../../../ccviewer/frontend/src/lib/latest.ts";
import { uploadedMessage } from "../../lib/history.ts";
import { listPath, type Router } from "../../lib/router.ts";
import { createSnippets } from "../../lib/snippets.ts";
import { type Artifact, Artifacts, events, type Part } from "../../mygo.ts";
import { errorText } from "../context.ts";
import { showToast } from "../Toasts.tsx";

const listeners = new Set<() => void>();

/**
 * Called after every change this window makes, to ask again without waiting.
 * Every window, this one too, also hears of each change from Go.
 */
export function artifactsChanged(): void {
  for (const listener of listeners) listener();
}

/** Switches the network or the own window of an artifact. */
export function setSwitch(artifact: Artifact, name: "setNetwork" | "setOwnWindow", on: boolean): void {
  Artifacts[name](artifact.id, on).then(artifactsChanged, (error: unknown) => showToast(errorText(error)));
}

export function openArtifactWindow(id: string, ...file: string[]): void {
  Artifacts.openWindow(id, ...file).catch((error: unknown) => showToast(errorText(error)));
}

/**
 * Asks for a file or a folder and publishes it as the next version of the
 * artifact id. Nothing when the dialog is cancelled or the screen was left.
 */
export async function uploadVersion(router: Router, id: string, mode: "file" | "folder"): Promise<void> {
  const onScreen = router.tokens.take();
  try {
    const paths = await Artifacts.pickFiles(mode);
    if (!onScreen() || !paths || paths.length === 0) return;
    showToast("Uploading…");
    const { artifact, notes } = await Artifacts.revise(id, paths);
    artifactsChanged();
    // With an action it stays longer, which notes need.
    showToast(uploadedMessage(artifact.version, notes), notes?.length ? { label: "OK", run: () => {} } : undefined);
  } catch (error) {
    showToast(`Error: ${errorText(error)}`);
  }
}

/**
 * What load answers, asked on arrival, after every change, made here, in another
 * window or by the command line, and when the window gets the focus. load must
 * be the same function at every render.
 */
export function useArtifactData<T>(load: () => Promise<T>): { data: T | null; error: string } {
  const [state, setState] = useState<{ data: T | null; error: string }>({ data: null, error: "" });
  useEffect(() => {
    let stopped = false;
    let loaded = false;
    const latest = createLatest();
    const reload = () => {
      const isLatest = latest.take();
      load().then(
        (data) => {
          if (stopped || !isLatest()) return;
          loaded = true;
          setState({ data, error: "" });
        },
        (error: unknown) => {
          if (stopped || !isLatest()) return;
          // What is shown stays; without it the screen has only the error.
          if (loaded) showToast(`Error: ${errorText(error)}`);
          else setState({ data: null, error: errorText(error) });
        },
      );
    };
    reload();
    listeners.add(reload);
    window.addEventListener("focus", reload);
    const unsubscribe = events.artifactsChanged.on(reload);
    return () => {
      stopped = true;
      listeners.delete(reload);
      window.removeEventListener("focus", reload);
      unsubscribe();
    };
  }, [load]);
  return state;
}

/** How long the typing must stop before a search is made. */
const SEARCH_DELAY_MS = 150;

/** value, once it has stayed for a moment; at once when it is emptied. */
function useSettled(value: string): string {
  const [settled, setSettled] = useState(value);
  useEffect(() => {
    const timer = setTimeout(() => setSettled(value), value ? SEARCH_DELAY_MS : 0);
    return () => clearTimeout(timer);
  }, [value]);
  return settled;
}

/**
 * What a search for query finds in folder, 0 for everywhere, the best first,
 * asked again after every change; null until a search has answered. What was
 * found for the query before stays while one is under way.
 */
export function useSearch(query: string, folder = 0): { ids: string[] | null; error: string; text: string } {
  const text = useSettled(query.trim());
  const load = useCallback(
    async () => ({ text, ids: text ? ((await Artifacts.search(text, folder)) ?? []) : [] }),
    [text, folder],
  );
  const { data, error } = useArtifactData(load);
  // text is the query the ids are of.
  return { ids: data && data.text ? data.ids : null, error, text: data?.text ?? "" };
}

// ---- The snippets of what is shown ----

/** An artifact a search found. answer is what it found, new with each answer. */
export interface Found {
  query: string;
  id: string;
  answer: readonly string[];
}

const snippetOf = createSnippets((query, ids) => Artifacts.snippets(query, ids));

/** The snippet of what was found, asked for while the element of ref is shown. */
export function useSnippet(ref: RefObject<HTMLElement | null>, found: Found | undefined): readonly Part[] | undefined {
  const [shown, setShown] = useState(false);
  const [parts, setParts] = useState<readonly Part[]>();
  const wanted = found !== undefined;
  const { query, id, answer } = found ?? {};
  useEffect(() => {
    if (!wanted || !ref.current) return;
    const observer = new IntersectionObserver((entries) => setShown(entries.at(-1)?.isIntersecting ?? false));
    observer.observe(ref.current);
    return () => observer.disconnect();
  }, [ref, wanted]);
  useEffect(() => {
    if (!shown || query === undefined || id === undefined) return;
    let stopped = false;
    snippetOf(query, id).then(
      (next) => {
        if (!stopped) setParts(next);
      },
      // The search, which the screen tells of, is what failed; without a
      // snippet the description is shown.
      () => {},
    );
    return () => {
      stopped = true;
    };
  }, [shown, query, id, answer]);
  return wanted ? parts : undefined;
}

// ---- A drop on the empty list ----

let dropped: string[] = [];

/** Keeps what was dropped for the create form, which takes it once. */
export function keepDrop(paths: string[]): void {
  dropped = paths;
}

export function takeDrop(): string[] {
  const paths = dropped;
  dropped = [];
  return paths;
}

// ---- The way back from the viewer ----

let list = listPath();

/** Keeps the address of the list as shown, with its tags. */
export function rememberList(path: string): void {
  list = path;
}

/** Where the viewer's way back leads (spec 09 lines 67 and 87). */
export const previousList = (): string => list;
