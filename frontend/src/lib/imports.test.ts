import { describe, expect, test } from "bun:test";
import { appName, createRun, itemNote, summaryLine } from "./imports.ts";

const item = (status: string, more: { newId?: string; error?: string } = {}) => ({
  source: "ccviewer",
  id: "a",
  title: "A",
  status,
  ...more,
});

describe("the report", () => {
  test("counts by status", () => {
    expect(summaryLine([])).toBe("No artifacts to import.");
    expect(summaryLine([item("imported"), item("imported"), item("failed")])).toBe("2 imported, 0 skipped, 1 failed");
  });

  test("notes what is not plain", () => {
    expect(itemNote(item("imported", { newId: "a" }))).toBe("");
    expect(itemNote(item("imported", { newId: "a-2" }))).toBe("The id was taken: now a-2");
    expect(itemNote(item("skipped", { newId: "a" }))).toBe("Imported before");
    expect(itemNote(item("failed", { error: "no files" }))).toBe("no files");
  });

  test("names the apps", () => {
    expect([appName("ccviewer"), appName("ccweb"), appName("other")]).toEqual(["CC Viewer", "ccweb", "other"]);
  });
});

describe("createRun", () => {
  test("one run at a time, kept until the next", async () => {
    let calls = 0;
    let finish = (_: string) => {};
    let done = 0;
    const run = createRun(
      () => new Promise<string>((resolve) => ((finish = resolve), calls++)),
      String,
      () => done++,
    );
    let heard = 0;
    run.subscribe(() => heard++);
    const first = run.start();
    void run.start();
    expect([calls, run.state().running]).toEqual([1, true]);
    finish("report");
    await first;
    expect(run.state()).toEqual({ running: false, result: "report", error: "" });
    expect([done, heard]).toEqual([1, 2]);
  });

  test("keeps why it failed", async () => {
    const run = createRun(
      () => Promise.reject(new Error("CC Viewer is running; quit it first")),
      (error) => (error as Error).message,
    );
    await run.start();
    expect(run.state()).toEqual({ running: false, result: null, error: "CC Viewer is running; quit it first" });
  });
});
