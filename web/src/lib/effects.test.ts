// What an effect gives back is what React calls to undo it. The methods that scroll gave nothing back and are typed so; from
// Chrome 150 on they give a promise, and React called that: each sheet that was closed took its page with it.
import { expect, test } from "vitest";

const files = import.meta.glob("../**/*.{ts,tsx}", { query: "?raw", import: "default", eager: true }) as Record<string, string>;

test("no effect gives back what a method that scrolls gives", () => {
  expect(Object.keys(files).length).toBeGreaterThan(100);
  const scrolls = String.raw`[\w.?!()\[\]]*\b(?:scroll|scrollTo|scrollBy|scrollIntoView)\(`;
  const found: string[] = [];
  for (const [name, text] of Object.entries(files)) {
    if (name.endsWith(".test.ts")) continue;
    for (const m of text.matchAll(new RegExp(String.raw`Effect\(\(\) => ${scrolls}|\breturn ${scrolls}`, "g"))) found.push(`${name}: ${m[0]}`);
  }
  expect(found).toEqual([]);
});
