import { describe, expect, it } from "vitest";
import { diff } from "./HistoryTab";
import { split } from "./RawTab";

describe("split", () => {
  it("cuts the probe's output at its headers and drops the end", () => {
    const raw = ["@@dcimsum probe 0 k3@@", "version=1", "@@dcimsum hostname 0 k3@@", "node-a", "@@dcimsum dmidecode noroot k3@@", "@@dcimsum end 0 k3@@", ""].join("\n");
    expect(split(raw)).toEqual([
      { name: "probe", code: "0", text: "version=1" },
      { name: "hostname", code: "0", text: "node-a" },
      { name: "dmidecode", code: "noroot", text: "" },
    ]);
  });
  it("keeps a line that only looks like a header as output", () => {
    const raw = ["@@dcimsum probe 0 k3@@", "@@dcimsum fake 0 other@@", "@@dcimsum end 0 k3@@"].join("\n");
    expect(split(raw)).toEqual([{ name: "probe", code: "0", text: "@@dcimsum fake 0 other@@" }]);
  });
  it("is one part when there are no headers", () => {
    expect(split('{"PowerState": "On"}\n')).toEqual([{ name: "", code: "", text: '{"PowerState": "On"}' }]);
  });
});

describe("diff", () => {
  it("lists the fields an edit changed, ids by their names", () => {
    expect(diff({ name: "a", rack_id: 1, rack_name: "A01", tags: ["x"], updated_at: "1" }, { name: "a", rack_id: 2, rack_name: "A02", tags: ["x", "y"], updated_at: "2" })).toEqual([
      { field: "rack_id", was: "A01", now: "A02" },
      { field: "tags", was: ["x"], now: ["x", "y"] },
    ]);
  });
  it("lists the custom fields that changed, each alone", () => {
    expect(diff({ name: "a", fields: { team: "Research", rent: 5 } }, { name: "a", fields: { rent: 5, until: "2027-03-31" } })).toEqual([
      { field: "fields.team", was: "Research", now: undefined },
      { field: "fields.until", was: undefined, now: "2027-03-31" },
    ]);
  });
});
