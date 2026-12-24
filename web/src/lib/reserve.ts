// Units of racks that are reserved for something that is to come: where they are drawn, what they stand
// in the way of, and what the forms for the devices are filled in with when those come. Pure
// functions with a test.
import type { S } from "../api/client";
import { namesFrom, overlaps, type Face, type Mount } from "./rackfit";

export type Kept = S["RackReservation"];

// The ids of reservations among things that take units are below zero, far from those of devices that
// are not there yet, which are below zero as well.
const BELOW = -5_000_000_000;

// keptMount is a reservation as something that takes units: as wide as the rack.
export const keptMount = (r: Pick<Kept, "id" | "name" | "position_u" | "height_u" | "face" | "full_depth">): Mount & { name: string } => ({
  id: BELOW - r.id,
  name: r.name,
  position_u: r.position_u,
  height_u: r.height_u ?? 1,
  face: r.face ?? "front",
  full_depth: r.full_depth,
  bays: 1,
  bay: 1,
});

// isKept is whether something in the way is a reservation and no device.
export const isKept = (m: Pick<Mount, "id">): boolean => m.id < BELOW;

// Block is units of a reservation that are drawn together, bottom to top, both included.
export type Block = { bottom: number; top: number };

// keptBlocks are the units of a reservation as they are drawn on a face: those that no device is drawn
// in. One that somebody put a device into all the same is drawn in two parts, over and under it.
export function keptBlocks(r: Kept, devices: Mount[], face: Face): Block[] {
  if (!r.full_depth && r.face !== face) return [];
  const out: Block[] = [];
  for (let u = r.position_u; u < r.position_u + (r.height_u ?? 1); u++) {
    // A device on this face, or the far end of one that goes through the rack.
    if (devices.some((d) => overlaps(d, { id: 0, position_u: u, height_u: 1, face, full_depth: false, bays: 1, bay: 1 }))) continue;
    const last = out[out.length - 1];
    if (last && last.top === u - 1) last.top = u;
    else out.push({ bottom: u, top: u });
  }
  return out;
}

// ofRack are the reservations of one rack, from its foot up.
export const ofRack = (all: readonly Kept[] | undefined, rack: number): Kept[] => (all ?? []).filter((r) => r.rack_id === rack).sort((a, b) => a.position_u - b.position_u);

// spanOf writes units as people say them: U5-U20.
export const spanOf = (r: { position_u: number; height_u?: number }): string => ((r.height_u ?? 1) > 1 ? `U${r.position_u}-U${r.position_u + r.height_u! - 1}` : `U${r.position_u}`);

// plannedKept are the units that open work orders will fill, as they are drawn in a rack that was found: as
// something that is to come, like what is reserved, with the title of the work order.
export const plannedKept = (steps: readonly S["SpaceStep"][]): Kept[] =>
  steps.map((s, i) => ({ id: -1 - i, name: s.work_order, position_u: s.position_u, height_u: s.height_u, face: s.face, full_depth: s.full_depth }) as Kept);

// Fill is what a form for the devices of a reservation, or of a place that was found, starts with.
export type Fill = {
  // reservation is the one the devices come for.
  reservation?: number;
  name: string;
  count: number;
  kind: S["DeviceInput"]["kind"];
  maker: string;
  model: string;
  height: number;
  // weight is of each of them, in kilograms.
  weight: number | null;
  // inlets are the power inlets of each, as is known of their model.
  inlets?: number | null;
  bays: number;
  face: Face;
  deep: boolean;
  start: number;
};

// fillOf is that of a reservation. One that says nothing of its devices is for one, as high as its units.
export function fillOf(r: Kept): Fill {
  const count = Math.max(1, r.devices ?? 0);
  return {
    reservation: r.id,
    name: r.device_name ?? "",
    count,
    kind: r.kind ?? "server",
    maker: r.manufacturer ?? "",
    model: r.model ?? "",
    height: r.device_u || Math.max(1, Math.floor((r.height_u ?? 1) / Math.ceil(count / (r.device_bays ?? 1)))),
    weight: r.weight_kg ? Math.round((r.weight_kg / count) * 1000) / 1000 : null,
    bays: r.device_bays ?? 1,
    face: r.face ?? "front",
    deep: r.full_depth ?? true,
    start: r.position_u,
  };
}

// restOf are reservations without the units at their ends that something fills: under what comes for one the drawing has
// no need of it, and its hatching and its name showed through the gaps between the devices.
export function restOf(kept: readonly Kept[], comes: readonly { position_u?: number | null; height_u: number }[]): Kept[] {
  const filled = (u: number) => comes.some((c) => c.position_u != null && u >= c.position_u && u < c.position_u + c.height_u);
  return kept.flatMap((k) => {
    let [lo, hi] = [k.position_u, k.position_u + (k.height_u ?? 1) - 1];
    while (lo <= hi && filled(lo)) lo++;
    while (hi >= lo && filled(hi)) hi--;
    return lo > hi ? [] : [{ ...k, position_u: lo, height_u: hi - lo + 1 }];
  });
}

// Found is a rack that the search found, and Wish what was asked of it.
export type Found = S["SpaceRack"];
export type Wish = S["SpaceWish"];

// Held is what is reserved with the units that were found, besides the units themselves.
export type Held = { name: string; kept_by: string; until: string; note: string; first: string };

// reserveFound are the reservations of the places found: one for each run of units, with its part of the
// power and the weight, and the names of the devices counted on over all of them.
export function reserveFound(racks: Found[], wish: Wish, held: Held): S["RackReservationInput"][] {
  const total = racks.reduce((n, r) => n + r.devices, 0);
  const names = held.first.trim() ? namesFrom(held.first.trim(), total) : [];
  let at = 0;
  return racks.flatMap((r) =>
    r.runs.map((g) => {
      const part = (v: number) => (v * g.devices) / Math.max(1, r.devices);
      const inRun = r.places.filter((p) => p.position_u >= g.position_u && p.position_u < g.position_u + g.height_u);
      const each = inRun.every((p) => p.height_u === inRun[0]?.height_u && p.bays === inRun[0]?.bays) ? inRun[0] : undefined;
      const out: S["RackReservationInput"] = {
        rack_id: r.rack_id,
        name: held.name.trim() || namesText(names) || wish.model || "",
        position_u: g.position_u,
        height_u: g.height_u,
        face: wish.face,
        full_depth: wish.full_depth,
        devices: g.devices,
        device_u: each?.height_u ?? 0,
        device_bays: each?.bays ?? 1,
        device_name: names[at] ?? "",
        kind: (wish.kind || "server") as S["RackReservationInput"]["kind"],
        manufacturer: wish.manufacturer,
        model: wish.model,
        power_w: Math.round(part(r.power.adds)) || null,
        weight_kg: Math.round(part(r.weight.adds) * 1000) / 1000 || null,
        until: held.until || null,
        note: held.note.trim(),
        kept_by: held.kept_by.trim(),
      };
      at += g.devices;
      return out;
    }),
  );
}

// namesText is the names of a row in short: the first and the last.
export const namesText = (names: string[]): string => (names.length > 1 ? `${names[0]} - ${names[names.length - 1]}` : (names[0] ?? ""));

// inputOf is a reservation as the API takes it back, to be changed.
export function keptInput(r: Kept): S["RackReservationInput"] {
  const { rack_id, name, position_u, height_u, face, full_depth, devices, device_u, device_bays, device_name, kind, manufacturer, model, power_w, weight_kg, until, note, kept_by } = r;
  return { rack_id, name, position_u, height_u, face, full_depth, devices, device_u, device_bays, device_name, kind, manufacturer, model, power_w: power_w ?? null, weight_kg: weight_kg ?? null, until: until ?? null, note, kept_by };
}

// daysLeft is how many days a day is after another one: 0 on the day itself, less than 0 past it.
export const daysLeft = (day: string, today: string): number => Math.round((Date.parse(`${day}T00:00:00Z`) - Date.parse(`${today}T00:00:00Z`)) / 86_400_000);

// daysOn is the day n days after one, as days are written.
export function daysOn(day: string, n: number): string {
  const d = new Date(`${day}T00:00:00Z`);
  d.setUTCDate(d.getUTCDate() + n);
  return d.toISOString().slice(0, 10);
}
