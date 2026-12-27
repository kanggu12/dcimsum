// A plan as it is being drawn: what is stored, with what was moved, resized, renamed, added and
// taken away since laid over it. Nothing of it is on the server until Save sends all of it in
// one request (POST /rooms/{id}/layout). The whole draft is one value that is never changed in
// place, so that a step back is the value before.
import type { S } from "../api/client";
import type { Pos, Size } from "./floor";

export type Entity = "rack" | "room_object";

// Item is one thing on the plan as it is drawn now: a rack or a floor object. A thing not saved
// yet has a negative id and version 0.
export type Item = {
  key: string;
  entity: Entity;
  id: number;
  version: number;
  pos: Pos;
  size: Size;
  rack?: S["Rack"];
  obj?: S["RoomObject"];
};

// Look is what the drawing can change of a thing: its place, its size, its name (a floor
// object's words), whether it is locked, and of a rack its row, its height in units, its status,
// its power budget and the weight it may hold (0 for none) and its tags. A floor object has the empty ones of those, and the
// size its words are drawn in.
export type Look = {
  x: number;
  y: number;
  rotation: number;
  w: number;
  d: number;
  name: string;
  locked: boolean;
  row: string;
  height: number;
  status: string;
  budget: number;
  maxWeight: number;
  tags: readonly string[];
  text: TextSize;
};
export type TextSize = NonNullable<S["RoomObjectInput"]["text_size"]>;
// Edit is a change of a stored thing: the version and the look it was made from, and the look now.
export type Edit = { entity: Entity; id: number; version: number; base: Look; now: Look };
export type Added = { entity: "rack"; rack: S["RackInput"] } | { entity: "room_object"; object: S["RoomObjectInput"] };
export type Gone = { entity: Entity; id: number; version: number };

export type Draft = {
  edits: Readonly<Record<string, Edit>>;
  // In the order they were drawn, by their keys.
  added: Readonly<Record<string, Added>>;
  gone: Readonly<Record<string, Gone>>;
};
export const blank: Draft = { edits: {}, added: {}, gone: {} };

export const keyFor = (entity: Entity, id: number) => `${entity}:${id}`;
export const isNew = (i: { id: number }) => i.id < 0;
// isLocked is whether a thing is held where it is: picked by a press on it, and not moved, sized
// or deleted until it is unlocked. It keeps a hand after the racks from taking the wall; it is no
// matter of who may change the plan.
export const isLocked = (i: Item) => !!(i.rack ?? i.obj)!.locked;

// lookOf is the look of a stored or drawn rack or object.
export function lookOf(i: { rack?: S["Rack"] | S["RackInput"]; obj?: S["RoomObject"] | S["RoomObjectInput"] }): Look {
  if (i.rack) {
    const r = i.rack;
    return {
      x: r.x_mm,
      y: r.y_mm,
      rotation: r.rotation ?? 0,
      w: r.width_mm ?? 600,
      d: r.depth_mm ?? 1200,
      name: r.name,
      locked: r.locked ?? false,
      row: r.row_label ?? "",
      height: r.height_u ?? 42,
      status: r.status ?? "active",
      budget: r.power_budget_w ?? 0,
      maxWeight: r.max_weight_kg ?? 0,
      tags: r.tags ?? [],
      text: "normal",
    };
  }
  const o = i.obj!;
  return { x: o.x_mm, y: o.y_mm, rotation: o.rotation ?? 0, w: o.w_mm, d: o.d_mm, name: o.label ?? "", locked: o.locked ?? false, row: "", height: 0, status: "", budget: 0, maxWeight: 0, tags: [], text: o.text_size ?? "normal" };
}

const fields = ["x", "y", "rotation", "w", "d", "name", "locked", "row", "height", "status", "budget", "maxWeight", "tags", "text"] as const;
// Two looks are told apart by what they say: a list of tags is a new one each time it is read.
const said = (l: Look, f: (typeof fields)[number]) => (f === "tags" ? JSON.stringify(l.tags) : l[f]);
const alike = (a: Look, b: Look) => fields.every((f) => said(a, f) === said(b, f));
// whole rounds what is measured to whole millimetres, as it is stored.
const whole = (l: Look): Look => ({ ...l, x: Math.round(l.x), y: Math.round(l.y), w: Math.round(l.w), d: Math.round(l.d) });

type Turn = 0 | 90 | 180 | 270;
// rackWith and objectWith put a look onto a rack or a floor object.
type State = NonNullable<S["RackInput"]["status"]>;
const rackWith = <R extends S["RackInput"]>(r: R, l: Look): R => ({
  ...r,
  x_mm: l.x,
  y_mm: l.y,
  rotation: l.rotation as Turn,
  width_mm: l.w,
  depth_mm: l.d,
  name: l.name,
  locked: l.locked,
  row_label: l.row,
  height_u: l.height,
  status: l.status as State,
  power_budget_w: l.budget || null,
  // A drawing kept by an earlier version knows nothing of it: the rack's own stays then.
  max_weight_kg: (l.maxWeight ?? r.max_weight_kg) || null,
  tags: [...l.tags],
});
const objectWith = <O extends S["RoomObjectInput"]>(o: O, l: Look): O => ({ ...o, x_mm: l.x, y_mm: l.y, rotation: l.rotation as Turn, w_mm: l.w, d_mm: l.d, label: l.name, locked: l.locked, text_size: l.text });

// rackInput and objectInput are the fields of a stored thing that a person gives it.
export const rackInput = (r: S["Rack"]): S["RackInput"] => ({
  room_id: r.room_id,
  name: r.name,
  row_label: r.row_label ?? "",
  x_mm: r.x_mm,
  y_mm: r.y_mm,
  rotation: r.rotation ?? 0,
  width_mm: r.width_mm,
  depth_mm: r.depth_mm,
  height_u: r.height_u,
  status: r.status,
  power_budget_w: r.power_budget_w ?? null,
  max_weight_kg: r.max_weight_kg ?? null,
  team_id: r.team_id ?? null,
  description: r.description ?? "",
  tags: r.tags ?? [],
  locked: r.locked,
  // Of a rack without any there is nothing to say: a drawing sends what it has of it.
  ...(r.fields ? { fields: r.fields } : {}),
});
export const objectInput = (o: S["RoomObject"]): S["RoomObjectInput"] => ({
  room_id: o.room_id,
  kind: o.kind,
  label: o.label ?? "",
  x_mm: o.x_mm,
  y_mm: o.y_mm,
  w_mm: o.w_mm,
  d_mm: o.d_mm,
  rotation: o.rotation ?? 0,
  locked: o.locked,
  text_size: o.text_size,
});
// tieOf is the device that an object stands for, and which of its probes. A copy has none: two objects would show one unit.
const tieOf = (o: S["RoomObject"]): Pick<S["RoomObjectInput"], "device_id" | "probe"> => (o.device_id ? { device_id: o.device_id, ...(o.probe ? { probe: o.probe } : {}) } : {});
// untied is a drawing whose object of that number comes without its device, which the server refused (add_objects[2].device_id),
// or nothing where the refusal is of something else.
export function untied(body: ReturnType<typeof request>["body"], refused: string | undefined): ReturnType<typeof request>["body"] | undefined {
  const at = Number(/^add_objects\[(\d+)\]\.(?:device_id|probe)$/.exec(refused ?? "")?.[1] ?? -1);
  if (!body.add_objects[at]?.device_id) return undefined;
  return { ...body, add_objects: body.add_objects.map((o, i) => (i === at ? { ...o, device_id: undefined, probe: undefined } : o)) };
}
// asAdded is a thing on the plan as one to add: what a copy is made from. A copy is to be put
// where it belongs, so it is not locked, and what is in its custom fields is of the one rack.
export const asAdded = (i: Item): Added =>
  i.rack ? { entity: "rack", rack: { ...rackInput(i.rack), locked: false, fields: undefined } } : { entity: "room_object", object: { ...objectInput(i.obj!), locked: false } };

function itemOf(entity: Entity, id: number, version: number, it: { rack?: S["Rack"]; obj?: S["RoomObject"] }): Item {
  const l = lookOf(it);
  return { key: keyFor(entity, id), entity, id, version, pos: { x: l.x, y: l.y, rotation: l.rotation }, size: { w: l.w, d: l.d }, ...it };
}

// drawn is every thing on the plan with the draft laid over it.
export function drawn(racks: S["Rack"][], objects: S["RoomObject"][], d: Draft, roomName = ""): Item[] {
  const out: Item[] = [];
  for (const o of objects) {
    const key = keyFor("room_object", o.id);
    if (d.gone[key]) continue;
    const e = d.edits[key];
    out.push(itemOf("room_object", o.id, o.version, { obj: e ? objectWith(o, e.now) : o }));
  }
  for (const [key, a] of Object.entries(d.added)) {
    if (a.entity !== "room_object") continue;
    const id = Number(key.split(":")[1]);
    out.push(itemOf("room_object", id, 0, { obj: { ...a.object, id, version: 0, created_at: 0, updated_at: 0 } as unknown as S["RoomObject"] }));
  }
  for (const r of racks) {
    const key = keyFor("rack", r.id);
    if (d.gone[key]) continue;
    const e = d.edits[key];
    out.push(itemOf("rack", r.id, r.version, { rack: e ? rackWith(r, e.now) : r }));
  }
  for (const [key, a] of Object.entries(d.added)) {
    if (a.entity !== "rack") continue;
    const id = Number(key.split(":")[1]);
    out.push(itemOf("rack", id, 0, { rack: { ...a.rack, id, version: 0, room_name: roomName, used_u: 0, devices: 0, created_at: 0, updated_at: 0 } as unknown as S["Rack"] }));
  }
  return out;
}

// change gives things a new look: each key with the fields that change. A stored thing that ends
// up as it was stored is no change any more. Where nothing changes the draft is the same one, so
// that it is no step either and what was undone can still be brought back.
export function change(d: Draft, items: ReadonlyMap<string, Item>, to: Record<string, Partial<Look>>): Draft {
  const edits = { ...d.edits };
  const added = { ...d.added };
  let changed = false;
  for (const [key, part] of Object.entries(to)) {
    const it = items.get(key);
    if (!it) continue;
    const a = added[key];
    if (a) {
      const was = a.entity === "rack" ? lookOf({ rack: a.rack }) : lookOf({ obj: a.object });
      const look = whole({ ...was, ...part });
      if (alike(look, was)) continue;
      changed = true;
      added[key] = a.entity === "rack" ? { ...a, rack: rackWith(a.rack, look) } : { ...a, object: objectWith(a.object, look) };
      continue;
    }
    // Without an edit yet, the thing is as stored: what it is drawn from is what it is.
    const e = edits[key] ?? { entity: it.entity, id: it.id, version: it.version, base: lookOf(it), now: lookOf(it) };
    const now = whole({ ...e.now, ...part });
    if (alike(now, e.now)) continue;
    changed = true;
    if (alike(now, e.base)) delete edits[key];
    else edits[key] = { ...e, now };
  }
  return changed ? { ...d, edits, added } : d;
}

// add puts new things on the plan, each under its key (see keyFor, with a negative id).
export const add = (d: Draft, things: Record<string, Added>): Draft => ({ ...d, added: { ...d.added, ...things } });

// fill puts the whole of a new rack's form into it. A stored rack's form is saved on its own.
export function fill(d: Draft, key: string, rack: S["RackInput"]): Draft {
  return d.added[key]?.entity === "rack" ? { ...d, added: { ...d.added, [key]: { entity: "rack", rack } } } : d;
}

// remove takes things off the plan: one not saved yet is simply gone, a stored one is marked.
export function remove(d: Draft, things: Item[]): Draft {
  const edits = { ...d.edits };
  const added = { ...d.added };
  const gone = { ...d.gone };
  for (const i of things) {
    if (added[i.key]) {
      delete added[i.key];
      continue;
    }
    // Deleted from the version its changes were made from, if it had some.
    gone[i.key] = { entity: i.entity, id: i.id, version: edits[i.key]?.version ?? i.version };
    delete edits[i.key];
  }
  return { edits, added, gone };
}

// countOf is how many things the draft changes.
export const countOf = (d: Draft) => Object.keys(d.edits).length + Object.keys(d.added).length + Object.keys(d.gone).length;

// settle leaves out of a draft the changes that the plan already has, and those of what is there
// no more. A draft with nothing to leave out is given back as it is.
//
// maybeSaved is whether the same drawing may be on the plan already: a save whose answer never
// came back (the page was closed, the line dropped) was made all the same, and drawn again its
// new things would stand there twice. Only then is a new thing left out for one like it on the
// plan, and never for one that this draft moves or takes away: a rack deleted and drawn anew in
// its place is a new rack.
export function settle(d: Draft, racks: S["Rack"][], objects: S["RoomObject"][], maybeSaved = false): Draft {
  if (!countOf(d)) return d;
  const text = (kind: string, l: Look) => [kind, ...fields.map((f) => said(l, f))].join("\n");
  const now = new Map<string, string>([
    ...racks.map((r) => [keyFor("rack", r.id), text("rack", lookOf({ rack: r }))] as const),
    ...objects.map((o) => [keyFor("room_object", o.id), text(o.kind, lookOf({ obj: o }))] as const),
  ]);
  // How many of each look there are to be one of the new things, each for one of them.
  const there = new Map<string, number>();
  if (maybeSaved) for (const [k, v] of now) if (!d.edits[k] && !d.gone[k]) there.set(v, (there.get(v) ?? 0) + 1);
  const isThere = (look: string) => {
    const n = there.get(look) ?? 0;
    if (n) there.set(look, n - 1);
    return n > 0;
  };
  const kindOf = new Map(objects.map((o) => [keyFor("room_object", o.id), o.kind as string]));
  const left = <T>(r: Readonly<Record<string, T>>, keeps: (k: string, v: T) => boolean) => Object.fromEntries(Object.entries(r).filter(([k, v]) => keeps(k, v))) as Record<string, T>;
  const out = {
    edits: left(d.edits, (k, e) => now.has(k) && now.get(k) !== text(kindOf.get(k) ?? "rack", e.now)),
    added: left(d.added, (_, a) => !isThere(a.entity === "rack" ? text("rack", lookOf({ rack: a.rack })) : text(a.object.kind, lookOf({ obj: a.object })))),
    gone: left(d.gone, (k) => now.has(k)),
  };
  return countOf(out) === countOf(d) ? d : out;
}

// changeOf is what a change of a thing is, for the list of what is not saved: by name, as only "A12"
// did not say what had become of it.
export type ChangeWord = "moved" | "turned" | "sized" | "named" | "other";
export function changeOf(e: Edit): ChangeWord[] {
  const differs = (...of: (typeof fields)[number][]) => of.some((f) => said(e.now, f) !== said(e.base, f));
  const out: ChangeWord[] = [];
  if (differs("name")) out.push("named");
  if (differs("rotation")) out.push("turned");
  // Made larger by one edge it has another corner, and has not been moved.
  if (differs("w", "d")) out.push("sized");
  else if (differs("x", "y")) out.push("moved");
  if (differs("locked", "row", "height", "status", "budget", "maxWeight", "tags", "text")) out.push("other");
  return out;
}

// rebase puts the change of one thing onto a newer version of it: what the draft changed stays
// changed, the rest is as it is stored now. Done after its own form saved it, or when a person
// keeps their drawing over what someone else saved. With form, the rack as its form found it, what
// the form changed is what it was made: a status drawn before came back over the one just saved.
export function rebase(d: Draft, key: string, stored: { rack?: S["Rack"]; obj?: S["RoomObject"] }, form?: S["RackInput"]): Draft {
  const version = (stored.rack ?? stored.obj)!.version;
  const g = d.gone[key];
  if (g) return { ...d, gone: { ...d.gone, [key]: { ...g, version } } };
  const e = d.edits[key];
  if (!e) return d;
  const base = lookOf(stored);
  const now = { ...base };
  const found = form ? lookOf({ rack: form }) : base;
  for (const f of fields) if (said(e.now, f) !== said(e.base, f) && said(found, f) === said(base, f)) (now as Record<string, unknown>)[f] = e.now[f];
  const edits = { ...d.edits };
  if (alike(now, base)) delete edits[key];
  else edits[key] = { ...e, version, base, now };
  return { ...d, edits };
}

// drop forgets the changes of some things, and leaves the rest of the draft.
export function drop(d: Draft, keys: string[]): Draft {
  const edits = { ...d.edits };
  const gone = { ...d.gone };
  for (const k of keys) {
    delete edits[k];
    delete gone[k];
  }
  return { ...d, edits, gone };
}

// Stored is what is stored of a room, by its keys.
export type Stored = ReadonlyMap<string, { rack?: S["Rack"]; obj?: S["RoomObject"] }>;
export const keptOf = (racks: S["Rack"][], objects: S["RoomObject"][]): Stored =>
  new Map<string, { rack?: S["Rack"]; obj?: S["RoomObject"] }>([...racks.map((rack) => [keyFor("rack", rack.id), { rack }] as const), ...objects.map((obj) => [keyFor("room_object", obj.id), { obj }] as const)]);

// carry is a draft that shows over what is stored now (is) what d showed over what was stored
// before (was), for the things of keys. With it the steps back and forth go on over a save: what
// was saved is taken back by drawing it as it was, to be saved again. given are the keys of what
// the save added, by those it was drawn under; a thing the save took away is drawn anew, under the
// key that anew gives, the same one at each step.
export function carry(d: Draft, keys: Iterable<string>, was: Stored, is: Stored, given: ReadonlyMap<string, string>, anew: (key: string) => string): Draft {
  const edits = { ...d.edits };
  const added = { ...d.added };
  const gone = { ...d.gone };
  const show = (key: string, look: Look) => {
    const it = is.get(key)!;
    const { id, version } = (it.rack ?? it.obj)!;
    const base = lookOf(it);
    if (!alike(look, base)) edits[key] = { entity: it.rack ? "rack" : "room_object", id, version, base, now: look };
  };
  for (const [from, to] of given) {
    const it = is.get(to);
    if (!it) continue;
    const a = added[from];
    delete added[from];
    // At a step before it was drawn it is not there.
    if (a) show(to, a.entity === "rack" ? lookOf({ rack: a.rack }) : lookOf({ obj: a.object }));
    else gone[to] = { entity: it.rack ? "rack" : "room_object", id: (it.rack ?? it.obj)!.id, version: (it.rack ?? it.obj)!.version };
  }
  for (const key of keys) {
    const old = was.get(key);
    if (!old) continue;
    const now = is.get(key);
    const g = gone[key];
    const look = edits[key]?.now ?? lookOf(old);
    delete edits[key];
    delete gone[key];
    if (g) {
      if (now) gone[key] = { ...g, version: (now.rack ?? now.obj)!.version };
    } else if (now) show(key, look);
    // It is the one that was there, and not one like it: it stands for the device that it stood for.
    else added[anew(key)] = old.rack ? { entity: "rack", rack: rackWith(rackInput(old.rack), look) } : { entity: "room_object", object: objectWith({ ...objectInput(old.obj!), ...tieOf(old.obj!) }, look) };
  }
  return { edits, added, gone };
}

// most is how many things of one kind a save takes: the server refuses a longer list.
export const most = 5000;

// request is the draft as the server takes it, with the keys of what is in it in the order it is
// sent: the answer gives the ids of what was added in that order, and a refusal the place in the
// list of what it is about.
export function request(d: Draft) {
  const racks: string[] = [];
  const objects: string[] = [];
  const add_racks: S["RackInput"][] = [];
  const add_objects: S["RoomObjectInput"][] = [];
  for (const [key, a] of Object.entries(d.added)) {
    if (a.entity === "rack") {
      racks.push(key);
      add_racks.push(a.rack);
    } else {
      objects.push(key);
      add_objects.push(a.object);
    }
  }
  const moves = Object.values(d.edits).map((e) => ({
    entity: e.entity,
    id: e.id,
    version: e.version,
    x_mm: e.now.x,
    y_mm: e.now.y,
    rotation: e.now.rotation as Turn,
    // Only what changed: the rest stays as whoever else has it.
    ...(e.now.w !== e.base.w ? { w_mm: e.now.w } : {}),
    ...(e.now.d !== e.base.d ? { d_mm: e.now.d } : {}),
    ...(e.now.name !== e.base.name ? { name: e.now.name } : {}),
    ...(e.now.locked !== e.base.locked ? { locked: e.now.locked } : {}),
    ...(e.now.row !== e.base.row ? { row_label: e.now.row } : {}),
    ...(e.now.height !== e.base.height ? { height_u: e.now.height } : {}),
    ...(e.now.status !== e.base.status ? { status: e.now.status as State } : {}),
    ...(e.now.budget !== e.base.budget ? { power_budget_w: e.now.budget } : {}),
    ...(e.now.maxWeight !== e.base.maxWeight ? { max_weight_kg: e.now.maxWeight } : {}),
    ...(said(e.now, "tags") !== said(e.base, "tags") ? { tags: [...e.now.tags] } : {}),
    ...(e.now.text !== e.base.text ? { text_size: e.now.text } : {}),
  }));
  return { body: { moves, add_racks, add_objects, remove: Object.values(d.gone) }, racks, objects, moved: Object.keys(d.edits) };
}

// Steps back and forth

export type Steps = { past: Draft[]; now: Draft; future: Draft[] };
export const started: Steps = { past: [], now: blank, future: [] };
// through puts every step through f, and leaves out those that then show the same as the one
// before: a step back that changes nothing looks like a button that does not work.
export function through(h: Steps, f: (d: Draft) => Draft): Steps {
  const now = f(h.now);
  const past: Draft[] = [];
  for (const d of h.past.map(f)) if (!past.length || !same(past.at(-1)!, d)) past.push(d);
  if (past.length && same(past.at(-1)!, now)) past.pop();
  const future: Draft[] = [];
  for (const d of h.future.map(f)) if (!same(future.at(-1) ?? now, d)) future.push(d);
  return { past, now, future };
}
// bySide is the steps after a thing was saved by a form of its own, beside the drawing: the drawing
// as it is goes on over what was saved (rebase), and back, the steps before it are carried to show
// the thing as it was then (on). Only those: the drawing with no change of the thing is the same
// object before and after, and carried along with them it held the old values as a change, which
// the next save of the plan put back.
export function bySide(h: Steps, key: string, stored: { rack: S["Rack"] }, form: S["RackInput"], on: (d: Draft) => Draft): Steps {
  return through({ past: [...h.past, h.now].map(on), now: rebase(h.now, key, stored, form), future: [] }, (d) => d);
}
// same is whether two drafts show the same.
function same(a: Draft, b: Draft): boolean {
  const both = <T>(x: Readonly<Record<string, T>>, y: Readonly<Record<string, T>>, eq: (p: T, q: T) => boolean) => {
    const keys = Object.keys(x);
    return keys.length === Object.keys(y).length && keys.every((k) => y[k] !== undefined && (x[k] === y[k] || eq(x[k]!, y[k]!)));
  };
  return both(a.gone, b.gone, () => true) && both(a.edits, b.edits, (p, q) => alike(p.now, q.now)) && both(a.added, b.added, (p, q) => JSON.stringify(p) === JSON.stringify(q));
}
// step makes a new draft the present one, which undo takes back. A draft that changed nothing is
// no step.
export const step = (h: Steps, now: Draft): Steps => (now === h.now ? h : { past: [...h.past.slice(-199), h.now], now, future: [] });
// again makes a draft the present one in place of the one before, as one step with it: what a held
// key does is one step, however often the key repeats.
export const again = (h: Steps, now: Draft): Steps => (now === h.now ? h : { past: h.past, now, future: [] });
export const undo = (h: Steps): Steps => (h.past.length ? { past: h.past.slice(0, -1), now: h.past.at(-1)!, future: [h.now, ...h.future] } : h);
export const redo = (h: Steps): Steps => (h.future.length ? { past: [...h.past, h.now], now: h.future[0]!, future: h.future.slice(1) } : h);
