import { describe, expect, it } from "vitest";
import { translate } from "../i18n";
import { cellText, duration, factLabel, humanize, isData, kwText, pairUp, sameText, tableChange, tableColumns, toneOf, type CatalogFact, valueText, withUnit } from "./facts";

const en = (k: string) => translate("en", k);
const ko = (k: string) => translate("ko", k);

describe("fact words", () => {
  it("names a fact the word files do not know from its key", () => {
    expect(humanize("cpu.max_mhz")).toBe("CPU max MHz");
    expect(humanize("bmc.system.uuid")).toBe("BMC system UUID");
    expect(humanize("time.ntp_enabled")).toBe("Time NTP enabled");
    expect(factLabel(en, "some.new_fact")).toBe("Some new fact");
  });
  it("uses the word files when they name it", () => {
    expect(factLabel(en, "memory.total_bytes")).toBe("Memory");
    expect(factLabel(ko, "memory.total_bytes")).toBe("메모리");
  });
});

describe("fact values", () => {
  it("writes units the way people read them", () => {
    expect(withUnit("en", 3500, "mhz")).toBe("3.5 GHz");
    expect(withUnit("en", 25000, "mbps")).toBe("25 Gb/s");
    expect(withUnit("en", 100, "mbps")).toBe("100 Mb/s");
    expect(withUnit("en", 512 * 1024 ** 3, "bytes")).toBe("512 GiB");
    expect(withUnit("en", 23.456, "celsius")).toBe("23.5 °C");
    expect(withUnit("en", 1234.5, "watts")).toBe("1,234.5 W");
    expect(withUnit("en", 12.25, "percent")).toBe("12.3%");
    expect([0, 640, 1000, 12_340].map((w) => kwText("en", w))).toEqual(["0", "0.64", "1", "12.3"]);
  });
  it("writes durations as the two largest units", () => {
    expect(duration("en", 1_045_000)).toBe("12 d 2 h");
    expect(duration("en", 200)).toBe("3 min 20 s");
    expect(duration("en", 3600)).toBe("1 h");
    expect(duration("ko", 90061)).toBe("1일 1시간");
    expect(duration("en", 0.00042)).toBe("0.42 ms");
    expect(duration("en", 0)).toBe("0 s");
    expect(duration("ko", 0)).toBe("0초");
  });
  it("writes booleans and lists in words", () => {
    expect(valueText(true, "bool", "", "en", en)).toBe("Yes");
    // The clock of a BMC that nobody set, and one that is a little off.
    expect(valueText(-1797433921, "number", "seconds", "en", en, "bmc.clock_offset_seconds")).toBe("Never set");
    expect(valueText(-75, "number", "seconds", "ko", ko, "bmc.clock_offset_seconds")).toBe("-1분 15초");
    expect(valueText(false, "bool", "", "ko", ko)).toBe("아니요");
    expect(valueText(["apparmor", "yama"], "list", "", "en", en)).toBe("apparmor, yama");
    expect(valueText(null, "string", "", "en", en)).toBe("");
    // The same word of two facts of a UPS is not the same in words.
    expect(valueText("normal", "string", "", "ko", ko, "ups.output_source")).toBe("상용 전원");
    expect(valueText("normal", "string", "", "ko", ko, "ups.battery_status")).toBe("정상");
    expect(valueText("battery", "string", "", "en", en, "ups.output_source")).toBe("Battery");
    expect(valueText("standby", "string", "", "ko", ko, "cooling.mode")).toBe("예비 대기");
  });
  it("sets identifiers in the data face and names in the text face", () => {
    expect(isData("SN100037")).toBe(true);
    expect(isData("192.0.2.10")).toBe(true);
    expect(isData("aa:bb:cc:dd:ee:01")).toBe(true);
    expect(isData("PowerEdge R760")).toBe(false);
    expect(isData("Linux")).toBe(false);
    expect(isData(5600)).toBe(false);
    expect(isData("2026-10-02T02:00:00Z")).toBe(false);
  });
  it("colours only state words in state columns", () => {
    expect(toneOf("status", "critical")).toBe("bad");
    expect(toneOf("health", "OK")).toBe("ok");
    expect(toneOf("bmc.health", "warning")).toBe("warn");
    expect(toneOf("name", "critical")).toBe("");
    expect(toneOf("status", "something else")).toBe("");
  });
});

describe("table facts", () => {
  const sensors: CatalogFact = {
    key: "bmc.sensors",
    type: "table",
    source: "bmc",
    group: "bmc",
    identity: "name",
    columns: [
      { key: "name", type: "string" },
      { key: "value", type: "number" },
      { key: "unit", type: "string" },
      { key: "upper_critical", type: "number" },
    ],
  };
  it("shows a row's unit with its numbers and not as a column", () => {
    const { columns, rowUnit } = tableColumns(sensors);
    expect(columns.map((c) => c.key)).toEqual(["name", "value", "upper_critical"]);
    const row = { name: "Inlet", value: 22, unit: "Celsius", upper_critical: 45 };
    expect(cellText(row, columns[1]!, rowUnit, "en", en)).toBe("22 °C");
    expect(cellText(row, columns[2]!, rowUnit, "en", en)).toBe("45 °C");
    expect(cellText({ name: "Fan1", value: 7200, unit: "RPM" }, columns[1]!, rowUnit, "en", en)).toBe("7,200 RPM");
  });
  it("writes a number that names a thing as it is", () => {
    // The code of a cooling unit's alarm, as APC's units give it.
    expect(cellText({ alarm: "Air filter clogged", code: 1201 }, { key: "code", type: "integer" } as never, false, "en", en)).toBe("1201");
  });
  it("compares two versions row by row on the identity column", () => {
    const before = [
      { name: "Inlet", value: 22 },
      { name: "CPU1", value: 50 },
    ];
    const after = [
      { name: "Inlet", value: 23 },
      { name: "CPU2", value: 51 },
    ];
    expect(tableChange(sensors, before, after)).toEqual({ added: ["CPU2"], removed: ["CPU1"], changed: ["Inlet"] });
  });
  it("does not count a new reading of a volatile column as a change", () => {
    const moving = { ...sensors, columns: sensors.columns?.map((c) => (c.key === "value" ? { ...c, volatile: true } : c)) };
    const before = [{ name: "Inlet", value: 22, status: "ok" }];
    expect(tableChange(moving, before, [{ name: "Inlet", value: 23, status: "ok" }]).changed).toEqual([]);
    expect(tableChange(moving, before, [{ name: "Inlet", value: 23, status: "warning" }]).changed).toEqual(["Inlet"]);
  });
});

describe("one fact from two sides", () => {
  const pairs = (has: string[], named: string[] = []) => Object.fromEntries(pairUp((k) => has.includes(k), (k) => named.includes(k)));
  it("joins what the system and its BMC both say", () => {
    expect(pairs(["system.serial", "bmc.system.serial", "cpu.model"])).toEqual({ "system.serial": "bmc.system.serial" });
  });
  it("puts the BMC's beside the system's fact that could not be read", () => {
    expect(pairs(["bmc.system.serial"], ["system.serial"])).toEqual({ "system.serial": "bmc.system.serial" });
  });
  it("leaves a fact only the BMC has as a line of its own", () => {
    expect(pairs(["bmc.system.serial", "bmc.firmware"])).toEqual({});
  });
  it("reads the same words in another case as the same", () => {
    expect(sameText("Dell Inc.", " DELL INC. ")).toBe(true);
    expect(sameText("7XK2M13", "7XK2M14")).toBe(false);
  });
});
