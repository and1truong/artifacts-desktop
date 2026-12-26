import { describe, expect, test } from "bun:test";
import { artifactFrameURL } from "./frames.ts";
import { fileOf, highlightAt, neighbours, pagesOf, pageURL, requestedFile, sameTarget, targetOf } from "./nav.ts";

const html = { kind: "html", entry: "index.html" };

const pages = pagesOf([
  { title: "Intro", path: "index.html" },
  {
    title: "Setup",
    path: "setup.html",
    children: [
      { title: "macOS", path: "setup.html", fragment: "macos" },
      { title: "Guide", path: "guide/" },
    ],
  },
  { title: "End", path: "end.html", fragment: "last" },
]);

const host = "h0123456789abcdef";
const base = `artifact://${host}/a/demo/`;

describe("the pages of a tree", () => {
  test("are in reading order, with their depth", () => {
    expect(pages.map((p) => [p.title, p.depth, p.fragment])).toEqual([
      ["Intro", 0, ""],
      ["Setup", 0, ""],
      ["macOS", 1, "macos"],
      ["Guide", 1, ""],
      ["End", 0, "last"],
    ]);
  });

  test("a folder and the artifact's own page stand for a file", () => {
    expect(fileOf("", html)).toBe("index.html");
    expect(fileOf("guide/", html)).toBe("guide/index.html");
    expect(fileOf("index.html", { kind: "tsx", entry: "App.tsx" })).toBe("App.tsx");
    expect(fileOf("index.html", { kind: "html", entry: "main.html" })).toBe("index.html");
  });
});

describe("addresses", () => {
  test("the entry is the address of the artifact, so a section of it only scrolls", () => {
    const target = targetOf({ title: "s", path: "index.html", fragment: "s 2", depth: 0 }, html);
    expect(target).toEqual({ file: "", fragment: "s 2" });
    expect(pageURL(base, 3, target)).toBe(`${base}?v=3#s%202`);
    expect(pageURL(base, 3, { file: "", fragment: "" })).toBe(`${base}?v=3`);
  });

  test("other files are escaped, segment by segment", () => {
    const url = pageURL(base, 1, { file: "a dir/q?#%.html", fragment: "x#y" });
    expect(url).toBe(`${base}a%20dir/q%3F%23%25.html?v=1#x%23y`);
    expect(artifactFrameURL(url)).toBe(url);
    expect(pageURL(base, 1, { file: "guide/", fragment: "" })).toBe(`${base}guide/?v=1`);
  });

  test("the same target is told apart from another", () => {
    expect(sameTarget({ file: "a", fragment: "" }, { file: "a", fragment: "" })).toBe(true);
    expect(sameTarget({ file: "a", fragment: "" }, { file: "a", fragment: "x" })).toBe(false);
  });
});

describe("a document request", () => {
  test("counts only for the origin and the artifact shown", () => {
    expect(requestedFile(base, "demo", { host, path: "/a/demo/guide/" })).toBe("guide/");
    expect(requestedFile(base, "demo", { host, path: "/a/demo/" })).toBe("");
    expect(requestedFile(`http://${host}.artifact.localhost/a/demo/`, "demo", { host, path: "/a/demo/x.html" })).toBe("x.html");
    expect(requestedFile(base, "demo", { host: "hfedcba9876543210", path: "/a/demo/x.html" })).toBeNull();
    expect(requestedFile(base, "demo", { host, path: "/a/other/x.html" })).toBeNull();
  });
});

describe("the highlight", () => {
  test("starts at the item of the entry, or at none", () => {
    expect(highlightAt(pages, -1, "", html)).toBe(0);
    expect(highlightAt(pages, -1, "", { kind: "html", entry: "other.html" })).toBe(-1);
  });

  test("follows a page of the tree, the whole page before a section", () => {
    expect(highlightAt(pages, 0, "setup.html", html)).toBe(1);
    expect(highlightAt(pages, 0, "guide/index.html", html)).toBe(3);
    expect(highlightAt(pages, 0, "end.html", html)).toBe(4);
  });

  test("stays on a section of the same page, and on a page not listed", () => {
    expect(highlightAt(pages, 2, "setup.html", html)).toBe(2);
    expect(highlightAt(pages, 2, "nowhere.html", html)).toBe(2);
  });

  test("Previous and Next", () => {
    expect(neighbours(pages, -1)).toEqual({ previous: undefined, next: 0 });
    expect(neighbours(pages, 0)).toEqual({ previous: undefined, next: 1 });
    expect(neighbours(pages, 4)).toEqual({ previous: 3, next: undefined });
    expect(neighbours(pages, 0, (p) => p.path === "setup.html")).toEqual({ previous: undefined, next: 1 });
    expect(neighbours(pages, 4, (p) => p.path === "setup.html")).toEqual({ previous: 2, next: undefined });
  });
});
