// The body of a Markdown artifact (spec 09 lines 91 and 93): its text, asked of
// the app, as the strict renderer draws it, with its table of contents. The
// document is untrusted: lib/markdown decides every address in it, and
// docs/plan/04-security.md R14 what the app's page loads and opens.

import { useEffect, useMemo, useRef, useState } from "react";
import { contentsOf } from "../../lib/view.ts";
import { type MarkdownDoc, parseMarkdown } from "../../../../../ccviewer/frontend/src/lib/markdown/parse.ts";
import { artifactFile } from "../../../../../ccviewer/frontend/src/lib/markdown/urls.ts";
import { AppInfo, Artifacts } from "../../mygo.ts";
import { errorText } from "../context.ts";
import { MarkdownBody, scrollToAnchor } from "../Markdown.tsx";
import { showToast } from "../Toasts.tsx";
import { Toc } from "./Toc.tsx";

type Loaded = { doc: MarkdownDoc; base: string; truncated: boolean } | { error: string };

/** A section the navigation tree asked for; "" is the start. */
export interface Jump {
  fragment: string;
  /** Another number scrolls there again. */
  clicks: number;
}

/** With preview, the text of that old version. */
export function MarkdownView({ id, preview, jump }: { id: string; preview?: number | undefined; jump?: Jump | undefined }) {
  const [loaded, setLoaded] = useState<Loaded | null>(null);

  // The files of a version never change: the caller keys this by the version
  // shown.
  useEffect(() => {
    let stopped = false;
    // Relative addresses are those of the artifact's own origin, which only Go
    // knows.
    Promise.all(
      preview === undefined
        ? [Artifacts.source(id), AppInfo.artifactURL(id)]
        : [Artifacts.versionSource(id, preview), AppInfo.historyURL(id, preview)],
    ).then(
      ([source, base]) =>
        !stopped && setLoaded({ doc: parseMarkdown(source.text, { base }), base, truncated: source.truncated }),
      (error: unknown) => !stopped && setLoaded({ error: errorText(error) }),
    );
    return () => {
      stopped = true;
    };
  }, [id, preview]);

  if (!loaded) return <p className="content muted">Loading…</p>;
  if ("error" in loaded) {
    return (
      <p className="content error" role="alert">
        Error: {loaded.error}
      </p>
    );
  }
  return <Document id={id} preview={preview !== undefined} jump={jump} {...loaded} />;
}

function Document({
  id,
  preview,
  jump,
  doc,
  base,
  truncated,
}: {
  id: string;
  preview: boolean;
  jump: Jump | undefined;
  doc: MarkdownDoc;
  base: string;
  truncated: boolean;
}) {
  const root = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (jump && root.current) scrollToAnchor(root.current, `#${encodeURIComponent(jump.fragment)}`);
  }, [jump?.fragment, jump?.clicks]);
  const headings = useMemo(() => contentsOf(doc.headings), [doc]);
  // The same element while the page around it changes: a long document is not
  // drawn again.
  const body = useMemo(() => {
    // A link to another file of the artifact opens it in the window that calls
    // nothing of the app. Go checks the path again.
    const openFile = (href: string) => {
      const file = artifactFile(href, base);
      if (file === null) return;
      // A window shows the current version only.
      if (preview) return showToast("Restore this version to open its files");
      Artifacts.openWindow(id, file).catch((error) => showToast(errorText(error)));
    };
    return <MarkdownBody doc={doc} onFile={openFile} />;
  }, [id, preview, doc, base]);

  return (
    <div className="viewer-doc">
      <Toc headings={headings} root={root} />
      <div className="viewer-page" ref={root}>
        {truncated && (
          <p className="viewer-notice" role="status">
            This document is too long to show whole: only its start is shown.
          </p>
        )}
        {body}
      </div>
    </div>
  );
}
