import { describe, expect, test } from "bun:test";
import type { Version } from "../mygo.ts";
import { authorLabel, previewKey, previewOf, restoredMessage, uploadedMessage, versionLine } from "./history.ts";
import { frameKey } from "./view.ts";

const version = (n: number): Version => ({
  n,
  kind: "html",
  entry: "index.html",
  source: "file",
  originName: "index.html",
  size: 1,
  files: 1,
  author: "cli",
  note: "",
  createdAt: new Date(2026, 2, 3, 14, 5).getTime(),
});

describe("previewOf", () => {
  const artifact = { id: "demo", version: 3 };

  test("an old version picked is previewed", () => {
    expect(previewOf({ id: "demo", version: version(2) }, artifact)?.n).toBe(2);
  });

  test("the current version is shown as the artifact, never as a preview", () => {
    expect(previewOf({ id: "demo", version: version(3) }, artifact)).toBeNull();
    expect(previewOf(null, artifact)).toBeNull();
  });

  test("a pick made of another artifact is dropped", () => {
    expect(previewOf({ id: "other", version: version(2) }, artifact)).toBeNull();
  });
});

test("a preview has a frame of its own", () => {
  expect(previewKey("demo", 2)).not.toBe(previewKey("demo", 1));
  expect(previewKey("demo", 2)).not.toBe(frameKey({ id: "demo", version: 2, network: false }));
});

test("the lines of the history", () => {
  expect(versionLine(version(1))).toStartWith("Command line · Mar 3, 2026");
  expect(authorLabel("agent")).toBe("Claude");
  expect(authorLabel("robot")).toBe("robot");
  expect(restoredMessage(1, 4)).toBe("Restored version 1 as version 4. Network is off.");
});

test("what is told after an upload: the version, then the notes", () => {
  expect(uploadedMessage(4, [])).toBe("Uploaded as version 4.");
  expect(uploadedMessage(2, null)).toBe("Uploaded as version 2.");
  expect(uploadedMessage(2, ["Entry: a.html.", "1 hidden file left out."])).toBe(
    "Uploaded as version 2. Entry: a.html. 1 hidden file left out.",
  );
});
