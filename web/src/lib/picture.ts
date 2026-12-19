// Where the picture under a plan lies on the floor, in millimetres: its corner and its width, as
// its depth follows from what it is.
import type { Point } from "./draw";
import type { Size } from "./floor";

export type Place = { x: number; y: number; width: number; opacity: number };

// fitIn puts a picture in the middle of a room, as large as it goes in whole. ratio is how many
// times as wide as deep it is.
export function fitIn(room: Size, ratio: number): Pick<Place, "x" | "y" | "width"> {
  const width = Math.min(room.w, room.d * ratio);
  return { x: (room.w - width) / 2, y: (room.d - width / ratio) / 2, width };
}

// scaleAbout makes a picture by times as large, with what is at a point of the floor staying there.
export function scaleAbout(p: Place, at: Point, by: number): Pick<Place, "x" | "y" | "width"> {
  return { x: at.x + (p.x - at.x) * by, y: at.y + (p.y - at.y) * by, width: p.width * by };
}

// isDrawn is whether a picture, given as its points of red, green, blue and alpha, is a drawing:
// most of it white paper, or nothing at all with dark lines on it.
export function isDrawn(rgba: ArrayLike<number>): boolean {
  const n = rgba.length / 4;
  let paper = 0;
  let empty = 0;
  let dark = 0;
  for (let i = 0; i < rgba.length; i += 4) {
    const light = Math.min(rgba[i]!, rgba[i + 1]!, rgba[i + 2]!);
    if (rgba[i + 3]! < 32) empty++;
    else if (light > 215) paper++;
    else if (light < 128) dark++;
  }
  // Lines already drawn light, for a dark ground, are left as they are.
  return paper > n * 0.55 || (empty > n * 0.5 && dark > (n - empty) * 0.5);
}
