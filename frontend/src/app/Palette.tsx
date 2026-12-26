// The command palette (Cmd+K, internal/app/menu.go): actions, and the way to
// every artifact, folder and collection, by name or by content. It is used with
// the keyboard alone: arrows choose, Enter takes, Cmd+Enter opens in another
// window, Esc goes back.

import { type KeyboardEvent, useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from "react";
import { type Candidates, type Entry, type Group, matching, selected, stepped } from "../lib/palette.ts";
import { folderTree } from "../lib/organize.ts";
import {
  artifactPath,
  claudePath,
  collectionPath,
  importPath,
  listPath,
  newPath,
  type Router,
  settingsPath,
  trashPath,
} from "../lib/router.ts";
import { KIND_BADGES, opensInWindow } from "../lib/view.ts";
import { AppInfo, type Artifact, Artifacts, events, Organize } from "../mygo.ts";
import { Snippet } from "./artifacts/ArtifactCard.tsx";
import { CollectionDialog } from "./artifacts/CollectionDialog.tsx";
import { trashShown } from "./artifacts/ConfirmTrash.tsx";
import { type Found, openArtifactWindow, useArtifactData, useSearch, useSnippet } from "./artifacts/data.ts";
import { newFolder, organize } from "./artifacts/organizing.ts";
import { askRevise } from "./artifacts/reviseRequest.ts";
import { errorText, isComposing, overlays, useApp, useOverlay } from "./context.ts";
import { showToast } from "./Toasts.tsx";

interface Item extends Entry {
  detail?: string;
  /** Set when a search found it in the content of the artifact. */
  found?: Found;
  run(): void;
  /** Cmd+Enter. */
  elsewhere?(): void;
  /** The palette stays, to ask for more. */
  stays?: boolean;
}

/** Listens for the menu item, and holds what the palette opens. */
export function PaletteHost() {
  const { router } = useApp();
  const [open, setOpen] = useState(false);
  const [creating, setCreating] = useState(false);
  const shown = useRef(false);
  shown.current = open;

  useLayoutEffect(
    () =>
      events.paletteRequested.on(() => {
        // Not over a dialog, whose answer is still awaited.
        if (shown.current) overlays.closeTop();
        else if (!overlays.isOpen) setOpen(true);
      }),
    [],
  );
  useLayoutEffect(() => router.onScreenChange(() => setOpen(false)), [router]);

  return (
    <>
      {open && <Palette onClose={() => setOpen(false)} onNewCollection={() => setCreating(true)} />}
      {creating && <CollectionDialog onClose={() => setCreating(false)} onCreated={(id) => router.navigate(collectionPath(id))} />}
    </>
  );
}

function openInWindow(path: string): void {
  AppInfo.openWindow(path).catch((error) => showToast(errorText(error)));
}

/** A place of the app: Enter goes there, Cmd+Enter opens it in another window. */
function place(router: Router, key: string, label: string, path: string, rest: Partial<Item> = {}): Item {
  return { key, label, run: () => router.navigate(path), elsewhere: () => openInWindow(path), ...rest };
}

// As a click on its card does.
function artifactItem(router: Router, artifact: Artifact, path: string, rest: Partial<Item>): Item {
  const windowed = opensInWindow(artifact);
  return place(router, `artifact ${artifact.id}`, artifact.title, path, {
    detail: KIND_BADGES[artifact.kind] ?? artifact.kind,
    words: `${artifact.id} ${artifact.tags.join(" ")}`,
    run: () => {
      // Arriving at the viewer opens the window; already there, nothing arrives.
      const { route } = router.location();
      if (windowed && route.page === "artifact" && route.id === artifact.id) openArtifactWindow(artifact.id);
      router.navigate(path);
    },
    elsewhere: () => (windowed ? openArtifactWindow(artifact.id) : openInWindow(path)),
    ...rest,
  });
}

/** Asked for while its item is in the part of the list that is shown. */
function FoundSnippet({ found }: { found: Found }) {
  const host = useRef<HTMLDivElement>(null);
  const snippet = useSnippet(host, found);
  return <div ref={host}>{snippet && snippet.length > 0 && <Snippet parts={snippet} />}</div>;
}

function Palette({ onClose, onNewCollection }: { onClose(): void; onNewCollection(): void }) {
  const { router } = useApp();
  const { route } = useSyncExternalStore(router.subscribe, router.location);
  const [query, setQuery] = useState("");
  // The second question of "Move to folder…".
  const [moving, setMoving] = useState<Artifact | null>(null);
  const [chosen, setChosen] = useState<string | null>(null);
  const listed = useArtifactData(Artifacts.list);
  const organized = useArtifactData(Organize.overview);
  const search = useSearch(moving ? "" : query);
  const input = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLDivElement>(null);
  // Where the focus returns: the element that had it, which may be a frame.
  const [before] = useState(() => document.activeElement);

  const ask = (text: string) => {
    setQuery(text);
    setChosen(null);
  };
  const giveBack = () => {
    if (before instanceof HTMLElement && before.isConnected) before.focus();
  };
  const back = () => {
    if (moving) {
      setMoving(null);
      ask("");
      return;
    }
    giveBack();
    onClose();
  };
  useOverlay(back);

  useEffect(() => {
    // The focus may be in the frame of an artifact.
    window.focus();
    input.current?.focus();
  }, []);

  const artifacts = listed.data?.artifacts ?? [];
  const folders = folderTree(organized.data?.folders ?? []);
  const collections = organized.data?.collections ?? [];
  const current = route.page === "artifact" ? artifacts.find((a) => a.id === route.id) : undefined;
  const here = route.page === "list" ? folders.find((n) => n.folder.id === route.folder) : undefined;
  const folder = here?.folder.id ?? 0;

  const action = (label: string, words: string, run: () => void, rest: Partial<Item> = {}): Item => ({
    key: `action ${label}`,
    label,
    words,
    run,
    ...rest,
  });
  const go = (label: string, words: string, path: string): Item => place(router, `action ${label}`, label, path, { words });

  const commands = (): Candidates<Item>[] => {
    const onArtifact = current
      ? [
          action("Revise with Claude", "change edit", () => askRevise(current.id)),
          action(
            "Move to folder…",
            "",
            () => {
              setMoving(current);
              ask("");
            },
            { stays: true },
          ),
          action("Move to Trash…", "delete remove", () => trashShown(router, current, listed.data!.itemsDir)),
        ]
      : [];
    const actions = [
      go("New artifact", "upload add create", newPath(folder)),
      go("New with Claude", "create generate", claudePath(folder)),
      go("Import from CC Viewer / ccweb", "migrate", importPath()),
      action("New folder", "create", () => void newFolder(router, 0)),
      ...(here ? [action(`New folder inside ${here.path}`, "create", () => void newFolder(router, folder))] : []),
      action("New collection", "create", onNewCollection),
      go("All artifacts", "home list", listPath()),
      go("Open Trash", "deleted restore", trashPath()),
      go("Settings", "preferences", settingsPath()),
    ];
    const jumps = [...artifacts]
      .filter((a) => query.trim() !== "" || a !== current)
      .sort((a, b) => b.updatedAt - a.updatedAt)
      .flatMap((a) => {
        const path = artifactPath(a.id);
        return path === null ? [] : [artifactItem(router, a, path, {})];
      });
    return [
      { name: "This artifact", items: onArtifact },
      { name: "Actions", items: actions },
      { name: query.trim() ? "Artifacts" : "Recent", items: jumps, limit: query.trim() ? 20 : 8 },
      { name: "Folders", items: folders.map((n) => place(router, `folder ${n.folder.id}`, n.path, listPath([], n.folder.id))) },
      { name: "Collections", items: collections.map((c) => place(router, `collection ${c.id}`, c.name, collectionPath(c.id))) },
    ];
  };

  const targets = (artifact: Artifact): Candidates<Item>[] => {
    const into = (id: number, label: string): Item => ({
      key: `into ${id}`,
      label,
      run: () => void organize(Organize.moveArtifact(artifact.id, id)),
    });
    return [
      {
        name: `Move “${artifact.title}” into`,
        items: [into(0, "No folder"), ...folders.map((n) => into(n.folder.id, n.path))].filter(
          (item) => item.key !== `into ${artifact.folderId}`,
        ),
      },
    ];
  };

  const groups: Group<Item>[] = matching(query, moving ? targets(moving) : commands());
  // What is found by content comes last, so that it moves nothing when it
  // arrives. Hits of what was typed before are left out.
  const text = query.trim();
  const answer = search.ids;
  if (!moving && text && search.text === text && answer) {
    const named = new Set(groups.flatMap((g) => g.items.map((item) => item.key)));
    const byId = new Map(artifacts.map((a) => [a.id, a]));
    const items = answer
      .flatMap((id) => {
        const artifact = byId.get(id);
        const path = artifact && artifactPath(artifact.id);
        if (!artifact || !path || named.has(`artifact ${artifact.id}`)) return [];
        return [artifactItem(router, artifact, path, { found: { query: text, id, answer } })];
      })
      .slice(0, 20);
    if (items.length > 0) groups.push({ name: "In content", items });
  }

  const all = groups.flatMap((g) => g.items);
  const keys = all.map((item) => item.key);
  const active = selected(keys, chosen);
  const domId = (key: string) => `palette-${keys.indexOf(key)}`;

  useEffect(() => {
    list.current?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: "nearest" });
  }, [active]);

  const take = (item: Item, elsewhere: boolean) => {
    if (item.stays) return item.run();
    // Before it runs: what it opens takes the focus from here.
    giveBack();
    onClose();
    if (elsewhere && item.elsewhere) item.elsewhere();
    else item.run();
  };

  const onKeyDown = (event: KeyboardEvent) => {
    // An input method is using the key, as when typing Vietnamese.
    if (isComposing(event.nativeEvent)) return;
    const down = event.key === "ArrowDown" || (event.ctrlKey && event.key === "n");
    const up = event.key === "ArrowUp" || (event.ctrlKey && event.key === "p");
    const step = down ? 1 : up ? -1 : 0;
    if (step) {
      event.preventDefault();
      setChosen(stepped(keys, chosen, step));
    } else if (event.key === "PageDown" || event.key === "PageUp") {
      event.preventDefault();
      const at = keys.indexOf(active ?? "") + (event.key === "PageDown" ? 8 : -8);
      setChosen(keys[Math.max(0, Math.min(keys.length - 1, at))] ?? null);
    } else if (event.key === "Enter") {
      event.preventDefault();
      const item = all.find((i) => i.key === active);
      if (item) take(item, event.metaKey);
    } else if (event.key === "Backspace" && moving && query === "") {
      event.preventDefault();
      back();
    } else if (event.key === "Tab") {
      // The input is all there is to focus.
      event.preventDefault();
    }
  };

  const error = listed.error || organized.error || search.error;

  return (
    <div
      className="backdrop palette-backdrop"
      onMouseDown={(event) => {
        if (event.target !== event.currentTarget) return;
        event.preventDefault();
        giveBack();
        onClose();
      }}
    >
      <div className="palette" role="dialog" aria-modal="true" aria-label="Command palette" onKeyDown={onKeyDown}>
        <input
          ref={input}
          className="palette-input"
          role="combobox"
          aria-label="Command or search"
          aria-expanded="true"
          aria-controls="palette-list"
          aria-activedescendant={active === null ? undefined : domId(active)}
          placeholder={moving ? "Folder" : "Type a command or search"}
          autoComplete="off"
          spellCheck={false}
          value={query}
          onChange={(event) => ask(event.target.value)}
        />
        {error && (
          <p className="palette-note error" role="alert">
            Error: {error}
          </p>
        )}
        <div ref={list} id="palette-list" className="palette-list" role="listbox" aria-label="Results">
          {groups.map((group) => (
            <div key={group.name} role="group" aria-label={group.name}>
              <p className="palette-group muted" aria-hidden="true">
                {group.name}
              </p>
              {group.items.map((item) => (
                <div
                  key={item.key}
                  id={domId(item.key)}
                  className="palette-item"
                  role="option"
                  aria-selected={item.key === active}
                  // The input keeps the focus.
                  onMouseDown={(event) => event.preventDefault()}
                  onMouseMove={() => setChosen(item.key)}
                  onClick={(event) => take(item, event.metaKey)}
                >
                  <div className="palette-line">
                    <span className="palette-label">{item.label}</span>
                    {item.detail && <span className="art-badge">{item.detail}</span>}
                  </div>
                  {item.found && <FoundSnippet found={item.found} />}
                </div>
              ))}
            </div>
          ))}
        </div>
        {all.length === 0 && <p className="palette-note muted">No results</p>}
      </div>
    </div>
  );
}
