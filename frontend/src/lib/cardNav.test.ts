import { describe, expect, test } from "bun:test";
import { cardStep, columnsOf } from "./cardNav.ts";

describe("columnsOf", () => {
  test("counts the cards of the first row", () => {
    expect(columnsOf([10, 10, 10, 300, 300])).toBe(3);
    expect(columnsOf([10, 90, 170])).toBe(1);
    expect(columnsOf([])).toBe(0);
  });
});

describe("cardStep", () => {
  // Seven cards in rows of three: 0 1 2 / 3 4 5 / 6.
  const step = (key: string, at: number, columns = 3) => cardStep(key, at, 7, columns);

  test("left and right go to the neighbour, across rows, and stop at the ends", () => {
    expect(step("ArrowRight", 0)).toBe(1);
    expect(step("ArrowRight", 2)).toBe(3);
    expect(step("ArrowLeft", 3)).toBe(2);
    expect(step("ArrowRight", 6)).toBeNull();
    expect(step("ArrowLeft", 0)).toBeNull();
  });

  test("up and down go by a row", () => {
    expect(step("ArrowDown", 1)).toBe(4);
    expect(step("ArrowUp", 4)).toBe(1);
    expect(step("ArrowUp", 2)).toBeNull();
    expect(step("ArrowDown", 6)).toBeNull();
  });

  test("down reaches a last row that is not full", () => {
    expect(step("ArrowDown", 5)).toBe(6);
  });

  test("in one column only up and down move", () => {
    expect(step("ArrowDown", 1, 1)).toBe(2);
    expect(step("ArrowUp", 1, 1)).toBe(0);
    expect(step("ArrowRight", 1, 1)).toBeNull();
    expect(step("ArrowLeft", 1, 1)).toBeNull();
  });

  test("other keys and a card that is not there do nothing", () => {
    expect(step("Enter", 1)).toBeNull();
    expect(step("ArrowDown", -1)).toBeNull();
  });
});
