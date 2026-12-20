import { describe, expect, it } from "vitest";
import { joinFilter, nodeState, nodeWhy, splitFilter, type NodeState } from "./cluster";

const node = (state: NodeState, stale = false) => ({ state, stale });

describe("what clusters say of a device", () => {
  it("comes to the worst of it", () => {
    expect(nodeState([])).toBeUndefined();
    expect(nodeState(undefined)).toBeUndefined();
    expect(nodeState([node("ready")])).toBe("ready");
    expect(nodeState([node("ready"), node("drained"), node("firing")])).toBe("firing");
    expect(nodeState([node("firing"), node("down")])).toBe("down");
  });
  it("is not known once the cluster does not answer", () => {
    expect(nodeState([node("down", true)])).toBe("unknown");
    expect(nodeState([node("down", true), node("drained")])).toBe("drained");
  });
  it("says why, in the cluster's words where it gives no reason", () => {
    expect(nodeWhy({ state: "down", says: "DOWN+NOT_RESPONDING", reason: "Not responding" })).toEqual({ text: "Not responding", data: false });
    expect(nodeWhy({ state: "drained", says: "Ready,SchedulingDisabled", reason: "" })).toEqual({ text: "Ready,SchedulingDisabled", data: true });
    expect(nodeWhy({ state: "ready", says: "IDLE", reason: "" })).toBeUndefined();
  });
});

describe("the filter of the list of devices", () => {
  it("is a state, a cluster or both", () => {
    for (const v of ["", "down", "none", "#3", "#3:drained"]) {
      const { cluster, node } = splitFilter(v);
      expect(joinFilter(cluster ?? "", node ?? "")).toBe(v);
    }
    expect(splitFilter("#12:down")).toEqual({ cluster: "12", node: "down" });
    expect(splitFilter("#12")).toEqual({ cluster: "12", node: null });
  });
});
