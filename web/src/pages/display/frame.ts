// How much a screen on the wall shows, by how large it is. A screen of twice the pixels is read from about as far away, so
// its letters are larger than on a small one, but not twice as large: the rest is room for more. What a browser cannot know,
// how large the screen is in metres and how far away somebody stands, is picked by hand (letters).
export const letters = ["small", "medium", "large"] as const;
export type Letters = (typeof letters)[number];
const times: Record<Letters, number> = { small: 0.82, medium: 1, large: 1.25 };

// Kind is how the parts stand: all of them round the room (wide), several rooms beside each other on a very wide screen
// (ultra), the room and the worst alone where there is little room (small), or one under the other (tall).
export type Kind = "small" | "wide" | "ultra" | "tall";
// by is how many times as large everything is drawn, w and h the size of the screen in the units that it is laid out in,
// and halls how many rooms are side by side.
export type Frame = { by: number; w: number; h: number; kind: Kind; halls: number };

// What is laid out for a screen as high as this is drawn as large as it was made.
const PLAIN = 1080;

export function frameOf(width: number, height: number, size: Letters = "medium"): Frame {
  const least = Math.max(1, Math.min(width, height)) / PLAIN;
  // No larger than leaves room for the line at the top and what a view has at least.
  const [narrow, low] = width < height ? [1000, 1200] : [1280, 700];
  const by = Math.min(least ** 0.6 * times[size], Math.max(1, width) / narrow, Math.max(1, height) / low);
  const [w, h] = [width / by, height / by];
  const kind: Kind = w < h ? "tall" : w / h > 2.2 ? "ultra" : h < 1000 || w < 1500 ? "small" : "wide";
  // What the panes at the sides leave is shared out among the rooms, each no narrower than it is high.
  return { by, w, h, kind, halls: kind === "ultra" ? Math.max(1, Math.min(3, Math.floor((w - 1040) / Math.max(820, h * 0.72)))) : 1 };
}
