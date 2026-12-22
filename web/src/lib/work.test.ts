import { describe, expect, it } from "vitest";
import { labelsPath, type Step } from "./work";

const step = (s: Partial<Step>) => s as Step;
const done = "2026-12-22T01:00:00Z";

describe("labelsPath", () => {
  it("chooses the devices put in and the cables connected by the steps that are done", () => {
    const steps = [
      step({ kind: "install", device_id: 5, done_at: done }),
      step({ kind: "install", device_id: 6, done_at: done }),
      step({ kind: "connect", cable_id: 9, done_at: done }),
      step({ kind: "install", device_id: null }),
      step({ kind: "move", device_id: 7, done_at: done }),
    ];
    expect(labelsPath(steps)).toBe("/labels?tab=device&device=5,6&cable=9");
  });

  it("opens on the cables where no device was put in", () => {
    expect(labelsPath([step({ kind: "connect", cable_id: 9, done_at: done })])).toBe("/labels?tab=cable&cable=9");
  });

  it("is empty where nothing new needs a label", () => {
    expect(labelsPath([])).toBe("");
    // One still to do, and one whose step made no cable.
    expect(labelsPath([step({ kind: "connect", cable_id: 9 }), step({ kind: "connect", cable_id: null, done_at: done })])).toBe("");
  });
});
