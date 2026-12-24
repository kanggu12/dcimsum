import { expect, test } from "vitest";
import type { S } from "../api/client";
import { everywhere, mayAt, mayCable, narrow, noneFor, placesFor, racksFor, roomed, teamsFor } from "./where";

const me = (where: Partial<S["Where"]>, role: S["Me"]["role"] = "operator") => ({ role, where: { everywhere: "", sites: [], rooms: [], teams: [], ...where } }) as unknown as S["Me"];

test("a role everywhere holds for whatever there is", () => {
  const all = me({ everywhere: "operator" });
  expect(narrow(all)).toBe(false);
  expect(everywhere(all, "operator")).toBe(true);
  expect(everywhere(all, "admin")).toBe(false);
  expect(mayAt(all, "operator", {})).toBe(true);
  expect(everywhere(null, "viewer")).toBe(false);
});

test("a role in a room or for a team holds there alone", () => {
  const some = me({ rooms: [{ id: 1, role: "operator" }, { id: 2, role: "viewer" }], sites: [{ id: 9, role: "operator" }], teams: [{ id: 5, role: "operator" }] });
  expect(narrow(some)).toBe(true);
  expect(everywhere(some, "viewer")).toBe(false);
  expect(mayAt(some, "operator", { room_id: 1 })).toBe(true);
  expect(mayAt(some, "operator", { room_id: 2 })).toBe(false);
  expect(mayAt(some, "viewer", { room_id: 2 })).toBe(true);
  // A device of their team in a room that they are not given.
  expect(mayAt(some, "operator", { room_id: 7, team: { id: 5 } })).toBe(true);
  expect(mayAt(some, "operator", { room_id: 7, team: { id: 6 } })).toBe(false);
  // One in no rack, of nobody.
  expect(mayAt(some, "operator", { room_id: null, team: null })).toBe(false);
  expect(mayAt(some, "operator", { site_id: 9 })).toBe(true);
  expect(mayAt(some, "admin", { room_id: 1 })).toBe(false);
  expect(placesFor(some, "operator", [{ id: 1 }, { id: 2 }, { id: 3 }])).toEqual([{ id: 1 }]);
});

test("a viewer of everything who is an operator in one room", () => {
  const both = me({ everywhere: "viewer", rooms: [{ id: 1, role: "operator" }] });
  expect(narrow(both)).toBe(false);
  expect(mayAt(both, "viewer", { room_id: 3 })).toBe(true);
  expect(mayAt(both, "operator", { room_id: 3 })).toBe(false);
  expect(mayAt(both, "operator", { room_id: 1 })).toBe(true);
});

test("a cable is changed by who has the role at both of its ends", () => {
  const some = me({ rooms: [{ id: 1, role: "operator" }] });
  const end = (room?: number) => ({ device_id: 1, port: "eth0", room_id: room });
  expect(mayCable(some, { a: end(1), b: end(1) })).toBe(true);
  expect(mayCable(some, { a: end(1), b: end(2) })).toBe(false);
  expect(mayCable(some, { a: end(1), elsewhere: true })).toBe(false);
  expect(mayCable(some, { a: end(1) })).toBe(true);
  expect(mayCable(me({ teams: [{ id: 5, role: "operator" }] }), { a: end(1), b: end(2) })).toBe(true);
  expect(mayCable(me({ everywhere: "viewer" }), { a: end(1), b: end(2) })).toBe(false);
});

test("a rack and a team to put something into are those that take it", () => {
  const racks = [{ id: 1, room_id: 1 }, { id: 2, room_id: 7, team: { id: 5 } }, { id: 3, room_id: 7, name_only: true, team: null }, { id: 4, room_id: 1, name_only: true }];
  const team = me({ teams: [{ id: 5, role: "operator" }, { id: 6, role: "viewer" }] });
  const room = me({ rooms: [{ id: 1, role: "operator" }] });
  expect(racksFor(team, racks).map((x) => x.id)).toEqual([2]);
  expect(racksFor(room, racks).map((x) => x.id)).toEqual([1]);
  expect(racksFor(me({ everywhere: "operator" }), racks.slice(0, 2)).map((x) => x.id)).toEqual([1, 2]);
  expect(racksFor(undefined, racks)).toEqual([]);
  const teams = [{ id: 5 }, { id: 6 }, { id: 7 }];
  expect(teamsFor(team, teams)).toEqual([{ id: 5 }]);
  expect(teamsFor(room, teams)).toEqual(teams);
  expect([roomed(team, "operator"), roomed(room, "operator"), roomed(me({ rooms: [{ id: 1, role: "viewer" }] }), "operator")]).toEqual([false, true, false]);
});

test("an empty page says that there is none where they see", () => {
  expect(noneFor(me({ teams: [{ id: 5, role: "operator" }] }), "racks.none")).toBe("where.none.racks");
  expect(noneFor(me({ everywhere: "viewer" }), "racks.none")).toBe("racks.none");
});
