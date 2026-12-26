// The navigation tree of an artifact (docs/artifacts/00-overview.md §10), with
// Previous and Next, beside the viewer. The app's page cannot read where a frame
// is: the highlight follows what is clicked here, and the documents Go says were
// asked for. Moves within a page, and going back or forward, are not seen.

import { useCallback, useEffect, useState } from "react";
import { previewKey } from "../../lib/history.ts";
import { highlightAt, neighbours, type Page, pagesOf, requestedFile, sameTarget, type Shown, type Target, targetOf } from "../../lib/nav.ts";
import { AppInfo, Artifacts, events } from "../../mygo.ts";
import { errorText } from "../context.ts";
import { IconButton } from "../Icons.tsx";
import { showToast } from "../Toasts.tsx";
import { useArtifactData } from "./data.ts";

interface State {
  /** The frame this is about: with another one it starts over. */
  of: string;
  /** The highlighted index, null for that of the entry. */
  current: number | null;
  /** Where the viewer was last sent, undefined before any click. */
  target: Target | undefined;
  /** A new number asks for a new frame, to go where the last one was sent. */
  frame: number;
  /** Counts the clicks, so that a text scrolls again. */
  clicks: number;
}

const start = (of: string): State => ({ of, current: null, target: undefined, frame: 0, clicks: 0 });

export function useNav({
  id,
  version,
  preview,
  kind,
  entry,
  of,
}: Shown & {
  id: string;
  /** The number of the version shown, and preview the same when it is an old one. */
  version: number;
  preview: number | undefined;
  of: string;
}) {
  const load = useCallback(async () => ({ of: `${id} ${version}`, tree: await Artifacts.nav(id, version) }), [id, version]);
  const { data, error } = useArtifactData(load);
  // Not that of what was shown before this.
  const tree = data?.of === `${id} ${version}` ? data.tree : null;
  const pages = pagesOf(tree?.items ?? []);
  const shown = { kind, entry };

  const [stored, setState] = useState(() => start(of));
  if (stored.of !== of) setState(start(of));
  const state = stored.of === of ? stored : start(of);
  const current = state.current ?? highlightAt(pages, -1, "", shown);

  // Only a frame asks for documents. Only Go knows the origin of an artifact.
  const listens = kind !== "md" && pages.length > 0;
  const [base, setBase] = useState<{ of: string; url: string } | null>(null);
  const origin = preview === undefined ? id : previewKey(id, preview);
  useEffect(() => {
    if (!listens) return;
    let stopped = false;
    (preview === undefined ? AppInfo.artifactURL(id) : AppInfo.historyURL(id, preview)).then(
      (url) => !stopped && setBase({ of: origin, url }),
      (failure: unknown) => !stopped && showToast(errorText(failure)),
    );
    return () => {
      stopped = true;
    };
  }, [listens, id, preview, origin]);

  // A hint: what it says can only move the highlight. Listened to without a gap,
  // since a click in the frame also gives the window the focus, which asks for
  // the tree again.
  const url = listens && base?.of === origin ? base.url : null;
  useEffect(() => {
    if (url === null) return;
    return events.artifactPageLoaded.on((loaded) => {
      const file = requestedFile(url, id, loaded);
      if (file === null) return;
      setState((now) => {
        const before = now.current ?? highlightAt(pages, -1, "", shown);
        return { ...now, current: highlightAt(pages, before, file, shown) };
      });
    });
    // pages and shown are of tree and of.
  }, [url, id, tree, of]);

  const go = (index: number) => {
    const page = pages[index];
    if (!page) return;
    const target = targetOf(page, shown);
    setState((now) => {
      // The frame was sent here already and may have left since: its address
      // would not change, so a new frame takes its place.
      const again = sameTarget(target, now.target ?? { file: "", fragment: "" });
      return { ...now, current: index, target, frame: now.frame + (again ? 1 : 0), clicks: now.clicks + 1 };
    });
  };

  return {
    pages,
    current,
    /** Why there is no tree, "" with nothing to say. */
    note: tree?.note || (error && `Error: ${error}`),
    target: state.target,
    frame: state.frame,
    clicks: state.clicks,
    go,
  };
}

export function PageNav({
  pages,
  current,
  steps,
  onGo,
}: {
  pages: readonly Page[];
  current: number;
  /** The pages Previous and Next go to. */
  steps?: ((page: Page) => boolean) | undefined;
  onGo(index: number): void;
}) {
  const { previous, next } = neighbours(pages, current, steps);
  const step = (word: string, index: number | undefined) => (index === undefined ? word : `${word}: ${pages[index]!.title}`);

  return (
    <nav className="viewer-nav" aria-label="Pages">
      <div className="viewer-nav-head">
        <h2>Pages</h2>
        <IconButton name="previous" label={step("Previous page", previous)} disabled={previous === undefined} onClick={() => onGo(previous!)} />
        <IconButton name="next" label={step("Next page", next)} disabled={next === undefined} onClick={() => onGo(next!)} />
      </div>
      <ul>
        {pages.map((page, index) => (
          <li key={index}>
            <button
              type="button"
              className="history-item"
              style={{ paddingLeft: 8 + page.depth * 12 }}
              aria-current={index === current ? "page" : undefined}
              onClick={() => onGo(index)}
            >
              {page.title}
            </button>
          </li>
        ))}
      </ul>
    </nav>
  );
}
