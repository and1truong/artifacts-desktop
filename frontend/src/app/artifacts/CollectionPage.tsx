// One collection: its artifacts in their order, which is changed here. One in
// Trash does not show and keeps its place.

import { useEffect, useState } from "react";
import { inOrder, moved } from "../../lib/organize.ts";
import { collectionArtifactPath, collectionPath, listPath } from "../../lib/router.ts";
import { cardDate, KIND_BADGES } from "../../lib/view.ts";
import { type Artifact, Artifacts, type CollectionView, Organize } from "../../mygo.ts";
import { useApp } from "../context.ts";
import { confirmDialog } from "../Dialogs.tsx";
import { IconButton } from "../Icons.tsx";
import { TopBar } from "../TopBar.tsx";
import { AddArtifactsDialog } from "./AddArtifactsDialog.tsx";
import { CollectionDialog } from "./CollectionDialog.tsx";
import { rememberList, useArtifactData } from "./data.ts";
import { organize } from "./organizing.ts";
import { LibraryLayout } from "./Sidebar.tsx";

export function CollectionPage({ id }: { id: number }) {
  const listed = useArtifactData(Artifacts.list);
  const organized = useArtifactData(Organize.overview);
  useEffect(() => rememberList(collectionPath(id)), [id]);

  const collection = organized.data?.collections.find((c) => c.id === id);
  const crumbs = [{ label: "Artifacts", href: listPath() }, { label: collection?.name ?? "Collection" }];
  const error = listed.error || organized.error;

  return (
    <>
      <TopBar crumbs={crumbs} />
      {listed.data && organized.data ? (
        <LibraryLayout overview={organized.data} artifacts={listed.data.artifacts} collection={id}>
          {collection ? (
            <Members collection={collection} all={listed.data.artifacts} />
          ) : (
            <p className="error" role="alert">
              Collection not found
            </p>
          )}
        </LibraryLayout>
      ) : error ? (
        <p className="content error" role="alert">
          Error: {error}
        </p>
      ) : (
        <p className="content muted">Loading…</p>
      )}
    </>
  );
}

/** all is every artifact in use, the collection's or not. */
function Members({ collection, all }: { collection: CollectionView; all: Artifact[] }) {
  const { router } = useApp();
  const artifacts = inOrder(all, collection.artifactIds);
  const [editing, setEditing] = useState(false);
  const [adding, setAdding] = useState(false);
  // One move at a time: the next one starts from the order it left.
  const [busy, setBusy] = useState(false);
  const ids = artifacts.map((a) => a.id);

  const change = async (request: Promise<unknown>) => {
    setBusy(true);
    await organize(request);
    setBusy(false);
  };
  const move = (index: number, delta: number) => void change(Organize.reorderCollection(collection.id, moved(ids, index, delta)));
  const remove = async () => {
    const ok = await confirmDialog({
      message: "Delete this collection?",
      detail: "Its artifacts stay in the library.",
      facts: [collection.name],
      confirmLabel: "Delete",
      cancelIsDefault: true,
    });
    if (ok && (await organize(Organize.deleteCollection(collection.id)))) router.navigate(listPath());
  };

  return (
    <>
      <header className="art-header">
        <div className="series-head">
          <h1>
            {collection.name} <span className="muted">{artifacts.length}</span>
          </h1>
          <IconButton name="edit" label="Edit collection" onClick={() => setEditing(true)} />
          <IconButton name="trash" label="Delete collection" onClick={() => void remove()} />
        </div>
        {collection.description && <p className="muted">{collection.description}</p>}
        <button type="button" className="button" onClick={() => setAdding(true)}>
          Add artifacts
        </button>
      </header>
      {artifacts.length === 0 ? (
        <p className="muted">No artifacts yet.</p>
      ) : (
        <ol className="series">
          {artifacts.map((artifact, index) => {
            const path = collectionArtifactPath(collection.id, artifact.id);
            return (
              <li key={artifact.id}>
                <span className="series-number muted">{index + 1}</span>
                <span className="art-badge">{KIND_BADGES[artifact.kind] ?? artifact.kind}</span>
                <div className="series-title">
                  {path === null ? <strong>{artifact.title}</strong> : <a href={path}>{artifact.title}</a>}
                  {artifact.description && <span className="muted">{artifact.description}</span>}
                </div>
                <span className="muted series-date">{cardDate(artifact.createdAt)}</span>
                <IconButton name="up" label="Move up" disabled={busy || index === 0} onClick={() => move(index, -1)} />
                <IconButton name="down" label="Move down" disabled={busy || index === ids.length - 1} onClick={() => move(index, 1)} />
                <IconButton
                  name="close"
                  label="Remove from collection"
                  disabled={busy}
                  onClick={() => void change(Organize.removeFromCollection(collection.id, artifact.id))}
                />
              </li>
            );
          })}
        </ol>
      )}
      {editing && <CollectionDialog collection={collection} onClose={() => setEditing(false)} />}
      {adding && <AddArtifactsDialog collection={collection} artifacts={all} onClose={() => setAdding(false)} />}
    </>
  );
}
