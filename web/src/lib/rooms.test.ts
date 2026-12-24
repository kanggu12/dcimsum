import { expect, it } from "vitest";
import { roomNames } from "./rooms";

it("names a room with its site only where there are several", () => {
  const one = [{ id: 1, name: "Hall 1", site_id: 1, site_name: "North" }, { id: 2, name: "Hall 2", site_id: 1, site_name: "North" }];
  expect(roomNames(one).of(1, "?")).toBe("Hall 1");
  const two = [...one, { id: 3, name: "Hall 1", site_id: 2, site_name: "South" }];
  expect([roomNames(two).of(1, "?"), roomNames(two).of(3, "?")]).toEqual(["North / Hall 1", "South / Hall 1"]);
  // One that is not in the list yet has the name it came with.
  expect(roomNames(two).of(9, "New hall")).toBe("New hall");
});
