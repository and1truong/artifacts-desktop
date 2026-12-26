// Routes as History API paths. MyGo serves index.html for a missing path only
// when it has no extension, so the last segment of every route has no ".".
// The router and linkAction are copied from ccviewer/frontend/src/lib/router.ts.

export type Route =
  /** Every artifact, or those of one folder. q is what is searched for. */
  | { page: "list"; tags: string[]; folder?: number; q?: string }
  | { page: "collection"; id: number }
  /** folder is the one the new artifact goes into. */
  | { page: "new"; folder?: number }
  /** A new artifact written by Claude, into folder. */
  | { page: "claude"; folder?: number }
  | { page: "trash" }
  | { page: "settings" }
  | { page: "import" }
  /** collection is the one the artifact is read in. */
  | { page: "artifact"; id: string; collection?: number };

// The ids of core/artifactfs; "new" and "trash" are pages of their own.
const ARTIFACT_ID = /^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$/;
const RESERVED_IDS = new Set(["new", "trash"]);

// The ids of folders and collections.
const NUMBER_ID = /^[1-9][0-9]{0,14}$/;

/** The list, of one folder unless it is 0, filtered by the tags and the search of the address. */
export function listPath(tags: readonly string[] = [], folder = 0, q = ""): string {
  const path = folder ? `/folders/${folder}` : "/";
  const params = new URLSearchParams(tags.map((tag) => ["tag", tag]));
  if (q) params.set("q", q);
  const query = params.toString();
  return query ? `${path}?${query}` : path;
}

export const collectionPath = (id: number): string => `/collections/${id}`;

export const newPath = (folder = 0): string => (folder ? `/artifacts/new?folder=${folder}` : "/artifacts/new");
export const claudePath = (folder = 0): string => (folder ? `/claude?folder=${folder}` : "/claude");
export const trashPath = (): string => "/artifacts/trash";
export const settingsPath = (): string => "/settings";
export const importPath = (): string => "/import";

export function artifactPath(id: string): string | null {
  return ARTIFACT_ID.test(id) && !RESERVED_IDS.has(id) ? `/artifacts/${id}` : null;
}

/** The viewer of an artifact, read in a collection. */
export function collectionArtifactPath(collection: number, id: string): string | null {
  return artifactPath(id) === null ? null : `${collectionPath(collection)}/${id}`;
}

/** The screen of an address. An unknown path shows the list. */
export function parseRoute(pathname: string, search = ""): Route {
  const [first, id, ...rest] = pathname.split("/").slice(1);
  if (first === "artifacts" && id !== undefined && rest.join("") === "") {
    if (id === "new") {
      const folder = new URLSearchParams(search).get("folder") ?? "";
      return NUMBER_ID.test(folder) ? { page: id, folder: Number(folder) } : { page: id };
    }
    if (id === "trash") return { page: id };
    if (artifactPath(id) !== null) return { page: "artifact", id };
  }
  if ((first === "settings" || first === "import") && id === undefined) return { page: first };
  if (first === "claude" && id === undefined) {
    const folder = new URLSearchParams(search).get("folder") ?? "";
    return NUMBER_ID.test(folder) ? { page: first, folder: Number(folder) } : { page: first };
  }
  const params = new URLSearchParams(search);
  const tags = params.getAll("tag");
  const q = params.get("q");
  const list = { page: "list" as const, tags, ...(q && { q }) };
  if (id !== undefined && NUMBER_ID.test(id)) {
    if (first === "folders" && rest.join("") === "") return { ...list, folder: Number(id) };
    if (first === "collections") {
      const [artifact = "", ...more] = rest;
      if (more.join("") === "") {
        if (artifact === "") return { page: "collection", id: Number(id) };
        if (artifactPath(artifact) !== null) return { page: "artifact", id: artifact, collection: Number(id) };
      }
    }
  }
  return list;
}

/** Equal for two addresses of one screen. */
export function screenKey(route: Route): string {
  if (route.page === "artifact" || route.page === "collection") return `${route.page}:${route.id}`;
  return route.page === "list" && route.folder ? `list:${route.folder}` : route.page;
}

export interface BrowserWindow {
  location: { pathname: string; search: string; hash: string };
  history: {
    pushState(data: unknown, unused: string, url: string): void;
    replaceState(data: unknown, unused: string, url: string): void;
  };
  addEventListener(type: "popstate", listener: () => void): void;
}

export interface Location {
  route: Route;
  path: string;
}

export function createRouter(win: BrowserWindow) {
  const listeners = new Set<() => void>();
  const screenListeners = new Set<() => void>();
  const read = (): Location => {
    const { pathname, search, hash } = win.location;
    return { route: parseRoute(pathname, search), path: pathname + search + hash };
  };
  let location = read();
  // Grows with every other screen.
  let screens = 0;

  const update = () => {
    const before = screenKey(location.route);
    location = read();
    if (screenKey(location.route) !== before) {
      // At once, not after rendering: what is shown next, such as a toast
      // right after navigate(), belongs to the new screen.
      screens++;
      for (const listener of screenListeners) listener();
    }
    for (const listener of listeners) listener();
  };
  win.addEventListener("popstate", update);

  return {
    /** The same object until the address changes. */
    location: (): Location => location,
    navigate(path: string): void {
      if (path === location.path) return;
      win.history.pushState(null, "", path);
      update();
    },
    /** As navigate, without a new step of the history. */
    replace(path: string): void {
      if (path === location.path) return;
      win.history.replaceState(null, "", path);
      update();
    },
    /** take() now; the function it returns tells whether the screen is still this one. */
    tokens: {
      take(): () => boolean {
        const taken = screens;
        return () => screens === taken;
      },
    },
    subscribe(listener: () => void): () => void {
      listeners.add(listener);
      return () => void listeners.delete(listener);
    },
    /** Called when another screen is about to be shown. */
    onScreenChange(listener: () => void): () => void {
      screenListeners.add(listener);
      return () => void screenListeners.delete(listener);
    },
  };
}

export type Router = ReturnType<typeof createRouter>;

// ---- Links ----

export interface LinkClick {
  /** The href attribute as written. */
  href: string;
  /** The address of the page. */
  base: string;
  button: number;
  metaKey: boolean;
  ctrlKey: boolean;
  shiftKey: boolean;
  altKey: boolean;
  target: string;
  download: boolean;
}

export type LinkAction =
  /** Leave the click to the webview. */
  | { kind: "default" }
  | { kind: "block" }
  | { kind: "navigate"; path: string }
  /** Open another app window (Cmd+click, Ctrl+click). */
  | { kind: "window"; path: string }
  /** Open with the system's browser or mail program. */
  | { kind: "external"; url: string };

export function linkAction(click: LinkClick): LinkAction {
  if (click.href.startsWith("#")) return { kind: "default" };
  let url: URL;
  let base: URL;
  try {
    base = new URL(click.base);
    url = new URL(click.href, base);
  } catch {
    return { kind: "block" };
  }
  // URL.origin is "null" for the mygo scheme: compare the parts.
  const internal = url.protocol === base.protocol && url.host === base.host && !url.username && !url.password;
  if (!internal) {
    if (!["http:", "https:", "mailto:"].includes(url.protocol)) return { kind: "block" };
    return click.button === 0 ? { kind: "external", url: url.href } : { kind: "default" };
  }
  if (click.button !== 0 || click.download || (click.target !== "" && click.target !== "_self")) {
    return { kind: "default" };
  }
  const path = url.pathname + url.search + url.hash;
  if (click.metaKey || click.ctrlKey) return { kind: "window", path };
  if (click.shiftKey || click.altKey) return { kind: "default" };
  return { kind: "navigate", path };
}
