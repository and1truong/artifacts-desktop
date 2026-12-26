import { describe, expect, test } from "bun:test";
import { cardTags, entryPath, frameKey, headingAt, isFramed, itemPath, opensInWindow, shortAddress, shownWidth, nextDetails, sizeLine, typeLine, SORTS, sortArtifacts, storedChoice, offersWindow } from "./view.ts";

describe("framing", () => {
  test("an own_window artifact is never put in a frame", () => {
    for (const kind of ["html", "tsx", "md"]) {
      expect([kind, isFramed({ kind, ownWindow: true })]).toEqual([kind, false]);
    }
  });

  test("without the switch, HTML and TSX are framed and Markdown is not", () => {
    expect(isFramed({ kind: "html", ownWindow: false })).toBe(true);
    expect(isFramed({ kind: "tsx", ownWindow: false })).toBe(true);
    expect(isFramed({ kind: "md", ownWindow: false })).toBe(false);
  });

  test("Markdown does not open in a window of its own", () => {
    expect(opensInWindow({ kind: "md", ownWindow: true })).toBe(false);
    expect(opensInWindow({ kind: "html", ownWindow: true })).toBe(true);
    expect(opensInWindow({ kind: "html", ownWindow: false })).toBe(false);
  });

  test("a new version or a switch of the network means a new frame", () => {
    const key = frameKey({ id: "a", version: 1, network: true });
    expect(frameKey({ id: "a", version: 1, network: true })).toBe(key);
    expect(frameKey({ id: "a", version: 2, network: true })).not.toBe(key);
    expect(frameKey({ id: "a", version: 1, network: false })).not.toBe(key);
    expect(frameKey({ id: "b", version: 1, network: true })).not.toBe(key);
  });
});

test("without the width control the frame is always fit", () => {
  for (const chosen of ["fit", "768", "390"] as const) {
    expect(shownWidth(false, chosen)).toBe("fit");
    expect(shownWidth(true, chosen)).toBe(chosen);
  }
});

test("cardTags keeps three", () => {
  expect(cardTags(["a", "b"])).toEqual({ shown: ["a", "b"], more: 0 });
  expect(cardTags(["a", "b", "c", "d", "e"])).toEqual({ shown: ["a", "b", "c"], more: 2 });
  expect(cardTags(["a", "b", "c", "d"], "list")).toEqual({ shown: ["a", "b", "c", "d"], more: 0 });
});

test("the list is sorted by date or title", () => {
  const list = [
    { id: "b", title: "Beta", createdAt: 2 },
    { id: "c", title: "alpha", createdAt: 3 },
    { id: "a", title: "Beta", createdAt: 2 },
  ];
  const ids = SORTS.map(([sort]) => sortArtifacts(list, sort).map((a) => a.id).join(""));
  expect(ids).toEqual(["cab", "abc", "cab"]);
});

test("a stored choice that is none of the choices is the first", () => {
  expect(storedChoice("title", SORTS)).toBe("title");
  expect(storedChoice("size", SORTS)).toBe("newest");
  expect(storedChoice(null, SORTS)).toBe("newest");
});

test("itemPath uses the separator of the system", () => {
  expect(itemPath("/d/items", "x", "index.html")).toBe("/d/items/x/index.html");
  expect(itemPath("C:\\d\\items", "x")).toBe("C:\\d\\items\\x");
  expect(entryPath("/d/items", { id: "x", version: 3, entry: "a/b.html" })).toBe("/d/items/x/v3/a/b.html");
});

test("shortAddress cuts after 200 characters", () => {
  expect(shortAddress("a".repeat(200))).toBe("a".repeat(200));
  expect(shortAddress("a".repeat(201))).toBe("a".repeat(200) + "…");
});

test("headingAt is the last heading above the limit", () => {
  const tops = [-100, -5, 40];
  expect(headingAt(3, (i) => tops[i]!, 0)).toBe(1);
  expect(headingAt(3, () => 10, 0)).toBe(0);
  expect(headingAt(0, () => 0, 0)).toBe(-1);
});

describe("details", () => {
  test("type and size", () => {
    expect(typeLine({ kind: "tsx", entry: "index.tsx" })).toBe("React (TSX) · index.tsx");
    expect(sizeLine({ size: 2048, files: 1 })).toBe("2.0 KB · 1 file");
  });

  test("open while held, pinned by a click", () => {
    expect(nextDetails("closed", { type: "enter" })).toBe("peek");
    expect(nextDetails("peek", { type: "leave", held: true })).toBe("peek");
    expect(nextDetails("peek", { type: "leave", held: false })).toBe("closed");
    expect(nextDetails("peek", { type: "click" })).toBe("pinned");
    expect(nextDetails("pinned", { type: "leave", held: false })).toBe("pinned");
    expect(nextDetails("pinned", { type: "dismiss" })).toBe("closed");
  });
});

test("a Markdown artifact is not offered a window, which would show its text", () => {
  expect(["html", "tsx", "md"].map((kind) => offersWindow({ kind }))).toEqual([true, true, false]);
});
