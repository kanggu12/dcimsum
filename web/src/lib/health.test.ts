import { describe, expect, it } from "vitest";
import { areas } from "../i18n/areas";
import { codes, faultDetail, faultLine, faultName, tabOf, type Fault } from "./health";

// Words as the pages have them, filled in the same way.
const words = Object.assign({}, ...areas.map((a) => a.en)) as Record<string, string>;
const t = (k: string, v?: Record<string, string | number>) => (words[k] ?? k).replace(/\{(\w+)\}/g, (_, n: string) => String(v?.[n] ?? ""));
const fault = (f: Partial<Fault>): Fault => ({ code: "", subject: "", level: "warning", value: null, unit: "", detail: "", ...f }) as Fault;

describe("faults in words", () => {
  it("has a name and a tab for every kind", () => {
    for (const c of codes) {
      expect(words[`issue.${c}`], c).toBeTruthy();
      expect(tabOf(c), c).not.toBe("overview");
    }
  });
  it("writes a kind it does not know as its code", () => {
    expect(faultName(t, "tape_drive")).toBe("tape drive");
    expect(tabOf("tape_drive")).toBe("overview");
  });
  it("tells which part and how bad", () => {
    expect(faultDetail(t, "en", fault({ code: "gpu_link", subject: "GPU 2", value: 8, detail: "x16" }))).toEqual({ subject: "GPU 2", text: expect.stringContaining("x8") });
    expect(faultLine(t, "en", fault({ code: "filesystem", subject: "/scratch", value: 93, unit: "percent" }))).toBe(`${words["issue.filesystem"]}: /scratch 93%`);
    expect(faultLine(t, "en", fault({ code: "power_off" }))).toBe(words["issue.power_off"]);
  });
});
