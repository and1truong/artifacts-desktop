import { describe, expect, test } from "bun:test";
import { matching, selected, stepped } from "./palette.ts";

const entry = (label: string, words?: string) => ({ key: label, label, words });
const labels = (groups: ReturnType<typeof matching>) => groups.map((g) => [g.name, g.items.map((i) => i.label)]);

const candidates = [
  { name: "Actions", items: [entry("New artifact"), entry("Open Trash", "bin")] },
  { name: "Artifacts", items: [entry("Weekly report"), entry("Báo cáo tuần", "sales"), entry("Trash can sizes")], limit: 2 },
  { name: "Folders", items: [] },
];

describe("matching", () => {
  test("with nothing typed, every group that has entries, in order and cut", () => {
    expect(labels(matching("  ", candidates))).toEqual([
      ["Actions", ["New artifact", "Open Trash"]],
      ["Artifacts", ["Weekly report", "Báo cáo tuần"]],
    ]);
  });

  test("accents and case aside, and every word", () => {
    expect(labels(matching("BAO cao", candidates))).toEqual([["Artifacts", ["Báo cáo tuần"]]]);
    expect(labels(matching("bao nothing", candidates))).toEqual([]);
  });

  test("other words find an entry", () => {
    expect(labels(matching("sales", candidates))).toEqual([["Artifacts", ["Báo cáo tuần"]]]);
  });

  test("the best match leads, within a group and between groups", () => {
    expect(labels(matching("trash", candidates))).toEqual([
      ["Artifacts", ["Trash can sizes"]],
      ["Actions", ["Open Trash"]],
    ]);
    const order = [{ name: "A", items: [entry("unreported"), entry("A report"), entry("Report"), entry("x", "report")] }];
    expect(labels(matching("report", order))).toEqual([["A", ["Report", "A report", "unreported", "x"]]]);
  });
});

describe("selection", () => {
  const keys = ["a", "b", "c"];

  test("the first unless the chosen one is shown", () => {
    expect(selected(keys, null)).toBe("a");
    expect(selected(keys, "b")).toBe("b");
    expect(selected(keys, "gone")).toBe("a");
    expect(selected([], "a")).toBeNull();
  });

  test("steps round both ends", () => {
    expect(stepped(keys, null, 1)).toBe("b");
    expect(stepped(keys, "a", -1)).toBe("c");
    expect(stepped(keys, "c", 1)).toBe("a");
    expect(stepped([], null, 1)).toBeNull();
  });
});
