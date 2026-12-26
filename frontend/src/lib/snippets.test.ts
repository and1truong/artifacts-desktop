import { expect, test } from "bun:test";
import { createSnippets } from "./snippets.ts";

test("what is wanted in one turn is one call for each query", async () => {
  const calls: [string, string[]][] = [];
  let run = () => {};
  const snippet = createSnippets(
    async (query, ids) => {
      calls.push([query, ids]);
      return ids.filter((id) => id !== "gone").map((id) => ({ artifactId: id, snippet: [{ text: `${query} ${id}`, match: true }] }));
    },
    (send) => (run = send),
  );
  const asked = [snippet("x", "a"), snippet("x", "gone"), snippet("y", "a"), snippet("x", "a")];
  expect(calls).toEqual([]);
  run();
  expect((await Promise.all(asked)).map((parts) => parts[0]?.text)).toEqual(["x a", undefined, "y a", "x a"]);
  expect(calls).toEqual([
    ["x", ["a", "gone"]],
    ["y", ["a"]],
  ]);
});
