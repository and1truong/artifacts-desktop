// The picture of an artifact on a card. No live page is ever framed here: an
// HTML or TSX artifact shows the PNG the app captured of it in a hidden window
// (internal/app/thumbnails.go), and until there is one, its title and kind.
// Markdown is drawn from what the app knows of it, as plain text.
// security.test.ts holds this file to these rules.

import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { KIND_BADGES } from "../../lib/view.ts";
import { type Artifact, Artifacts, events, type MDPreview } from "../../mygo.ts";

/** The size of the window an HTML page is shown in before it is scaled down. */
export const PAGE_WIDTH = 1280;
export const PAGE_HEIGHT = 800;

export function Thumbnail({ artifact }: { artifact: Artifact }) {
  if (artifact.kind === "md") return <MarkdownThumbnail preview={artifact.mdPreview} />;
  return <PageThumbnail artifact={artifact} />;
}

export function MarkdownThumbnail({ preview }: { preview: MDPreview | undefined }) {
  const { title = "", para = "", heads = [] } = preview ?? {};
  return (
    <div className="thumb thumb-text" aria-hidden="true">
      {title && <strong>{title}</strong>}
      {para && <span className="thumb-para">{para}</span>}
      {heads.slice(0, 3).map((head, i) => (
        <span key={i} className="thumb-head">
          {head}
        </span>
      ))}
    </div>
  );
}

/** A box, and what a page of PAGE_WIDTH must be scaled by to fit its width. */
export function usePageScale() {
  const box = useRef<HTMLDivElement>(null);
  // 0 until the box is measured: no page is shown at full size.
  const [scale, setScale] = useState(0);
  useLayoutEffect(() => {
    const element = box.current;
    if (!element) return;
    const measure = () => setScale(element.clientWidth / PAGE_WIDTH);
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(element);
    return () => observer.disconnect();
  }, []);
  return { box, scale };
}

// The PNG of the current version, "" while there is none. Asking has one made.
function useThumbnail(id: string, version: number): string {
  const [shown, setShown] = useState({ of: "", src: "" });
  const of = `${id} ${version}`;
  useEffect(() => {
    let stopped = false;
    const ask = () =>
      Artifacts.thumbnail(id).then(
        (src) => !stopped && src && setShown({ of, src }),
        // The placeholder stays.
        () => {},
      );
    // Listening before asking, so that none is missed.
    const unsubscribe = events.thumbnailMade.on((made) => {
      if (made.id === id) void ask();
    });
    void ask();
    return () => {
      stopped = true;
      unsubscribe();
    };
  }, [id, of]);
  return shown.of === of ? shown.src : "";
}

function PageThumbnail({ artifact }: { artifact: Artifact }) {
  const src = useThumbnail(artifact.id, artifact.version);
  return src ? (
    <div className="thumb thumb-page" aria-hidden="true">
      <img src={src} alt="" />
    </div>
  ) : (
    <div className="thumb thumb-tile" aria-hidden="true">
      <strong>{artifact.title}</strong>
      <code>{KIND_BADGES[artifact.kind] ?? artifact.kind}</code>
    </div>
  );
}
