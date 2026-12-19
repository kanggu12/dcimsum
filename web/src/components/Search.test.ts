import { expect, test } from "vitest";
import type { S } from "../api/client";
import { foundOf } from "./Search";

test("a rack named as the text starts comes before the devices, another after them", () => {
  const racks = [{ id: 1, name: "B07" }, { id: 2, name: "A01" }] as S["Rack"][];
  const devices = [{ id: 9, name: "a01-node1" }] as S["Device"][];
  expect(foundOf("a01", racks, devices).map((f) => (f.rack ?? f.device!).name)).toEqual(["A01", "a01-node1", "B07"]);
});
