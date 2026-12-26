import { describe, expect, test } from "bun:test";
import { createRuns, doneMessage, NEW_RUN, progressLine } from "./claude.ts";

function call() {
  let resolve!: (value: string) => void;
  let reject!: (error: unknown) => void;
  const seen = { text: "", signal: null as AbortSignal | null, onStage: (_: string) => {}, calls: 0 };
  const run = (text: string, signal: AbortSignal, onStage: (stage: string) => void) => {
    Object.assign(seen, { text, signal, onStage, calls: seen.calls + 1 });
    return new Promise<string>((ok, no) => {
      resolve = ok;
      reject = no;
    });
  };
  return { run, seen, resolve: (v: string) => resolve(v), reject: (e: unknown) => reject(e) };
}

function start(text = "a page") {
  const runs = createRuns(() => 1000);
  const c = call();
  const done: string[] = [];
  const failed: string[] = [];
  runs.setText(NEW_RUN, text);
  runs.start(NEW_RUN, c.run, (v) => done.push(v), (m) => failed.push(m));
  return { runs, c, done, failed };
}

const settle = () => new Promise((ok) => setTimeout(ok, 0));

describe("runs", () => {
  test("a run that succeeds clears its text", async () => {
    const { runs, c, done } = start();
    expect(runs.get(NEW_RUN)).toEqual({ text: "a page", running: true, stage: "", startedAt: 1000, error: "" });
    c.seen.onStage("saving");
    expect(runs.get(NEW_RUN).stage).toBe("saving");
    // One at a time.
    runs.start(NEW_RUN, c.run, () => {}, () => {});
    expect(c.seen.calls).toBe(1);
    c.resolve("made");
    await settle();
    expect(done).toEqual(["made"]);
    expect(runs.get(NEW_RUN).text).toBe("");
  });

  test("a failed run keeps its text and says why", async () => {
    const { runs, c, done, failed } = start();
    c.reject(new Error("no claude"));
    await settle();
    expect(runs.get(NEW_RUN)).toEqual({ text: "a page", running: false, stage: "", startedAt: 0, error: "no claude" });
    expect(failed).toEqual(["no claude"]);
    expect(done).toEqual([]);
  });

  test("a cancelled run keeps its text and says nothing", async () => {
    const { runs, c, failed } = start();
    runs.cancel(NEW_RUN);
    expect(c.seen.signal?.aborted).toBe(true);
    c.reject(c.seen.signal?.reason);
    await settle();
    expect(runs.get(NEW_RUN)).toEqual({ text: "a page", running: false, stage: "", startedAt: 0, error: "" });
    expect(failed).toEqual([]);
  });

  test("blank text starts nothing", () => {
    const { runs, c } = start("  \n");
    expect(c.seen.calls).toBe(0);
    expect(runs.get(NEW_RUN).running).toBe(false);
  });
});

test("progress and result lines", () => {
  const session = { text: "x", running: true, stage: "asking", startedAt: 1000, error: "" };
  expect(progressLine(session, 66_500)).toBe("Claude is writing… 1:05");
  expect(progressLine({ ...session, stage: "saving" }, 500)).toBe("Saving… 0:00");
  expect(doneMessage(false, 1, [])).toBe("Artifact created.");
  expect(doneMessage(true, 3, ["Left out: .env."])).toBe("Revised: version 3. Network is off. Left out: .env.");
});
