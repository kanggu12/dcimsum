import { expect, test } from "vitest";
import { unlikeIn } from "./differ";

const parts = (value: string, other: string) => {
  const p = unlikeIn(value, other);
  expect(p.head + p.unlike + p.tail).toBe(value);
  return [p.head, p.unlike, p.tail];
};

test("a value is unlike another in whole words and numbers", () => {
  expect(parts("198.51.100.144", "198.51.100.44")).toEqual(["198.51.100.", "144", ""]);
  expect(parts("PowerEdge R760xa", "PowerEdge R760")).toEqual(["PowerEdge ", "R760xa", ""]);
  expect(parts("sw-a1-tor Ethernet5", "sw-a1-tor Ethernet2")).toEqual(["sw-a1-tor ", "Ethernet5", ""]);
  expect(parts("gpu-07-old", "gpu-08-old")).toEqual(["gpu-", "07", "-old"]);
});

test("one that has nothing in common is unlike as a whole", () => {
  expect(parts("7Q2K9X3", "SN100481")).toEqual(["", "7Q2K9X3", ""]);
  // A sign in common is nothing in common.
  expect(parts("a-b", "c-d")).toEqual(["", "a-b", ""]);
  expect(parts("cn013", "")).toEqual(["", "cn013", ""]);
  // What is left out of the other is not to be seen in this one.
  expect(parts("cn044", "cn044-new")).toEqual(["", "cn044", ""]);
  expect(parts("", "x")).toEqual(["", "", ""]);
});
