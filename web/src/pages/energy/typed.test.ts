import { expect, test } from "vitest";
import { digitsOf, lineOf, numberOf, pasted, same, tidy, wrong, type Line } from "./typed";

const none: Line = { kwh: "", cost: "", note: "" };

test("numbers are read as a bill writes them", () => {
  expect(["41,200", " 41200 ", "41 200.5", "₩1,234", "$7,685.40", "41200 kWh", "0.5"].map(numberOf)).toEqual([41200, 41200, 41200.5, 1234, 7685.4, 41200, 0.5]);
  expect(numberOf("  ")).toBeNull();
  for (const x of ["-3", "n/a", "1.2.3", "$", "1e5"]) expect(numberOf(x), x).toBeNaN();
  // The point of another country is not taken for thousands.
  for (const x of ["41200,5", "41.200,50", "0,5", "1,2345", "4120,500"]) expect(numberOf(x), x).toBeNaN();
  expect(["1,234,567.5", "12,34,567"].map(numberOf)).toEqual([1234567.5, 1234567]);
});

test("a cost needs the energy that it is of", () => {
  expect(wrong({ ...none, cost: "100" })).toEqual({ kwh: true, cost: false });
  expect(wrong({ ...none, kwh: "5", cost: "x" })).toEqual({ kwh: false, cost: true });
  expect(wrong(none)).toEqual({ kwh: false, cost: false });
});

test("a copied column fills the months from the one it is pasted into", () => {
  const months = ["2027-01", "2027-02", "2027-03"];
  const at = () => none;
  expect(pasted("41,200", months, at, "2027-01", "kwh")).toBeNull();
  expect(pasted("10\r\n20\r\n", months, at, "2027-02", "kwh")).toEqual({ "2027-02": { ...none, kwh: "10" }, "2027-03": { ...none, kwh: "20" } });
  // More rows than there are months, and more columns than there are fields.
  expect(pasted("1\t2\tA\tB\n3\t4\n5\n6", months, at, "2027-01", "kwh")).toEqual({
    "2027-01": { kwh: "1", cost: "2", note: "A" },
    "2027-02": { kwh: "3", cost: "4", note: "" },
    "2027-03": { kwh: "5", cost: "", note: "" },
  });
  expect(pasted("1\t2\n", months, () => ({ kwh: "9", cost: "", note: "x" }), "2027-01", "cost")).toEqual({ "2027-01": { kwh: "9", cost: "1", note: "2" } });
});

test("a number written another way is no change", () => {
  const b = { month: "2027-01", kwh: 41200, cost: 7000.5, note: "", version: 1 } as never;
  expect(same(lineOf(b), { kwh: "41,200", cost: "7,000.50", note: " " })).toBe(true);
  expect(same(lineOf(b), { kwh: "41,201", cost: "7,000.50", note: "" })).toBe(false);
  expect(same(lineOf(undefined), none)).toBe(true);
});

test("the costs of a year line up, with the digits of their currency", () => {
  expect(["USD", "KRW", "JPY", "", "zz"].map(digitsOf)).toEqual([2, 0, 0, 0, 0]);
  const b = { month: "2027-01", kwh: 41200, cost: 12407, note: "", version: 1 } as never;
  expect(lineOf(b, 2)).toEqual({ kwh: "41,200", cost: "12,407.00", note: "" });
  expect(lineOf(b, 0).cost).toBe("12,407");
  // What was typed is written the same once its field is left; what is no number stays to be corrected.
  expect(tidy({ kwh: "41200 kWh", cost: "$12407.5", note: "x" }, 2)).toEqual({ kwh: "41,200", cost: "12,407.50", note: "x" });
  expect(tidy({ kwh: "4l200", cost: "", note: "" }, 2)).toEqual({ kwh: "4l200", cost: "", note: "" });
});
