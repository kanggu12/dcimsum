// Where each device of a rack is drawn on the rack's front and rear. A pure function with a
// test, because the earlier tool lost devices here: it walked the units downwards and skipped
// a device's height after drawing it, so a small device whose top unit sat inside a bigger
// one was never drawn, in nine racks. Here every mounted device is drawn, and devices that
// take the same space share it side by side, outlined as overlapping, instead of hiding.

export type Face = "front" | "rear";
export type Side = "full" | "left" | "right";

// Mount is what a device says about its place in the rack.
export type Mount = {
  id: number;
  position_u?: number | null;
  height_u: number;
  face: Face;
  // Left out, a device is full depth (the API's own default).
  full_depth?: boolean;
  bay: Side;
};

// Plate is a device as drawn on one face: units bottom to top (both included), the part of
// the width it takes (side, then lane of lanes when overlapping devices share it), whether the
// device is mounted on this face or seen from behind (the far end of a full-depth device), and
// whether it overlaps another device or reaches above the rack.
export type Plate = {
  id: number;
  bottom: number;
  top: number;
  side: Side;
  lane: number;
  lanes: number;
  mounted: boolean;
  overlap: boolean;
  above: boolean;
};

export type RackFit = {
  front: Plate[];
  rear: Plate[];
  // Devices in the rack but in no unit: without a position, or of no height (a vertical PDU).
  unitless: number[];
  // Units that no device takes on a face, for the "add here" rows.
  free: Record<Face, Set<number>>;
};

const other = (f: Face): Face => (f === "front" ? "rear" : "front");

// sidesMeet is whether two bays share some width.
const sidesMeet = (a: Side, b: Side) => a === "full" || b === "full" || a === b;

// clash is the server's overlap rule (store.Overlaps): the same units, on a face both use, in a
// bay both use. Faces are already the same here: plates are per face.
function clash(a: Plate, b: Plate): boolean {
  if (a.top < b.bottom || b.top < a.bottom) return false;
  return sidesMeet(a.side, b.side);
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
    const plate = (mounted: boolean): Plate => ({
      id: d.id,
      bottom: Math.min(d.position_u!, height),
      // A device that reaches above the rack is cut at the top and marked, not dropped.
      top: Math.min(top, height),
      side: d.bay,
      lane: 0,
      lanes: 1,
      mounted,
      overlap: false,
      above: top > height,
    });
    faces[d.face].push(plate(true));
    if (d.full_depth ?? true) faces[other(d.face)].push(plate(false));
  }

  for (const face of ["front", "rear"] as const) {
    const plates = faces[face].sort((a, b) => b.top - a.top || a.id - b.id);
    // Two plates on a face that clash are a real overlap: either both are mounted here, or one
    // is the far end of a full-depth device, which takes the unit through the whole rack. (Two
    // half-depth devices on opposite faces never meet here: a half-depth device is only drawn
    // on its own face.) Overlapping plates are grouped; each group shares the width in lanes.
    const group = plates.map((_, i) => i);
    const root = (i: number): number => (group[i] === i ? i : (group[i] = root(group[i]!)));
    for (let i = 0; i < plates.length; i++) {
      for (let j = i + 1; j < plates.length; j++) {
        const a = plates[i]!;
        const b = plates[j]!;
        if (!clash(a, b)) continue;
        a.overlap = true;
        b.overlap = true;
        group[root(i)] = root(j);
      }
    }
    const members = new Map<number, Plate[]>();
    plates.forEach((p, i) => {
      const r = root(i);
      members.set(r, [...(members.get(r) ?? []), p]);
    });
    for (const list of members.values()) {
      if (list.length === 1) continue;
      // Within a group the lanes split the whole width; halves are kept only for plates that
      // overlap nothing.
      const taken: Plate[][] = [];
      for (const p of list) {
        let lane = taken.findIndex((ps) => ps.every((q) => p.top < q.bottom || q.top < p.bottom));
        if (lane < 0) {
          lane = taken.length;
          taken.push([]);
        }
        taken[lane]!.push(p);
        p.lane = lane;
        p.side = "full";
      }
      for (const p of list) p.lanes = taken.length;
    }
  }

  const free: Record<Face, Set<number>> = { front: new Set(), rear: new Set() };
  for (const face of ["front", "rear"] as const) {
    for (let u = 1; u <= height; u++) free[face].add(u);
    for (const p of faces[face]) {
      // A unit with only half its width taken is still a place to add a half-width device,
      // but the "add" row is for whole units; a half is reached through the form.
      for (let u = p.bottom; u <= p.top; u++) free[face].delete(u);
    }
  }
  return { front: faces.front, rear: faces.rear, unitless, free };
}

// Rect is where a plate is drawn, in pixels, in a face of width w with units of uh pixels and
// a rack of height units. The top of the rack is y = 0: the highest unit is drawn at the top.
export function plateRect(p: Plate, height: number, uh: number, w: number): { x: number; y: number; w: number; h: number } {
  const half = p.side === "full" ? w : w / 2;
  const x0 = p.side === "right" ? w / 2 : 0;
  const lw = half / p.lanes;
  return { x: x0 + p.lane * lw, y: (height - p.top) * uh, w: lw, h: (p.top - p.bottom + 1) * uh };
}
