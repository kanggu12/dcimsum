// The marks in the text stand on what was replaced, also after a letter that a text in the browser counts as two.
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test } from "vitest";
import { marked } from "./AnswerSheet";

const marks = (line: string, ...at: [number, number][]) =>
  [...renderToStaticMarkup(<>{marked(line, at.map(([from, to]) => ({ line: 1, from, to, kind: "name" as const })))}</>).matchAll(/<mark[^>]*>(.*?)<\/mark>/g)].map((m) => m[1]);

test("marks what was replaced", () => {
  expect(marks("from host-1 to host-2", [5, 11], [15, 21])).toEqual(["host-1", "host-2"]);
});

test("counts letters as the server does", () => {
  expect(marks("서울 host-1", [3, 9])).toEqual(["host-1"]);
  expect(marks("\u{1F5A5}\u{1F5A5} host-1 host-2", [3, 9], [10, 16])).toEqual(["host-1", "host-2"]);
});

test("keeps all of the line", () => {
  const text = renderToStaticMarkup(<>{marked("\u{1F5A5} a host-1 z", [{ line: 1, from: 4, to: 10, kind: "name" }])}</>).replace(/<[^>]+>/g, "");
  expect(text).toBe("\u{1F5A5} a host-1 z");
  expect(marked("nothing here")).toBe("nothing here");
});
