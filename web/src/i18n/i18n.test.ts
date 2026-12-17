import { describe, expect, it } from "vitest";
import { areas } from "./areas";
import { translate } from "./index";

describe("words", () => {
  it("has every word in both languages", () => {
    for (const a of areas) {
      // English has extra _one forms for counts of one; Korean does not need them.
      const en = Object.keys(a.en).filter((k) => !k.endsWith("_one")).sort();
      const ko = Object.keys(a.ko).sort();
      expect(ko).toEqual(en);
    }
  });
  it("uses no key in two areas", () => {
    const seen = new Set<string>();
    for (const a of areas) {
      for (const k of Object.keys(a.en)) {
        expect(seen.has(k), k).toBe(false);
        seen.add(k);
      }
    }
  });
  it("fills in numbers and picks the form for one", () => {
    expect(translate("en", "devices.count", { n: 1 })).toBe("1 device");
    expect(translate("en", "devices.count", { n: 1200 })).toBe("1,200 devices");
    expect(translate("ko", "devices.count", { n: 3 })).toBe("장비 3대");
  });
});
