// What the list and the viewer decide and write about an artifact. Parts are
// copied from ccviewer/frontend/src/lib/artifactViewer.ts and artifactFilters.ts.

import type { Heading } from "../../../../ccviewer/frontend/src/lib/markdown/parse.ts";
import type { Artifact } from "../mygo.ts";
import { fileSize } from "./artifactEdit.ts";

// ---- Frames ----

type Framing = Pick<Artifact, "kind" | "ownWindow">;

/**
 * Whether the artifact is only run in a window of its own. A Markdown artifact
 * is drawn by the app's page and keeps no data, so the switch means nothing for
 * it.
 */
export const opensInWindow = ({ kind, ownWindow }: Framing): boolean => ownWindow && kind !== "md";

/**
 * Whether "Open in new window" is offered. That window has the files as they
 * are, so a Markdown artifact would be its raw text there.
 */
export const offersWindow = ({ kind }: Pick<Framing, "kind">): boolean => kind !== "md";

/** Whether the viewer may put the artifact in a frame: never an own_window one. */
export const isFramed = (artifact: Framing): boolean => artifact.kind !== "md" && !artifact.ownWindow;

/**
 * Another key means another frame. A loaded page keeps the policy it came with,
 * so a switch of the network needs a new frame, as a new version does.
 */
export const frameKey = ({ id, version, network }: Pick<Artifact, "id" | "version" | "network">): string =>
  `${id} ${version} ${network}`;

// ---- The widths of the frame ----

export type ViewWidth = "fit" | "768" | "390";

/** The choice, its label and its tooltip. */
export const VIEW_WIDTHS: readonly (readonly [ViewWidth, string, string])[] = [
  ["fit", "Fit", "Fit to window"],
  ["768", "768", "768 px wide"],
  ["390", "390", "390 px wide"],
];

/** The width the frame has: without the control to change it, always fit. */
export const shownWidth = (control: boolean, chosen: ViewWidth): ViewWidth => (control ? chosen : "fit");

// ---- Sort and layout of the list ----

export type ArtifactSort = "newest" | "oldest" | "title";
export type ArtifactLayout = "grid" | "list";

export const SORTS: readonly (readonly [ArtifactSort, string])[] = [
  ["newest", "Newest first"],
  ["oldest", "Oldest first"],
  ["title", "Title A to Z"],
];

export const LAYOUTS: readonly (readonly [ArtifactLayout, string])[] = [
  ["grid", "Grid"],
  ["list", "List"],
];

/** The stored choice if it is one of the choices, else the first of them. */
export function storedChoice<T extends string>(stored: string | null, choices: readonly (readonly [T, string])[]): T {
  return (choices.find(([value]) => value === stored) ?? choices[0]!)[0];
}

type Sortable = Pick<Artifact, "id" | "title" | "createdAt">;

const byId = (a: Sortable, b: Sortable) => (a.id < b.id ? -1 : a.id > b.id ? 1 : 0);

const orders: Record<ArtifactSort, (a: Sortable, b: Sortable) => number> = {
  newest: (a, b) => b.createdAt - a.createdAt || byId(a, b),
  oldest: (a, b) => a.createdAt - b.createdAt || byId(a, b),
  title: (a, b) => a.title.localeCompare(b.title) || byId(a, b),
};

export function sortArtifacts<T extends Sortable>(artifacts: readonly T[], sort: ArtifactSort): T[] {
  return [...artifacts].sort(orders[sort]);
}

// ---- Texts ----

export const KIND_BADGES: Record<string, string> = { html: "HTML", md: "MD", tsx: "TSX" };

const GRID_CHIPS = 3;

/** The tags a card shows and how many it leaves out, which only a grid does. */
export function cardTags(tags: readonly string[], layout: ArtifactLayout = "grid"): { shown: string[]; more: number } {
  const shown = layout === "grid" ? tags.slice(0, GRID_CHIPS) : [...tags];
  return { shown, more: tags.length - shown.length };
}

const DATE = new Intl.DateTimeFormat("en-US", { month: "short", day: "numeric", year: "numeric" });

/** "Mar 3, 2026", in local time. */
export const cardDate = (ms: number): string => DATE.format(ms);

/** The folder of an artifact, or a file in it, in the form of the system's paths. */
export function itemPath(itemsDir: string, id: string, entry?: string): string {
  // Only a Windows path has backslashes and no slash.
  const separator = itemsDir.includes("\\") && !itemsDir.includes("/") ? "\\" : "/";
  return [itemsDir, id, ...(entry === undefined ? [] : [entry])].join(separator);
}

/** The entry file of the current version, which is in items/<id>/v<n>/. */
export function entryPath(itemsDir: string, { id, version, entry }: Pick<Artifact, "id" | "version" | "entry">): string {
  return itemPath(itemPath(itemsDir, id), `v${version}`, entry);
}

const SHOWN_ADDRESS = 200;

/** The start of an address, at most 200 characters of it. */
export function shortAddress(url: string): string {
  const chars = [...url];
  return chars.length > SHOWN_ADDRESS ? `${chars.slice(0, SHOWN_ADDRESS).join("")}…` : url;
}

// ---- The details ----

const KINDS: Record<string, string> = { html: "HTML", md: "Markdown", tsx: "React (TSX)" };

export const typeLine = ({ kind, entry }: Pick<Artifact, "kind" | "entry">): string => `${KINDS[kind] ?? kind} · ${entry}`;

export const sizeLine = ({ size, files }: Pick<Artifact, "size" | "files">): string =>
  `${fileSize(size)} · ${files} ${files === 1 ? "file" : "files"}`;

/** Closed, open while pointed at or focused, or open until closed. */
export type Details = "closed" | "peek" | "pinned";

export type DetailsEvent =
  /** The pointer came over them, or the focus into them. */
  | { type: "enter" }
  /** The pointer or the focus left; held tells that the other still holds them. */
  | { type: "leave"; held: boolean }
  /** Their button was clicked. */
  | { type: "click" }
  /** Esc, or a click elsewhere. */
  | { type: "dismiss" };

export function nextDetails(now: Details, event: DetailsEvent): Details {
  switch (event.type) {
    case "enter":
      return now === "closed" ? "peek" : now;
    case "leave":
      return now === "peek" && !event.held ? "closed" : now;
    case "click":
      return now === "pinned" ? "closed" : "pinned";
    case "dismiss":
      return "closed";
  }
}

// ---- Contents ----

/** The headings the table of contents lists: levels 1 to 3. */
export const contentsOf = (headings: readonly Heading[]): Heading[] => headings.filter((heading) => heading.level <= 3);

/**
 * The heading a reader is at: the last whose top is at or above limit, the first
 * while none is, and -1 with no heading. topOf must not fall from one heading
 * to the next, as in a document read downwards; it is asked of a few of them
 * only.
 */
export function headingAt(count: number, topOf: (index: number) => number, limit: number): number {
  let low = 0;
  let high = count - 1;
  while (low < high) {
    const middle = Math.ceil((low + high) / 2);
    if (topOf(middle) <= limit) low = middle;
    else high = middle - 1;
  }
  return count > 0 ? low : -1;
}
