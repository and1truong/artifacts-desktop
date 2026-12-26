// The arrow keys between the cards of the list, which is a grid or rows.

/** The number of cards in the first row, from the top of each card. */
export function columnsOf(tops: readonly number[]): number {
  return tops.filter((top) => top === tops[0]).length;
}

/** The index of the card an arrow key goes to from the card at, or null. */
export function cardStep(key: string, at: number, count: number, columns: number): number | null {
  if (at < 0) return null;
  let to: number;
  if (key === "ArrowLeft" || key === "ArrowRight") {
    if (columns < 2) return null;
    to = at + (key === "ArrowRight" ? 1 : -1);
  } else if (key === "ArrowUp") {
    to = at - columns;
  } else if (key === "ArrowDown") {
    to = at + columns;
    // The last row need not be full.
    if (to >= count && Math.floor(at / columns) < Math.floor((count - 1) / columns)) to = count - 1;
  } else {
    return null;
  }
  return to >= 0 && to < count ? to : null;
}
