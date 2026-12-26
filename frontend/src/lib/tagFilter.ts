// The tag filter of the artifact list (spec 09 line 59): the tags of the
// address, the row of chips and what "All tags" holds. Copied, in part, from
// ccviewer/frontend/src/lib/artifactFilters.ts.

import { fold, tagKey } from "../../../../ccviewer/frontend/src/lib/fold.ts";
import type { Artifact, ArtifactTag } from "../mygo.ts";

/** The tags of an address, each once. */
export function selectedTags(tags: readonly string[]): string[] {
  const found = new Map<string, string>();
  for (const tag of tags) {
    const key = tagKey(tag);
    if (key && !found.has(key)) found.set(key, tag);
  }
  return [...found.values()];
}

/** The selection with the tag taken out, or put in if it was not there. */
export function toggleTag(selected: readonly string[], tag: string): string[] {
  const key = tagKey(tag);
  const others = selected.filter((other) => tagKey(other) !== key);
  return others.length < selected.length ? others : [...selected, tag];
}

/** The artifacts that have every tag. */
export function withTags(artifacts: readonly Artifact[], tags: readonly string[]): Artifact[] {
  const keys = tags.map(tagKey);
  return artifacts.filter((artifact) => {
    const own = new Set(artifact.tags.map(tagKey));
    return keys.every((key) => own.has(key));
  });
}

export interface TagChoice {
  name: string;
  count: number;
  selected: boolean;
}

/**
 * Every tag with its count, in the order given, which is the most used first. A
 * selected tag that no artifact has comes last with 0, so it can be taken off.
 */
export function tagChoices(tags: readonly ArtifactTag[], selected: readonly string[]): TagChoice[] {
  const wanted = new Map(selected.map((tag) => [tagKey(tag), tag]));
  const choices = tags.map(({ name, count }) => ({ name, count, selected: wanted.delete(tagKey(name)) }));
  return [...choices, ...[...wanted.values()].map((name) => ({ name, count: 0, selected: true }))];
}

const ROW_CHIPS = 10;
const ROW_OTHERS = 7;

/** The chips of the row: the selected tags and the 7 most used others, 10 at most. */
export function rowChoices(choices: readonly TagChoice[]): TagChoice[] {
  const selected = choices.filter((choice) => choice.selected).slice(0, ROW_CHIPS);
  const others = choices.filter((choice) => !choice.selected).slice(0, Math.min(ROW_OTHERS, ROW_CHIPS - selected.length));
  const shown = new Set([...selected, ...others]);
  // In the order of the counts, so a chip stays put when it is clicked.
  return choices.filter((choice) => shown.has(choice));
}

/** The choices whose name holds the text typed into "Filter tags". */
export function findChoices(choices: readonly TagChoice[], text: string): TagChoice[] {
  const wanted = fold(text.trim());
  return choices.filter((choice) => fold(choice.name).includes(wanted));
}

const artifacts = (count: number) => (count === 1 ? "artifact" : "artifacts");

export function resultLine(shown: number, total: number, tags: readonly string[], query = ""): string {
  if (tags.length === 0 && !query) return `${total} ${artifacts(total)}`;
  const matching = query ? ` matching “${query}”` : "";
  const tagged = tags.length > 0 ? ` tagged ${tags.join(" and ")}` : "";
  return `${shown} of ${total} ${artifacts(total)}${matching}${tagged}`;
}
