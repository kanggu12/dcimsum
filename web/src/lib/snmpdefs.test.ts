import { describe, expect, it } from "vitest";
import { entryForm, entryOf, fileOf, placeOf, readFile, readText, type SnmpFact } from "./snmpdefs";

const state: SnmpFact = { fact: "outlet.state", states: ["on", "off"], column: true };
const watts: SnmpFact = { fact: "pdu.power_watts", unit: "W", column: false };

describe("a definition's form", () => {
  it("keeps the values of a state by their words", () => {
    const f = entryForm({ fact: "outlet.state", oid: ".1.3.6.1", states: { "1": "on", "2": "off", "3": "off" } });
    expect(f.states).toEqual({ on: "1", off: "2, 3" });
    expect(entryOf(f, state)).toEqual({ fact: "outlet.state", oid: "1.3.6.1", states: { "1": "on", "2": "off", "3": "off" } });
  });
  it("sends what makes sense for the value alone", () => {
    const f = { ...entryForm({ fact: "pdu.power_watts", oid: "1.3.6.1.1", many: "sum" }), scale: "0,1", unit: "kilowatts", name: "left over", states: { on: "1" } };
    expect(entryOf(f, watts)).toEqual({ fact: "pdu.power_watts", oid: "1.3.6.1.1", many: "sum", scale: 0.1, unit: "kilowatts" });
    // Turned into another value, it leaves behind what that one has not.
    expect(entryOf({ ...f, fact: "outlet.name" }, { fact: "outlet.name", column: true })).toEqual({ fact: "outlet.name", oid: "1.3.6.1.1" });
    expect(entryOf({ ...f, scale: "1", unit: "", many: "" }, watts)).toEqual({ fact: "pdu.power_watts", oid: "1.3.6.1.1" });
  });
  it("names the column of a row and a value of its own by itself", () => {
    expect(placeOf("1.3.6.1.4.1.9.1.0")).toBe("1.3.6.1.4.1.9.1.0");
    expect(placeOf("1.3.6.1.4.1.9.2.1.4.12")).toBe("1.3.6.1.4.1.9.2.1.4");
  });
});

describe("a definition's file", () => {
  const d = { name: "Example PDU", description: "", object_id: "1.3.6.1.4.1.32473.9", device_ids: [4], entries: [{ fact: "pdu.power_watts" as const, oid: "1.3.6.1.1.0" }] };
  it("comes back as it was, without the devices", () => {
    const text = JSON.stringify(fileOf(d));
    expect(text).not.toContain("device");
    expect(readFile(text)).toEqual({ name: d.name, description: "", object_id: d.object_id, entries: d.entries });
  });
  it("writes what is measured as a number, and a version or a serial number as it came", () => {
    const firmware: SnmpFact = { fact: "snmp.firmware", column: false };
    expect([readText("en", watts, "28250 W"), readText("en", watts, "-3.5 W")]).toEqual(["28,250 W", "-3.5 W"]);
    expect(["6.10.4", "202011150042", "0451"].map((v) => readText("en", firmware, v))).toEqual(["6.10.4", "202011150042", "0451"]);
  });
  it("is told from another file", () => {
    for (const text of ["", "{}", "[]", '{"name":"x"}', '{"name":"x","entries":[1]}', '{"format":"dcimsum","version":1}']) expect(readFile(text)).toBeNull();
  });
});
