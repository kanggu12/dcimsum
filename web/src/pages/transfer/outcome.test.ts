import { describe, expect, it } from "vitest";
import { comesTo } from "./outcome";

const count = (created: number, updated = 0, unchanged = 0) => ({ created, updated, unchanged, skipped: 0 });

describe("what an import comes to", () => {
  it("says that nothing goes in, and not that there are no errors, with all of a sheet left out", () => {
    expect(comesTo({ counts: {}, applied: false, problems: [] }, 1002)).toEqual({ key: "transfer.outcome.nothing", n: 0, tone: "warn" });
    expect(comesTo({ counts: {}, applied: true, problems: [] }, 1002).key).toBe("transfer.outcome.nothing");
  });
  it("says how many go in, with what is left out", () => {
    const counts = { room: count(1), rack: count(50), device: count(998, 1) };
    expect(comesTo({ counts, applied: false, problems: [] }, 3)).toEqual({ key: "transfer.outcome.ready_but", n: 1050, tone: "ok" });
    expect(comesTo({ counts, applied: true, problems: [] }, 3).key).toBe("transfer.outcome.done_but");
    expect(comesTo({ counts, applied: false, problems: [] }, 0).key).toBe("transfer.outcome.ready");
  });
  it("has nothing to add where all of it is there already", () => {
    expect(comesTo({ counts: { device: count(0, 0, 12) }, applied: false, problems: [] }, 0)).toEqual({ key: "transfer.outcome.nothing", n: 0, tone: "ok" });
  });
  it("counts what is to be put right first", () => {
    expect(comesTo({ counts: { device: count(4) }, applied: false, problems: [1, 2] }, 0)).toEqual({ key: "transfer.outcome.problems", n: 2, tone: "bad" });
  });
});
