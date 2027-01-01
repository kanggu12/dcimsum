// The way of the eye round a room on the wall: slowly all the way round it, and up to a rack that something has happened to.
import type { Box } from "../../lib/floor";
import type { Cam } from "../plan/Plan3D";

// Once round takes so long, in ms, and the way to a rack and back.
export const ROUND = 110_000;
export const WAY = 2200;
// From how high the room is looked at as it turns, and how high and how far from straight ahead a rack is.
const PITCH = 52;
const CLOSE = { pitch: 60, aside: 24 };

// The turn at which the front of a rack faces the eye, by how the rack is turned on the plan.
const faces: Record<number, number> = { 0: 0, 90: -90, 180: 180, 270: 90 };

// round is the view of the whole room at a turn of it.
export const round = (yaw: number): Cam => ({ yaw, pitch: PITCH, zoom: 1, panX: 0, panY: 0 });

// closeTo is the view of a rack before it is moved into the middle: its front a little from the side, and about six metres of
// the room round it.
export function closeTo(rotation: number, room: { width_mm: number; depth_mm: number }): Cam {
  const far = Math.hypot(room.width_mm, room.depth_mm);
  return { yaw: (faces[rotation] ?? 0) - CLOSE.aside, pitch: CLOSE.pitch, zoom: Math.min(7, Math.max(1.3, far / 7500)), panX: 0, panY: 0 };
}

// inWay is whether another rack stands between the eye and the front of the one that is looked at from close to it.
export function inWay(box: Box, rotation: number, other: Box): boolean {
  const a = (rotation * Math.PI) / 180;
  // Straight ahead of the rack, and along its front.
  const [ahead, along] = [[-Math.sin(a), Math.cos(a)], [Math.cos(a), Math.sin(a)]] as const;
  const by = [other.x + other.w / 2 - box.x - box.w / 2, other.y + other.d / 2 - box.y - box.d / 2] as const;
  const far = by[0] * ahead[0] + by[1] * ahead[1];
  const wide = (b: Box) => (Math.abs(along[0]) * b.w + Math.abs(along[1]) * b.d) / 2;
  // The eye is a little to the left of it, and the more so the farther ahead.
  const off = by[0] * along[0] + by[1] * along[1] + far * Math.tan((CLOSE.aside * Math.PI) / 180);
  return far > 600 && far < 5000 && Math.abs(off) < wide(box) + wide(other) + 150;
}

// between is the view on the way from one to the other, 0 at the first and 1 at the second. It turns the shorter way round,
// and comes nearer by the same share in every moment, as a zoom does to the eye.
export function between(a: Cam, b: Cam, share: number): Cam {
  const e = share * share * (3 - 2 * share);
  const mix = (x: number, y: number) => x + (y - x) * e;
  const turn = ((((b.yaw - a.yaw) % 360) + 540) % 360) - 180;
  return { yaw: a.yaw + turn * e, pitch: mix(a.pitch, b.pitch), zoom: a.zoom * (b.zoom / a.zoom) ** e, panX: mix(a.panX, b.panX), panY: mix(a.panY, b.panY) };
}

// step is how far on the way the view is after ms more of it, towards the rack or back.
export const step = (share: number, ms: number, there: boolean) => Math.min(1, Math.max(0, share + ((there ? 1 : -1) * ms) / WAY));
