// Looking closer at a photo: how far it is enlarged and which part of it is in the window. The
// photo lies in the middle of its stage, as large as it goes in whole, and is moved and enlarged
// from there.
export type Size = { w: number; h: number };

// Look is the photo as it is moved: scale is 1 when it is in whole, and x and y how far its middle
// is from the stage's, in pixels of the screen.
export type Look = { scale: number; x: number; y: number };
export const whole: Look = { scale: 1, x: 0, y: 0 };

// fitOf is how many pixels of the screen one of the photo takes when it is in whole. A small photo is
// not enlarged for it.
export const fitOf = (stage: Size, photo: Size): number => (stage.w > 0 && stage.h > 0 ? Math.min(1, stage.w / photo.w, stage.h / photo.h) : 1);

// mostOf is the furthest it can be enlarged: until a pixel of it takes three of the screen, or to
// four times its whole where it has few.
export const mostOf = (fit: number): number => Math.max(4, 3 / fit);

// kept moves a look so that no edge of the photo comes further in than the stage's own: a photo that
// is smaller than the stage stays in the middle of it.
export function kept(look: Look, stage: Size, photo: Size): Look {
  const fit = fitOf(stage, photo);
  const scale = Math.min(mostOf(fit), Math.max(1, look.scale));
  const room = (at: number, long: number, wide: number) => {
    const over = Math.max(0, (long * fit * scale - wide) / 2);
    return Math.min(over, Math.max(-over, at)) || 0;
  };
  return { scale, x: room(look.x, photo.w, stage.w), y: room(look.y, photo.h, stage.h) };
}

// closer enlarges by a factor about a point, which is given from the middle of the stage: what is
// under the pointer stays under it.
export function closer(look: Look, by: number, at: { x: number; y: number }, stage: Size, photo: Size): Look {
  const scale = Math.min(mostOf(fitOf(stage, photo)), Math.max(1, look.scale * by));
  const k = scale / look.scale;
  return kept({ scale, x: at.x - (at.x - look.x) * k, y: at.y - (at.y - look.y) * k }, stage, photo);
}
