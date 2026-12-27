// The arithmetic of the wall, the drawing of every rack beside the others: how wide a rack and how
// high a unit is, which rack stands where, and how a whole is cut into slats.
import type { S } from "../api/client";
import { rowLabel } from "./draw";
import { heatOf, shadeOf, type Shade, type Warmth } from "./hues";
import { inOrder } from "./text";

export type WallDevice = S["WallDevice"];
export const measures = ["health", "busy", "power", "inlet"] as const;
export type Measure = (typeof measures)[number];

// slats cuts a whole into at most so many slats, shared as the parts are: one for each thing when
// there is room. No part that is there is left without one, however small, as a single failed
// machine of a thousand is what one looks for.
export function slats(parts: readonly number[], most: number): number[] {
  const total = parts.reduce((a, b) => a + b, 0);
  const there = parts.filter((p) => p > 0).length;
  if (total <= most || most <= 0) return most <= 0 ? parts.map(() => 0) : [...parts];
  const n = Math.max(most, there);
  const exact = parts.map((p) => (p / total) * n);
  const out = exact.map((e, i) => (parts[i]! > 0 ? Math.max(1, Math.floor(e)) : 0));
  // What rounding left over goes to the parts that lost the most; what it gave too much is taken
  // from the largest.
  for (let left = n - out.reduce((a, b) => a + b, 0); left !== 0; left -= Math.sign(left)) {
    const i =
      left > 0
        ? exact.reduce((best, e, k) => (parts[k]! > 0 && e - out[k]! > exact[best]! - out[best]! ? k : best), exact.findIndex((_, k) => parts[k]! > 0))
        : out.reduce((best, v, k) => (v > out[best]! ? k : best), 0);
    out[i]! += Math.sign(left);
  }
  return out;
}

export type WallRoom = { room: S["Room"]; racks: S["Rack"][] };

// roomsOf are the rooms that have racks, each with its racks by row and name.
export function roomsOf(rooms: S["Room"][], racks: S["Rack"][]): WallRoom[] {
  const by = new Map<number, S["Rack"][]>();
  for (const r of racks) by.set(r.room_id, [...(by.get(r.room_id) ?? []), r]);
  return rooms.filter((r) => by.has(r.id)).map((room) => ({ room, racks: by.get(room.id)!.sort((a, b) => inOrder(a.name, b.name)) }));
}

// linesOf puts the racks of a room that do not stand in one line of so many into several, as even as they come and none broken
// inside a row of the room: of A01 to D12 in lines of 47 the last one, alone in a line of its own, looked like a mistake.
export function linesOf<R extends { name: string; row_label?: string }>(racks: readonly R[], most: number): R[][] {
  if (racks.length <= most || most < 1) return [[...racks]];
  const rows: R[][] = [];
  let last: string | undefined;
  for (const r of racks) {
    const label = (r.row_label?.trim() || rowLabel(r.name)).toLowerCase();
    if (label === last) rows.at(-1)!.push(r);
    else rows.push([r]);
    last = label;
  }
  // A row longer than a line is cut into even parts.
  const packed = (cap: number): R[][] => {
    const lines: R[][] = [];
    for (const row of rows) {
      const parts = Math.ceil(row.length / cap);
      for (let i = 0; i < parts; i++) {
        const part = row.slice(Math.round((i * row.length) / parts), Math.round(((i + 1) * row.length) / parts));
        const line = lines.at(-1);
        if (line && line.length + part.length <= cap) line.push(...part);
        else lines.push(part);
      }
    }
    return lines;
  };
  // As many lines as there have to be, and then the shortest in which they are as many.
  const lines = packed(most).length;
  for (let cap = Math.ceil(racks.length / lines); cap < most; cap++) {
    const tried = packed(cap);
    if (tried.length <= lines) return tried;
  }
  return packed(most);
}

// sizeOf is how wide a rack and how high a unit is drawn: as large as lets every rack stand in one
// row, between what can still be pressed and what is still a rack and not a slab. Past that the
// racks go on in a second line, and row is how many stand in the longest. It ends with the pane: what
// rounding the racks left over goes between them. one is whether the rooms all stand beside each other. high is how high all of
// it is to be: a unit is then as high as goes into that, in whole pixels but for a wall that is drawn larger than it is laid
// out (loose).
export function sizeOf(width: number, rooms: WallRoom[], high?: number, loose = false): { w: number; u: number; gap: number; row: number; one: boolean } {
  const n = rooms.reduce((a, r) => a + r.racks.length, 0);
  if (!n || !width) return { w: 0, u: 0, gap: 0, row: 0, one: true };
  let gap = n > 40 ? 4 : 6;
  // Never so narrow that a name of up to five letters does not go under its rack: cut to its last
  // two, A12 and B12 were both "12".
  const letters = Math.min(5, Math.max(...rooms.flatMap((r) => r.racks.map((x) => x.name.length))));
  // A pane wider than any but a large screen gives has larger racks, as wide and as high alike.
  const widest = width > 1800 ? LARGEST : WIDEST;
  let w = Math.max(width < 600 ? 22 : 16, Math.ceil(letters * LETTER), Math.min(widest, Math.floor((width - (rooms.length - 1) * ROOM_GAP) / n - gap)));
  const most = Math.max(...rooms.map((r) => r.racks.length));
  let row = Math.min(most, Math.floor((width + gap) / (w + gap)));
  if (w < widest && row > 1 && (rooms.length === 1 || most > row)) {
    row = Math.max(2, ...rooms.flatMap((r) => linesOf(r.racks, row).map((l) => l.length)));
    w = Math.min(widest, Math.floor((width + gap) / row - gap));
    if (w < widest) gap = (width - row * w) / (row - 1);
  } else if (rooms.length > 1 && linesAt(width, rooms, w, gap) > 1) {
    // The rooms do not go beside each other in one line. As wide as leaves them in as many lines as they take anyway: the
    // largest ended far before the pane, with nothing beside it.
    const lines = linesAt(width, rooms, w, gap);
    while (w < widest && most * (w + 1 + gap) - gap <= width && linesAt(width, rooms, w + 1, gap) === lines) w++;
    const all = (width - most * w) / Math.max(1, most - 1);
    if (w < widest && all - gap < 1 && linesAt(width, rooms, w, all) === lines) gap = all;
    row = most;
  }
  const one = linesAt(width, rooms, w, gap) === 1;
  const u = n > 60 ? 3 : n > 30 ? 4 : width < 600 ? 4 : 6;
  return { w, u: high && (one || rooms.length === 1) ? unitIn(high, rooms, row, loose) : Math.max(u, Math.min(u + 3, Math.round(w / 16))), gap, row, one };
}

// highOf is how high the wall is with that: of rooms that do not go beside each other, as if each had a line of its own.
export function highOf(rooms: WallRoom[], { u, row, one }: { u: number; row: number; one: boolean }): number {
  const each = rooms.map((r) => {
    const lines = linesOf(r.racks, row);
    return NAME + lines.length * FOOT + (lines.length - 1) * LINES + lines.reduce((a, l) => a + Math.max(...l.map((k) => k.height_u)), 0) * u;
  });
  return one ? Math.max(...each) : each.reduce((a, h) => a + h + 24, -24);
}

// unitIn is the highest unit with which the lines of racks of every room go into so high a wall: 3 px at the least, and no
// more than makes a rack three times as high as it is wide in a large window.
function unitIn(high: number, rooms: WallRoom[], row: number, loose: boolean): number {
  const over = (r: WallRoom) => {
    const lines = linesOf(r.racks, row);
    return { fixed: NAME + lines.length * FOOT + (lines.length - 1) * LINES, units: lines.reduce((a, l) => a + Math.max(...l.map((k) => k.height_u)), 0) };
  };
  const least = Math.min(...rooms.map(over).map(({ fixed, units }) => (high - fixed) / Math.max(1, units)));
  return Math.max(3, Math.min(MOST, loose ? Math.floor(least * 4) / 4 : Math.floor(least)));
}
const MOST = 12;

// snapped is the height about so high into which racks of so many units go in one line without a rest, no lower than least.
export function snapped(high: number, units: number, least: number): number {
  const over = NAME + FOOT;
  const u = Math.max(3, Math.min(MOST, Math.round((high - over) / Math.max(1, units))));
  const at = (k: number) => over + units * k;
  return at(u) < least && u < MOST ? at(Math.min(MOST, Math.ceil((least - over) / Math.max(1, units)))) : at(u);
}
// The name of a room over its racks, that of a rack under it, and the room between two lines of them.
const NAME = 30;
const FOOT = 24;
const LINES = 16;
export const ROOM_GAP = 36;

// linesAt is in how many lines the rooms stand, one beside the other as far as they go.
function linesAt(width: number, rooms: WallRoom[], w: number, gap: number): number {
  let [lines, x] = [1, 0];
  for (const r of rooms) {
    const wide = r.racks.length * (w + gap) - gap;
    // What rounding makes of a line that is as long as the pane is not over it.
    if (x > 0 && x + ROOM_GAP + wide > width + 0.5) [lines, x] = [lines + 1, wide];
    else x += (x > 0 ? ROOM_GAP : 0) + wide;
  }
  return lines;
}
// How wide a letter of a rack's name is under it.
export const LETTER = 6.8;
export const WIDEST = 96;
export const LARGEST = 152;

// slotOf is where a device is in its rack's drawing, in pixels: its units from the top, and its
// part of the width when it shares them.
export function slotOf(d: Pick<WallDevice, "u" | "h" | "bays" | "bay">, height: number, w: number, u: number): { x: number; y: number; w: number; h: number } {
  const top = Math.min(height, d.u + d.h - 1);
  const bays = d.bays ?? 1;
  const each = w / bays;
  const x = Math.round(((d.bay ?? 1) - 1) * each);
  return { x, y: (height - top) * u, w: Math.max(1, Math.round((d.bay ?? 1) * each) - x - (bays > 1 && d.bay !== bays ? 1 : 0)), h: Math.max(1, (top - d.u + 1) * u - (u > 3 ? 1.5 : 1)) };
}

// What a device has nothing to say of: nothing was read of it.
export type Paint = Shade & { hollow?: boolean };
const unread: Paint = { key: "unread", css: "var(--ink-3)", hollow: true };

// paintOf is the colour of a device by what is looked at. most is the most any draws for each of
// its units: so a big machine is not bright for being big, but for being hot to feed.
export function paintOf(d: WallDevice, by: Measure, most: number, warmth: Warmth): Paint {
  switch (by) {
    case "busy":
      return d.busy == null ? unread : shadeOf("load", d.busy / 100);
    case "power":
      return d.watts == null ? unread : shadeOf("watt", d.watts / d.h / Math.max(1, most));
    case "inlet":
      return d.inlet_c == null ? unread : heatOf(d.inlet_c, warmth);
  }
  // The health the server tells and nothing else, so that the colours are the four of the key and
  // as many of each as it counts.
  if (d.health === "critical") return { key: "critical", css: "var(--bad-dot)" };
  if (d.health === "warning") return { key: "warning", css: "var(--warn-dot)" };
  return d.health === "ok" ? { key: "ok", css: "var(--fine)" } : unread;
}

// mostOf is the most a device of these draws for each unit it takes.
export const mostOf = (devices: readonly WallDevice[]) => devices.reduce((a, d) => (d.watts != null && d.h > 0 ? Math.max(a, d.watts / d.h) : a), 0);
