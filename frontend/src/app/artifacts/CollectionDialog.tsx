// The name and description of a new collection, or of one there is.

import { useState } from "react";
import { type CollectionView, Organize } from "../../mygo.ts";
import { Modal } from "../Modal.tsx";
import { organize } from "./organizing.ts";

export function CollectionDialog({
  collection,
  onClose,
  onCreated,
}: {
  /** None for a new one. */
  collection?: CollectionView;
  onClose(): void;
  onCreated?(id: number): void;
}) {
  const [name, setName] = useState(collection?.name ?? "");
  const [description, setDescription] = useState(collection?.description ?? "");

  const save = async () => {
    if (!name.trim()) return;
    let made = 0;
    const change = collection
      ? Organize.updateCollection(collection.id, { name, description })
      : Organize.createCollection(name, description).then((c) => (made = c.id));
    // A refused name keeps the dialog, to be corrected.
    if (!(await organize(change))) return;
    onClose();
    if (made) onCreated?.(made);
  };

  return (
    <Modal label={collection ? "Edit collection" : "New collection"} onClose={onClose} onSubmit={() => void save()}>
      <label className="field">
        <span>Name</span>
        <input className="text-input" autoComplete="off" value={name} onChange={(event) => setName(event.target.value)} />
      </label>
      <label className="field">
        <span>Description</span>
        <textarea className="text-input" rows={3} value={description} onChange={(event) => setDescription(event.target.value)} />
      </label>
      <div className="dialog-buttons">
        <button type="button" className="button" onClick={onClose}>
          Cancel
        </button>
        <button type="submit" className="button button-primary" disabled={!name.trim()}>
          {collection ? "Save" : "Create"}
        </button>
      </div>
    </Modal>
  );
}
