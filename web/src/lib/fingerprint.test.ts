import { expect, test } from "vitest";
import { shadesOf } from "./fingerprint";

test("a fingerprint is 32 shades", () => {
  expect(shadesOf(`SHA256:${"A".repeat(43)}`)).toEqual(Array(32).fill(0));
  const some = shadesOf("SHA256:oE+1fNwVvUhpMGhuphcX5NqzYT2wYbQ9rXkLm0sTe3c");
  expect(some).toHaveLength(32);
  expect(some.every((s) => s >= 0 && s <= 3)).toBe(true);
  // One written with the sign at its end is the same.
  expect(shadesOf("SHA256:oE+1fNwVvUhpMGhuphcX5NqzYT2wYbQ9rXkLm0sTe3c=")).toEqual(some);
});

test("what is no fingerprint has none", () => {
  for (const x of ["", "SHA256:", "SHA256:short", "MD5:aa:bb", `SHA256:${"!".repeat(43)}`]) expect(shadesOf(x)).toEqual([]);
});
