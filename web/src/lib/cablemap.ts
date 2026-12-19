// The cable diagram, worked out apart from its page: which devices stand in which column, how
// high, and the lines between them. Switches and patch panels stand at the left, in the order of
// their tiers, the devices they serve at the right in their racks, so that a line runs from left to
// right and one that does not stands out.
import type { S } from "../api/client";
import { inOrder } from "./text";

type Device = S["MapDevice"];
type Cable = S["MapCable"];

// MapBox is a device, or a rack that is closed and stands for the devices in it; a rack that is
// open is a heading over them.
export type MapBox = {
  key: string;
  col: number;
  x: number;
  y: number;
  w: number;
  h: number;
  device?: Device;
  rack?: MapRack;
  // Its cables: those to others, those that stay inside a closed rack, and those with no other end
  // on record.
  cables: number;
  inside: number;
  loose: number;
};
export type MapRack = { key: string; name: string; room: string; devices: Device[]; open: boolean };

// MapLine is every cable of one kind between two boxes, drawn as one band as wide as they are
// many. The ones a device sees plugged in elsewhere are a band of their own: one in fourteen is
// not shown as fourteen.
export type MapLine = { key: string; a: string; b: string; cables: Cable[]; path: string; mid: [number, number]; width: number; kind: string; differs: boolean; planned: boolean };
export type Drawing = { boxes: MapBox[]; lines: MapLine[]; width: number; height: number; racks: MapRack[] };

export const ROW = 32;
export const DEVICE_ROW = 26;
const HEAD = 30;
const RACK = 40;
// Between two boxes of a column.
const GAP = 12;
// One cable's width in a line, and the least a line is drawn with.
const EACH = 1.75;
const LEAST = 1.25;
// With more devices than this the racks start closed: the cabling of a hall is first read by rack.
const OPEN_UP_TO = 40;

const isHub = (d: Device) => d.kind === "switch" || d.kind === "patch_panel";
const rackKey = (d: Device) => `rack ${d.rack_id ?? "none"}`;
const deviceKey = (id: number) => `device ${id}`;

// tiers says how far each switch is from the devices: 1 for one that serves devices, 2 for one that
// serves those, and so on. With no device that is not a switch, the ones with the fewest cables
// are taken for the edge.
export function tiers(devices: Device[], cables: Cable[]): Map<number, number> {
  const hubs = new Set(devices.filter(isHub).map((d) => d.id));
  const next = new Map<number, Set<number>>();
  const tier = new Map<number, number>();
  for (const c of cables) {
    if (!c.b || c.a.device_id === c.b.device_id) continue;
    for (const [from, to] of [[c.a.device_id, c.b.device_id], [c.b.device_id, c.a.device_id]] as const) {
      if (!hubs.has(from)) continue;
      if (!hubs.has(to)) tier.set(from, 1);
      else next.set(from, (next.get(from) ?? new Set()).add(to));
    }
  }
  if (tier.size === 0) {
    const degree = (id: number) => next.get(id)?.size ?? 0;
    const least = Math.min(...[...hubs].map(degree).filter((n) => n > 0));
    for (const id of hubs) if (degree(id) === least) tier.set(id, 1);
  }
  for (let queue = [...tier.keys()]; queue.length > 0; ) {
    const later: number[] = [];
    for (const id of queue)
      for (const to of next.get(id) ?? [])
        if (!tier.has(to)) {
          tier.set(to, (tier.get(id) ?? 1) + 1);
          later.push(to);
        }
    queue = later;
  }
  // Four columns are the most that stay readable; a switch with no cable stands at the edge.
  for (const id of hubs) tier.set(id, Math.min(3, tier.get(id) ?? 1));
  return tier;
}

// spread puts boxes of one height as near as it can to where each wants its middle, in that order
// and a gap apart: those that would overlap settle round the mean of what they want.
export function spread(wanted: number[], h: number, gap: number): number[] {
  const step = h + gap;
  const blocks: { sum: number; n: number }[] = [];
  wanted.forEach((w, i) => {
    blocks.push({ sum: w - h / 2 - i * step, n: 1 });
    while (blocks.length > 1) {
      const last = blocks[blocks.length - 1]!;
      const before = blocks[blocks.length - 2]!;
      if (before.sum / before.n <= last.sum / last.n) break;
      blocks.splice(-2, 2, { sum: before.sum + last.sum, n: before.n + last.n });
    }
  });
  const out: number[] = [];
  for (const b of blocks) for (let k = 0; k < b.n; k++) out.push(b.sum / b.n + out.length * step);
  return out;
}

// push adds to the list a map has under a key.
function push<K, V>(m: Map<K, V[]>, key: K, v: V) {
  const list = m.get(key);
  if (list) list.push(v);
  else m.set(key, [v]);
}

const clamp = (low: number, v: number, high: number) => Math.max(low, Math.min(high, v));

// draw lays a map out in width. toggled are the racks a person opened or closed against the way
// they start, own the room the map is of, whose racks come first.
export function draw(devices: Device[], cables: Cable[], width: number, toggled: ReadonlySet<string> = new Set(), own = ""): Drawing {
  const tier = tiers(devices, cables);
  const others = devices.filter((d) => !isHub(d));
  const startOpen = others.length <= OPEN_UP_TO;

  // The racks of the devices that are not switches, in the order one walks past them.
  const byRack = new Map<string, MapRack>();
  for (const d of others) {
    const key = rackKey(d);
    const r = byRack.get(key) ?? { key, name: d.rack_name, room: d.room_name, devices: [], open: startOpen !== toggled.has(key) };
    r.devices.push(d);
    byRack.set(key, r);
  }
  const racks = [...byRack.values()].sort(
    (a, b) => Number(!a.name) - Number(!b.name) || Number(a.room !== own) - Number(b.room !== own) || inOrder(a.room, b.room) || inOrder(a.name, b.name),
  );
  // In a rack from the top down, as it is looked at.
  for (const r of racks) r.devices.sort((a, b) => (b.position_u ?? 0) - (a.position_u ?? 0) || inOrder(a.name, b.name));

  const deepest = Math.max(0, ...tier.values());
  const columns = deepest + (racks.length ? 1 : 0);
  // On a phone the boxes are as narrow as their names allow, for the lines to have some room.
  const hubW = clamp(82, width * 0.18, 200);
  const rackW = racks.length ? clamp(106, width * 0.26, 300) : 0;
  // Between the columns, where the lines run. A lone column leaves room for the lines that go
  // out and come back.
  const between = columns > 1 ? (width - deepest * hubW - rackW) / (columns - 1) : 0;
  // A lone column stands in the middle.
  const lone = columns === 1 ? (width - Math.max(hubW * Math.min(1, deepest), rackW)) / 2 : 0;
  const hubX = (t: number) => lone + (deepest - t) * (hubW + between);
  const rackX = width - rackW - lone;

  const boxes: MapBox[] = [];
  // Which box a device is drawn as: its own, or its closed rack's.
  const boxOf = new Map<number, MapBox>();
  const put = (b: Omit<MapBox, "cables" | "inside" | "loose">, ...ds: Device[]) => {
    const box = { ...b, cables: 0, inside: 0, loose: 0 };
    boxes.push(box);
    for (const d of ds) boxOf.set(d.id, box);
    return box;
  };
  let y = 0;
  for (const r of racks) {
    if (!r.open) {
      put({ key: r.key, col: deepest, x: rackX, y, w: rackW, h: RACK, rack: r }, ...r.devices);
      y += RACK + GAP;
      continue;
    }
    put({ key: r.key, col: deepest, x: rackX, y, w: rackW, h: HEAD, rack: r });
    y += HEAD;
    for (const d of r.devices) {
      put({ key: deviceKey(d.id), col: deepest, x: rackX, y, w: rackW, h: DEVICE_ROW, device: d }, d);
      y += DEVICE_ROW;
    }
    y += GAP;
  }
  let height = Math.max(0, y - GAP);

  // Who each device is cabled to, for the height a switch wants: the middle of what it serves.
  const peers = new Map<number, number[]>();
  for (const c of cables) {
    if (!c.b) continue;
    push(peers, c.a.device_id, c.b.device_id);
    push(peers, c.b.device_id, c.a.device_id);
  }
  for (let t = 1; t <= deepest; t++) {
    const hubs = devices.filter((d) => tier.get(d.id) === t);
    const wants = hubs.map((d) => {
      // Those of the columns already laid out; with none the middle.
      const at = (peers.get(d.id) ?? []).map((p) => boxOf.get(p)).filter((b): b is MapBox => !!b);
      return { d, want: at.length ? at.reduce((n, b) => n + b.y + b.h / 2, 0) / at.length : height / 2 };
    });
    wants.sort((a, b) => a.want - b.want || inOrder(a.d.name, b.d.name));
    // The boxes of a column are put on the map only after the whole column is placed, so that two
    // switches of a pair do not pull at each other.
    const tops = spread(wants.map((w) => w.want), ROW, GAP);
    wants.forEach(({ d }, i) => put({ key: deviceKey(d.id), col: deepest - t, x: hubX(t), y: Math.round(tops[i] ?? 0), w: hubW, h: ROW, device: d }, d));
  }
  // A column taller than the racks reached over the top: all of it moves down by as much.
  const top = Math.min(0, ...boxes.map((b) => b.y));
  for (const b of boxes) b.y -= top;
  height = Math.max(0, ...boxes.map((b) => b.y + b.h));

  // One line for all the cables of a kind between two boxes.
  const bundles = new Map<string, { key: string; a: MapBox; b: MapBox; cables: Cable[] }>();
  for (const c of cables) {
    let a = boxOf.get(c.a.device_id);
    let b = c.b && boxOf.get(c.b.device_id);
    if (!a) continue;
    if (!b) {
      a.loose++;
      continue;
    }
    if (a === b) {
      a.inside++;
      continue;
    }
    a.cables++;
    b.cables++;
    // The left one first; of one column the upper.
    if (a.x > b.x || (a.x === b.x && a.y > b.y)) [a, b] = [b, a];
    const key = `${a.key} - ${b.key} ${c.kind}${c.differs ? " differs" : ""}`;
    const bundle = bundles.get(key) ?? { key, a, b, cables: [] };
    bundle.cables.push(c);
    bundles.set(key, bundle);
  }

  // Where the lines of a box leave it: side by side over its height, in the order of where they
  // go, so that those of one switch do not cross each other.
  const middle = (b: MapBox) => b.y + b.h / 2;
  const all = [...bundles.values()].map((l) => ({ ...l, width: l.cables.length * EACH }));
  // By box, as a hall with every rack open has thousands of each.
  const linesOf = new Map<MapBox, typeof all>();
  for (const l of all) {
    push(linesOf, l.a, l);
    push(linesOf, l.b, l);
  }
  const ends = new Map<string, number>();
  // The room a box has for its lines on one side. Where they need more, they all get narrower by
  // as much, so that twice the cables stay twice as wide.
  const room = (box: MapBox) => box.h - 12;
  // Lines of one column leave it at its left and come back there; those of the first at its
  // right, as there is nothing to its left.
  const goesRight = (l: (typeof all)[number], box: MapBox) => (l.a.x === l.b.x ? columns > 1 && box.x < 1 : l.a === box);
  const sides = [...linesOf].flatMap(([box, its]) => [true, false].map((right) => ({ box, mine: its.filter((l) => goesRight(l, box) === right) })));
  for (const { box, mine } of sides) {
    const full = mine.reduce((n, l) => n + l.cables.length * EACH, 0);
    for (const l of mine) l.width = Math.min(l.width, (l.cables.length * EACH * room(box)) / Math.max(full, room(box)));
  }
  for (const l of all) l.width = Math.max(LEAST, l.width);
  for (const { box, mine } of sides) {
    const far = (l: (typeof all)[number]) => (l.a === box ? l.b : l.a);
    mine.sort((p, q) => middle(far(p)) - middle(far(q)) || (p.key < q.key ? -1 : 1));
    // Side by side with even gaps between them; overlapping evenly where even the thinnest do
    // not all fit.
    const taken = mine.reduce((n, l) => n + l.width, 0);
    const gap = mine.length > 1 ? Math.min(6, (room(box) - taken) / (mine.length - 1)) : 0;
    let at = middle(box) - (taken + gap * (mine.length - 1)) / 2;
    for (const l of mine) {
      ends.set(`${box.key} ${l.key}`, at + l.width / 2);
      at += l.width + gap;
    }
  }
  const lines = all.map((l): MapLine => {
    const ya = ends.get(`${l.a.key} ${l.key}`) ?? middle(l.a);
    const yb = ends.get(`${l.b.key} ${l.key}`) ?? middle(l.b);
    const n = (v: number) => Math.round(v * 10) / 10;
    let path: string;
    // The middle of it, where a mark on it stands.
    let mid: [number, number];
    if (l.a.x === l.b.x) {
      // Out and back, further out for one that goes further.
      const far = clamp(14, 10 + Math.abs(yb - ya) * 0.25, between ? between * 0.45 : 40);
      const side = goesRight(l, l.a) ? n(l.a.x + l.a.w) : n(l.a.x);
      const out = n(goesRight(l, l.a) ? side + far : side - far);
      path = `M${side} ${n(ya)}C${out} ${n(ya)} ${out} ${n(yb)} ${side} ${n(yb)}`;
      mid = [n(side + (out - side) * 0.75), n((ya + yb) / 2)];
    } else {
      const x0 = n(l.a.x + l.a.w);
      const half = n((x0 + l.b.x) / 2);
      path = `M${x0} ${n(ya)}C${half} ${n(ya)} ${half} ${n(yb)} ${n(l.b.x)} ${n(yb)}`;
      mid = [half, n((ya + yb) / 2)];
    }
    return {
      key: l.key,
      a: l.a.key,
      b: l.b.key,
      cables: l.cables,
      path,
      mid,
      width: Math.round(l.width * 100) / 100,
      kind: l.cables[0]!.kind,
      differs: l.cables.some((c) => !!c.differs),
      planned: l.cables.every((c) => c.status === "planned"),
    };
  });
  return { boxes, lines, width, height, racks };
}

// touching are the cables of one box or one line, as the list under the drawing shows them.
export function touching(d: Drawing, cables: Cable[], key: string): Cable[] {
  const line = d.lines.find((l) => l.key === key);
  if (line) return line.cables;
  const box = d.boxes.find((b) => b.key === key);
  if (!box) return [];
  const ids = new Set(box.device ? [box.device.id] : (box.rack?.devices ?? []).map((x) => x.id));
  return cables.filter((c) => ids.has(c.a.device_id) || (!!c.b && ids.has(c.b.device_id)));
}
