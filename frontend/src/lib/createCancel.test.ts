// Cancel of the create form. A create does not end with its page, so leaving
// the form must tell the app to give up the one under way.

import { afterEach, describe, expect, spyOn, test } from "bun:test";
import type { ReactElement } from "react";
import { CancelButton } from "../app/artifacts/CreatePage.tsx";
import { Artifacts } from "../mygo.ts";

const cancelCreate = spyOn(Artifacts, "cancelCreate").mockImplementation((() => Promise.resolve()) as never);
afterEach(() => cancelCreate.mockClear());

// The button has no hooks, so it is called as the function it is.
function press(upload: AbortController | null): { left: number } {
  const seen = { left: 0 };
  const button = CancelButton({ upload: { current: upload }, onLeave: () => seen.left++ }) as ReactElement<{
    onClick: () => void;
  }>;
  button.props.onClick();
  return seen;
}

describe("Cancel of the create form", () => {
  test("gives up the upload under way, in the page and in the app, and leaves", () => {
    const upload = new AbortController();
    expect(press(upload).left).toBe(1);
    expect(upload.signal.aborted).toBe(true);
    expect(cancelCreate).toHaveBeenCalledTimes(1);
  });

  test("only leaves with no upload under way", () => {
    expect(press(null).left).toBe(1);
    expect(cancelCreate).not.toHaveBeenCalled();
  });
});
