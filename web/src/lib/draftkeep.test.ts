import { beforeEach, expect, test } from "vitest";
import { add, blank, type Added } from "./draft";
import { keepDraft, lowest, readKept } from "./draftkeep";

// The little of a browser's storage that is used, as the tests run without a browser.
beforeEach(() => {
  const kept = new Map<string, string>();
  globalThis.localStorage = { getItem: (k: string) => kept.get(k) ?? null, setItem: (k: string, v: string) => void kept.set(k, v), removeItem: (k: string) => void kept.delete(k) } as Storage;
});

const wall: Added = { entity: "room_object", object: { room_id: 1, kind: "wall", label: "", x_mm: 0, y_mm: 0, w_mm: 1000, d_mm: 200, rotation: 0 } };

test("a drawing is kept for its person and room, until nothing of it is left to save", () => {
  const d = add(blank, { "room_object:-3": wall });
  keepDraft(1, 7, d, new Date("2026-01-02T03:04:05Z"));
  expect(readKept(1, 7)).toEqual({ at: "2026-01-02T03:04:05.000Z", draft: d });
  expect(readKept(2, 7)).toBeNull();
  expect(readKept(1, 8)).toBeNull();
  expect(lowest(d)).toBe(-3);
  keepDraft(1, 7, blank, new Date());
  expect(readKept(1, 7)).toBeNull();
});

test("what is kept and is no drawing is not offered", () => {
  for (const bad of ["", "{", "null", "[]", '{"at":"x"}', '{"at":"x","draft":{}}', '{"at":"x","draft":{"edits":{},"added":{},"gone":{}}}']) {
    localStorage.setItem("dcimsum.plan.draft.1.7", bad);
    expect(readKept(1, 7)).toBeNull();
  }
});
