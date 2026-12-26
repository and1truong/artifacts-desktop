// What the version history of the viewer decides and writes
// (docs/artifacts/00-overview.md §5).

import type { Artifact, Version } from "../mygo.ts";

/** A version the user picked in the history of the artifact id. */
export interface Chosen {
  id: string;
  version: Version;
}

/**
 * The old version to preview, or null to show the artifact as it is: with
 * nothing picked, a pick made of another artifact, or the current version, which
 * is never shown as a preview.
 */
export function previewOf(chosen: Chosen | null, artifact: Pick<Artifact, "id" | "version">): Version | null {
  return chosen && chosen.id === artifact.id && chosen.version.n !== artifact.version ? chosen.version : null;
}

/** Another key means another frame; no frame of a current version has it. */
export const previewKey = (id: string, n: number): string => `${id} preview ${n}`;

const AUTHORS: Record<string, string> = { user: "You", cli: "Command line", agent: "Claude", import: "Import" };

export const authorLabel = (author: string): string => AUTHORS[author] ?? author;

const TIME = new Intl.DateTimeFormat("en-US", {
  month: "short",
  day: "numeric",
  year: "numeric",
  hour: "numeric",
  minute: "2-digit",
});

/** Who made a version and when, in local time. */
export const versionLine = ({ author, createdAt }: Pick<Version, "author" | "createdAt">): string =>
  `${authorLabel(author)} · ${TIME.format(createdAt)}`;

export const restoreNote = (n: number): string => `Restored from version ${n}`;

/** After an upload: the version it became, then what its import left out or chose. */
export const uploadedMessage = (version: number, notes: readonly string[] | null): string =>
  [`Uploaded as version ${version}.`, ...(notes ?? [])].join(" ");

export const restoredMessage = (from: number, to: number): string =>
  `Restored version ${from} as version ${to}. Network is off.`;
