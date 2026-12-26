// The choice of the artifacts to put into a collection, which go to its end.

import { useState } from "react";
import { addable } from "../../lib/organize.ts";
import { KIND_BADGES } from "../../lib/view.ts";
import { type Artifact, type CollectionView, Organize } from "../../mygo.ts";
import { Modal } from "../Modal.tsx";
import { organize } from "./organizing.ts";

export function AddArtifactsDialog({
  collection,
  artifacts,
  onClose,
}: {
  collection: CollectionView;
  /** Every artifact in use. */
  artifacts: readonly Artifact[];
  onClose(): void;
}) {
  const [text, setText] = useState("");
  const [chosen, setChosen] = useState<ReadonlySet<string>>(new Set());
  const [busy, setBusy] = useState(false);
  const shown = addable(artifacts, collection.artifactIds, text);
  // One that is hidden by the filter stays chosen.
  const picked = addable(artifacts, collection.artifactIds, "").filter((a) => chosen.has(a.id));

  const toggle = (id: string, on: boolean) => {
    const next = new Set(chosen);
    if (on) next.add(id);
    else next.delete(id);
    setChosen(next);
  };
  const add = async () => {
    if (busy || picked.length === 0) return;
    setBusy(true);
    // One after the other, so that they keep the order of the list.
    const change = async () => {
      for (const { id } of picked) await Organize.addToCollection(collection.id, id);
    };
    if (await organize(change())) onClose();
    else setBusy(false);
  };

  return (
    <Modal label="Add artifacts" onClose={onClose} onSubmit={() => void add()}>
      <input
        className="text-input"
        aria-label="Filter artifacts"
        placeholder="Filter by title"
        autoComplete="off"
        value={text}
        onChange={(event) => setText(event.target.value)}
      />
      <div className="choices">
        {shown.map((artifact) => (
          <label key={artifact.id}>
            <input type="checkbox" checked={chosen.has(artifact.id)} onChange={(event) => toggle(artifact.id, event.target.checked)} />
            <span className="art-badge">{KIND_BADGES[artifact.kind] ?? artifact.kind}</span>
            {artifact.title}
          </label>
        ))}
        {shown.length === 0 && <p className="muted">No artifacts to add.</p>}
      </div>
      <div className="dialog-buttons">
        <button type="button" className="button" onClick={onClose}>
          Cancel
        </button>
        <button type="submit" className="button button-primary" disabled={busy || picked.length === 0}>
          Add{picked.length > 0 ? ` ${picked.length}` : ""}
        </button>
      </div>
    </Modal>
  );
}
