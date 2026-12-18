import { expect, test } from "vitest";
import { partsOf, rowsOf } from "./auditdiff";

test("an entry of one thing has no parts, and its fields stand side by side", () => {
  expect(partsOf({ name: "A01" }, { name: "A02" })).toBeNull();
  expect(rowsOf({ name: "A01", bmc: { port: 623 } }, { name: "A02", bmc: { port: 623 } })).toEqual([
    { k: "name", b: "A01", a: "A02", changed: true },
    { k: "bmc.port", b: 623, a: 623, changed: false },
  ]);
  // Made or deleted, every field is news.
  expect(rowsOf(null, { name: "A01" })).toEqual([{ k: "name", b: undefined, a: "A01", changed: true }]);
});

test("a saved plan is told thing by thing: moved, drawn and deleted", () => {
  const parts = partsOf([{ name: "A01", x_mm: 0 }, null, { kind: "wall", label: "", x_mm: 5 }], [{ name: "B01", x_mm: 600 }, { kind: "zone", label: "Cold aisle" }, null])!;
  expect(parts.map((p) => [p.name, p.kind])).toEqual([
    ["B01", "changed"],
    ["Cold aisle", "new"],
    ["wall", "gone"],
  ]);
  expect(parts[0]!.rows.filter((r) => r.changed).map((r) => r.k)).toEqual(["name", "x_mm"]);
});
