// What the plan can be drawn with, and how each tool lays down what it draws: a press and a drag
// in, the things to add out. The editor holds the pointer, the panel the choices; what is drawn
// is worked out here, where a test can reach it.
import type { S } from "../../api/client";
import { coverOf, guidesOf, holdIn, inWall, keptIn, layRows, nameRun, nextRow, posOfBox, rowLabel, snapAt, snapBox, spanBox, wallBox, type Guide, type Point, type Rotation } from "../../lib/draw";
import type { Added } from "../../lib/draft";
import { clamp, overlaps, type Box, type Ground, type Size } from "../../lib/floor";
import { inOrder } from "../../lib/text";

export const objectKinds = ["cooling", "ups", "door", "column", "wall", "zone", "label", "other", "tile", "tray", "panel", "fan", "sensor", "ramp", "arrow"] as const;
export type ObjectKind = (typeof objectKinds)[number];

// The tools in the order they stand in, each with the key that takes it up. The digits go down
// the list, so that the key is known from the place, and what is drawn less often has a letter;
// they are the same in every language.
export const tools = [
  { id: "select", key: "" },
  { id: "rack", key: "1" },
  { id: "wall", key: "2" },
  { id: "zone", key: "3" },
  { id: "door", key: "4" },
  { id: "column", key: "5" },
  { id: "cooling", key: "6" },
  { id: "ups", key: "7" },
  { id: "other", key: "8" },
  { id: "label", key: "9" },
  { id: "tile", key: "T" },
  { id: "tray", key: "Y" },
  { id: "panel", key: "B" },
  { id: "fan", key: "C" },
  { id: "sensor", key: "N" },
  { id: "ramp", key: "P" },
  { id: "arrow", key: "A" },
  { id: "measure", key: "M" },
  { id: "picture", key: "I" },
] as const;
export type ToolId = (typeof tools)[number]["id"];

// The size a new floor object starts with, in millimetres: a cooling unit and a UPS cabinet of a
// common size, a door leaf, a building column, a wall's thickness, an aisle, a label, one floor
// tile, a cable tray of a common width, a distribution board, a circulating fan, a sensor big
// enough to take hold of, a ramp up to a raised floor, an arrow.
export const objectSizes: Record<ObjectKind, Size> = {
  cooling: { w: 1800, d: 900 },
  ups: { w: 1200, d: 800 },
  door: { w: 900, d: 900 },
  column: { w: 600, d: 600 },
  wall: { w: 3000, d: 200 },
  zone: { w: 4800, d: 1200 },
  label: { w: 1800, d: 600 },
  other: { w: 600, d: 600 },
  tile: { w: 600, d: 600 },
  tray: { w: 3000, d: 300 },
  panel: { w: 800, d: 400 },
  fan: { w: 600, d: 600 },
  sensor: { w: 300, d: 300 },
  ramp: { w: 1200, d: 2400 },
  arrow: { w: 1800, d: 400 },
};

// solid is whether a thing stands in the way: nothing else can stand where it does. A perforated
// tile is the floor itself, a tray runs overhead and a sensor hangs on something.
const solids = ["cooling", "ups", "column", "wall", "other", "panel", "fan", "ramp"];
export const solid = (i: { rack?: unknown; obj?: { kind: string } }) => !!i.rack || (!!i.obj && solids.includes(i.obj.kind));
// machine is whether a thing of the floor is one that takes its place alone, as a rack does.
export const machine = (i: { obj?: { kind: string } }) => !!i.obj && ["cooling", "ups", "panel"].includes(i.obj.kind);
// kept is whether nothing new is put there: what is solid, and the floor a door swings over. A rack
// may be moved onto that floor, but a row that is drawn or copied leaves it free.
export const kept = (i: { rack?: unknown; obj?: { kind: string } }) => solid(i) || i.obj?.kind === "door";

// runs is whether a thing is drawn from one end to the other, with a thickness of its own.
export const runs = (kind: string) => kind === "wall" || kind === "tray" || kind === "arrow";

// racksRun is whether the rows of some racks run along x: most of them face up or down the plan.
export const racksRun = (racks: { pos: { rotation: number } }[]) => racks.filter((r) => r.pos.rotation % 180 === 0).length * 2 >= racks.length;

// RackChoice is what the rack tool draws: one rack's size and how a row of them is laid out.
export type RackChoice = {
  // name is the first name as typed; empty, it follows on from what stands there (firstName).
  name: string;
  size: Size;
  height: number;
  rotation: Rotation;
  gap: number;
  aisle: number;
  // pair is whether a row put down after another is turned to face it.
  pair: boolean;
  count: number;
  status: S["RackInput"]["status"];
  power: number | null;
  maxWeight: number | null;
};
// ThingChoice is the same for a floor object: its words as typed (null until then), size and turn.
export type ThingChoice = { label: string | null; size: Size; rotation: Rotation };
export type Choices = { rack: RackChoice; things: Record<ObjectKind, ThingChoice> };

// choicesFor is what the tools start with in a room: racks like the last one there, or the
// commonest size in an empty room.
// turn is how the plan is looked at, in degrees: the fronts stay on the side of the room they are on.
export function choicesFor(racks: S["Rack"][], pair = true, turn: Rotation = 0): Choices {
  const like = [...racks].sort((a, b) => inOrder(a.name, b.name)).at(-1);
  return {
    rack: {
      name: "",
      size: { w: like?.width_mm ?? 600, d: like?.depth_mm ?? 1200 },
      height: like?.height_u ?? 42,
      rotation: turn,
      gap: 0,
      aisle: 1200,
      pair,
      count: 10,
      status: "active",
      power: like?.power_budget_w ?? null,
      maxWeight: like?.max_weight_kg ?? null,
    },
    things: Object.fromEntries(objectKinds.map((k) => [k, { label: null, size: objectSizes[k], rotation: turn }])) as Choices["things"],
  };
}

// turnChoices is what the tools are set to with the plan turned a quarter more, clockwise.
export function turnChoices(c: Choices): Choices {
  const on = <T extends { rotation: Rotation }>(x: T): T => ({ ...x, rotation: ((x.rotation + 90) % 360) as Rotation });
  return { rack: on(c.rack), things: Object.fromEntries(objectKinds.map((k) => [k, on(c.things[k])])) as Choices["things"] };
}

// firstName is the name the next rack drawn starts from: the one typed, or else what follows on.
// After a row it is the next row, after one rack the next number; in a room with racks the row
// after the last, and A01 in an empty one. drew is the names of what was drawn last, which counts
// while it stands: after an undo the name is free again.
export function firstName(typed: string, names: string[], drew: string[]): string {
  if (typed.trim()) return typed.trim();
  const taken = new Set(names.map((n) => n.toLowerCase()));
  const last = drew.at(-1);
  if (last !== undefined && drew.every((n) => taken.has(n.toLowerCase()))) {
    if (drew.length === 1) return nameRun(last, 1, taken)[0] ?? "";
    const row = nextRow(last, taken);
    if (row) return row;
    return nameRun(last, 1, taken)[0] ?? "";
  }
  const end = [...names].sort(inOrder).at(-1);
  if (end === undefined) return "A01";
  return nextRow(end, taken) || (nameRun(end, 1, taken)[0] ?? "");
}

// thingLabel is the words the next floor object gets: those typed, or the next of its kind's
// numbered names ("CRAC-2" after "CRAC-1"). start is the name the first one gets, if its kind has
// one.
export function thingLabel(typed: string | null, labels: string[], start: string): string {
  if (typed !== null) return typed.trim();
  const numbered = labels.filter((l) => /\d$/.test(l)).sort(inOrder).at(-1);
  if (numbered) return nameRun(numbered, 1, new Set(labels.map((l) => l.toLowerCase())))[0] ?? "";
  return labels.length ? "" : start;
}

// Floor is what a tool draws on: the room, its grid, what stands there and what is in the way,
// and how near an edge pulls; free turns snapping off.
export type Floor = { room: Ground; grid: number; edges: Box[]; walls: Box[]; solids: Box[]; reach: number; free: boolean };

// Ghost is what would be drawn if the pointer were let go now.
export type Ghost = {
  racks: { box: Box; rotation: number; name: string }[];
  // thing is a floor object, with whether it lies over something solid.
  thing: { kind: ObjectKind; box: Box; rotation: number; label: string } | null;
  over: boolean;
  guides: Guide[];
};

// drawRacks is the racks from one point to another: as many as the drag is long, off what stands
// in the way, each with its name. A press without a drag is one rack.
export function drawRacks(c: RackChoice, from: Point, to: Point, f: Floor, first: string, names: string[]): Ghost {
  const o = { size: c.size, rotation: c.rotation, gap: c.gap, aisle: c.aisle, pair: c.pair };
  const raw = layRows(from, to, o, { x: -1e9, y: -1e9, w: 2e9, d: 2e9 });
  // The first rack finds its place, and the rest stand where they do beside it. Pressed near a
  // wall, the first one stands against it: past it, it was not drawn, and with it the whole row.
  const s = f.free ? { dx: 0, dy: 0 } : snapBox(raw[0]!.box, f.edges, f.room, f.grid, f.reach);
  const held = holdIn({ ...raw[0]!.box, x: raw[0]!.box.x + s.dx, y: raw[0]!.box.y + s.dy }, f.room);
  const shift = (p: Point) => ({ x: p.x + s.dx + held.x, y: p.y + s.dy + held.y });
  const laid = layRows(shift(from), shift(to), o, f.room).filter((r) => !f.solids.some((b) => overlaps(r.box, b)));
  const taken = new Set(names.map((n) => n.toLowerCase()));
  const racks: Ghost["racks"] = [];
  let start = first;
  for (const row of new Set(laid.map((r) => r.row))) {
    const these = laid.filter((r) => r.row === row);
    const run = nameRun(start || "A01", these.length, taken);
    these.forEach((r, i) => racks.push({ box: r.box, rotation: r.rotation, name: run[i]! }));
    run.forEach((n) => taken.add(n.toLowerCase()));
    start = nextRow(run[0]!, taken) || (nameRun(run.at(-1)!, 1, taken)[0] ?? "");
  }
  // With all of them in the way of something, the row is still drawn, in red: it was not drawn at
  // all, and nothing said why.
  if (racks.length === 0) {
    const blocked = layRows(shift(from), shift(to), o, f.room);
    return { racks: blocked.map((r, i) => ({ box: r.box, rotation: r.rotation, name: String(i) })), thing: null, over: true, guides: [] };
  }
  return { racks, thing: null, over: false, guides: [] };
}

// drawThing is a floor object from one point to another. Pressed without a drag it has the size
// chosen; dragged, the size of the drag: a wall along it, a door as wide as it is deep, the rest
// the box between.
export function drawThing(kind: ObjectKind, c: ThingChoice, from: Point, to: Point, dragged: boolean, f: Floor, label: string): Ghost {
  // Walls meet walls, not the racks near them; an area or a cabinet goes by every edge.
  const edges = kind === "wall" ? f.walls : f.edges;
  const snapped = (p: Point): Point => (f.free ? p : { x: snapAt(p.x, "x", edges, f.room, f.grid, f.reach), y: snapAt(p.y, "y", edges, f.room, f.grid, f.reach) });
  // A drag past the wall draws as far as the wall.
  const at = (p: Point): Point => {
    const q = snapped(p);
    return { x: clamp(q.x, f.room.x, f.room.x + f.room.w), y: clamp(q.y, f.room.y, f.room.y + f.room.d) };
  };
  let box: Box;
  let guides: Guide[] = [];
  // A door held at a wall is turned into it, whichever way the last one was.
  let turn = c.rotation;
  if (runs(kind) && dragged) box = wallBox(at(from), at(to), c.size.d, f.room);
  else if (dragged) {
    const a = at(from);
    box = spanBox(a, at(to), 100);
    if (kind === "door") {
      // A leaf sweeps a quarter circle, so its box is square; it grows the way it is pulled.
      const side = Math.max(300, box.w, box.d);
      box = { x: to.x < from.x ? a.x - side : a.x, y: to.y < from.y ? a.y - side : a.y, w: side, d: side };
      const wall = f.free ? null : inWall(box, box, turn, f.room, f.walls);
      if (wall) ({ box, rotation: turn } = wall);
    }
    box = keptIn(box, f.room);
  } else {
    const cover = coverOf(c.size, c.rotation);
    const b = { x: from.x - cover.w / 2, y: from.y - cover.d / 2, w: cover.w, d: cover.d };
    const s = f.free ? { dx: 0, dy: 0 } : snapBox(b, edges, f.room, f.grid, f.reach);
    box = keptIn({ ...b, x: b.x + s.dx, y: b.y + s.dy }, f.room);
    if (kind === "door" && !f.free) {
      // The pointer says which wall is meant and which side of it, and the snapped box how far
      // along it: the box as a whole has been drawn to the wall's edge by then.
      const held = keptIn(b, f.room);
      const wall = inWall(held, c.size, turn, f.room, f.walls);
      if (wall) {
        const there = wall.rotation % 180 === 0 ? { ...held, x: box.x } : { ...held, y: box.y };
        ({ box, rotation: turn } = inWall(there, c.size, wall.rotation, f.room, f.walls) ?? wall);
      }
    }
    guides = f.free ? [] : guidesOf(box, edges);
  }
  // A size that was dragged is as it lies on the plan; a turn is kept where it shows. An arrow
  // points the way it was drawn.
  const across = Math.abs(to.x - from.x) >= Math.abs(to.y - from.y);
  const way = across ? (to.x < from.x ? 180 : 0) : to.y < from.y ? 270 : 90;
  const rotation = !dragged || kind === "door" ? turn : kind === "arrow" ? way : 0;
  const over = solids.includes(kind) && f.solids.some((b) => overlaps(box, b));
  return { racks: [], thing: { kind, box, rotation, label }, over, guides };
}

// things is what a ghost adds to the plan.
export function things(g: Ghost, room: number, c: RackChoice): Added[] {
  const racks = g.racks.map((r): Added => {
    const p = posOfBox(r.box, c.size, r.rotation);
    return {
      entity: "rack",
      rack: {
        room_id: room,
        name: r.name,
        row_label: rowLabel(r.name),
        x_mm: Math.round(p.x),
        y_mm: Math.round(p.y),
        rotation: r.rotation as Rotation,
        width_mm: c.size.w,
        depth_mm: c.size.d,
        height_u: c.height,
        status: c.status,
        power_budget_w: c.power,
        max_weight_kg: c.maxWeight,
        description: "",
        tags: [],
      },
    };
  });
  if (!g.thing) return racks;
  const size = coverOf({ w: g.thing.box.w, d: g.thing.box.d }, g.thing.rotation);
  const p = posOfBox(g.thing.box, size, g.thing.rotation);
  return [
    ...racks,
    {
      entity: "room_object",
      object: {
        room_id: room,
        kind: g.thing.kind,
        label: g.thing.label,
        x_mm: Math.round(p.x),
        y_mm: Math.round(p.y),
        w_mm: Math.round(size.w),
        d_mm: Math.round(size.d),
        text_size: "normal",
        rotation: g.thing.rotation as Rotation,
      },
    },
  ];
}
