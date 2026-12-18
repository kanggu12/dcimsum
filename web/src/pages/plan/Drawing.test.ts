import { expect, test } from "vitest";
import type { Item } from "../../lib/draft";
import { rowsOf } from "./Drawing";

const rack = (name: string, x: number, y: number) => ({ key: name, pos: { x, y, rotation: 0 }, size: { w: 600, d: 1200 }, rack: { name } }) as unknown as Item;
const rows = (items: Item[]) => rowsOf(items, (i) => i.pos);

test("a row is where its racks stand in line, without one carried off", () => {
  const a = [0, 1, 2, 3].map((i) => rack(`A0${i + 1}`, 600 + i * 600, 1200));
  expect(rows(a)).toEqual([{ name: "A", across: true, box: { x: 600, y: 1200, w: 2400, d: 1200 } }]);
  // A04 far down the room: the row is the three that stayed.
  const moved = [...a.slice(0, 3), rack("A04", 5000, 9000)];
  expect(rows(moved)).toEqual([{ name: "A", across: true, box: { x: 600, y: 1200, w: 1800, d: 1200 } }]);
  // Racks side by side down the room are a row that runs down.
  expect(rows([0, 1, 2].map((i) => rack(`B${i}`, 600, i * 1200)))[0]).toMatchObject({ name: "B", across: false, box: { x: 600, y: 0, w: 600, d: 3600 } });
});
