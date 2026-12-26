import { describe, expect, test } from "bun:test";
import type { Artifact } from "../mygo.ts";
import { findChoices, resultLine, rowChoices, selectedTags, tagChoices, toggleTag, withTags } from "./tagFilter.ts";

const artifact = (id: string, ...tags: string[]) => ({ id, tags }) as Artifact;

describe("tag filter", () => {
  test("a tag of the address is taken once and toggles", () => {
    expect(selectedTags(["a", "A", " ", "b"])).toEqual(["a", "b"]);
    expect(toggleTag(["a", "b"], "A")).toEqual(["b"]);
    expect(toggleTag(["a"], "b")).toEqual(["a", "b"]);
  });

  test("an artifact needs every tag", () => {
    const all = [artifact("one", "a", "b"), artifact("two", "a")];
    expect(withTags(all, []).map((a) => a.id)).toEqual(["one", "two"]);
    expect(withTags(all, ["A", "b"]).map((a) => a.id)).toEqual(["one"]);
  });

  test("the row keeps the order of the counts, and a selected tag nothing has", () => {
    const tags = Array.from({ length: 12 }, (_, i) => ({ name: `t${i}`, count: 12 - i }));
    const choices = tagChoices(tags, ["t11", "gone"]);
    expect(choices.at(-1)).toEqual({ name: "gone", count: 0, selected: true });
    expect(rowChoices(choices).map((c) => c.name)).toEqual(["t0", "t1", "t2", "t3", "t4", "t5", "t6", "t11", "gone"]);
    expect(findChoices(tagChoices([{ name: "báo-cáo", count: 1 }], []), "bao").length).toBe(1);
  });

  test("the result line", () => {
    expect(resultLine(1, 1, [])).toBe("1 artifact");
    expect(resultLine(1, 3, ["a", "b"])).toBe("1 of 3 artifacts tagged a and b");
  });
});

test("the result line tells of a search", () => {
  expect(resultLine(1, 3, [], "zebra")).toBe("1 of 3 artifacts matching “zebra”");
  expect(resultLine(0, 1, ["a", "b"], "x")).toBe("0 of 1 artifact matching “x” tagged a and b");
});
