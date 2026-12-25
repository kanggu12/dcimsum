// How labels lie on A4 sheets: side by side with 2 mm between them, inside a margin of 10 mm, as the page prints them
// (pages/Labels.tsx).
export const MARGIN = 10;
export const APART = 2;
const [WIDE, HIGH] = [210 - 2 * MARGIN, 297 - 2 * MARGIN];

// sheetsFor is how many sheets n labels of w by h millimetres take. One larger than the sheet has it alone.
export function sheetsFor(n: number, w: number, h: number): number {
  const along = (room: number, size: number) => Math.max(1, Math.floor((room + APART) / (size + APART)));
  return Math.ceil(n / (along(WIDE, w) * along(HIGH, h)));
}
