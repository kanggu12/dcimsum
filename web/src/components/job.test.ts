import { describe, expect, it } from "vitest";
import { jobLook } from "./Job";

describe("jobLook", () => {
  const job = (failed: number, held: number, done = 4) => ({ state: "done" as const, failed, held, done });
  it("is green only when nothing failed", () => {
    expect(jobLook(job(0, 0))).toEqual({ dot: "dot-ok", word: "done" });
  });
  it("is red when every device failed for a reason of its own", () => {
    expect(jobLook(job(4, 0))).toEqual({ dot: "dot-bad", word: "failed" });
    expect(jobLook(job(4, 2))).toEqual({ dot: "dot-bad", word: "failed" });
  });
  it("is amber when some worked", () => {
    expect(jobLook(job(1, 0))).toEqual({ dot: "dot-warn", word: "partial" });
  });
  it("is amber, not failed, when what did not run waits for an admin", () => {
    expect(jobLook(job(4, 4))).toEqual({ dot: "dot-warn", word: "held" });
    expect(jobLook(job(2, 2))).toEqual({ dot: "dot-warn", word: "held" });
  });
  it("keeps the state of a job that has not ended", () => {
    expect(jobLook({ state: "running", failed: 1, held: 0, done: 2 })).toEqual({ dot: "dot-info", word: "running" });
  });
});
