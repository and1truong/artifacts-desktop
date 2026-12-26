// The toolbar of the viewer, in place of the top bar.

import { type MouseEvent, useRef, useState } from "react";
import { listPath } from "../../lib/router.ts";
import { cardTags, entryPath, KIND_BADGES, offersWindow, opensInWindow, VIEW_WIDTHS, type ViewWidth } from "../../lib/view.ts";
import { AppInfo, type Artifact } from "../../mygo.ts";
import { useApp } from "../context.ts";
import { Icon } from "../Icons.tsx";
import { type MenuItems, MoreMenu } from "../Menu.tsx";
import { showToast } from "../Toasts.tsx";
import { useRun } from "./ClaudeForms.tsx";
import { trashShown } from "./ConfirmTrash.tsx";
import { openArtifactWindow, previousList, setSwitch, uploadVersion } from "./data.ts";
import { InfoPopover } from "./InfoPopover.tsx";
import { OrganizeDialog } from "./OrganizeDialog.tsx";
import { SeriesNav } from "./SeriesNav.tsx";

export function ViewerToolbar({
  artifact,
  itemsDir,
  collection,
  framed,
  previewing,
  history,
  onHistory,
  revising,
  onRevise,
  widthControl,
  view,
  onView,
  onReload,
  onEdit,
}: {
  artifact: Artifact;
  itemsDir: string;
  /** The collection of the address. */
  collection: number | undefined;
  /** Whether a frame is shown: only it has a width to choose and something to load again. */
  framed: boolean;
  /** Whether an old version is shown in place of the current one. */
  previewing: boolean;
  /** Whether the history panel is open. */
  history: boolean;
  onHistory(): void;
  /** Whether the panel of Claude is open. */
  revising: boolean;
  onRevise(): void;
  /** The setting that shows the choice of width. */
  widthControl: boolean;
  view: ViewWidth;
  onView(view: ViewWidth): void;
  onReload(): void;
  /** Opens the edit popover at a field. */
  onEdit(start: "title" | "description"): void;
}) {
  const { router } = useApp();
  const edit = useRef<HTMLButtonElement>(null);
  const [organizing, setOrganizing] = useState(false);
  const { running } = useRun(artifact.id);
  const { shown, more } = cardTags(artifact.tags);

  const copyPath = () =>
    void AppInfo.copyText(entryPath(itemsDir, artifact)).catch(() => showToast("Could not copy the path"));
  const trash = (event: MouseEvent<HTMLButtonElement>) => {
    // WebKit gives a clicked button no focus; the dialog returns it here.
    event.currentTarget.focus();
    trashShown(router, artifact, itemsDir);
  };
  const items: MenuItems = [];
  if (framed) items.push(["Reload", onReload]);
  // The entry file, which the scheme serves as text.
  if (artifact.kind === "tsx" && !previewing) items.push(["View source", () => openArtifactWindow(artifact.id, artifact.entry)]);
  items.push(["Copy path", copyPath]);
  // Over the preview of an old version it would not be clear what is replaced.
  if (!previewing) {
    items.push(["Upload new version from file", () => void uploadVersion(router, artifact.id, "file")]);
    items.push(["Upload new version from folder", () => void uploadVersion(router, artifact.id, "folder")]);
  }

  return (
    <header className="topbar viewer-toolbar">
      <div className="viewer-title">
        <button
          type="button"
          className="icon-button"
          aria-label="Back to Artifacts"
          title="Back to Artifacts"
          onClick={() => router.navigate(previousList())}
        >
          ←
        </button>
        <h1 title={artifact.title}>{artifact.title}</h1>
        <InfoPopover
          artifact={artifact}
          itemsDir={itemsDir}
          onAddDescription={() => {
            // Where the focus returns when the popover closes.
            edit.current?.focus();
            onEdit("description");
          }}
        />
        <span className="art-badge">{KIND_BADGES[artifact.kind] ?? artifact.kind}</span>
        <div className="viewer-tags">
          {shown.map((tag) => (
            <button key={tag} type="button" className="chip chip-button art-chip" onClick={() => router.navigate(listPath([tag]))}>
              {tag}
            </button>
          ))}
          {more > 0 && <span className="chip">+{more}</span>}
        </div>
      </div>
      <div className="topbar-actions">
        <SeriesNav artifactId={artifact.id} from={collection} />
        {framed && widthControl && (
          <div className="art-layout" role="group" aria-label="View width">
            {VIEW_WIDTHS.map(([value, label, tooltip]) => (
              <button
                key={value}
                type="button"
                className="button"
                title={tooltip}
                aria-pressed={view === value}
                onClick={() => onView(value)}
              >
                {label}
              </button>
            ))}
          </div>
        )}
        <button
          type="button"
          className="button"
          role="switch"
          aria-checked={!previewing && artifact.network}
          disabled={previewing}
          title={
            previewing
              ? "A preview of an old version never has the network"
              : "Off: the artifact cannot load from or send to the network (WebRTC is not covered). Links still ask first."
          }
          onClick={() => setSwitch(artifact, "setNetwork", !artifact.network)}
        >
          Network: {!previewing && artifact.network ? "on" : "off"}
        </button>
        {artifact.kind !== "md" && (
          <button
            type="button"
            className="button"
            role="switch"
            aria-checked={artifact.ownWindow}
            title="Open only in a window of its own, so that what the artifact saves is kept"
            onClick={() => setSwitch(artifact, "setOwnWindow", !artifact.ownWindow)}
          >
            Own window: {artifact.ownWindow ? "on" : "off"}
          </button>
        )}
        {!previewing && offersWindow(artifact) && !opensInWindow(artifact) && (
          <button
            type="button"
            className="button button-icon"
            title="Open in new window"
            onClick={() => openArtifactWindow(artifact.id)}
          >
            <svg viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="currentColor" strokeWidth="1.5" aria-hidden="true">
              <path d="M6.5 3.5h-3a1 1 0 0 0-1 1v8a1 1 0 0 0 1 1h8a1 1 0 0 0 1-1v-3M9.5 2.5h4v4M13.5 2.5 7.5 8.5" />
            </svg>
            <span className="visually-hidden">Open in new window</span>
          </button>
        )}
        <button
          type="button"
          className="button button-icon"
          title="Folder and collections"
          aria-label="Folder and collections"
          onClick={(event) => {
            event.currentTarget.focus();
            setOrganizing(true);
          }}
        >
          <Icon name="folder" />
        </button>
        <button type="button" className="button" aria-pressed={revising} onClick={onRevise}>
          {running ? "Revising…" : "Revise"}
        </button>
        <button type="button" className="button" aria-pressed={history} onClick={onHistory}>
          History
        </button>
        <button
          ref={edit}
          type="button"
          className="button"
          onClick={(event) => {
            event.currentTarget.focus();
            onEdit("title");
          }}
        >
          Edit
        </button>
        <button type="button" className="button" onClick={trash}>
          Move to Trash
        </button>
        <MoreMenu items={items} className="viewer-menu" />
      </div>
      {organizing && <OrganizeDialog artifact={artifact} onClose={() => setOrganizing(false)} />}
    </header>
  );
}
