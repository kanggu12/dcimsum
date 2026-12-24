import { expect, test } from "vitest";
import type { Item } from "../../lib/draft";
import { alongOf, fansOf, rowsOf } from "./Drawing";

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

test("the fans of a cooling unit leave its name free", () => {
  // The same are in internal/plandraw.
  expect(fansOf(120, 60, 0)).toEqual({ at: [30, 90], r: 21.599999999999998 });
  const { at, r } = fansOf(120, 60, 20);
  expect(at).toEqual([25, 95]);
  expect(at.every((v) => Math.abs(v - 60) >= r + 10)).toBe(true);
  // Too small to be seen, there are none.
  expect(fansOf(20, 10, 0).at).toEqual([]);
});

test("the fans of a cooling unit leave free what it says under its name as well", () => {
  const name = alongOf("CRAH 1", 120, 60);
  const says = (short: string, level = "ok") => ({ text: `${short}, and more than there is room for in the box`, short, level }) as Parameters<typeof alongOf>[3];
  // Shorter than the name it changes nothing; longer, and with a light before it, it is what counts.
  expect(alongOf("CRAH 1", 120, 60, says("19 °C"))).toBe(name);
  expect(alongOf("CRAH 1", 120, 60, says("Supply 19 °C"))).toBeGreaterThan(name + 15);
  expect(alongOf("CRAH 1", 120, 60, says("Supply 19 °C", "warning"))).toBe(alongOf("CRAH 1", 120, 60, says("Supply 19 °C")) + 10);
  // Two lines do not go into a low one: there is the name alone.
  expect(alongOf("CRAH 1", 120, 30, says("Supply 19 °C"))).toBe(name);
});
