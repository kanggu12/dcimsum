// A row of cells that belong together, such as the figures over a page, goes on in the next line where there is no room
// for all of it. evenly is in how many columns so many cells stand by the width of what they are in, so that the lines
// come out even at any width: none is left alone in the last one, and the rules between them run on from line to line.
// Where they would not, the first cell, which says the most, is two columns wide. What holds the grid is a container
// (@container). The classes are written out, as they are looked for in the source.
export type Even = { grid: string; lead: string };

const by: Record<number, Even> = {
  1: { grid: "grid-cols-1", lead: "" },
  2: { grid: "grid-cols-2", lead: "" },
  3: { grid: "grid-cols-2 @min-[560px]:grid-cols-3", lead: "@max-[560px]:col-span-2" },
  4: { grid: "grid-cols-2 @min-[800px]:grid-cols-4", lead: "" },
  5: { grid: "grid-cols-2 @min-[600px]:grid-cols-3 @min-[980px]:grid-cols-5", lead: "@max-[980px]:col-span-2" },
  6: { grid: "grid-cols-2 @min-[560px]:grid-cols-3 @min-[1180px]:grid-cols-6", lead: "" },
  7: { grid: "grid-cols-2 @min-[760px]:grid-cols-4 @min-[1380px]:grid-cols-7", lead: "@max-[1380px]:col-span-2" },
  8: { grid: "grid-cols-2 @min-[760px]:grid-cols-4 @min-[1560px]:grid-cols-8", lead: "" },
};

export const evenly = (cells: number): Even => by[Math.min(8, Math.max(1, cells))]!;
