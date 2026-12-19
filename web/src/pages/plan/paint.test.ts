import { expect, test } from "vitest";
import type { S } from "../../api/client";
import { legend, look, rackState, rackStats } from "./paint";

const rack = (id: number, status: string) => ({ id, status, height_u: 42, used_u: 0 }) as S["Rack"];
const device = (rack_id: number, status: string) => ({ rack_id, status, drift_count: 0, height_u: 1, observed: {} }) as unknown as S["Device"];

test("a rack shows the worst of itself and its devices", () => {
  expect(rackState("failed", "active")).toBe("failed");
  expect(rackState("active", "failed")).toBe("failed");
  expect(rackState("offline", "failed")).toBe("failed");
  expect(rackState("failed", null)).toBe("failed");
  // A plan says how the rack came to be, and the devices that are in it what it is now.
  expect(rackState("planned", "active")).toBe("active");
  expect(rackState("staged", "active")).toBe("active");
  expect(look("health", rack(1, "failed"), rackStats([device(1, "active")]).get(1), []).key).toBe("failed");
});

test("an empty rack is counted in the legend as it is drawn", () => {
  const racks = [rack(1, "active"), rack(2, "failed"), rack(3, "planned"), rack(4, "active")];
  const stats = rackStats([device(4, "active"), device(4, "failed")]);
  expect(racks.map((r) => look("health", r, stats.get(r.id), []).key)).toEqual(["empty", "failed", "planned", "failed"]);
  expect(look("health", racks[0]!, undefined, []).ring).toBeUndefined();
  expect(look("health", racks[1]!, undefined, []).ring).toBe(true);
  const rows = legend("health", racks, stats, [], (k) => k);
  expect(rows.map((r) => [r.key, r.count])).toEqual([
    ["failed", 2],
    ["planned", 1],
    ["empty", 1],
  ]);
});
