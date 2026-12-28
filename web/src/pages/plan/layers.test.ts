import { expect, test } from "vitest";
import type { Item } from "../../lib/draft";
import { layerOf, layerOfTool, layers } from "./layers";
import { objectKinds } from "./tools";

test("everything on the plan is on one of the layers", () => {
  const item = (kind: string) => ({ obj: { kind } }) as unknown as Item;
  expect(layerOf({ rack: {} } as unknown as Item)).toBe("racks");
  expect(objectKinds.map((k) => layerOf(item(k)))).toEqual(["units", "units", "walls", "walls", "walls", "words", "words", "units", "units", "trays", "units", "units", "units", "walls", "words"]);
  // A tool puts down what its layer shows.
  for (const k of objectKinds) expect(layerOfTool(k)).toBe(layerOf(item(k)));
  // But for the lengths, which are the room's own, the cables, which are drawn by what is picked, and the picture.
  expect(new Set([...objectKinds.map((k) => layerOfTool(k)), layerOfTool("rack")]).size).toBe(layers.length - 3);
  expect(layerOfTool("measure")).toBe(null);
});
