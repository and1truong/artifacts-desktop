// The folder tree and the order of collections.

import { fold } from "../../../../ccviewer/frontend/src/lib/fold.ts";
import type { Artifact, ArtifactTag, CollectionView, Folder } from "../mygo.ts";

export interface FolderNode {
  folder: Folder;
  depth: number;
  /** The names from the top, "Work / Reports". */
  path: string;
}

/** Every folder, each before those in it. Folders of one parent keep their order. */
export function folderTree(folders: readonly Folder[]): FolderNode[] {
  const nodes: FolderNode[] = [];
  const add = (parentId: number, depth: number, above: string) => {
    for (const folder of folders) {
      if (folder.parentId !== parentId) continue;
      const path = above ? `${above} / ${folder.name}` : folder.name;
      nodes.push({ folder, depth, path });
      add(folder.id, depth + 1, path);
    }
  };
  add(0, 0, "");
  return nodes;
}

/** The folder id and every folder under it: what is in any of them is in it. */
export function folderAndUnder(folders: readonly Folder[], id: number): Set<number> {
  const inside = new Set([id]);
  for (const { folder } of folderTree(folders)) {
    if (inside.has(folder.parentId) && folder.parentId !== 0) inside.add(folder.id);
  }
  return inside;
}

/** How many of the artifacts are in the folder id or under it. */
export function countIn(artifacts: readonly Artifact[], folders: readonly Folder[], id: number): number {
  const inside = folderAndUnder(folders, id);
  return artifacts.filter((a) => inside.has(a.folderId)).length;
}

/** The folders that folder id may move into: all but itself and those in it. */
export function moveTargets(folders: readonly Folder[], id: number): FolderNode[] {
  const inside = new Set([id]);
  return folderTree(folders).filter(({ folder }) => {
    if (folder.id !== id && !inside.has(folder.parentId)) return true;
    inside.add(folder.id);
    return false;
  });
}

/** ids with the one at index moved by delta places; unchanged past either end. */
export function moved<T>(ids: readonly T[], index: number, delta: number): T[] {
  const next = [...ids];
  const to = index + delta;
  if (index < 0 || index >= next.length || to < 0 || to >= next.length) return next;
  next.splice(to, 0, ...next.splice(index, 1));
  return next;
}

export interface Series {
  collection: CollectionView;
  /** The place of the artifact, from 0. */
  index: number;
  previous?: string;
  next?: string;
}

/**
 * The collection an artifact is read in: the one of the address, or else the
 * only one that has it.
 */
export function seriesOf(collections: readonly CollectionView[], artifactId: string, from?: number): Series | null {
  const having = collections.filter((c) => c.artifactIds.includes(artifactId));
  const collection = having.find((c) => c.id === from) ?? (having.length === 1 ? having[0] : undefined);
  if (!collection) return null;
  const index = collection.artifactIds.indexOf(artifactId);
  return { collection, index, previous: collection.artifactIds[index - 1], next: collection.artifactIds[index + 1] };
}

/** The artifacts of ids, in that order; an id without one is left out. */
export function inOrder(artifacts: readonly Artifact[], ids: readonly string[]): Artifact[] {
  const byId = new Map(artifacts.map((a) => [a.id, a]));
  return ids.flatMap((id) => byId.get(id) ?? []);
}

/**
 * The artifacts a collection can still take: those not in it whose title or id
 * holds the text, accents and case aside.
 */
export function addable(artifacts: readonly Artifact[], members: readonly string[], text: string): Artifact[] {
  const inside = new Set(members);
  const wanted = fold(text.trim());
  return artifacts.filter((a) => !inside.has(a.id) && (fold(a.title).includes(wanted) || a.id.includes(wanted)));
}

/** The tags of the artifacts, the most used first. */
export function tagCounts(artifacts: readonly Artifact[]): ArtifactTag[] {
  const counts = new Map<string, number>();
  for (const artifact of artifacts) for (const tag of artifact.tags) counts.set(tag, (counts.get(tag) ?? 0) + 1);
  return [...counts]
    .map(([name, count]) => ({ name, count }))
    .sort((a, b) => b.count - a.count || (a.name < b.name ? -1 : 1));
}
