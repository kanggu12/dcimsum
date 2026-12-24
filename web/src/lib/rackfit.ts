// Where each device of a rack is drawn on the rack's front and rear, and where another one can go.
// Pure functions with a test, because the earlier tool lost devices here: it walked the units
// downwards and skipped a device's height after drawing it, so a small device whose top unit sat
// inside a bigger one was never drawn, in nine racks. Here every mounted device is drawn, and
// devices that take the same space share it side by side, outlined as overlapping, instead of
// hiding.

import { inOrder } from "./text";

export type Face = "front" | "rear";

// Mount is what a device says about its place in the rack.
export type Mount = {
  id: number;
  position_u?: number | null;
  height_u: number;
  face: Face;
  // Left out, a device is full depth (the API's own default).
  full_depth?: boolean;
  // Into how many bays its units are split across, and which one it is in, counted from the left
  // of the front. Left out, it is as wide as the rack.
  bays?: number;
  bay?: number;
};

// Taken are units that something of another team takes, of which no more is known to who is signed in.
export type Taken = { position_u: number; height_u: number; face: Face; full_depth: boolean; bays: number; bay: number };

// othersIn are those as mounts, with ids below zero, which no device has: a rack is drawn with them, and no place is offered
// in them.
export const othersIn = (taken: readonly Taken[] | null | undefined): (Mount & { name: string })[] => (taken ?? []).map((x, i) => ({ ...x, id: OTHERS - i, name: "" }));
const OTHERS = -1_000_000;
export const isOthers = (id: number) => id <= OTHERS;

// Plate is a device as drawn on one face: units bottom to top (both included), the part of the
// width it takes as fractions from the left of the drawing, whether the device is mounted on this
// face or seen from behind (the far end of a full-depth device), and whether it overlaps another
// device or reaches above the rack.
export type Plate = {
  id: number;
  bottom: number;
  top: number;
  x: number;
  w: number;
  mounted: boolean;
  overlap: boolean;
  above: boolean;
};

// Opening is a free bay beside a device that does not take the whole width: the empty slots of a
// chassis, the other half of a half-width device.
export type Opening = { bottom: number; height: number; bays: number; bay: number; x: number; w: number };

export type RackFit = {
  front: Plate[];
  rear: Plate[];
  // Devices in the rack but in no unit: without a position, or of no height (a vertical PDU).
  unitless: number[];
  // Units that no device takes on a face, for the "add here" rows.
  free: Record<Face, Set<number>>;
  // What is free in units that others share.
  openings: Record<Face, Opening[]>;
};

const other = (f: Face): Face => (f === "front" ? "rear" : "front");

// Edges closer than this are one: thirds and halves do not add up exactly.
const HAIR = 1e-6;

const baysOf = (m: Pick<Mount, "bays">) => Math.max(1, m.bays ?? 1);
const bayOf = (m: Pick<Mount, "bay">) => Math.max(1, m.bay ?? 1);

// across is the part of a face's width a bay takes. Bays count from the left of the front, so from
// behind the first is on the right.
function across(bays: number, bay: number, face: Face): { x: number; w: number } {
  const w = 1 / bays;
  const x = (bay - 1) * w;
  return { x: face === "rear" ? 1 - x - w : x, w };
}

const rowsMeet = (a: { bottom: number; top: number }, b: { bottom: number; top: number }) => a.bottom <= b.top && b.bottom <= a.top;
const widthsMeet = (a: { x: number; w: number }, b: { x: number; w: number }) => a.x < b.x + b.w - HAIR && b.x < a.x + a.w - HAIR;

// overlaps is the server's rule (store.Overlaps): the same units, on a face both use, in a part of
// the width both use. A device of no height takes no units.
export function overlaps(a: Mount, b: Mount): boolean {
  if (a.position_u == null || b.position_u == null || a.height_u <= 0 || b.height_u <= 0) return false;
  if (a.position_u + a.height_u <= b.position_u || b.position_u + b.height_u <= a.position_u) return false;
  if (a.full_depth === false && b.full_depth === false && a.face !== b.face) return false;
  const [an, bn] = [baysOf(a), baysOf(b)];
  return (bayOf(a) - 1) * bn < bayOf(b) * an && (bayOf(b) - 1) * an < bayOf(a) * bn;
}

// inWay is the devices in the way of one at a place.
export function inWay<M extends Mount>(devices: M[], at: Mount): M[] {
  return devices.filter((d) => d.id !== at.id && overlaps(d, at));
}

// Wanted is what a place is looked for: a device of a height, on a face, through the rack or not.
export type Wanted = Pick<Mount, "height_u" | "face" | "full_depth" | "bays">;

// freePlace is the lowest place from a unit up that a device fits in with nothing in its way, and
// null when there is none. It looks at both faces for a device that goes through the rack: the
// lowest unit free on the front alone was offered before, and refused for what was behind it.
export function freePlace(height: number, devices: Mount[], want: Wanted, from = 1): { position_u: number; bay: number } | null {
  const bays = baysOf(want);
  const tall = Math.max(1, want.height_u);
  for (let u = Math.max(1, from); u + tall - 1 <= height; u++) {
    for (let bay = 1; bay <= bays; bay++) {
      if (inWay(devices, { ...want, id: 0, position_u: u, bay }).length === 0) return { position_u: u, bay };
    }
  }
  return null;
}

// fitRack lays out the devices of a rack of height units.
export function fitRack(height: number, devices: Mount[]): RackFit {
  const faces: Record<Face, Plate[]> = { front: [], rear: [] };
  const unitless: number[] = [];
  for (const d of devices) {
    if (d.position_u == null || d.position_u < 1 || d.height_u <= 0) {
      unitless.push(d.id);
      continue;
    }
    const top = d.position_u + d.height_u - 1;
    const plate = (mounted: boolean, face: Face): Plate => ({
      id: d.id,
      bottom: Math.min(d.position_u!, height),
      // A device that reaches above the rack is cut at the top and marked, not dropped.
      top: Math.min(top, height),
      ...across(baysOf(d), bayOf(d), face),
      mounted,
      overlap: false,
      above: top > height,
    });
    faces[d.face].push(plate(true, d.face));
    if (d.full_depth ?? true) faces[other(d.face)].push(plate(false, other(d.face)));
  }

  const free: Record<Face, Set<number>> = { front: new Set(), rear: new Set() };
  const openings: Record<Face, Opening[]> = { front: [], rear: [] };
  for (const face of ["front", "rear"] as const) {
    // Read from the left and the top, and the lanes of an overlap in that order too.
    const plates = faces[face].sort((a, b) => a.x - b.x || b.top - a.top || a.id - b.id);
    for (let u = 1; u <= height; u++) free[face].add(u);
    for (const p of plates) for (let u = p.bottom; u <= p.top; u++) free[face].delete(u);
    // The free bays, from where the devices say they are, before an overlap shares any out.
    openings[face] = openBays(devices, plates, face);
    share(plates);
  }
  return { front: faces.front, rear: faces.rear, unitless, free, openings };
}

// Stand is a device that stands along the rack beside its units, a vertical power strip mostly: on
// which side of the rack's rear as one faces it, and which part of that side's height it has,
// counted from the top.
export type Stand = { id: number; side: "left" | "right"; part: number; of: number };

// standing gives the devices of no height their places along the rack: on the side on record, or else
// the one the name says ("-l" or "-right" at its end), and the others by the order of their names to
// the side with fewer, the first (feed A) to the left. They are at the
// rear whatever face is on record, as that is asked only of what is mounted in units. The drawing for
// paper goes by the same rule (internal/elevation), and both by standing.cases.json.
export function standing(devices: { id: number; name: string; height_u: number; stand_side?: "auto" | "left" | "right" }[]): Stand[] {
  const all = devices.filter((d) => d.height_u <= 0).sort((a, b) => inOrder(a.name, b.name));
  const says = (d: (typeof all)[number]) => {
    if (d.stand_side === "left" || d.stand_side === "right") return d.stand_side;
    return /(^|[^a-z])(l|left)$|좌$/i.test(d.name) ? "left" : /(^|[^a-z])(r|right)$|우$/i.test(d.name) ? "right" : null;
  };
  const sides: Record<Stand["side"], number[]> = { left: [], right: [] };
  for (const d of all) {
    const side = says(d);
    if (side) sides[side].push(d.id);
  }
  for (const d of all) if (!says(d)) sides[sides.right.length < sides.left.length ? "right" : "left"].push(d.id);
  return (["left", "right"] as const).flatMap((side) => sides[side].map((id, part) => ({ id, side, part, of: sides[side].length })));
}

// openBays are the bays beside devices that take a part of the width, with nothing in them: as
// many units as the device beside them, since the next node of a chassis is as high as the first.
function openBays(devices: Mount[], plates: Plate[], face: Face): Opening[] {
  const out: Opening[] = [];
  const said = new Set<string>();
  const byId = new Map(devices.map((d) => [d.id, d]));
  for (const p of plates) {
    const d = byId.get(p.id)!;
    const bays = baysOf(d);
    if (!p.mounted || bays < 2 || p.above) continue;
    for (let bay = 1; bay <= bays; bay++) {
      const o = { bottom: p.bottom, top: p.top, ...across(bays, bay, face) };
      const key = `${p.bottom}-${p.top}-${bays}-${bay}`;
      if (said.has(key) || plates.some((q) => rowsMeet(o, q) && widthsMeet(o, q))) continue;
      // Two splits side by side (a third free beside a half) offer one of the two.
      if (out.some((q) => rowsMeet(o, { bottom: q.bottom, top: q.bottom + q.height - 1 }) && widthsMeet(o, q))) continue;
      said.add(key);
      out.push({ bottom: o.bottom, height: o.top - o.bottom + 1, bays, bay, x: o.x, w: o.w });
    }
  }
  return out;
}

// share gives plates that overlap the width they cover between them, side by side in lanes. Two
// plates on a face that meet are a real overlap: either both are mounted here, or one is the far
// end of a full-depth device, which takes the unit through the whole rack. (Two half-depth
// devices on opposite faces never meet here: a half-depth device is only drawn on its own face.)
function share(plates: Plate[]) {
  const group = plates.map((_, i) => i);
  const root = (i: number): number => (group[i] === i ? i : (group[i] = root(group[i]!)));
  for (let i = 0; i < plates.length; i++) {
    for (let j = i + 1; j < plates.length; j++) {
      const a = plates[i]!;
      const b = plates[j]!;
      if (!rowsMeet(a, b) || !widthsMeet(a, b)) continue;
      a.overlap = true;
      b.overlap = true;
      group[root(i)] = root(j);
    }
  }
  // The lanes run over the whole width from the group's first plate to its last, so a plate of no
  // overlap that stands in that width beside one of the group takes a lane too: it was drawn over.
  const members = () => {
    const m = new Map<number, Plate[]>();
    plates.forEach((p, i) => m.set(root(i), [...(m.get(root(i)) ?? []), p]));
    return [...m.entries()].filter(([, list]) => list.length > 1);
  };
  const span = (list: Plate[]) => {
    const x = Math.min(...list.map((p) => p.x));
    return { x, w: Math.max(...list.map((p) => p.x + p.w)) - x };
  };
  for (let again = true; again; ) {
    again = false;
    for (const [r, list] of members()) {
      const whole = span(list);
      plates.forEach((p, i) => {
        if (root(i) === root(r) || !widthsMeet(p, whole) || !list.some((q) => rowsMeet(p, q))) return;
        group[root(i)] = root(r);
        again = true;
      });
      if (again) break;
    }
  }
  for (const [, list] of members()) {
    const whole = span(list);
    const lanes: Plate[][] = [];
    const at = new Map<Plate, number>();
    for (const p of list) {
      let lane = lanes.findIndex((ps) => ps.every((q) => !rowsMeet(p, q)));
      if (lane < 0) lane = lanes.push([]) - 1;
      lanes[lane]!.push(p);
      at.set(p, lane);
    }
    for (const p of list) {
      p.w = whole.w / lanes.length;
      p.x = whole.x + at.get(p)! * p.w;
    }
  }
}

// plateOf is a device on a face as it would stand at a place: for one that is on the move, or is
// being given a place, drawn over the devices that are there.
export function plateOf(m: Mount, face: Face, height: number): Plate | null {
  if (m.position_u == null || m.height_u <= 0) return null;
  const mounted = m.face === face;
  if (!mounted && m.full_depth === false) return null;
  const top = m.position_u + m.height_u - 1;
  return { id: m.id, bottom: Math.min(m.position_u, height), top: Math.min(top, height), ...across(baysOf(m), bayOf(m), face), mounted, overlap: false, above: top > height };
}

// Moving devices

// Shift is a move of devices of a rack together: how many units up, and the bay for one that
// moves on its own.
export type Shift = { ids: number[]; du: number; bay?: number };

// shifted are the devices of a move, at their new places.
export function shifted<M extends Mount>(devices: M[], s: Shift): M[] {
  return devices
    .filter((d) => s.ids.includes(d.id) && d.position_u != null)
    .map((d) => ({ ...d, position_u: d.position_u! + s.du, bay: (s.ids.length === 1 && s.bay) || d.bay }));
}

// keepIn is how far devices can move of the way asked for, with all of them still in a rack of so
// many units: their own, or another one, which may be lower than theirs.
export function keepIn(height: number, devices: Mount[], ids: number[], du: number, other = false): number {
  let down = -Infinity;
  let up = Infinity;
  for (const d of devices) {
    if (!ids.includes(d.id) || d.position_u == null || d.height_u <= 0) continue;
    down = Math.max(down, 1 - d.position_u);
    up = Math.min(up, height - (d.position_u + d.height_u - 1));
  }
  // One that reaches above its rack already may stay or come down. Higher than another rack is,
  // it stands on that one's floor and reaches out of it.
  return Math.max(down, Math.min(other ? up : Math.max(up, 0), du));
}

// blockers are the devices that stay and are in the way of those that move.
export function blockers<M extends Mount>(devices: M[], moved: Mount[]): M[] {
  const ids = new Set(moved.map((m) => m.id));
  return devices.filter((d) => !ids.has(d.id) && moved.some((m) => overlaps(d, m)));
}

// placeAll gives devices a place in a rack from a unit up. Those that stand in units of one rack
// keep the way they stand to each other; the others go one over the other, and those that share
// their units side by side, from the bay given on.
export function placeAll<M extends Mount>(devices: M[], at: number, together: boolean, bay = 1): M[] {
  const standing = together ? devices.filter((d) => d.position_u != null && d.height_u > 0) : [];
  const low = Math.min(...standing.map((d) => d.position_u!));
  let next = standing.length ? at + Math.max(...standing.map((d) => d.position_u! + d.height_u)) - low : at;
  // The units being shared out, while there are bays left in them.
  let cell: { u: number; bays: number; height: number; bay: number } | null = null;
  return devices.map((d) => {
    if (standing.includes(d)) return { ...d, position_u: at + d.position_u! - low };
    // A device of no height (a PDU that stands along the rack) takes no units.
    if (d.height_u <= 0) return { ...d, position_u: null };
    const bays = baysOf(d);
    if (cell && cell.bays === bays && cell.height === d.height_u && cell.bay < bays) {
      cell.bay++;
      return { ...d, position_u: cell.u, bay: cell.bay };
    }
    const u = next;
    next += d.height_u;
    // Only the first of them starts beside what is there; the next units are theirs alone.
    const start = u === at && bay <= bays ? bay : 1;
    cell = bays > 1 ? { u, bays, height: d.height_u, bay: start } : null;
    return { ...d, position_u: u, bay: start };
  });
}

// roomFor is the lowest unit devices can be placed from with nothing in their way, and null when
// the rack has no such place.
export function roomFor(height: number, inRack: Mount[], devices: Mount[], together: boolean): number | null {
  for (let at = 1; at <= height; at++) {
    const placed = placeAll(devices, at, together);
    if (placed.some((d) => d.position_u != null && d.position_u + d.height_u - 1 > height)) return null;
    if (blockers(inRack, placed).length === 0) return at;
  }
  return null;
}

// plateRect is where a plate is drawn, in pixels, in a face of width w with units of uh pixels and
// a rack of height units. The top of the rack is y = 0: the highest unit is drawn at the top.
export function plateRect(p: Pick<Plate, "bottom" | "top" | "x" | "w">, height: number, uh: number, w: number): { x: number; y: number; w: number; h: number } {
  return { x: p.x * w, y: (height - p.top) * uh, w: p.w * w, h: (p.top - p.bottom + 1) * uh };
}

// Many devices at once

// Row is how many devices are put in a rack in one go: the first name, how many, the units the
// first one takes, how many units on the next one goes, and what they are like.
export type Row = { name: string; count: number; position_u: number; step: number } & Wanted & { bay?: number };

// namesFrom are count names that count on from the first: the last number in it goes up by one
// each, as wide as it was written (node-08, node-09, node-10). A name without a number gets one.
export function namesFrom(first: string, count: number): string[] {
  const m = /^(.*?)(\d+)(\D*)$/.exec(first);
  if (count <= 1) return count === 1 ? [first] : [];
  if (!m) return Array.from({ length: count }, (_, i) => `${first}${first && !/[-_. ]$/.test(first) ? "-" : ""}${String(i + 1).padStart(Math.max(2, String(count).length), "0")}`);
  const start = BigInt(m[2]!);
  return Array.from({ length: count }, (_, i) => `${m[1]}${String(start + BigInt(i)).padStart(m[2]!.length, "0")}${m[3]}`);
}

// rowPlaces are the places of a row of devices, from its first up: those that share their units
// fill the bays of one place before the next place starts.
export function rowPlaces(r: Row): { name: string; position_u: number; bay: number }[] {
  const bays = baysOf(r);
  const names = namesFrom(r.name, r.count);
  const first = Math.min(bayOf(r), bays) - 1;
  return names.map((name, i) => ({ name, position_u: r.position_u + Math.floor((first + i) / bays) * r.step, bay: ((first + i) % bays) + 1 }));
}
