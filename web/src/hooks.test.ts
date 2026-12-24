import { describe, expect, it } from "vitest";

// A hook that is called only when something before it on the line holds changes how many a component has, and the page
// goes with it. It shows with some people and some answers alone: a device's page broke for operators of one room.
const sources = import.meta.glob(["./**/*.ts", "./**/*.tsx", "!./**/*.test.ts", "!./**/*.test.tsx"], { query: "?raw", import: "default", eager: true }) as Record<string, string>;
const hook = /\buse[A-Z]\w*\(/;

// late is whether a hook of a line is called only when something before it holds.
const late = (line: string) => {
  const before = line.split(hook)[0]!;
  return before !== line && !before.includes("=>") && /(&&|\|\||\?\?|\?)(?!.*[=;{])/.test(before.replace(/\?\./g, "."));
};

describe("hooks", () => {
  it("are told apart from those called late", () => {
    expect(late('  const operator = asks && everywhere(useMe().data, "operator");')).toBe(true);
    expect(late("  const me = given ?? useMe().data;")).toBe(true);
    expect(late("  const me = useMe().data;")).toBe(false);
    expect(late("  const n = useTeams().data?.items ?? [];")).toBe(false);
  });

  it("are called whatever holds", () => {
    const found = Object.entries(sources).flatMap(([file, text]) =>
      text
        .split("\n")
        .map((line, i) => ({ line: line.replace(/\/\/.*$/, ""), at: `${file}:${i + 1}` }))
        .filter(({ line }) => late(line))
        .map(({ at, line }) => `${at} ${line.trim()}`),
    );
    expect(found).toEqual([]);
  });
});
