import { describe, expect, test } from "bun:test";
import {
  claudePath,
  artifactPath,
  collectionArtifactPath,
  collectionPath,
  createRouter,
  importPath,
  linkAction,
  listPath,
  newPath,
  parseRoute,
  screenKey,
  settingsPath,
  trashPath,
} from "./router.ts";

describe("routes", () => {
  test("an artifact path and back", () => {
    expect(artifactPath("a-1")).toBe("/artifacts/a-1");
    expect(parseRoute("/artifacts/a-1")).toEqual({ page: "artifact", id: "a-1" });
    expect(parseRoute("/artifacts/a-1/")).toEqual({ page: "artifact", id: "a-1" });
  });

  test("no path for what is not an id, so the last segment has no dot", () => {
    for (const id of ["", "a.html", "A", "-a", "new", "trash", "a/b"]) expect([id, artifactPath(id)]).toEqual([id, null]);
  });

  test("anything else is the list", () => {
    for (const path of ["/", "", "/artifacts", "/artifacts/a/b", "/artifacts/new/x", "/other/a"]) {
      expect([path, parseRoute(path)]).toEqual([path, { page: "list", tags: [] }]);
    }
  });

  test("the create and Trash pages, and the tags of the list", () => {
    expect(parseRoute(newPath())).toEqual({ page: "new" });
    expect(parseRoute(trashPath())).toEqual({ page: "trash" });
    expect(listPath()).toBe("/");
    const path = listPath(["a b", "c&d"]);
    expect(parseRoute("/", path.slice(1))).toEqual({ page: "list", tags: ["a b", "c&d"] });
  });

  test("the page of Claude", () => {
    expect([claudePath(), claudePath(3)]).toEqual(["/claude", "/claude?folder=3"]);
    expect(parseRoute("/claude")).toEqual({ page: "claude" });
    expect(parseRoute("/claude", "?folder=3")).toEqual({ page: "claude", folder: 3 });
  });

  test("the folder a new artifact goes into", () => {
    expect(newPath(3)).toBe("/artifacts/new?folder=3");
    expect(parseRoute("/artifacts/new", "?folder=3")).toEqual({ page: "new", folder: 3 });
    for (const search of ["", "?folder=0", "?folder=x"]) expect(parseRoute("/artifacts/new", search)).toEqual({ page: "new" });
  });

  test("what the list is searched for", () => {
    expect(listPath([], 0, "a b&c")).toBe("/?q=a+b%26c");
    const path = listPath(["x"], 3, "duong");
    expect(parseRoute("/folders/3", path.slice("/folders/3".length))).toEqual({ page: "list", tags: ["x"], folder: 3, q: "duong" });
    expect(parseRoute("/", "?q=")).toEqual({ page: "list", tags: [] });
    expect(screenKey(parseRoute("/", "?q=a"))).toBe(screenKey(parseRoute("/")));
  });

  test("folders and collections, whose last segment has no dot", () => {
    expect(parseRoute(listPath([], 3))).toEqual({ page: "list", tags: [], folder: 3 });
    expect(parseRoute("/folders/3", listPath(["x"], 3).slice("/folders/3".length))).toEqual({ page: "list", tags: ["x"], folder: 3 });
    expect(parseRoute(collectionPath(4))).toEqual({ page: "collection", id: 4 });
    expect(collectionArtifactPath(4, "a-1")).toBe("/collections/4/a-1");
    expect(parseRoute("/collections/4/a-1")).toEqual({ page: "artifact", id: "a-1", collection: 4 });
    expect(collectionArtifactPath(4, "a.html")).toBeNull();
    for (const path of ["/folders/0", "/folders/x", "/folders/3/a", "/collections/04", "/collections/4/a/b", "/collections/4/new"]) {
      expect([path, parseRoute(path)]).toEqual([path, { page: "list", tags: [] }]);
    }
  });

  test("each folder and collection is a screen, the tags of one are not", () => {
    const keys = ["/", "/folders/1", "/folders/2", "/collections/1", "/collections/2"].map((path) => screenKey(parseRoute(path)));
    expect(new Set(keys).size).toBe(5);
    expect(screenKey(parseRoute("/folders/1", "?tag=a"))).toBe(keys[1]!);
  });

  test("the Settings page", () => {
    expect(parseRoute(settingsPath())).toEqual({ page: "settings" });
  });

  test("the import page", () => {
    expect(parseRoute(importPath())).toEqual({ page: "import" });
  });

  test("the router tells of a new screen", () => {
    const location = { pathname: "/", search: "", hash: "" };
    const router = createRouter({
      location,
      history: {
        pushState: (_data, _unused, url) => void (location.pathname = url),
        replaceState: (_data, _unused, url) => void (location.pathname = url),
      },
      addEventListener: () => {},
    });
    let screens = 0;
    router.onScreenChange(() => screens++);
    const onScreen = router.tokens.take();
    expect(onScreen()).toBe(true);
    router.navigate("/artifacts/a");
    router.navigate("/artifacts/a");
    expect(onScreen()).toBe(false);
    expect(screens).toBe(1);
    expect(router.location().route).toEqual({ page: "artifact", id: "a" });
  });
});

describe("linkAction", () => {
  const click = {
    base: "mygo://localhost/",
    button: 0,
    metaKey: false,
    ctrlKey: false,
    shiftKey: false,
    altKey: false,
    target: "",
    download: false,
  };

  test("internal, external and refused addresses", () => {
    expect(linkAction({ ...click, href: "/artifacts/a" })).toEqual({ kind: "navigate", path: "/artifacts/a" });
    expect(linkAction({ ...click, href: "/", metaKey: true })).toEqual({ kind: "window", path: "/" });
    expect(linkAction({ ...click, href: "https://example.invalid/" })).toEqual({ kind: "external", url: "https://example.invalid/" });
    for (const href of ["artifact://h0123456789abcdef/a/x/", "file:///etc/hosts", "javascript:alert(1)"]) {
      expect([href, linkAction({ ...click, href }).kind]).toEqual([href, "block"]);
    }
  });
});
