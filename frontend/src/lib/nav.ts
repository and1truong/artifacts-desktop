// What the navigation tree of an artifact decides
// (docs/artifacts/00-overview.md §10): the pages it lists, the address of each
// in the frame, and which one is highlighted.

import type { ArtifactPage, Item } from "../mygo.ts";
import { versionedURL } from "./frames.ts";

/** One item of the tree, in the order it is read. */
export interface Page {
  title: string;
  /** A file of the artifact as Go cleaned it; one ending in "/" is its index.html. */
  path: string;
  /** Not escaped. */
  fragment: string;
  /** 0 at the top. */
  depth: number;
}

/** The kind and entry of the version whose tree it is. */
export interface Shown {
  kind: string;
  entry: string;
}

export const pagesOf = (items: readonly Item[], depth = 0): Page[] =>
  items.flatMap((item) => [
    { title: item.title, path: item.path, fragment: item.fragment ?? "", depth },
    ...pagesOf(item.children ?? [], depth + 1),
  ]);

/** The one file a path of the artifact stands for; "" is the artifact's own page. */
export function fileOf(path: string, { kind, entry }: Shown): string {
  if (path === "") return entry;
  const file = path.endsWith("/") ? `${path}index.html` : path;
  // A TSX artifact answers index.html with the page of its entry.
  return kind === "tsx" && file === "index.html" ? entry : file;
}

/** Where the frame or the text is to go. file is "" for the artifact's own page. */
export interface Target {
  file: string;
  fragment: string;
}

export function targetOf({ path, fragment }: Page, shown: Shown): Target {
  // The entry by the address the viewer opened, so that only the fragment
  // differs and the page is not loaded again. By its own name it would be
  // another document, and that of a TSX artifact its source.
  return { file: fileOf(path, shown) === shown.entry ? "" : path, fragment };
}

export const sameTarget = (a: Target, b: Target): boolean => a.file === b.file && a.fragment === b.fragment;

/**
 * The address of target at a version of its artifact. base is the address of
 * the artifact or of its history preview, which ends with "/". The result still
 * goes through artifactFrameURL.
 */
export function pageURL(base: string, version: number, { file, fragment }: Target): string {
  const url = versionedURL(base + file.split("/").map(encodeURIComponent).join("/"), version);
  return fragment ? `${url}#${encodeURIComponent(fragment)}` : url;
}

/**
 * The file of the artifact id that a document request was for, or null when it
 * was for another artifact or origin than that of base.
 */
export function requestedFile(base: string, id: string, { host, path }: ArtifactPage): string | null {
  const own = /^(?:artifact:\/\/|http:\/\/)(h[0-9a-f]{16})[./]/.exec(base)?.[1];
  const prefix = `/a/${id}/`;
  return own === host && path.startsWith(prefix) ? path.slice(prefix.length) : null;
}

/**
 * The index to highlight once path is what is shown, current being that before
 * it, -1 for none. An item of the same file keeps the highlight: it may be one
 * of several sections of the page. A path the tree does not list changes
 * nothing.
 */
export function highlightAt(pages: readonly Page[], current: number, path: string, shown: Shown): number {
  const file = fileOf(path, shown);
  const here = (page: Page | undefined) => page !== undefined && fileOf(page.path, shown) === file;
  if (here(pages[current])) return current;
  const whole = pages.findIndex((page) => here(page) && !page.fragment);
  const found = whole >= 0 ? whole : pages.findIndex(here);
  return found >= 0 ? found : current;
}

/**
 * The indexes of Previous and Next among the pages that steps allows, undefined
 * where there is none. With nothing highlighted, Next is the first.
 */
export function neighbours(
  pages: readonly Page[],
  current: number,
  steps: (page: Page) => boolean = () => true,
): { previous: number | undefined; next: number | undefined } {
  const allowed = pages.flatMap((page, index) => (steps(page) ? [index] : []));
  return {
    previous: allowed.filter((index) => index < current).pop(),
    next: allowed.find((index) => index > current),
  };
}
