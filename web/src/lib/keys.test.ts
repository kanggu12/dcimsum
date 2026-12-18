import { expect, test } from "vitest";
import { keyOf } from "./keys";

const key = (key: string, code: string, shiftKey = false) => keyOf({ key, code, shiftKey });

test("keys typed in English are as they are named", () => {
  expect(key("v", "KeyV")).toBe("v");
  expect(key("V", "KeyV", true)).toBe("v");
  expect(key("?", "Slash", true)).toBe("?");
  expect(key("ArrowLeft", "ArrowLeft")).toBe("arrowleft");
  // Another layout puts the letter elsewhere: the letter counts, not the place.
  expect(key("z", "KeyY")).toBe("z");
});

test("with an input method on, the key's place says which it is", () => {
  expect(key("ㅍ", "KeyV")).toBe("v");
  expect(key("Process", "KeyE")).toBe("e");
  expect(key("Process", "Slash")).toBe("/");
  expect(key("Process", "Slash", true)).toBe("?");
  expect(key("Process", "Digit0")).toBe("0");
});
