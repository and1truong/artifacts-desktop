// The panels of the in-app agent: what to ask Claude for, how far it is, and
// the Cancel that stops it. A run goes on when its screen is left.

import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import { Channel } from "mygo-runtime";
import { createRuns, doneMessage, NEW_RUN, progressLine } from "../../lib/claude.ts";
import { artifactPath, type Router } from "../../lib/router.ts";
import { type ArtifactCreated, Claude } from "../../mygo.ts";
import { showToast } from "../Toasts.tsx";
import { artifactsChanged } from "./data.ts";

const runs = createRuns();

/** The run of a key, as it is now. */
export const useRun = (key: string) => useSyncExternalStore(runs.subscribe, () => runs.get(key));

/** The notes of what was made, told where the user now is. */
function finished(router: Router, { artifact, notes }: ArtifactCreated, revised: boolean): void {
  artifactsChanged();
  const path = artifactPath(artifact.id);
  if (path === null) return;
  const { route } = router.location();
  // Whoever still waits for a new artifact is taken to it.
  if (!revised && route.page === "claude") router.navigate(path);
  const there = router.location().route;
  const shown = there.page === "artifact" && there.id === artifact.id;
  // With an action it stays longer, which notes need.
  const action = !shown
    ? { label: "Open", run: () => router.navigate(path) }
    : notes.length > 0
      ? { label: "OK", run: () => {} }
      : undefined;
  showToast(doneMessage(revised, artifact.version, notes), action);
}

const failed = (message: string) => showToast(`Claude: ${message}`);

export function ClaudeCreateForm({ router, folder }: { router: Router; folder: number }) {
  const create = () =>
    runs.start(
      NEW_RUN,
      (brief, signal, onStage) => Claude.create.with({ signal })({ brief, folder }, new Channel<string>(onStage)),
      (created) => finished(router, created, false),
      // The page shows it.
      (message) => router.location().route.page !== "claude" && failed(message),
    );

  return (
    <AskForm
      runKey={NEW_RUN}
      label="What should Claude make?"
      placeholder="A checklist for the release, with one page for each platform"
      action="Create"
      onSubmit={create}
    />
  );
}

/** A focus above 0, and each new one, puts the focus in the text. */
export function RevisePanel({ router, id, focus }: { router: Router; id: string; focus: number }) {
  const revise = () =>
    runs.start(
      id,
      (instruction, signal, onStage) => Claude.revise.with({ signal })(id, instruction, new Channel<string>(onStage)),
      (revised) => finished(router, revised, true),
      (message) => {
        const { route } = router.location();
        if (route.page !== "artifact" || route.id !== id) failed(message);
      },
    );

  return (
    <aside className="viewer-history" aria-label="Revise with Claude">
      <h2>Revise with Claude</h2>
      <AskForm focus={focus} runKey={id} label="What should change?" placeholder="Add a summary at the top" action="Revise" onSubmit={revise} />
      <p className="muted">The result is a new version, with the network off.</p>
    </aside>
  );
}

function AskForm({
  runKey,
  label,
  placeholder,
  action,
  onSubmit,
  focus = 0,
}: {
  focus?: number;
  runKey: string;
  label: string;
  placeholder: string;
  action: string;
  onSubmit(): void;
}) {
  const session = useRun(runKey);
  const text = useRef<HTMLTextAreaElement>(null);
  useEffect(() => {
    if (focus > 0) text.current?.focus();
  }, [focus]);

  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        onSubmit();
      }}
    >
      <label className="field">
        <span>{label}</span>
        <textarea
          ref={text}
          className="text-input"
          rows={6}
          placeholder={placeholder}
          value={session.text}
          readOnly={session.running}
          onChange={(event) => runs.setText(runKey, event.target.value)}
        />
      </label>
      {session.error && (
        <p className="error" role="alert">
          Error: {session.error}
        </p>
      )}
      {session.running ? (
        <div className="claude-run">
          <Progress runKey={runKey} />
          <button type="button" className="button" onClick={() => runs.cancel(runKey)}>
            Cancel
          </button>
        </div>
      ) : (
        <button type="submit" className="button button-primary" disabled={!session.text.trim()}>
          {action}
        </button>
      )}
    </form>
  );
}

function Progress({ runKey }: { runKey: string }) {
  const session = useRun(runKey);
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, []);
  return (
    <span className="muted" role="status">
      {progressLine(session, now)}
    </span>
  );
}
