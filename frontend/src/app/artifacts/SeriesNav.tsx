// Previous and Next of the viewer, within a collection.

import { seriesOf } from "../../lib/organize.ts";
import { collectionArtifactPath, collectionPath } from "../../lib/router.ts";
import { Artifacts, Organize } from "../../mygo.ts";
import { useApp } from "../context.ts";
import { IconButton } from "../Icons.tsx";
import { useArtifactData } from "./data.ts";

export function SeriesNav({ artifactId, from }: { artifactId: string; from: number | undefined }) {
  const { router } = useApp();
  const collections = useArtifactData(Organize.overview).data?.collections;
  const artifacts = useArtifactData(Artifacts.list).data?.artifacts;
  const series = seriesOf(collections ?? [], artifactId, from);
  if (!series) return null;
  const { collection, index, previous, next } = series;

  // In place of this one: the way back stays the way out of the series.
  const go = (id: string | undefined) => {
    const path = id === undefined ? null : collectionArtifactPath(collection.id, id);
    if (path !== null) router.replace(path);
  };
  const named = (word: string, id: string | undefined) => {
    const title = artifacts?.find((a) => a.id === id)?.title;
    return title ? `${word}: ${title}` : word;
  };

  return (
    <nav className="series-nav" aria-label={`Collection ${collection.name}`}>
      <a href={collectionPath(collection.id)} title={collection.name}>
        {collection.name}
      </a>
      <IconButton name="previous" label={named("Previous", previous)} disabled={previous === undefined} onClick={() => go(previous)} />
      <span className="muted">
        {index + 1}/{collection.artifactIds.length}
      </span>
      <IconButton name="next" label={named("Next", next)} disabled={next === undefined} onClick={() => go(next)} />
    </nav>
  );
}
