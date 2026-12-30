import { describe, expect, it } from "vitest";
import { colourOf, namedOf, newestOf, offAt, offRow, openOf, openText, piecesOf, SLAT, type FirmwareOff, type FirmwareVersion } from "./firmware";

const v = (version: string, devices: number, more: Partial<FirmwareVersion> = {}): FirmwareVersion => ({ version, devices, parts: devices, differs: false, wanted: false, ...more });
// The width that a strip ends at: the last slat has nothing after it.
const end = (p: { at: number; slats: number }) => (p.at + p.slats) * SLAT - 2;

describe("the strip of versions", () => {
  it("begins and ends where every other one does", () => {
    for (const width of [180, 301, 402, 640])
      for (const list of [[v("1", 7)], [v("1", 1), v("2", 999)], [v("1", 3), v("2", 3), v("3", 3)], [v("1", 0, { wanted: true }), v("2", 12000)]]) {
        const p = piecesOf(list, width);
        expect(p[0]!.at).toBe(0);
        expect(end(p.at(-1)!)).toBeLessThanOrEqual(width);
        expect(end(p.at(-1)!)).toBeGreaterThan(width - SLAT);
      }
  });
  it("is as long as many devices have a version", () => {
    const [a, b, c] = piecesOf([v("1", 10), v("2", 20), v("3", 70)], 510).map((p) => p.slats);
    expect([a, b, c]).toEqual([10, 20, 70]);
  });
  it("keeps a piece to press for one device of thousands, and for a wanted version that none has", () => {
    const p = piecesOf([v("1", 1), v("2", 20000), v("3", 0, { wanted: true })], 400);
    expect(p.map((x) => x.slats)).toEqual([3, 72, 3]);
    // One slat's place is free between two.
    expect(p[1]!.at).toBe(4);
  });
  it("takes more versions than there is room for", () => {
    const many = Array.from({ length: 60 }, (_, i) => v(String(i), i + 1));
    expect(end(piecesOf(many, 300).at(-1)!)).toBeLessThanOrEqual(300);
    expect(piecesOf(many, 0)).toEqual([]);
    expect(piecesOf([], 300)).toEqual([]);
  });
});

describe("the colours of versions", () => {
  it("say what differs where there is a baseline, and the age where there is none", () => {
    const versions = [v("1", 4, { differs: true }), v("2", 9, { wanted: true }), v("3", 1)];
    expect(versions.map((x) => colourOf({ versions, want: {} as never }, x))).toEqual(["var(--warn-dot)", "var(--steel)", "var(--steel)"]);
    expect(new Set(versions.map((x) => colourOf({ versions }, x))).size).toBe(3);
  });
});

describe("the names under a strip", () => {
  it("are all of a few, and of many the wanted one and the most common, in their order", () => {
    const few = [v("1", 1), v("2", 2)];
    expect(namedOf(few, 3)).toEqual(few);
    const many = [v("1", 9), v("2", 1), v("3", 0, { wanted: true }), v("4", 2), v("5", 30)];
    expect(namedOf(many, 4).map((x) => x.version)).toEqual(["1", "3", "5"]);
  });
});

describe("what is open in the address", () => {
  it("comes back as it went", () => {
    for (const o of [
      { part: "bmc", maker: "Dell Inc.", model: "PowerEdge R760", show: "version", version: "7.10.30.00" },
      { part: "disk", maker: "", model: "", show: "differ", version: "" },
      { part: "disk", maker: "", model: "MZ7L3 960", show: "", version: "" },
    ] as const)
      expect(openOf(openText(o))).toEqual(o);
    expect(openOf("bmc")).toBeNull();
    expect(newestOf({ versions: [v("1", 1), v("2", 1)] })).toBe("2");
  });
});

describe("the versions of a device that are off", () => {
  const off = (part: FirmwareOff["part"], version: string, slots: string[] = []) => ({ part, version, slots }) as unknown as FirmwareOff;
  it("are found at the facts that say them", () => {
    const list = [off("bios", "2.2.0"), off("disk", "GDC5602Q", ["sda", "sdb"])];
    expect(offAt(list, "bios.version")).toBe(list[0]);
    expect(offAt(list, "bmc.bios.version")).toBe(list[0]);
    expect(offAt(list, "bmc.firmware")).toBeUndefined();
    const rows = [{ name: "sda", revision: "GDC5602Q" }, { name: "sdc", revision: "GDC7202Q" }];
    expect(offRow(list, "storage.disks", "revision", rows[0]!, rows)).toBe(list[1]);
    expect(offRow(list, "storage.disks", "revision", rows[1]!, rows)).toBeUndefined();
    expect(offRow(list, "storage.disks", "model", rows[0]!, rows)).toBeUndefined();
  });
  it("are at both ports of one card", () => {
    const list = [off("nic", "28.39.1002", ["mlx5_0"])];
    const rows = [
      { ca: "mlx5_0", ca_type: "MT4129", firmware: "28.39.1002" },
      { ca: "mlx5_1", ca_type: "MT4129", firmware: "28.39.1002" },
      { ca: "mlx5_2", ca_type: "MT4125", firmware: "22.39.1002" },
    ];
    expect(rows.map((r) => !!offRow(list, "ib.ports", "firmware", r, rows))).toEqual([true, true, false]);
  });
});
