// One artifact of the list. The card is not a link: a click, or Enter or Space
// on its title, opens the viewer, with Cmd or Ctrl in another window. For an
// artifact that opens in a window of its own the viewer opens that window too,
// and it is the other one. The title is the button of the card, since the card
// holds buttons of its own; the arrow keys go from one title to another.

import { type KeyboardEvent, type MouseEvent, useRef } from "react";
import { tagKey } from "../../../../../ccviewer/frontend/src/lib/fold.ts";
import { cardStep, columnsOf } from "../../lib/cardNav.ts";
import { artifactPath } from "../../lib/router.ts";
import { type ArtifactLayout, cardDate, cardTags, entryPath, KIND_BADGES, offersWindow, opensInWindow } from "../../lib/view.ts";
import { AppInfo, type Artifact, type Part } from "../../mygo.ts";
import { errorText, useApp } from "../context.ts";
import { type MenuItems, MoreMenu } from "../Menu.tsx";
import { showToast } from "../Toasts.tsx";
import { moveToTrash } from "./ConfirmTrash.tsx";
import { type Found, openArtifactWindow, useSnippet } from "./data.ts";
import { Thumbnail } from "./Thumbnail.tsx";

export function ArtifactCard({
  artifact,
  layout,
  found,
  itemsDir,
  selected,
  onToggleTag,
  onEdit,
  onOrganize,
}: {
  artifact: Artifact;
  layout: ArtifactLayout;
  /** Set when a search found it: its snippet takes the place of the description. */
  found?: Found;
  itemsDir: string;
  /** The keys of the selected tags. */
  selected: ReadonlySet<string>;
  onToggleTag(tag: string): void;
  onEdit(): void;
  /** Opens the choice of folder and collections. */
  onOrganize(): void;
}) {
  const { router } = useApp();
  const card = useRef<HTMLElement>(null);
  const snippet = useSnippet(card, found);
  const path = artifactPath(artifact.id);
  const { shown, more } = cardTags(artifact.tags, layout);

  const open = (event?: MouseEvent | KeyboardEvent) => {
    if (path === null) return;
    const elsewhere = event?.metaKey || event?.ctrlKey;
    if (!elsewhere) router.navigate(path);
    else if (opensInWindow(artifact)) openArtifactWindow(artifact.id);
    else AppInfo.openWindow(path).catch((error) => showToast(errorText(error)));
  };

  const onTitleKey = (event: KeyboardEvent<HTMLButtonElement>) => {
    // A click made of Enter with Cmd or Ctrl is not to be counted on.
    if (event.key === "Enter" && (event.metaKey || event.ctrlKey)) {
      event.preventDefault();
      open(event);
      return;
    }
    if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
    const cards = [...(card.current?.parentElement?.children ?? [])] as HTMLElement[];
    const columns = columnsOf(cards.map((each) => each.offsetTop));
    const to = cardStep(event.key, cards.indexOf(card.current!), cards.length, columns);
    if (to === null) return;
    event.preventDefault();
    cards[to]?.querySelector<HTMLElement>(".art-open")?.focus();
  };

  const items: MenuItems = [
    ["Open", () => open()],
    ...(offersWindow(artifact) ? ([["Open in new window", () => openArtifactWindow(artifact.id)]] satisfies MenuItems) : []),
    ["Edit details", onEdit],
    ["Folder and collections…", onOrganize],
    [
      "Copy path",
      () =>
        void AppInfo.copyText(entryPath(itemsDir, artifact)).catch(() => showToast("Could not copy the path")),
    ],
    ["Move to Trash…", () => void moveToTrash(artifact, itemsDir)],
  ];

  return (
    <article
      ref={card}
      className="art-card"
      aria-label={artifact.title}
      onClick={(event) => {
        // What is clickable inside the card does its own thing.
        if ((event.target as Element).closest("a, button, .menu-host")) return;
        open(event);
      }}
    >
      <Thumbnail artifact={artifact} />
      <div className="art-body">
        <div className="art-title">
          <span className="art-badge">{KIND_BADGES[artifact.kind] ?? artifact.kind}</span>
          <button type="button" className="art-open" onClick={open} onKeyDown={onTitleKey}>
            <strong>{artifact.title}</strong>
          </button>
        </div>
        {snippet && snippet.length > 0 ? (
          <Snippet parts={snippet} />
        ) : artifact.description ? (
          <p className="art-description">{artifact.description}</p>
        ) : (
          <p className="art-description muted">
            No description.{" "}
            <button
              type="button"
              className="link-button"
              onClick={(event) => {
                // WebKit gives a clicked button no focus; the drawer returns it here.
                event.currentTarget.focus();
                onEdit();
              }}
            >
              Add one
            </button>
          </p>
        )}
        {shown.length > 0 && (
          <div className="chips">
            {shown.map((tag) => (
              <button
                key={tag}
                type="button"
                className="chip chip-button art-chip"
                aria-pressed={selected.has(tagKey(tag))}
                onClick={() => onToggleTag(tag)}
              >
                {tag}
              </button>
            ))}
            {more > 0 && <span className="chip">+{more}</span>}
          </div>
        )}
        <div className="art-foot">
          <span>{cardDate(artifact.createdAt)}</span>
          <code className="art-id">{artifact.id}</code>
          <MoreMenu items={items} className="" />
        </div>
      </div>
    </article>
  );
}

// The text is that of the artifact, which is not trusted: it is only ever text.
export function Snippet({ parts }: { parts: readonly Part[] }) {
  return (
    <p className="art-description art-snippet">
      {parts.map((part, index) => (part.match ? <mark key={index}>{part.text}</mark> : <span key={index}>{part.text}</span>))}
    </p>
  );
}
