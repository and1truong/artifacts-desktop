// The tree of folders and the collections, beside the list and a collection.

import { type ReactNode, useState } from "react";
import { countIn, folderTree, moveTargets } from "../../lib/organize.ts";
import { collectionPath, listPath } from "../../lib/router.ts";
import { type Artifact, type Folder, Organize, type Overview } from "../../mygo.ts";
import { useApp } from "../context.ts";
import { confirmDialog, promptDialog } from "../Dialogs.tsx";
import { IconButton } from "../Icons.tsx";
import { type MenuItems, MoreMenu } from "../Menu.tsx";
import { Modal } from "../Modal.tsx";
import { CollectionDialog } from "./CollectionDialog.tsx";
import { newFolder, organize } from "./organizing.ts";

interface Shown {
  overview: Overview;
  artifacts: readonly Artifact[];
  /** What is on the screen: a folder, a collection, or all of them. */
  folder?: number;
  collection?: number;
  all?: boolean;
}

export function LibraryLayout({ children, ...shown }: Shown & { children: ReactNode }) {
  return (
    <div className="library">
      <Sidebar {...shown} />
      <div className="content library-content">{children}</div>
    </div>
  );
}

const current = (on: boolean) => (on ? "page" : undefined);

function Sidebar({ overview, artifacts, folder, collection, all }: Shown) {
  const { router } = useApp();
  const [moving, setMoving] = useState<Folder | null>(null);
  const [creating, setCreating] = useState(false);

  const rename = async (target: Folder) => {
    const name = await promptDialog({ message: "Rename folder", defaultValue: target.name });
    if (name?.trim()) await organize(Organize.renameFolder(target.id, name));
  };
  const remove = async (target: Folder) => {
    const ok = await confirmDialog({
      message: "Delete this folder?",
      detail: "Only an empty folder can be deleted.",
      facts: [target.name],
      confirmLabel: "Delete",
      cancelIsDefault: true,
    });
    if (!ok) return;
    if ((await organize(Organize.deleteFolder(target.id))) && folder === target.id) router.navigate(listPath([], target.parentId));
  };

  // The dialogs are beside the sidebar, not in it: what is in a sticky box is
  // drawn under the content that follows it.
  return (
    <>
      <aside className="sidebar" aria-label="Library">
        <a className="side-item" href={listPath()} aria-current={current(!!all)}>
          All artifacts <span className="side-count">{artifacts.length}</span>
        </a>
        <div className="side-head">
          <h2>Folders</h2>
          <IconButton name="plus" label="New folder" onClick={() => void newFolder(router, 0)} />
        </div>
        <ul>
          {folderTree(overview.folders).map((node) => {
            const items: MenuItems = [
              ["New folder inside", () => void newFolder(router, node.folder.id)],
              ["Rename", () => void rename(node.folder)],
              ["Move to…", () => setMoving(node.folder)],
              ["Delete", () => void remove(node.folder)],
            ];
            return (
              <li key={node.folder.id} className="side-row">
                <a
                  className="side-item"
                  style={{ paddingLeft: 8 + node.depth * 12 }}
                  href={listPath([], node.folder.id)}
                  title={node.path}
                  aria-current={current(folder === node.folder.id)}
                >
                  <span className="side-name">{node.folder.name}</span>
                  <span className="side-count">{countIn(artifacts, overview.folders, node.folder.id)}</span>
                </a>
                <MoreMenu items={items} className="side-menu" />
              </li>
            );
          })}
        </ul>
        <div className="side-head">
          <h2>Collections</h2>
          <IconButton name="plus" label="New collection" onClick={() => setCreating(true)} />
        </div>
        <ul>
          {overview.collections.map((c) => (
            <li key={c.id}>
              <a className="side-item" href={collectionPath(c.id)} title={c.name} aria-current={current(collection === c.id)}>
                <span className="side-name">{c.name}</span>
                <span className="side-count">{c.artifactIds.length}</span>
              </a>
            </li>
          ))}
        </ul>
      </aside>
      {moving && <MoveFolderDialog folders={overview.folders} folder={moving} onClose={() => setMoving(null)} />}
      {creating && (
        <CollectionDialog onClose={() => setCreating(false)} onCreated={(id) => router.navigate(collectionPath(id))} />
      )}
    </>
  );
}

function MoveFolderDialog({ folders, folder, onClose }: { folders: Folder[]; folder: Folder; onClose(): void }) {
  const [parent, setParent] = useState(folder.parentId);
  const move = async () => {
    if (await organize(Organize.moveFolder(folder.id, parent))) onClose();
  };
  return (
    <Modal label={`Move “${folder.name}”`} onClose={onClose} onSubmit={() => void move()}>
      <label className="field">
        <span>Into</span>
        <select className="text-input" value={parent} onChange={(event) => setParent(Number(event.target.value))}>
          <option value={0}>Top level</option>
          {moveTargets(folders, folder.id).map((node) => (
            <option key={node.folder.id} value={node.folder.id}>
              {node.path}
            </option>
          ))}
        </select>
      </label>
      <div className="dialog-buttons">
        <button type="button" className="button" onClick={onClose}>
          Cancel
        </button>
        <button type="submit" className="button button-primary">
          Move
        </button>
      </div>
    </Modal>
  );
}
