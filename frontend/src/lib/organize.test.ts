import { describe, expect, test } from "bun:test";
import type { Artifact, CollectionView, Folder } from "../mygo.ts";
import { addable, countIn, folderAndUnder, folderTree, inOrder, moved, moveTargets, seriesOf, tagCounts } from "./organize.ts";

const folder = (id: number, parentId: number, name: string): Folder => ({ id, parentId, name });
// By name, as the library lists them.
const folders = [folder(3, 2, "Deep"), folder(4, 0, "Home"), folder(2, 1, "Reports"), folder(1, 0, "Work")];

describe("folder tree", () => {
  test("each folder before those in it, with its path", () => {
    expect(folderTree(folders).map((n) => [n.depth, n.path])).toEqual([
      [0, "Home"],
      [0, "Work"],
      [1, "Work / Reports"],
      [2, "Work / Reports / Deep"],
    ]);
  });

  test("a folder has what is in the folders under it", () => {
    expect([...folderAndUnder(folders, 1)]).toEqual([1, 2, 3]);
    expect([...folderAndUnder(folders, 4)]).toEqual([4]);
    const artifacts = [0, 1, 2, 3, 3, 4].map((folderId) => ({ folderId }) as Artifact);
    expect([1, 2, 3, 4].map((id) => countIn(artifacts, folders, id))).toEqual([4, 3, 2, 1]);
  });

  test("a folder cannot move into itself or below", () => {
    expect(moveTargets(folders, 1).map((n) => n.folder.name)).toEqual(["Home"]);
    expect(moveTargets(folders, 3).map((n) => n.folder.name)).toEqual(["Home", "Work", "Reports"]);
  });
});

describe("order of a collection", () => {
  test("moving one place, not past an end", () => {
    expect(moved(["a", "b", "c"], 2, -1)).toEqual(["a", "c", "b"]);
    expect(moved(["a", "b", "c"], 0, 1)).toEqual(["b", "a", "c"]);
    expect(moved(["a", "b"], 0, -1)).toEqual(["a", "b"]);
    expect(moved(["a", "b"], 1, 1)).toEqual(["a", "b"]);
  });

  const collection = (id: number, ...artifactIds: string[]): CollectionView => ({ id, name: `c${id}`, description: "", artifactIds });

  test("previous and next", () => {
    const all = [collection(1, "a", "b", "c"), collection(2, "c", "a")];
    expect(seriesOf(all, "b")).toEqual({ collection: all[0]!, index: 1, previous: "a", next: "c" });
    expect(seriesOf(all, "a", 2)).toEqual({ collection: all[1]!, index: 1, previous: "c", next: undefined });
    // In two, and the address names none that has it.
    expect(seriesOf(all, "a")).toBeNull();
    expect(seriesOf(all, "a", 9)).toBeNull();
    expect(seriesOf(all, "z", 1)).toBeNull();
  });

  const artifact = (id: string, ...tags: string[]) => ({ id, tags }) as Artifact;

  test("artifacts in the order of the ids, and their tags", () => {
    const list = [artifact("a", "x"), artifact("b", "y", "x")];
    expect(inOrder(list, ["b", "gone", "a"]).map((a) => a.id)).toEqual(["b", "a"]);
    expect(tagCounts(list)).toEqual([
      { name: "x", count: 2 },
      { name: "y", count: 1 },
    ]);
  });
});

test("a collection takes what it does not have yet, found by title or id", () => {
  const list = [
    { id: "a-1", title: "Đường dẫn" },
    { id: "b-2", title: "Report" },
    { id: "c-3", title: "Notes" },
  ] as Artifact[];
  const ids = (found: Artifact[]) => found.map((a) => a.id);
  expect(ids(addable(list, ["b-2"], ""))).toEqual(["a-1", "c-3"]);
  expect(ids(addable(list, [], " duong "))).toEqual(["a-1"]);
  expect(ids(addable(list, [], "c-3"))).toEqual(["c-3"]);
  expect(ids(addable(list, ["b-2"], "report"))).toEqual([]);
});
