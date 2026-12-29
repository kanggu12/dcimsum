import { expect, test } from "vitest";
import { around, nearby } from "./nearby";

test("the network around a private address, and none around another", () => {
  expect(around("10.20.30.40")).toBe("10.20.30.0/24");
  expect(around("172.31.1.9")).toBe("172.31.1.0/24");
  for (const h of ["8.8.8.8", "127.0.0.1", "localhost", "dcimsum.example.com", "fd00::1", "[fd00::1]", ""]) expect(around(h)).toBe("");
});

test("each network once, the recorded ones first with their names", () => {
  const recorded = [
    { cidr: "10.1.0.0/24", name: "Servers", size: 256 },
    { cidr: "10.0.0.0/8", name: "All", size: 16777216 },
  ];
  expect(nearby(recorded, ["10.1.0.0/24", "10.2.0.0/24"], "10.2.0.7")).toEqual([
    { cidr: "10.1.0.0/24", name: "Servers" },
    { cidr: "10.2.0.0/24", name: "" },
  ]);
  // One that lies in another that is offered is searched with it.
  expect(nearby([], ["192.168.0.0/20"], "192.168.4.2")).toEqual([{ cidr: "192.168.0.0/20", name: "" }]);
  expect(nearby([], [], "dcimsum.local")).toEqual([]);
});
