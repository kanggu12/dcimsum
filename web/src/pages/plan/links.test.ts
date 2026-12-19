import { expect, test } from "vitest";
import type { S } from "../../api/client";
import { linkPath, linksOf } from "./links";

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

test("the line between two racks is the same from either end", () => {
  const [a, b] = [{ x: 0, y: 0 }, { x: 100, y: 0 }];
  expect(linkPath(a, b).mid).toEqual(linkPath(b, a).mid);
  expect(linkPath(a, b).mid.y).toBeCloseTo(-9);
});
