import { expect, test } from "vitest";
import { braces, open, put } from "./braces";

test("a text is cut into words and fields", () => {
  expect(braces("S/N {serial}, {rack} ")).toEqual([{ text: "S/N " }, { text: "{serial}", field: "serial" }, { text: ", " }, { text: "{rack}", field: "rack" }, { text: " " }]);
  expect(braces("{field.owner}")).toEqual([{ text: "{field.owner}", field: "field.owner" }]);
  expect(braces("a { b")).toEqual([{ text: "a { b" }]);
  expect(braces("")).toEqual([]);
});

test("a field is offered after an open brace, and takes its place", () => {
  expect(open("S/N {ser", 8)).toBe("ser");
  expect(open("S/N {serial} x", 14)).toBeNull();
  expect(put("S/N {ser", 8, "serial")).toEqual({ text: "S/N {serial}", at: 12 });
  expect(put("{", 1, "name")).toEqual({ text: "{name}", at: 6 });
  // In the middle of one that is whole: that one is changed.
  expect(put("{rack} on", 3, "room")).toEqual({ text: "{room} on", at: 6 });
  expect(put("a  b", 2, "rack")).toEqual({ text: "a {rack} b", at: 8 });
});
