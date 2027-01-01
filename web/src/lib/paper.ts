// How labels lie on A4 sheets: side by side with 2 mm between them, inside a margin of 10 mm, as the page prints them
// (pages/Labels.tsx).
export const MARGIN = 10;
export const APART = 2;
const [WIDE, HIGH] = [210 - 2 * MARGIN, 297 - 2 * MARGIN];

// sheetsFor is how many sheets labels of these sizes, in millimetres, take in this order, as the page lays them: in rows as
// wide as the sheet, each as high as the highest in it. One larger than the sheet has it alone.
export function sheetsFor(labels: [number, number][]): number {
  let [sheets, foot, along, high] = [labels.length ? 1 : 0, 0, 0, 0];
  for (const [w, h] of labels) {
    if (along > 0 && along + APART + w > WIDE) [foot, along, high] = [foot + high + APART, 0, 0];
    if (foot > 0 && foot + Math.max(high, h) > HIGH) [sheets, foot, along, high] = [sheets + 1, 0, 0, 0];
    along += (along > 0 ? APART : 0) + w;
    high = Math.max(high, h);
  }
  return sheets;
}
