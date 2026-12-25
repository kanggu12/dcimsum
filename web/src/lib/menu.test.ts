import { expect, test } from "vitest";
import { fitting } from "./menu";

const words = [40, 60, 40, 50, 60, 80, 50];
const with_ = { gap: 10, tail: 70, list: 28 };
const at = (room: number, here = -1) => fitting(words, room, { ...with_, here });
// All of them with their gaps, and what stands after them.
const whole = 380 + 60 + 70;

test("a bar with room for all has all, and no list", () => {
  expect(at(whole)).toEqual([0, 1, 2, 3, 4, 5, 6]);
  expect(at(5000)).toEqual([0, 1, 2, 3, 4, 5, 6]);
});

test("they go into the list one at a time, the last first, and come back the same way", () => {
  let last = at(whole).length;
  const seen = new Set([last]);
  for (let room = whole; room >= 0; room--) {
    const n = at(room);
    expect(n).toEqual(words.slice(0, n.length).map((_, i) => i));
    expect(n.length).toBeLessThanOrEqual(last);
    // The first to go makes room for the button of the list too, and may take one with it.
    expect(last - n.length).toBeLessThanOrEqual(last === words.length ? 2 : 1);
    last = n.length;
    seen.add(last);
  }
  expect(last).toBe(0);
  expect(seen.size).toBeGreaterThanOrEqual(words.length);
});

test("the page that is open is always there, in its place", () => {
  for (let here = 0; here < words.length; here++)
    for (let room = 0; room < whole + 20; room += 7) {
      const n = at(room, here);
      expect(n).toContain(here);
      expect([...n].sort((a, b) => a - b)).toEqual(n);
      // The others are the first ones.
      const others = n.filter((i) => i !== here);
      expect(others).toEqual(words.map((_, i) => i).filter((i) => i !== here).slice(0, others.length));
    }
});

test("what is shown fits, unless it is the open page alone", () => {
  for (let here = -1; here < words.length; here++)
    for (let room = 0; room < whole + 20; room += 3) {
      const n = at(room, here);
      const wide = n.reduce((a, i) => a + words[i]! + 10, 0) - (n.length ? 10 : 0) + 70 + (n.length < words.length ? 38 : 0);
      if (n.length > (here >= 0 ? 1 : 0)) expect(wide).toBeLessThanOrEqual(room + 0.5);
    }
});
