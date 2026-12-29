import { expect, test } from "vitest";
import { guideOf, keys, type There } from "./guide";

const none: There = { racks: 0, accounts: 0, devices: 0, collected: 0, unplaced: 0, cables: 0, sources: 0, channels: 0 };
const all: There = { racks: 12, accounts: 2, devices: 40, collected: 38, unplaced: 0, cables: 80, sources: 2, channels: 1 };

test("the steps follow what is there, whatever came first", () => {
  expect(guideOf(none, [], false)).toMatchObject({ now: "racks", done: 0 });
  expect(guideOf({ ...none, racks: 12, accounts: 2, devices: 40, collected: 40, unplaced: 40 }, [], true)).toMatchObject({ now: "place", done: 4 });
  // Devices that are all in racks need no places, and with none there is nothing in them yet.
  expect(guideOf({ ...none, racks: 1 }, [], true)!.steps.find((s) => s.key === "place")!.how).toBe("ahead");
});

test("one that is passed over is not asked for again, and done all the same it is done", () => {
  const g = guideOf({ ...all, sources: 0, channels: 0 }, ["power"], true)!;
  expect(g.now).toBe("alerts");
  expect(g.steps.find((s) => s.key === "power")!.how).toBe("passed");
  expect(guideOf({ ...all, channels: 0 }, ["power"], true)!.steps.find((s) => s.key === "power")!.how).toBe("done");
  expect(guideOf({ ...all, channels: 0 }, ["alerts"], true)).toBeNull();
});

test("it is over once all is done, and does not come back to an installation that was set up before", () => {
  expect(guideOf(all, [], true)).toBeNull();
  const before = { ...all, unplaced: 3, cables: 0, sources: 0 };
  expect(guideOf(before, [], false)).toBeNull();
  expect(guideOf(before, [], true)!.now).toBe("place");
  expect(guideOf(none, [], false)!.steps.map((s) => s.key)).toEqual([...keys]);
});
