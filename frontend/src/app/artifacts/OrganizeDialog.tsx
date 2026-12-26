// The folder of an artifact, one at most, and the collections it is in, any
// number. Each choice is applied at once.

import { useState } from "react";
import { folderTree } from "../../lib/organize.ts";
import { type Artifact, Artifacts, Organize } from "../../mygo.ts";
import { IconButton } from "../Icons.tsx";
import { Modal } from "../Modal.tsx";
import { useArtifactData } from "./data.ts";
import { organize } from "./organizing.ts";

export function OrganizeDialog({ artifact, onClose }: { artifact: Artifact; onClose(): void }) {
  const overview = useArtifactData(Organize.overview).data;
  // The artifact as it is now: it was opened with what the screen had.
  const current = useArtifactData(Artifacts.list).data?.artifacts.find((a) => a.id === artifact.id) ?? artifact;
  const [name, setName] = useState("");

  const add = async () => {
    if (!name.trim()) return;
    const made = Organize.createCollection(name, "").then((c) => Organize.addToCollection(c.id, artifact.id));
    if (await organize(made)) setName("");
  };

  return (
    <Modal label="Folder and collections" onClose={onClose} onSubmit={() => void add()}>
      <p className="dialog-detail">{current.title}</p>
      <label className="field">
        <span>Folder</span>
        <select
          className="text-input"
          value={current.folderId}
          disabled={!overview}
          onChange={(event) => void organize(Organize.moveArtifact(artifact.id, Number(event.target.value)))}
        >
          <option value={0}>No folder</option>
          {folderTree(overview?.folders ?? []).map(({ folder, path }) => (
            <option key={folder.id} value={folder.id}>
              {path}
            </option>
          ))}
        </select>
      </label>
      <fieldset className="choices">
        <legend>Collections</legend>
        {overview?.collections.map((collection) => (
          <label key={collection.id}>
            <input
              type="checkbox"
              checked={collection.artifactIds.includes(artifact.id)}
              onChange={(event) =>
                void organize(
                  event.target.checked
                    ? Organize.addToCollection(collection.id, artifact.id)
                    : Organize.removeFromCollection(collection.id, artifact.id),
                )
              }
            />
            {collection.name}
          </label>
        ))}
      </fieldset>
      <div className="inline-field">
        <input
          className="text-input"
          aria-label="New collection"
          placeholder="New collection"
          autoComplete="off"
          value={name}
          onChange={(event) => setName(event.target.value)}
        />
        <IconButton name="plus" label="Create collection and add" disabled={!name.trim()} onClick={() => void add()} />
      </div>
      <div className="dialog-buttons">
        <button type="button" className="button button-primary" onClick={onClose}>
          Done
        </button>
      </div>
    </Modal>
  );
}
