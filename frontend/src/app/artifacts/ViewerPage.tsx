// One artifact. An HTML or TSX artifact runs in the frame of ArtifactFrame, on
// its own origin, or, with its own_window switch on, only in a window of its
// own; a Markdown artifact is drawn by the app's page from its text. From the
// history panel an old version takes its place, as a preview. A version with a
// nav.json has its tree beside it.

import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { refusedLink } from "../../lib/frames.ts";
import { addressToOpen, barFor, enabled, OPEN_DELAY_MS, onScreen, type RefusedBar } from "../../lib/refusedBar.ts";
import { previewKey, previewOf } from "../../lib/history.ts";
import { fileOf, type Page, targetOf } from "../../lib/nav.ts";
import { listPath, trashPath } from "../../lib/router.ts";
import { frameKey, isFramed, opensInWindow, shortAddress, shownWidth, type ViewWidth } from "../../lib/view.ts";
import { AppInfo, AppSettings, type Artifact, Artifacts, type Version } from "../../mygo.ts";
import { errorText, useApp } from "../context.ts";
import { showToast } from "../Toasts.tsx";
import { TopBar } from "../TopBar.tsx";
import { ArtifactFrame } from "./ArtifactFrame.tsx";
import { RevisePanel } from "./ClaudeForms.tsx";
import { openArtifactWindow, useArtifactData } from "./data.ts";
import { EditPopover } from "./EditPopover.tsx";
import { HistoryPanel, PreviewBar } from "./HistoryPanel.tsx";
import { MarkdownView } from "./MarkdownView.tsx";
import { PageNav, useNav } from "./PageNav.tsx";
import { useReviseRequest } from "./reviseRequest.ts";
import { ViewerToolbar } from "./ViewerToolbar.tsx";

export function ViewerPage({ id, collection }: { id: string; collection?: number }) {
  const load = useCallback(() => Artifacts.get(id), [id]);
  const { data, error } = useArtifactData(load);

  if (data?.state === "ok" && data.artifact) {
    return <Viewer artifact={data.artifact} itemsDir={data.itemsDir} collection={collection} />;
  }

  return (
    <>
      <TopBar crumbs={[{ label: "Artifacts", href: listPath() }, { label: id }]} />
      <div className="content">
        {!data && !error && <p className="muted">Loading…</p>}
        {!data && error && (
          <p className="error" role="alert">
            Error: {error}
          </p>
        )}
        {data?.state === "not_found" && (
          <>
            <p className="error" role="alert">
              Artifact not found
            </p>
            <a href={listPath()}>Back to Artifacts</a>
          </>
        )}
        {data?.state === "trashed" && (
          <>
            <p>This artifact is in the Trash.</p>
            <a href={trashPath()}>Open Trash</a>
          </>
        )}
      </div>
    </>
  );
}

// The width of the frame is kept for as long as the app's page is, and no
// longer.
let chosenView: ViewWidth = "fit";

function Viewer({ artifact, itemsDir, collection }: { artifact: Artifact; itemsDir: string; collection: number | undefined }) {
  const { router } = useApp();
  const [view, setView] = useState<ViewWidth>(chosenView);
  // Off until the settings are here, and when they cannot be read.
  const widthControl = useArtifactData(AppSettings.get).data?.viewWidthControl ?? false;
  // A new number puts a new frame in place of the old one.
  const [loads, setLoads] = useState(0);
  const [refused, setRefused] = useState<RefusedBar | null>(null);
  const [editing, setEditing] = useState<{ artifact: Artifact; start: "title" | "description" } | null>(null);
  const [history, setHistory] = useState(false);
  // The panel of Claude, which takes the place of the history.
  const [revising, setRevising] = useState(false);
  const [chosen, setChosen] = useState<{ id: string; version: Version } | null>(null);
  // Grows with each request of the command palette, which the panel answers by
  // taking the focus.
  const [asked, setAsked] = useState(0);
  // Arriving at an own_window artifact opens its window, from wherever one
  // came: a card, a link of a collection, Previous and Next, the palette. Once:
  // the switch turned on here opens nothing.
  const arrived = useRef("");
  useEffect(() => {
    if (arrived.current === artifact.id) return;
    arrived.current = artifact.id;
    if (opensInWindow(artifact)) openArtifactWindow(artifact.id);
  }, [artifact]);
  useReviseRequest(artifact.id, () => {
    setChosen(null);
    setHistory(false);
    setRevising(true);
    setAsked((n) => n + 1);
  });
  // The old version shown, null for the current one.
  const preview = history ? previewOf(chosen, artifact) : null;
  const kind = preview?.kind ?? artifact.kind;
  // The current version of an own_window artifact is never framed; an old one
  // is, on its history host.
  const framed = preview ? preview.kind !== "md" : isFramed(artifact);
  const frame = preview ? previewKey(artifact.id, preview.n) : frameKey(artifact);

  const shown = { kind, entry: preview?.entry ?? artifact.entry };
  // Reload starts over at the entry, with the tree.
  const nav = useNav({ id: artifact.id, version: preview?.n ?? artifact.version, preview: preview?.n, of: `${frame} ${loads}`, ...shown });
  // There is nothing to move in an own_window artifact's current version.
  const hasView = framed || kind === "md";
  // A Markdown artifact is drawn from its entry alone.
  const inEntry = (page: Page) => fileOf(page.path, shown) === shown.entry;
  const goTo = (index: number) => {
    const page = nav.pages[index];
    if (!page) return;
    if (kind !== "md" || inEntry(page)) return nav.go(index);
    // As a link to another file does (MarkdownView).
    if (preview) return showToast("Restore this version to open its files");
    openArtifactWindow(artifact.id, targetOf(page, shown).file);
  };

  // R13: what the frame was refused. The page has no other frame, and its
  // policy lets this one load nothing from the web. Before the frame is there.
  useLayoutEffect(() => {
    // Of the frame before this one.
    setRefused(null);
    if (!framed) return;
    const onViolation = (event: SecurityPolicyViolationEvent) => {
      const link = refusedLink(event);
      // One bar: the latest takes the place of the one before.
      if (link) setRefused((before) => barFor(before, link));
    };
    document.addEventListener("securitypolicyviolation", onViolation);
    return () => document.removeEventListener("securitypolicyviolation", onViolation);
  }, [framed, frame]);

  // R13: the delay of "Open site in browser", after each change of the bar. It
  // starts once the change has been drawn: the artifact can keep the page busy
  // before that, and nothing is drawn while the window is hidden.
  useEffect(() => {
    if (!refused || refused.ready) return;
    if (refused.shownAt === null) {
      // The second frame from here comes after the first has been drawn.
      let next = requestAnimationFrame(() => {
        next = requestAnimationFrame(() => setRefused((now) => onScreen(now, refused, performance.now())));
      });
      return () => cancelAnimationFrame(next);
    }
    const timer = setTimeout(() => setRefused((now) => enabled(now, refused)), OPEN_DELAY_MS);
    return () => clearTimeout(timer);
  }, [refused]);

  const open = (drawn: RefusedBar, clicked: number) => {
    // Also refused here, not by the disabled button alone.
    const url = addressToOpen(drawn, clicked, performance.now());
    if (url === null) return;
    setRefused(null);
    // The click of the user, in the app's own page.
    AppInfo.openExternal(url).catch((error) => showToast(errorText(error)));
  };

  return (
    <div className={kind === "md" ? "viewer" : "viewer viewer-framed"}>
      <ViewerToolbar
        artifact={artifact}
        itemsDir={itemsDir}
        collection={collection}
        framed={framed}
        previewing={preview !== null}
        history={history}
        onHistory={() => {
          // Closing it goes back to the current version.
          setChosen(null);
          setHistory(!history);
          setRevising(false);
        }}
        revising={revising}
        onRevise={() => {
          setChosen(null);
          setHistory(false);
          setRevising(!revising);
        }}
        widthControl={widthControl}
        view={view}
        onView={(next) => {
          chosenView = next;
          setView(next);
        }}
        onReload={() => {
          setRefused(null);
          setLoads((n) => n + 1);
        }}
        onEdit={(start) => setEditing({ artifact, start })}
      />
      {framed && refused && (
        <div className="viewer-refused" role="status">
          <span className="viewer-refused-body">
            <span className="viewer-refused-text">
              This artifact tried to open <strong>{refused.link.host}</strong> — {shortAddress(refused.link.url)}
            </span>
            {/* The webview gives this page the origin of the link only. */}
            {!preview && (
              <span className="viewer-refused-hint muted">For the exact link, use "Open in new window" and click it there.</span>
            )}
          </span>
          <button
            type="button"
            className="button"
            disabled={!refused.ready}
            onClick={(event) => open(refused, event.timeStamp)}
          >
            Open site in browser
          </button>
          <button type="button" className="button" onClick={() => setRefused(null)}>
            Dismiss
          </button>
        </div>
      )}
      {preview && <PreviewBar key={preview.n} id={artifact.id} version={preview} onDone={() => setChosen(null)} />}
      {hasView && nav.note && (
        <p className="viewer-notice viewer-nav-note" role="status">
          {nav.note}
        </p>
      )}
      <div className="viewer-body">
        {hasView && nav.pages.length > 0 && (
          <PageNav pages={nav.pages} current={nav.current} steps={kind === "md" ? inEntry : undefined} onGo={goTo} />
        )}
        <div className="viewer-main">
          {framed && (
            <div className="viewer-stage" data-view={shownWidth(widthControl, view)}>
              <ArtifactFrame key={loads} artifact={artifact} preview={preview?.n} target={nav.target} visit={nav.frame} />
            </div>
          )}
          {!preview && opensInWindow(artifact) && (
            <div className="viewer-own-window">
              <p className="muted">This artifact opens in a window of its own.</p>
              <button type="button" className="button button-primary" onClick={() => openArtifactWindow(artifact.id)}>
                Open window
              </button>
            </div>
          )}
          {/* The text of another version is asked for anew. */}
          {kind === "md" && (
            <MarkdownView
              key={preview ? `preview ${preview.n}` : artifact.version}
              id={artifact.id}
              preview={preview?.n}
              jump={nav.target && { fragment: nav.target.fragment, clicks: nav.clicks }}
            />
          )}
        </div>
        {history && (
          <HistoryPanel
            artifact={artifact}
            shown={preview?.n ?? artifact.version}
            onShow={(version) => {
              setRefused(null);
              setChosen({ id: artifact.id, version });
            }}
          />
        )}
        {revising && <RevisePanel router={router} id={artifact.id} focus={asked} />}
      </div>
      {editing && <EditPopover artifact={editing.artifact} start={editing.start} onClose={() => setEditing(null)} />}
    </div>
  );
}
