import { beforeEach, expect, test } from "vitest";
import type { S } from "../api/client";
import { add, blank, type Added, type Draft, type Look } from "./draft";
import { answerFor, bornOf, dropCopy, keepCopy, lowest, nameCopy, openElsewhere, readKept, sameThings } from "./draftkeep";

// The little of a browser's storage that is used, as the tests run without a browser.
beforeEach(() => {
  const kept = new Map<string, string>();
  globalThis.localStorage = {
    get length() {
      return kept.size;
    },
    key: (i: number) => [...kept.keys()][i] ?? null,
    getItem: (k: string) => kept.get(k) ?? null,
    setItem: (k: string, v: string) => void kept.set(k, v),
    removeItem: (k: string) => void kept.delete(k),
  } as Storage;
});

const room = (id: number, created_at = "2026-01-01T00:00:00Z") => ({ id, created_at }) as S["Room"];
const rack = (id: number, created_at: string) => ({ id, created_at }) as S["Rack"];
const wall: Added = { entity: "room_object", object: { room_id: 1, kind: "wall", label: "", x_mm: 0, y_mm: 0, w_mm: 1000, d_mm: 200, rotation: 0, text_size: "normal" } };
const look: Look = { x: 0, y: 0, rotation: 0, w: 600, d: 1200, name: "A01", locked: false, row: "A", height: 42, status: "active", budget: 0, maxWeight: 0, tags: [], text: "normal" };
const drawn: Draft = { ...add(blank, { "room_object:-3": wall }), edits: { "rack:1": { entity: "rack", id: 1, version: 1, base: look, now: { ...look, x: 600 } } }, gone: { "rack:2": { entity: "rack", id: 2, version: 1 } } };
const born = bornOf([rack(1, "a"), rack(2, "b")], []);
const at = new Date("2026-01-02T03:04:05Z");

test("a drawing is kept for its person and room, the latest first, until it is let go of", () => {
  const [one, two] = [nameCopy(1, 7), nameCopy(1, 7)];
  expect(one).not.toBe(two);
  keepCopy(one, room(7), born, drawn, at);
  keepCopy(two, room(7), born, drawn, new Date("2026-01-02T04:00:00Z"));
  const left = readKept(1, room(7), at);
  expect(left.map((k) => k.name)).toEqual([two, one]);
  expect(left[1]!.draft).toEqual(drawn);
  for (const [user, r] of [[2, 7], [1, 8], [1, 77]] as const) expect(readKept(user, room(r), at)).toEqual([]);
  expect(lowest(drawn)).toBe(-3);
  // One tab's copy saved takes nothing from the other's.
  keepCopy(two, room(7), born, blank, at);
  expect(readKept(1, room(7), at).map((k) => k.name)).toEqual([one]);
  dropCopy(one);
  expect(readKept(1, room(7), at)).toEqual([]);
});

test("a room or a rack of the same number that is another one gets nothing of it", () => {
  const name = nameCopy(1, 7);
  keepCopy(name, room(7), born, drawn, at);
  // Rack 2 was made again since: its number is another rack's now.
  const rest = sameThings(readKept(1, room(7), at)[0]!, bornOf([rack(1, "a"), rack(2, "later")], []));
  expect([Object.keys(rest.edits), Object.keys(rest.added), Object.keys(rest.gone)]).toEqual([["rack:1"], ["room_object:-3"], []]);
  expect(readKept(1, room(7, "2026-05-05T00:00:00Z"), at)).toEqual([]);
  expect(localStorage.getItem(`dcimsum.${name}`)).toBeNull();
});

test("what is old, or no drawing, is let go of", () => {
  keepCopy(nameCopy(1, 7), room(7), born, drawn, at);
  expect(readKept(1, room(7), new Date("2026-03-01T00:00:00Z"))).toEqual([]);
  for (const bad of ["", "{", "null", "[]", '{"at":"x"}', '{"at":"2026-01-02T03:04:05Z","room":"2026-01-01T00:00:00Z","born":{},"draft":{}}']) {
    localStorage.setItem("dcimsum.plan.draft.1.7.x", bad);
    expect(readKept(1, room(7), at)).toEqual([]);
    expect(localStorage.length).toBe(0);
  }
});

test("a copy that is open in another tab is told apart", async () => {
  const stop = answerFor("plan.draft.1.7.open");
  expect([...(await openElsewhere(50))]).toEqual(["plan.draft.1.7.open"]);
  stop();
  expect((await openElsewhere(50)).size).toBe(0);
});
