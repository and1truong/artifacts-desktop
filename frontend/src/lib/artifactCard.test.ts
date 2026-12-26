// What a screen reader and the keyboard find in a card of the list.

import { describe, expect, test } from "bun:test";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { ArtifactCard } from "../app/artifacts/ArtifactCard.tsx";
import { AppContext } from "../app/context.ts";
import type { Artifact } from "../mygo.ts";
import type { Router } from "./router.ts";

const artifact: Artifact = {
  id: "sales",
  title: "Sales report",
  description: "",
  tags: ["q1"],
  folderId: 0,
  kind: "html",
  entry: "index.html",
  source: "file",
  originName: "sales.html",
  size: 1,
  files: 1,
  version: 1,
  network: false,
  ownWindow: false,
  createdAt: 1000,
  updatedAt: 1000,
};

const nothing = () => {};

const html = renderToStaticMarkup(
  createElement(
    AppContext.Provider,
    { value: { router: {} as Router } },
    createElement(ArtifactCard, {
      artifact,
      layout: "grid",
      itemsDir: "/items",
      selected: new Set<string>(),
      onToggleTag: nothing,
      onEdit: nothing,
      onOrganize: nothing,
    }),
  ),
);

describe("ArtifactCard", () => {
  test("is opened by a real button named by the title, which Enter and Space press", () => {
    expect(html).toContain('<button type="button" class="art-open"><strong>Sales report</strong></button>');
  });

  // A card that takes the focus has no role of an action, and one with such a
  // role would hide the buttons inside it.
  test("is itself neither focusable nor a control", () => {
    const article = /<article[^>]*>/.exec(html)![0];
    expect(article).not.toContain("tabindex");
    expect(article).not.toContain("role=");
  });
});
