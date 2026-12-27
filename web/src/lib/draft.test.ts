import { describe, expect, it } from "vitest";
import type { S } from "../api/client";
import { add, again, asAdded, blank, bySide, carry, change, changeOf, countOf, drawn, drop, keptOf, rebase, redo, remove, request, settle, started, step, through, undo, untied, type Added, type Draft, type Item } from "./draft";

const rack = (id: number, name: string, x: number, more: object = {}) =>
  ({ id, version: 1, room_id: 1, room_name: "Hall", name, row_label: "A", x_mm: x, y_mm: 0, rotation: 0, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active", used_u: 3, devices: 2, tags: [], power_budget_w: null, max_weight_kg: null, ...more }) as unknown as S["Rack"];
const column = { id: 1, version: 4, room_id: 1, kind: "column", label: "", x_mm: 3000, y_mm: 3000, w_mm: 600, d_mm: 600, rotation: 0 } as unknown as S["RoomObject"];
const racks = [rack(1, "A01", 0), rack(2, "A02", 600)];
const map = (d: Draft) => new Map<string, Item>(drawn(racks, [column], d).map((i) => [i.key, i]));
const fresh = { entity: "rack" as const, rack: { room_id: 1, name: "B01", x_mm: 0, y_mm: 4000, width_mm: 600, depth_mm: 1200, height_u: 42, status: "active" as const, power_budget_w: null } };

describe("a plan being drawn", () => {
  it("lays changes over what is stored", () => {
    let d = change(blank, map(blank), { "rack:1": { x: 1200.4, name: "A09" }, "room_object:1": { w: 900 } });
    d = add(d, { "rack:-1": fresh });
    const items = map(d);
    expect(items.get("rack:1")).toMatchObject({ pos: { x: 1200 }, rack: { name: "A09", devices: 2 } });
    expect(items.get("room_object:1")!.size).toEqual({ w: 900, d: 600 });
    expect(items.get("rack:-1")).toMatchObject({ version: 0, rack: { name: "B01", devices: 0, used_u: 0 } });
    expect(countOf(d)).toBe(3);
  });

  it("is no change once a thing is back where it was", () => {
    const d = change(blank, map(blank), { "rack:1": { x: 1200 } });
    expect(countOf(change(d, map(d), { "rack:1": { x: 0 } }))).toBe(0);
  });

  it("is the same draft when nothing changes", () => {
    const d = change(add(blank, { "rack:-1": fresh }), map(blank), { "rack:1": { x: 1200 } });
    expect(change(d, map(d), { "rack:1": { x: 1200 }, "rack:-1": { name: "B01" }, "rack:2": { x: 600 } })).toBe(d);
  });

  it("forgets a new thing that is deleted, and marks a stored one", () => {
    let d = add(blank, { "rack:-1": fresh });
    d = change(d, map(d), { "rack:2": { x: 1200 } });
    d = remove(d, [map(d).get("rack:-1")!, map(d).get("rack:2")!]);
    expect(d).toEqual({ edits: {}, added: {}, gone: { "rack:2": { entity: "rack", id: 2, version: 1 } } });
    expect([...map(d).keys()]).toEqual(["room_object:1", "rack:1"]);
  });

  it("sends only what changed", () => {
    let d = change(blank, map(blank), { "rack:1": { x: 1200 }, "rack:2": { name: "A01" }, "room_object:1": { d: 300, name: "C1", text: "huge" } });
    d = add(d, { "rack:-1": fresh });
    const r = request(d);
    expect(r.racks).toEqual(["rack:-1"]);
    expect(r.body.add_racks).toEqual([fresh.rack]);
    expect(r.body.moves).toEqual([
      { entity: "rack", id: 1, version: 1, x_mm: 1200, y_mm: 0, rotation: 0 },
      { entity: "rack", id: 2, version: 1, x_mm: 600, y_mm: 0, rotation: 0, name: "A01" },
      { entity: "room_object", id: 1, version: 4, x_mm: 3000, y_mm: 3000, rotation: 0, d_mm: 300, name: "C1", text_size: "huge" },
    ]);
  });

  it("changes what many racks have alike, and sends it", () => {
    const all = { height: 48, status: "planned", budget: 12000, maxWeight: 1200, tags: ["gpu"], locked: true };
    const d = change(blank, map(blank), { "rack:1": all, "rack:2": { tags: [], budget: 0, maxWeight: 0 } });
    // The second one had neither tags nor a limit: no change of it.
    expect(Object.keys(d.edits)).toEqual(["rack:1"]);
    expect(map(d).get("rack:1")!.rack).toMatchObject({ height_u: 48, status: "planned", power_budget_w: 12000, max_weight_kg: 1200, tags: ["gpu"] });
    expect(request(d).body.moves).toEqual([{ entity: "rack", id: 1, version: 1, x_mm: 0, y_mm: 0, rotation: 0, locked: true, height_u: 48, status: "planned", power_budget_w: 12000, max_weight_kg: 1200, tags: ["gpu"] }]);
    expect(countOf(change(d, map(d), { "rack:1": { height: 42, status: "active", budget: 0, maxWeight: 0, tags: [], locked: false } }))).toBe(0);
    // A copy of a locked rack is to be put somewhere, and is not locked.
    expect(asAdded(map(d).get("rack:1")!)).toMatchObject({ rack: { height_u: 48, locked: false } });
  });

  it("takes from a rack's own form what the form changed", () => {
    const d = change(blank, map(blank), { "rack:1": { x: 1200, status: "planned", budget: 9000 } });
    const after = rebase(d, "rack:1", { rack: rack(1, "A01", 0, { version: 2, status: "offline" }) }, racks[0]);
    expect(after.edits["rack:1"]).toMatchObject({ version: 2, now: { x: 1200, status: "offline", budget: 9000 } });
  });

  it("keeps what was drawn over a newer version, and takes the rest from it", () => {
    const d = change(blank, map(blank), { "rack:1": { x: 1200 } });
    const newer = rebase(d, "rack:1", { rack: rack(1, "A77", 300, { version: 5, y_mm: 600 }) });
    expect(newer.edits["rack:1"]).toMatchObject({ version: 5, now: { x: 1200, y: 600, name: "A77" } });
    // Someone else put it just where it was drawn: nothing is left to save.
    expect(countOf(rebase(d, "rack:1", { rack: rack(1, "A01", 1200, { version: 5 }) }))).toBe(0);
    const gone = remove(blank, [map(blank).get("rack:1")!]);
    expect(rebase(gone, "rack:1", { rack: rack(1, "A01", 0, { version: 5 }) }).gone["rack:1"]!.version).toBe(5);
  });

  it("has nothing left to save of a rack that its form saved", () => {
    const before = keptOf([racks[0]!], []);
    const saved = rack(1, "A01", 0, { version: 2, height_u: 47 });
    const on = (d: Draft) => carry(d, ["rack:1"], before, keptOf([saved], []), new Map(), (k) => k);
    const h = bySide(started, "rack:1", { rack: saved }, racks[0]!, on);
    expect(countOf(h.now)).toBe(0);
    // A step back draws it as it was before the form.
    expect(undo(h).now.edits["rack:1"]!.now).toMatchObject({ height: 42 });
    // What was drawn of something else stays, and is all there is to save.
    const moved = step(started, change(blank, map(blank), { "rack:2": { x: 1800 } }));
    expect(Object.keys(bySide(moved, "rack:1", { rack: saved }, racks[0]!, on).now.edits)).toEqual(["rack:2"]);
  });

  it("drops changes of what someone else deleted", () => {
    const d = change(blank, map(blank), { "rack:1": { x: 1200 }, "rack:2": { x: 1800 } });
    expect(Object.keys(settle(d, [racks[1]!], [column]).edits)).toEqual(["rack:2"]);
    expect(settle(d, racks, [column])).toBe(d);
    expect(Object.keys(drop(d, ["rack:2"]).edits)).toEqual(["rack:1"]);
  });

  it("leaves out what the plan already has", () => {
    let d = change(blank, map(blank), { "rack:1": { x: 1200 }, "rack:2": { x: 1800 } });
    d = add(d, { "rack:-1": fresh, "room_object:-2": { entity: "room_object", object: { room_id: 1, kind: "column", label: "", x_mm: 9000, y_mm: 0, w_mm: 600, d_mm: 600, rotation: 0, text_size: "normal" } } });
    // Saved meanwhile: the first rack where it was drawn and the new rack. The rest is still to do.
    const now = [rack(1, "A01", 1200, { version: 2 }), racks[1]!, rack(3, "B01", 0, { y_mm: 4000, row_label: "" })];
    expect(Object.keys(settle(d, now, [column]).added)).toEqual(["rack:-1", "room_object:-2"]);
    const rest = settle(d, now, [column], true);
    expect([Object.keys(rest.edits), Object.keys(rest.added)]).toEqual([["rack:2"], ["room_object:-2"]]);
    // A column of the same size elsewhere, or a wall in its place, is another thing.
    expect(countOf(settle(rest, now, [column, { ...column, id: 2, kind: "wall", x_mm: 9000, y_mm: 0 }], true))).toBe(2);
    expect(countOf(settle(rest, now, [column, { ...column, id: 2, x_mm: 9000, y_mm: 0 }], true))).toBe(1);
  });

  it("keeps a new thing where an old one is taken away or moved off", () => {
    // Drawn anew in the old one's place, the same in name and size.
    const a01: Added = { entity: "rack", rack: { ...fresh.rack, name: "A01", x_mm: 0, y_mm: 0, row_label: racks[0]!.row_label } } as Added;
    const same: Added = { entity: "room_object", object: { room_id: 1, kind: column.kind, label: column.label, x_mm: column.x_mm, y_mm: column.y_mm, w_mm: column.w_mm, d_mm: column.d_mm, rotation: column.rotation, text_size: "normal" } };
    const gone = add(remove(blank, [map(blank).get("rack:1")!]), { "rack:-1": a01 });
    const off = add(change(blank, map(blank), { "room_object:1": { x: 9000 } }), { "room_object:-2": same });
    for (const maybe of [false, true]) {
      expect(settle(gone, racks, [column], maybe)).toBe(gone);
      expect(settle(off, racks, [column], maybe)).toBe(off);
    }
    // Two drawn alike, one of them there: the other is still to be saved.
    const two = add(blank, { "room_object:-3": same, "room_object:-4": same });
    expect(countOf(settle(two, racks, [column], true))).toBe(1);
    expect(countOf(settle(two, racks, [column]))).toBe(2);
  });

  it("takes back at once what a held key did", () => {
    const at = (x: number) => change(blank, map(blank), { "rack:1": { x } });
    const [one, two, three] = [at(10), at(20), at(30)];
    const h = again(again(step(started, one), two), three);
    expect(h.now).toBe(three);
    expect(undo(h).now).toBe(blank);
    expect(again(h, three)).toBe(h);
  });

  it("goes back and forth one step at a time", () => {
    const a = add(blank, { "rack:-1": fresh });
    const b = remove(a, [map(a).get("rack:1")!]);
    let h = step(step(started, a), b);
    expect(step(h, b)).toBe(h);
    h = undo(h);
    expect(h.now).toBe(a);
    h = undo(undo(h));
    expect(h.now).toBe(blank);
    expect(redo(redo(h)).now).toBe(b);
  });

  it("goes on over a save: a step back draws what was there before it", () => {
    // Drawn: a rack, then one moved, then one deleted; all of it saved.
    let h = step(started, add(blank, { "rack:-1": fresh }));
    h = step(h, change(h.now, map(h.now), { "rack:1": { x: 1200 } }));
    h = step(h, remove(h.now, [map(h.now).get("rack:2")!]));
    const after = [rack(1, "A01", 1200, { version: 2 }), rack(9, "B01", 0, { y_mm: 4000 })];
    const given = new Map([["rack:-1", "rack:9"]]);
    h = { ...through(h, (d) => carry(d, ["rack:1", "rack:2"], keptOf(racks, [column]), keptOf(after, [column]), given, () => "rack:-2")), now: blank };
    expect(h.past.length).toBe(3);
    const names = (d: Draft) => drawn(after, [column], d).filter((i) => i.rack).map((i) => `${i.rack!.name} ${i.pos.x}`);
    h = undo(h);
    expect(names(h.now)).toEqual(["A01 1200", "B01 0", "A02 600"]);
    h = undo(h);
    expect(names(h.now)).toEqual(["A01 0", "B01 0", "A02 600"]);
    h = undo(h);
    expect(names(h.now)).toEqual(["A01 0", "A02 600"]);
    // Saved so, it is made from what is there now.
    expect(h.now.edits["rack:1"]!.version).toBe(2);
    expect(Object.keys(h.now.gone)).toEqual(["rack:9"]);
    expect(names(redo(redo(redo(h))).now)).toEqual(["A01 1200", "B01 0"]);
  });

  it("brings an object back with the device it stands for", () => {
    const unit = { ...column, id: 3, kind: "sensor", label: "S1", device_id: 69, probe: "Rack 4" } as unknown as S["RoomObject"];
    const key = "room_object:3";
    let h = step(started, remove(blank, [drawn([], [unit], blank)[0]!]));
    h = { ...through(h, (d) => carry(d, [key], keptOf([], [unit]), keptOf([], []), new Map(), () => "room_object:-1")), now: blank };
    const sent = request(undo(h).now).body;
    expect(sent.add_objects).toMatchObject([{ kind: "sensor", label: "S1", device_id: 69, probe: "Rack 4" }]);
    // Where that device is gone by now, the object can still come back.
    const two = { ...sent, add_objects: [...sent.add_objects, { ...sent.add_objects[0]!, device_id: 70 }] };
    expect(untied(two, "add_objects[0].device_id")!.add_objects.map((o) => o.device_id)).toEqual([undefined, 70]);
    expect(untied(two, "add_objects[1].device_id")!.add_objects.map((o) => o.device_id)).toEqual([69, undefined]);
    for (const other of [undefined, "device_id", "add_objects[0].kind", "add_objects[7].device_id"]) expect(untied(two, other)).toBeUndefined();
    // A copy of it is another object.
    const copy = asAdded(drawn([], [unit], blank)[0]!);
    expect(copy.entity === "room_object" && copy.object).not.toHaveProperty("device_id");
  });

  it("leaves no step that changes nothing", () => {
    let h = step(started, change(blank, map(blank), { "rack:1": { x: 1200 } }));
    h = step(h, change(h.now, map(h.now), { "rack:2": { x: 3000 } }));
    h = through(h, (d) => drop(d, ["rack:1"]));
    expect(h.past).toEqual([blank]);
    expect(Object.keys(h.now.edits)).toEqual(["rack:2"]);
  });
});

describe("what a change is", () => {
  const of = (to: object, key = "rack:1") => changeOf(change(blank, map(blank), { [key]: to }).edits[key]!);
  it("is said by what was done", () => {
    expect(of({ x: 1200 })).toEqual(["moved"]);
    expect(of({ rotation: 90, name: "A09" })).toEqual(["named", "turned"]);
    expect(of({ status: "planned" })).toEqual(["other"]);
  });
  it("does not call a thing made larger by its left edge moved", () => {
    expect(of({ x: 2400, w: 1200 }, "room_object:1")).toEqual(["sized"]);
  });
});
