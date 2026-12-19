import { expect, test } from "vitest";
import { withSeen, type Seen } from "./recent";

const d = (id: number, name = `n${id}`): Seen => ({ kind: "device", id, name });

test("what was seen last comes first, once, under its newest name", () => {
  const list = withSeen(withSeen(withSeen([], d(1)), d(2)), d(1, "renamed"));
  expect(list.map((s) => s.name)).toEqual(["renamed", "n2"]);
  // A rack with the number of a device is another thing.
  expect(withSeen(list, { kind: "rack", id: 1, name: "A01" })).toHaveLength(3);
});

test("only so many are kept", () => {
  let list: Seen[] = [];
  for (let i = 1; i <= 20; i++) list = withSeen(list, d(i));
  expect(list).toHaveLength(8);
  expect(list[0]!.id).toBe(20);
});
