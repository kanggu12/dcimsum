// What can be shown or put out of sight on the plan, as sheets of one drawing: a hall of racks
// without the trays over them, or the walls alone. What is out of sight is not picked either, and
// still stands where it does: a rack put on a hidden wall is told as one on a wall.
import type { Item } from "../../lib/draft";
import { recall } from "../../lib/keep";
import type { ToolId } from "./tools";

// Dims are the lengths beside the walls, cables those of the rack picked, as lines to the racks they
// go to; the picture is the one under the plan.
export const layers = ["racks", "walls", "units", "trays", "words", "dims", "cables", "picture"] as const;
export type Layer = (typeof layers)[number];

const of: Record<string, Layer> = { wall: "walls", column: "walls", door: "walls", ramp: "walls", tray: "trays", zone: "words", label: "words", arrow: "words" };

// layerOf is the layer a thing is on; what is neither the building nor words is a unit.
export const layerOf = (i: Item): Layer => (i.rack ? "racks" : (of[i.obj!.kind] ?? "units"));
// layerOfTool is the layer of what a tool puts down; none for picking and measuring.
export const layerOfTool = (t: ToolId): Layer | null => (t === "select" || t === "measure" ? null : t === "rack" ? "racks" : t === "picture" ? t : (of[t] ?? "units"));

// What was put out of sight stays so on the next visit, in this browser.
export const HIDDEN = "plan.hidden";
export const hiddenNow = (): ReadonlySet<Layer> => new Set((recall(HIDDEN) ?? "").split(",").filter((l): l is Layer => (layers as readonly string[]).includes(l)));
