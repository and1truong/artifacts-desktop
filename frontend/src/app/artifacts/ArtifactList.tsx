// The list of artifacts (spec 09 line 59), all of them or those of one folder.
// The folder, the search and the selected tags are those of the address; sort
// and layout are kept in localStorage.

import { useEffect, useState } from "react";
import { tagKey } from "../../../../../ccviewer/frontend/src/lib/fold.ts";
import { folderAndUnder, folderTree, inOrder, tagCounts } from "../../lib/organize.ts";
import { claudePath, importPath, listPath, newPath, settingsPath, trashPath } from "../../lib/router.ts";
import { resultLine, selectedTags, tagChoices, toggleTag, withTags } from "../../lib/tagFilter.ts";
import { LAYOUTS, SORTS, sortArtifacts, storedChoice } from "../../lib/view.ts";
import { type Artifact, type ArtifactList as Listed, Artifacts, Organize, type Overview } from "../../mygo.ts";
import { useApp } from "../context.ts";
import { TopBar } from "../TopBar.tsx";
import { ArtifactCard } from "./ArtifactCard.tsx";
import { keepDrop, rememberList, useArtifactData, useSearch } from "./data.ts";
import { useFileDrop } from "./DropZone.tsx";
import { EditDrawer } from "./EditDrawer.tsx";
import { LibraryLayout } from "./Sidebar.tsx";
import { OrganizeDialog } from "./OrganizeDialog.tsx";
import { TagRow } from "./TagRow.tsx";

const SORT_KEY = "art.sort";
const LAYOUT_KEY = "art.layout";

/** A choice of the list, kept in localStorage. */
function useStoredChoice<T extends string>(key: string, choices: readonly (readonly [T, string])[]): [T, (value: T) => void] {
  const [chosen, setChosen] = useState(() => storedChoice(localStorage.getItem(key), choices));
  const choose = (value: T) => {
    localStorage.setItem(key, value);
    setChosen(value);
  };
  return [chosen, choose];
}

export function ArtifactList({ tags, folder, q }: { tags: string[]; folder: number; q: string }) {
  const { data, error } = useArtifactData(Artifacts.list);
  const organized = useArtifactData(Organize.overview);
  const address = listPath(tags, folder, q);
  useEffect(() => rememberList(address), [address]);
  if (!data || !organized.data) {
    const failed = error || organized.error;
    return (
      <>
        <TopBar crumbs={[{ label: "Artifacts" }]} />
        {failed ? (
          <p className="content error" role="alert">
            Error: {failed}
          </p>
        ) : (
          <p className="content muted">Loading…</p>
        )}
      </>
    );
  }
  const overview = organized.data;
  // With nothing kept at all, not even a folder or a collection.
  if (data.artifacts.length === 0 && overview.folders.length === 0 && overview.collections.length === 0) {
    return <Empty trashCount={data.trashCount} />;
  }
  return <Filled data={data} overview={overview} tags={tags} folder={folder} q={q} />;
}

function TrashLink({ count }: { count: number }) {
  return (
    <a className="button" href={trashPath()}>
      Trash <span className="art-chip-count">{count}</span>
    </a>
  );
}

function SettingsLink() {
  return (
    <a className="button" href={settingsPath()}>
      Settings
    </a>
  );
}

// With no artifact at all. A file dropped here goes to the create form.
function Empty({ trashCount }: { trashCount: number }) {
  const { router } = useApp();
  const dragging = useFileDrop((paths) => {
    keepDrop(paths);
    router.navigate(newPath());
  });

  return (
    <>
      <TopBar crumbs={[{ label: "Artifacts" }]} actions={<SettingsLink />} />
      <div className="content art-empty">
        <h1>Keep the pages your sessions produce</h1>
        <p>An artifact is a folder with an index.html or index.md.</p>
        <p>
          <a className="button button-primary" href={newPath()}>
            Upload an artifact
          </a>{" "}
          <a className="button" href={claudePath()}>
            New with Claude
          </a>
        </p>
        <p className="muted">Upload a single .html or .md file, a whole folder, or a .zip. Or drop it anywhere on this page.</p>
        <p>
          <a href={importPath()}>Import from CC Viewer / ccweb</a>
        </p>
        <p>
          <TrashLink count={trashCount} />
        </p>
      </div>
      {dragging && <div className="drop-overlay">Drop to upload</div>}
    </>
  );
}

interface Filtered {
  tags: string[];
  folder: number;
  q: string;
}

function Filled({ data, overview, tags, folder, q }: Filtered & { data: Listed; overview: Overview }) {
  const { router } = useApp();
  const [editing, setEditing] = useState<Artifact | null>(null);
  const [organizing, setOrganizing] = useState<Artifact | null>(null);
  const [sort, setSort] = useStoredChoice(SORT_KEY, SORTS);
  const [layout, setLayout] = useStoredChoice(LAYOUT_KEY, LAYOUTS);
  const query = q.trim();
  // With the folder, so that the most hits a search gives are all of it.
  const found = useSearch(query, folder);

  const tree = folderTree(overview.folders);
  const node = folder ? tree.find((n) => n.folder.id === folder) : undefined;
  const inside = folderAndUnder(overview.folders, folder);
  const here = folder ? data.artifacts.filter((a) => inside.has(a.folderId)) : data.artifacts;
  const counted = folder ? tagCounts(here) : data.tags;
  const choices = tagChoices(counted, selectedTags(tags));
  // A tag of the address is written as the artifacts write it.
  const selected = selectedTags(tags).map((tag) => choices.find((c) => tagKey(c.name) === tagKey(tag))?.name ?? tag);
  const selectedKeys = new Set(selected.map(tagKey));
  // What is found keeps the order of the search, the best first.
  const searched = query ? inOrder(here, found.ids ?? []) : sortArtifacts(here, sort);
  const shown = withTags(searched, selected);
  const searching = query !== "" && found.ids === null;
  const filtered = selected.length > 0 || query !== "";

  const toggle = (tag: string) => router.replace(listPath(toggleTag(selected, tag), folder, q));
  const clear = () => router.replace(listPath([], folder));
  const total = here.length;
  const title = folder ? (node?.folder.name ?? "Folder not found") : "Artifacts";

  return (
    <>
      <TopBar
        crumbs={folder ? [{ label: "Artifacts", href: listPath() }, { label: node?.path ?? title }] : [{ label: "Artifacts" }]}
        actions={
          <>
            <SettingsLink />
            <TrashLink count={data.trashCount} />
            <a className="button" href={claudePath(folder)}>
              New with Claude
            </a>
            <a className="button button-primary" href={newPath(folder)}>
              + New artifact
            </a>
          </>
        }
      />
      <LibraryLayout overview={overview} artifacts={data.artifacts} folder={folder} all={!folder}>
        <header className="art-header">
          <h1>
            {title} <span className="muted">{total}</span>
          </h1>
          {!folder && <p className="muted">Reports, visualisations, prototypes and documents you want to keep.</p>}
        </header>
        {total === 0 && !query ? (
          <p className="muted art-result">
            {folder
              ? "No artifacts in this folder. Add one with New artifact, or move one here from its menu."
              : "No artifacts yet. Add one with New artifact."}
          </p>
        ) : (
          <>
            <div className="art-toolbar">
              <input
                type="search"
                className="text-input art-search"
                placeholder="Search titles, tags and content"
                aria-label="Search artifacts"
                autoComplete="off"
                spellCheck={false}
                value={q}
                onChange={(event) => router.replace(listPath(selected, folder, event.target.value))}
              />
              {tree.length > 0 && (
                <select
                  className="art-sort"
                  aria-label="Folder"
                  value={folder}
                  onChange={(event) => router.replace(listPath(selected, Number(event.target.value), q))}
                >
                  <option value={0}>All folders</option>
                  {tree.map(({ folder: each, path }) => (
                    <option key={each.id} value={each.id}>
                      {path}
                    </option>
                  ))}
                </select>
              )}
              {query ? (
                <select className="art-sort" aria-label="Sort" disabled>
                  <option>Best match</option>
                </select>
              ) : (
                <select
                  className="art-sort"
                  aria-label="Sort"
                  value={sort}
                  onChange={(event) => setSort(storedChoice(event.target.value, SORTS))}
                >
                  {SORTS.map(([value, label]) => (
                    <option key={value} value={value}>
                      {label}
                    </option>
                  ))}
                </select>
              )}
              <div className="art-layout" role="group" aria-label="Layout">
                {LAYOUTS.map(([value, label]) => (
                  <button key={value} type="button" className="button" aria-pressed={layout === value} onClick={() => setLayout(value)}>
                    {label}
                  </button>
                ))}
              </div>
            </div>
            <TagRow choices={choices} total={counted.length} onToggle={toggle} onClear={filtered ? clear : undefined} />
            {query && found.error ? (
              <p className="error art-result" role="alert">
                Error: {found.error}
              </p>
            ) : searching ? (
              <p className="art-result muted">Searching…</p>
            ) : (
              <>
                <p className="art-result muted" aria-live="polite">
                  {resultLine(shown.length, total, selected, query)}
                </p>
                {shown.length === 0 ? (
                  <div className="art-empty">
                    <h2>No artifacts match</h2>
                    <p className="muted">Try fewer tags or a different search.</p>
                    <button type="button" className="button" onClick={clear}>
                      Clear filters
                    </button>
                  </div>
                ) : (
                  <div className={layout === "grid" ? "art-grid" : "art-rows"}>
                    {shown.map((artifact) => (
                      <ArtifactCard
                        key={artifact.id}
                        artifact={artifact}
                        layout={layout}
                        found={query && found.ids ? { query: found.text, id: artifact.id, answer: found.ids } : undefined}
                        itemsDir={data.itemsDir}
                        selected={selectedKeys}
                        onToggleTag={toggle}
                        onEdit={() => setEditing(artifact)}
                        onOrganize={() => setOrganizing(artifact)}
                      />
                    ))}
                  </div>
                )}
              </>
            )}
          </>
        )}
      </LibraryLayout>
      {editing && <EditDrawer artifact={editing} tags={data.tags} onClose={() => setEditing(null)} />}
      {organizing && <OrganizeDialog artifact={organizing} onClose={() => setOrganizing(null)} />}
    </>
  );
}
