import { describe, expect, it } from "vitest";
import { affects } from "./queries";

// Every source file of the pages, as text: the keys the pages really ask with are read from it.
const sources = import.meta.glob("../**/*.{ts,tsx}", { query: "?raw", import: "default", eager: true }) as Record<string, string>;

// asked is the first part of every query key a page defines, by itself or with the questions of ask.ts.
// An invalidation names a key too, but only a query that asks with it is refreshed by it.
function asked(): Set<string> {
  const keys = new Set<string>();
  for (const [file, text] of Object.entries(sources)) {
    if (file.endsWith(".test.ts")) continue;
    for (const m of text.matchAll(/(?:use(?:Infinite)?Query|(?:infiniteQ|q)ueryOptions)\(\{\s*queryKey:\s*\[\s*"([a-z-]+)"/g)) keys.add(m[1]!);
  }
  return keys;
}

describe("live updates", () => {
  const keys = asked();
  it("reads the keys of the pages", () => {
    // Far fewer would mean the pages are written another way now and nothing is checked.
    expect(keys.size).toBeGreaterThan(25);
  });
  it("makes stale only keys that a page asks with", () => {
    // A key in the table that no query has was the cause of pages that never refreshed: the
    // device page asked for its credentials under another key than the events named.
    const unused = Object.entries(affects).flatMap(([entity, list]) => list.filter((k) => !keys.has(k)).map((k) => `${entity}: ${k}`));
    expect(unused).toEqual([]);
  });
  it("refreshes the tokens when a user changes", () => {
    // A new password revokes the person's tokens; the server tells it as a change of the user.
    expect(affects.user).toContain("tokens");
  });
  it("refreshes a device's credentials when the device, a credential or a rule changes", () => {
    for (const e of ["device", "credential", "credential_rule"]) expect(affects[e], e).toContain("device-credentials");
  });
});
