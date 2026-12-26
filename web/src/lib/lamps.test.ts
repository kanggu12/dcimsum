import { expect, test } from "vitest";
import { lampsOf } from "./front";
import { flowing, litAt, workOf } from "./lamps";

const device = (kind: string, observed: object, status = "active") => ({ kind, status, observed: { last_ssh: "ok", last_bmc: "ok", last_snmp: "", power_state: "on", cpu_busy: null, gpu_busy: null, ...observed } }) as unknown as Parameters<typeof workOf>[0];

test("what is off, not in service or silent is dark", () => {
  expect(workOf(device("server", { power_state: "off" }))).toBeNull();
  expect(workOf(device("server", {}, "planned"))).toBeNull();
  expect(workOf(device("server", { last_ssh: "failed", last_bmc: "failed" }))).toBeNull();
  // Its BMC says that it is on, and nothing says what it does: it hardly blinks.
  expect(workOf(device("server", { last_ssh: "failed", cpu_busy: 90 }))).toEqual({ load: 0 });
});

test("a busy machine has more to do, by its processors or its network", () => {
  expect(workOf(device("server", { cpu_busy: 80 }))!.load).toBeCloseTo(0.8);
  expect(workOf(device("server", { cpu_busy: 5 }), { device_id: 1, traffic: 1e9 })!.load).toBeCloseTo(0.8);
  expect([flowing(null), flowing(1e3), flowing(1e12)]).toEqual([0, 0, 1]);
});

test("a switch is lit by its links, and dark where they are not known", () => {
  expect(workOf(device("switch", {}), { device_id: 1, traffic: 1e8, links: "0110" })).toEqual({ load: 0.8, links: "0110" });
  expect(workOf(device("switch", {}))).toBeNull();
});

test("the busier the more often, and never all at once", () => {
  const share = (load: number) => {
    let n = 0;
    for (let beat = 0; beat < 4000; beat++) for (let lamp = 0; lamp < 8; lamp++) if (litAt(7, lamp, { load }, beat)) n++;
    return n / 32000;
  };
  const [idle, half, full] = [share(0), share(0.5), share(1)];
  expect(idle).toBeLessThan(0.03);
  expect(half).toBeGreaterThan(3 * idle);
  expect(full).toBeGreaterThan(1.5 * half);
  expect(full).toBeLessThan(0.45);
  // Twenty machines alike: at no beat more than half of their lights.
  for (let beat = 0; beat < 400; beat++) {
    let on = 0;
    for (let d = 1; d <= 20; d++) for (let lamp = 0; lamp < 8; lamp++) if (litAt(d, lamp, { load: 0.9 }, beat)) on++;
    expect(on / 160).toBeLessThan(0.5);
  }
});

test("the lights are on the disks and in the ports, and nothing else has any", () => {
  for (const [kind, u] of [["server", 1], ["server", 2], ["server", 4], ["storage", 4], ["switch", 1]] as const)
    for (const w of [60, 120, 220]) {
      const [h, lamps] = [u * 22 - 1, lampsOf(kind, u, w, u * 22 - 1)];
      expect(lamps.length).toBeGreaterThan(2);
      for (const l of lamps) expect(l.x >= 0 && l.y >= 0 && l.x + l.w <= w + 0.6 && l.y + l.h <= h).toBe(true);
    }
  expect(new Set(lampsOf("switch", 1, 220, 21).map((l) => l.port)).size).toBe(lampsOf("switch", 1, 220, 21).length);
  for (const kind of ["pdu", "ups", "patch_panel", "sensor", "cooling", "other"]) expect(lampsOf(kind, 1, 200, 21)).toEqual([]);
});
