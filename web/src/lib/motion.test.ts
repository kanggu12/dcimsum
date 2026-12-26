import { expect, test } from "vitest";
import { calmBy } from "./motion";

test("what was picked here wins over what the system asks for", () => {
  expect([calmBy("", false), calmBy("", true)]).toEqual([false, true]);
  expect([calmBy("on", true), calmBy("off", false)]).toEqual([false, true]);
});
