// The version history of an artifact (docs/artifacts/00-overview.md §5): the
// panel beside the viewer, and the bar over the preview of an old version, from
// which it is restored.

import { useCallback, useState } from "react";
import { restoredMessage, restoreNote, versionLine } from "../../lib/history.ts";
import { type Artifact, Artifacts, type Version } from "../../mygo.ts";
import { errorText } from "../context.ts";
import { showToast } from "../Toasts.tsx";
import { artifactsChanged, useArtifactData } from "./data.ts";

export function HistoryPanel({
  artifact: { id, version },
  shown,
  onShow,
}: {
  artifact: Artifact;
  /** The number of the version on screen. */
  shown: number;
  onShow(version: Version): void;
}) {
  const load = useCallback(async () => ({ id, versions: (await Artifacts.versions(id)) ?? [] }), [id]);
  const { data, error } = useArtifactData(load);
  // Not those of the artifact shown before this one.
  const versions = data?.id === id ? data.versions : null;

  return (
    <aside className="viewer-history" aria-label="History">
      <h2>History</h2>
      {!versions && <p className="muted">{error ? `Error: ${error}` : "Loading…"}</p>}
      <ul className="history-list">
        {versions?.map((item) => (
          <li key={item.n}>
            <button
              type="button"
              className="history-item"
              aria-current={item.n === shown ? "true" : undefined}
              onClick={() => onShow(item)}
            >
              <strong>
                Version {item.n}
                {item.n === version && " (current)"}
              </strong>
              <span className="history-meta muted">{versionLine(item)}</span>
              {item.note && <span className="history-meta">{item.note}</span>}
            </button>
          </li>
        ))}
      </ul>
    </aside>
  );
}

export function PreviewBar({ id, version: { n }, onDone }: { id: string; version: Version; onDone(): void }) {
  const [note, setNote] = useState(restoreNote(n));
  const [busy, setBusy] = useState(false);

  const restore = () => {
    setBusy(true);
    Artifacts.restoreVersion(id, n, note).then(
      (restored) => {
        onDone();
        artifactsChanged();
        showToast(restoredMessage(n, restored.version));
      },
      (error: unknown) => {
        setBusy(false);
        showToast(errorText(error));
      },
    );
  };

  return (
    <div className="viewer-preview">
      <span role="status">
        Preview of <strong>version {n}</strong>. Network is off.
      </span>
      <input type="text" aria-label="Note" placeholder="Note" value={note} onChange={(event) => setNote(event.target.value)} />
      <button type="button" className="button button-primary" disabled={busy} onClick={restore}>
        Restore this version
      </button>
      <button type="button" className="button" onClick={onDone}>
        Back to current
      </button>
    </div>
  );
}
