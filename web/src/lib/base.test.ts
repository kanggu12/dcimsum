import { expect, test } from "vitest";
import { inside, isUnder } from "./base";

test("a path as the routes know it", () => {
  expect(inside("/dcim/racks/3", "/dcim")).toBe("/racks/3");
  expect(inside("/dcim", "/dcim")).toBe("/");
  expect(inside("/dcim/", "/dcim")).toBe("/");
  expect(inside("/racks/3", "")).toBe("/racks/3");
  // Another program beside it, whose name begins the same.
  expect(inside("/dcimsum/racks", "/dcim")).toBe("/dcimsum/racks");
  expect(isUnder("/dcimsum", "/dcim")).toBe(false);
  expect(isUnder("/a/b/racks", "/a/b")).toBe(true);
});
