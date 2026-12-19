import { describe, expect, it } from "vitest";
import type { S } from "../api/client";
import { draw, spread, tiers, touching } from "./cablemap";

type Device = S["MapDevice"];
type Cable = S["MapCable"];
let last = 0;
const device = (id: number, name: string, kind: Device["kind"] = "server", rack = 0, u = 1): Device => ({ id, name, kind, status: "active", room_name: rack ? "Hall A" : "", rack_name: rack ? `A${rack}` : "", rack_id: rack || null, position_u: rack ? u : null });
const cable = (a: number, b: number | null, more: Partial<Cable> = {}): Cable => ({ id: ++last, kind: "copper", status: "connected", a: { device_id: a, port: `p${last}` }, ...(b ? { b: { device_id: b, port: `q${last}` } } : {}), ...more });

// Two spines over two leaves, each over the servers of its rack.
const hall = (perRack: number) => {
  const devices = [device(1, "spine1", "switch"), device(2, "spine2", "switch"), device(11, "leaf1", "switch"), device(12, "leaf2", "switch")];
  const cables = [cable(1, 11), cable(1, 12), cable(2, 11), cable(2, 12)];
  for (const r of [1, 2]) {
    for (let i = 0; i < perRack; i++) {
      devices.push(device(r * 100 + i, `cn${r}${i}`, "server", r, i + 1));
      cables.push(cable(10 + r, r * 100 + i));
    }
  }
  return { devices, cables };
};

describe("tiers", () => {
  it("counts from the devices up", () => {
    const { devices, cables } = hall(2);
    expect([...tiers(devices, cables)].sort((a, b) => a[0] - b[0])).toEqual([[1, 2], [2, 2], [11, 1], [12, 1]]);
  });
  it("takes the switches with the fewest cables for the edge where there is nothing else", () => {
    const devices = [1, 2, 3, 4, 5].map((n) => device(n, `sw${n}`, "switch"));
    const t = tiers(devices, [cable(1, 3), cable(1, 4), cable(1, 5), cable(2, 3), cable(2, 4), cable(2, 5)]);
    expect([t.get(1), t.get(2), t.get(3), t.get(5)]).toEqual([2, 2, 1, 1]);
  });
  it("gives a switch with no cable a place too", () => {
    expect(tiers([device(1, "sw", "switch")], []).get(1)).toBe(1);
  });
});

describe("spread", () => {
  it("leaves apart what does not touch", () => expect(spread([16, 100], 32, 10)).toEqual([0, 84]));
  it("sets a pair that wants one place round it", () => expect(spread([100, 100], 32, 10)).toEqual([63, 105]));
  it("keeps the order and the gap however many want one place", () => {
    const at = spread([50, 50, 50, 400, 401], 32, 10);
    for (let i = 1; i < at.length; i++) expect(at[i]! - at[i - 1]!).toBeGreaterThanOrEqual(42 - 1e-9);
  });
});

describe("draw", () => {
  it("stands spines, leaves and racks in three columns, a leaf level with its rack", () => {
    const { devices, cables } = hall(3);
    const d = draw(devices, cables, 1200);
    const x = (key: string) => d.boxes.find((b) => b.key === key)!.x;
    expect(x("device 1")).toBe(0);
    expect(x("device 11")).toBeGreaterThan(x("device 1") + 200);
    expect(x("device 100")).toBeGreaterThan(x("device 11") + 200);
    const box = (key: string) => d.boxes.find((b) => b.key === key)!;
    const mid = (key: string) => box(key).y + box(key).h / 2;
    expect(Math.abs(mid("device 11") - mid("device 101"))).toBeLessThan(2);
    // In a rack from the top down.
    expect(box("device 102").y).toBeLessThan(box("device 100").y);
  });
  it("closes the racks of a big room, with one line for all the cables of one", () => {
    const { devices, cables } = hall(30);
    const d = draw(devices, cables, 1200);
    expect(d.boxes.filter((b) => b.rack && !b.rack.open)).toHaveLength(2);
    expect(d.lines).toHaveLength(4 + 2);
    expect(d.lines.find((l) => l.b === "rack 1")?.cables).toHaveLength(30);
    const opened = draw(devices, cables, 1200, new Set(["rack 1"]));
    expect(opened.lines).toHaveLength(4 + 30 + 1);
  });
  it("has no box over another, at any width, and all of them inside", () => {
    for (const width of [318, 700, 1352]) {
      for (const toggled of [new Set<string>(), new Set(["rack 1"])]) {
        const { devices, cables } = hall(30);
        const d = draw([...devices, device(900, "loose-01"), device(13, "leaf3", "switch")], [...cables, cable(13, 900)], width, toggled);
        for (const [i, a] of d.boxes.entries()) {
          expect(a.x >= -0.5 && a.x + a.w <= width + 0.5 && a.y >= 0 && a.y + a.h <= d.height, `${a.key} at ${width}`).toBe(true);
          for (const b of d.boxes.slice(i + 1)) expect(a.x < b.x + b.w - 0.5 && b.x < a.x + a.w - 0.5 && a.y < b.y + b.h && b.y < a.y + a.h, `${a.key} over ${b.key} at ${width}`).toBe(false);
        }
      }
    }
  });
  it("counts what is not a line: inside a closed rack, and with one end", () => {
    const { devices, cables } = hall(30);
    const d = draw(devices, [...cables, cable(100, 101), cable(102, null)], 1200);
    expect(d.boxes.find((b) => b.key === "rack 1")).toMatchObject({ cables: 30, inside: 1, loose: 1 });
  });
  it("marks a line that LLDP sees otherwise, and one that is only planned", () => {
    const devices = [device(1, "sw", "switch"), device(2, "a"), device(3, "b")];
    const d = draw(devices, [cable(1, 2, { differs: "other 1" }), cable(1, 3, { status: "planned" })], 800);
    expect(d.lines.map((l) => [l.b, l.differs, l.planned])).toEqual([["device 2", true, false], ["device 3", false, true]]);
  });
  it("draws each kind of cable between two boxes as a band of its own, as wide as they are many", () => {
    const devices = [device(1, "sw", "switch"), device(2, "a")];
    const many = Array.from({ length: 4 }, () => cable(1, 2, { kind: "dac" }));
    const d = draw(devices, [...many, cable(1, 2, { kind: "power" }), cable(1, 2, { kind: "dac", differs: "other 1" })], 800);
    const of = (kind: string, differs: boolean) => d.lines.find((l) => l.kind === kind && l.differs === differs)!;
    expect(d.lines).toHaveLength(3);
    expect(of("dac", false).cables).toHaveLength(4);
    expect(of("dac", false).width).toBeCloseTo(4 * of("power", false).width, 1);
    // Side by side: together no higher than the box they leave.
    expect(d.lines.reduce((n, l) => n + l.width, 0)).toBeLessThanOrEqual(d.boxes[0]!.h);
  });
  it("draws two servers cabled to each other with no switch", () => {
    const d = draw([device(1, "a", "server", 1), device(2, "b", "server", 2)], [cable(1, 2)], 800);
    expect(d.lines).toHaveLength(1);
    expect(d.lines[0]!.path).not.toContain("NaN");
  });
  it("keeps a line between two switches of the first column on the page", () => {
    const { devices, cables } = hall(2);
    const d = draw(devices, [...cables, cable(1, 2)], 800);
    const xs = [...d.lines.find((l) => l.a === "device 1" && l.b === "device 2")!.path.matchAll(/(-?[\d.]+) -?[\d.]+/g)].map((m) => Number(m[1]));
    expect(Math.min(...xs)).toBeGreaterThanOrEqual(0);
    // And of two alone.
    const pair = draw([device(1, "a", "switch"), device(2, "b", "switch")], [cable(1, 2)], 800);
    expect(pair.boxes[0]!.x).toBeGreaterThan(200);
  });
  it("lays out a hall of 8000 servers with every rack open without a wait", () => {
    const devices: Device[] = [];
    const cables: Cable[] = [];
    for (let r = 1; r <= 200; r++) {
      devices.push(device(r, `leaf${r}`, "switch", r, 42));
      for (let i = 1; i <= 40; i++) {
        devices.push(device(r * 1000 + i, `cn${r}-${i}`, "server", r, i));
        cables.push(cable(r, r * 1000 + i));
      }
    }
    const start = performance.now();
    const d = draw(devices, cables, 1352, new Set(Array.from({ length: 200 }, (_, i) => `rack ${i + 1}`)));
    const took = performance.now() - start;
    expect(d.lines).toHaveLength(8000);
    // Far over what it takes (under 100 ms), and far under what going through every line for every
    // box did.
    expect(took).toBeLessThan(1000);
  });
  it("is nothing for nothing", () => expect(draw([], [], 800)).toMatchObject({ boxes: [], lines: [], height: 0 }));
});

describe("touching", () => {
  it("lists the cables of a device, a rack or a line", () => {
    const { devices, cables } = hall(30);
    const d = draw(devices, cables, 1200);
    expect(touching(d, cables, "device 11")).toHaveLength(32);
    expect(touching(d, cables, "rack 2")).toHaveLength(30);
    expect(touching(d, cables, d.lines.find((l) => l.a === "device 1" && l.b === "device 11")!.key)).toHaveLength(1);
    expect(touching(d, cables, "nothing")).toEqual([]);
  });
});
