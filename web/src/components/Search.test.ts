import { expect, test } from "vitest";
import type { S } from "../api/client";
import { main, more } from "./Header";
import { icons } from "./pageIcons";
import { foundOf, hitPath, hitsOf, whyOf } from "./Search";

test("every page of the menus has a sign in the search", () => {
  // A page without one breaks the search as it opens, which no build notices.
  expect([...main, ...more, { to: "/photos" }].filter((i) => !icons[i.to]).map((i) => i.to)).toEqual([]);
});

test("a rack named as the text starts comes before the devices, another after them", () => {
  const racks = [{ id: 1, name: "B07" }, { id: 2, name: "A01" }] as S["Rack"][];
  const devices = [{ id: 9, name: "a01-node1" }] as S["Device"][];
  expect(foundOf("a01", racks, devices).map((f) => (f.rack ?? f.device!).name)).toEqual(["A01", "a01-node1", "B07"]);
});

test("a device says what it was found by when its row does not show it", () => {
  const d = { name: "cn001", host_ip: "198.51.100.1", bmc_address: "192.0.2.111", recorded_serial: "EX000101", tags: ["spare"], nodes: [{ cluster: "hpc", node: "gpu-07" }], observed: {} } as unknown as S["Device"];
  expect(whyOf("192.0.2", d)).toEqual({ key: "device.bmc_address", value: "192.0.2.111" });
  expect(whyOf("ex0001", d)).toEqual({ key: "device.serial", value: "EX000101" });
  // A tag has no name of its own.
  expect(whyOf("cn spare", d)).toEqual({ value: "spare" });
  // A name that a cluster has for it.
  expect(whyOf("gpu-07", d)).toEqual({ key: "clusters.col.node", value: "gpu-07" });
  expect(whyOf("cn001", d)).toBeUndefined();
  expect(whyOf("198.51.100.1", d)).toBeUndefined();
});

test("a circuit named just as typed comes before the devices whose names hold it", () => {
  // Read off a breaker and typed in: the circuit itself, not cn-a1-02.
  const hits = [{ name: "A1-02" }, { name: "A1-021" }];
  expect(hitsOf("a1-02", hits)).toEqual({ exact: [{ name: "A1-02" }], rest: [{ name: "A1-021" }] });
});

test("what is found leads to where it is shown", () => {
  expect(hitPath({ entity: "power_circuit", id: 7 })).toBe("/power?at=circuit:7");
  expect(hitPath({ entity: "power_panel", id: 3 })).toBe("/power?at=panel:3");
  expect(hitPath({ entity: "cable", id: 5 })).toBe("/cables?cable=5");
  expect(hitPath({ entity: "work_order", id: 2 })).toBe("/work/2");
  expect(hitPath({ entity: "spare", id: 9 })).toBe("/spares?part=9");
});
