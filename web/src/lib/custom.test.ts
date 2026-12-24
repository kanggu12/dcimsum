import { describe, expect, it } from "vitest";
import { bad, columnsIn, type CustomField, filledIn, filterText, filtersIn, isDay, isLink, keyOf, matches, order, readFilter, sayFilter, sayValue, waysOf } from "./custom";

const field = (key: string, kind: CustomField["kind"], more: Partial<CustomField> = {}): CustomField => ({ id: 1, version: 1, created_at: "", updated_at: "", position: 1, key, name: key, kind, targets: ["device"], ...more });
const t = (k: string, v?: Record<string, string | number>) => (v ? `${k} ${Object.values(v).join("|")}` : k);

describe("a filter by a custom field", () => {
  it("is the same after it was written and read", () => {
    for (const s of ["cost_center=CC-1, west", "cost_center!=x", "note~a=b", "kw>=1.5", "day<=2027-03-31", "grade=", "grade!="]) expect(filterText(readFilter(s)!)).toBe(s);
  });
  it("is none for what the server would refuse", () => {
    for (const s of ["", "cost", "Cost=1", "=x", "kw>=", "kw>5"]) expect(readFilter(s)).toBeNull();
  });
  it("is left out of an address when its field is gone or takes no such value", () => {
    const fields = [field("kw", "number"), field("grade", "choice", { choices: ["Public", "Secret"] }), field("day", "date")];
    const p = new URLSearchParams([["field", "kw>=5"], ["field", "kw>=a lot"], ["field", "grade=secret"], ["field", "grade=None"], ["field", "gone=1"], ["field", "day>=2027-02-30"], ["field", "grade="], ["field", "kw~1"]]);
    expect(filtersIn(p, fields).map(filterText)).toEqual(["kw>=5", "grade=secret", "grade="]);
  });
  it("fits a value as the server says", () => {
    const team = field("team", "text"), kw = field("kw", "number"), day = field("day", "date");
    const fits = (f: CustomField, s: string, v: unknown) => matches(f, readFilter(s)!, v);
    expect([fits(team, "team=OPS", "Ops"), fits(team, "team~p", "Ops"), fits(team, "team!=ops", undefined), fits(team, "team!=ops", "Ops"), fits(team, "team=", undefined), fits(team, "team!=", "x")]).toEqual([true, true, true, false, true, true]);
    expect([fits(kw, "kw>=9", 10), fits(kw, "kw<=9", 10), fits(kw, "kw=10.0", 10), fits(kw, "kw>=1", undefined)]).toEqual([true, false, true, false]);
    expect([fits(day, "day>=2026-01-01", "2026-01-01"), fits(day, "day<=2025-12-31", "2026-01-01")]).toEqual([true, false]);
  });
  it("has a word for every way of each kind", () => {
    for (const kind of ["text", "number", "date", "choice", "boolean", "link"]) expect(waysOf(kind)).toContain("empty");
    expect(sayFilter(t, "en", field("kw", "number", { unit: "kW" }), readFilter("kw>=1200")!)).toBe("custom.said.least kw|1,200 kW");
  });
});

describe("a value of a custom field", () => {
  it("reads in the way of the language", () => {
    expect(sayValue(t, "en", field("kw", "number", { unit: "kW" }), 1234.5)).toBe("1,234.5 kW");
    // A year is no amount; five digits are read in threes with a unit or without.
    expect(sayValue(t, "en", field("year", "number"), 2030)).toBe("2030");
    expect(sayValue(t, "en", field("n", "number"), 12030)).toBe("12,030");
    expect(sayValue(t, "en", field("x", "boolean"), false)).toBe("no");
    expect(sayValue(t, "en", field("x", "text"), undefined)).toBe("");
  });
  it("is told apart from what is none", () => {
    expect([isDay("2024-02-29"), isDay("2023-02-29"), isDay("2027-3-1")]).toEqual([true, false, false]);
    expect([isLink("https://a.example/x"), isLink("javascript:alert(1)"), isLink("https://"), isLink("https://a b")]).toEqual([true, false, false, false]);
    expect(bad(field("x", "link"), "ssh://a")).toBe("custom.error.link");
    expect(bad(field("x", "number"), Number.NaN)).toBe("custom.error.number");
    expect(filledIn({ a: "", b: null, c: false, d: 0 })).toEqual({ c: false, d: 0 });
  });
  it("sorts a choice in the order of its list", () => {
    const f = field("grade", "choice", { choices: ["Public", "Internal", "Confidential"] });
    expect(["Confidential", "Public", "Internal"].sort((a, b) => order(f, a, b))).toEqual(["Public", "Internal", "Confidential"]);
    expect([10, 9].sort((a, b) => order(field("n", "number"), a, b))).toEqual([9, 10]);
  });
});

describe("the key of a field", () => {
  it("is made of its name as the server makes it", () => {
    expect([keyOf("Cost center"), keyOf("  U.S. tax-ID "), keyOf("3rd party"), keyOf("비용 부서"), keyOf("비용 (KRW)")]).toEqual(["cost_center", "u_s_tax_id", "f_3rd_party", "", "krw"]);
  });
  it("is a column of an address only while there is such a field", () => {
    expect(columnsIn(new URLSearchParams("cols=b,gone,a"), [field("a", "text"), field("b", "text")]).map((f) => f.key)).toEqual(["b", "a"]);
  });
});
