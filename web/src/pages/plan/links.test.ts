import { expect, test } from "vitest";
import type { S } from "../../api/client";
import { linkPath, linksOf, notesApart } from "./links";

const end = (rack: number, room = 1) => ({ device_id: rack * 10, port: "eno1", ...(rack ? { rack_id: rack, rack_name: `A0${rack}`, room_id: room, room_name: `Hall ${room}` } : {}) });
const cable = (a: object, b: object, kind = "fiber", status = "connected") => ({ a, b, kind, status }) as unknown as S["Cable"];

test("a rack is linked to the racks at the other end of its cables", () => {
  const { racks, inside, loose } = linksOf(1, [
    cable(end(1), end(2)),
    cable(end(3), end(1), "copper"),
    cable(end(1), end(3)),
    cable(end(3), end(1)),
    cable(end(1), end(1), "dac"),
    cable(end(1), end(0)),
    cable(end(4, 2), end(1), "power", "planned"),
    // Between two others, as a list asked for a moment ago may still hold.
    cable(end(2), end(3)),
  ]);
  expect(racks.map((l) => [l.name, l.count])).toEqual([["A03", 3], ["A02", 1], ["A04", 1]]);
  expect(racks[0]!.kinds).toEqual([["fiber", 2], ["copper", 1]]);
  expect(racks[2]).toMatchObject({ roomName: "Hall 2", planned: true });
  expect([inside, loose]).toEqual([1, 1]);
});

test("the lines go between the sides that face each other, and out into the aisle in one row", () => {
  const rack = (x: number, y: number, rotation: number) => ({ box: { x, y, w: 60, d: 120 }, rotation });
  // Two rows facing each other across an aisle of 120: from front to front, straight.
  const across = linkPath(rack(0, 0, 0), rack(0, 240, 180));
  expect([across.from, across.to]).toEqual([{ x: 30, y: 120 }, { x: 30, y: 240 }]);
  expect(across.note.x).toBe(30);
  // Back to back: between the rears.
  const behind = linkPath(rack(0, 0, 180), rack(0, 240, 0));
  expect([behind.from.y, behind.to.y]).toEqual([120, 240]);
  // Side by side: both at their fronts, and the line in front of them.
  const beside = linkPath(rack(0, 0, 0), rack(60, 0, 0));
  expect([beside.from, beside.to]).toEqual([{ x: 30, y: 120 }, { x: 90, y: 120 }]);
  expect(beside.note.y).toBeGreaterThan(120);
  // Off the racks: before the front of each.
  const off = linkPath(rack(0, 0, 0), rack(60, 0, 0), 5);
  expect([off.from, off.to]).toEqual([{ x: 30, y: 125 }, { x: 90, y: 125 }]);
});

test("of two numbers in one place the first is written", () => {
  const at = (x: number, y: number) => ({ note: { x, y } });
  const [a, b, c] = [at(0, 0), at(12, 3), at(24, 3)];
  expect(notesApart([a, b, c], 22, 20)).toEqual([a, c]);
  expect(notesApart([a, at(0, 20)], 22, 20)).toHaveLength(2);
});
