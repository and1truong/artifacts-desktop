// The import from CC Viewer and ccweb (docs/artifacts/00-overview.md §8): only
// the user starts it.

import { useSyncExternalStore } from "react";
import { appName, createRun, itemNote, summaryLine } from "../../lib/imports.ts";
import { artifactPath, listPath } from "../../lib/router.ts";
import { type ImportResult, Imports } from "../../mygo.ts";
import { errorText } from "../context.ts";
import { TopBar } from "../TopBar.tsx";
import { artifactsChanged, useArtifactData } from "./data.ts";

const run = createRun(Imports.run, errorText, artifactsChanged);

export function ImportPage() {
  const { data, error } = useArtifactData(Imports.sources);
  const state = useSyncExternalStore(run.subscribe, run.state);

  return (
    <>
      <TopBar crumbs={[{ label: "Artifacts", href: listPath() }, { label: "Import" }]} />
      <div className="content">
        <header className="art-header">
          <h1>Import from CC Viewer / ccweb</h1>
          <p className="muted">
            Quit CC Viewer and ccweb first. Their data is only read. Imported artifacts have the network on; what they
            saved in the browser is not carried over. Importing again adds only what is new.
          </p>
        </header>
        {!data && error && (
          <p className="error" role="alert">
            Error: {error}
          </p>
        )}
        {!data && !error && <p className="muted">Loading…</p>}
        {data?.length === 0 && <p>Nothing to import from: this run has a data directory of its own.</p>}
        {data && data.length > 0 && (
          <>
            <ul>
              {data.map((source) => (
                <li key={source.name}>
                  {appName(source.name)}: <code>{source.dir}</code>
                </li>
              ))}
            </ul>
            <button type="button" className="button button-primary" disabled={state.running} onClick={() => void run.start()}>
              {state.running ? "Importing…" : "Import"}
            </button>
          </>
        )}
        {state.error && (
          <p className="error" role="alert">
            {state.error}
          </p>
        )}
        {state.result && <Report result={state.result} />}
      </div>
    </>
  );
}

function Report({ result }: { result: ImportResult }) {
  const { sources, items } = result.report;
  return (
    <section aria-label="Report">
      {result.error && (
        <p className="error" role="alert">
          The import stopped early: {result.error}
        </p>
      )}
      {sources.map((source) =>
        source.error ? (
          <p key={source.name} className="error" role="alert">
            {appName(source.name)}: nothing was imported: {source.error}
          </p>
        ) : (
          !source.found && (
            <p key={source.name} className="muted">
              {appName(source.name)}: no data found.
            </p>
          )
        ),
      )}
      <p role="status">{summaryLine(items)}</p>
      {items.length > 0 && (
        <table className="import-report">
          <thead>
            <tr>
              <th>Artifact</th>
              <th>From</th>
              <th>Result</th>
              <th>Note</th>
            </tr>
          </thead>
          <tbody>
            {items.map((item) => {
              const path = item.status === "imported" ? artifactPath(item.newId ?? "") : null;
              return (
                <tr key={`${item.source}/${item.id}`}>
                  <td>{path ? <a href={path}>{item.title}</a> : item.title}</td>
                  <td>{appName(item.source)}</td>
                  <td className={item.status === "failed" ? "error" : undefined}>{item.status}</td>
                  <td>{itemNote(item)}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}
    </section>
  );
}
