import { expect, test } from "vitest";
import { dotsOf, packed, zplOf, type Dots } from "./zpl";

// unpacked reads what packed wrote, as a printer does.
function unpacked(s: string, line: number): string[] {
  const out: string[] = [];
  let now = "";
  let times = 0;
  for (const c of s) {
    if (c === ":") out.push(out.at(-1)!);
    else if (c === ",") (out.push(now.padEnd(line * 2, "0")), (now = ""));
    else if (c >= "g" && c <= "z") times += (c.charCodeAt(0) - 102) * 20;
    else if (c >= "G" && c <= "Y") times += c.charCodeAt(0) - 70;
    else {
      now += c.repeat(times || 1);
      times = 0;
      if (now.length === line * 2) (out.push(now), (now = ""));
    }
  }
  return out;
}

const hex = (d: Dots) => {
  const line = Math.ceil(d.width / 8);
  return Array.from({ length: d.height }, (_, y) => [...d.data.subarray(y * line, (y + 1) * line)].map((b) => b.toString(16).padStart(2, "0")).join("").toUpperCase());
};

test("dots are packed as a printer reads them, and as the server packs them", () => {
  const solid: Dots = { width: 12, height: 8, data: new Uint8Array(16).map((_, i) => (i % 2 ? 0xf0 : 0xff)) };
  expect(packed(solid)).toBe("IF,:::::::");
  let seed = 7;
  const next = () => (seed = (seed * 1103515245 + 12345) % 2147483648) / 2147483648;
  for (const width of [8, 62, 400, 1200]) {
    const line = Math.ceil(width / 8);
    const d: Dots = { width, height: 40, data: new Uint8Array(line * 40).map(() => (next() < 0.7 ? (next() < 0.5 ? 0 : 255) : Math.floor(next() * 256))) };
    d.data.copyWithin(line * 3, line * 2, line * 3);
    expect(unpacked(packed(d), line)).toEqual(hex(d));
  }
});

test("a label is cut into black and white, and a logo's grey into dots", () => {
  const rgba = (v: number[]) => v.flatMap((x) => [x, x, x, 255]);
  // Half and darker is black; what is clear is paper.
  expect(hex(dotsOf([...rgba([0, 100, 127, 128, 200, 255]), 0, 0, 0, 0, 0, 0, 0, 255], 8, 1))).toEqual(["E1"]);
  const grey = dotsOf(rgba(Array(64 * 64).fill(191)), 64, 64, [{ x: 0, y: 0, w: 64, h: 64 }]);
  const black = grey.data.reduce((n, b) => n + b.toString(2).replace(/0/g, "").length, 0);
  // A grey is as many of the dots as it is dark, and without the box it is paper. What is nearly black is all black.
  expect(Math.abs(black / 4096 - 0.167)).toBeLessThan(0.02);
  expect(dotsOf(rgba(Array(64).fill(20)), 8, 8, [{ x: 0, y: 0, w: 8, h: 8 }]).data.every((b) => b === 255)).toBe(true);
  expect(dotsOf(rgba(Array(64).fill(191)), 8, 8).data.every((b) => b === 0)).toBe(true);
});

test("a label says its size and how many", () => {
  const z = zplOf({ width: 16, height: 2, data: new Uint8Array([255, 255, 0, 0]) }, 3);
  expect(z).toContain("^PW16\n^LL2\n");
  expect(z).toContain("^GFA,4,4,2,JF,^FS");
  expect(z).toContain("^PQ3");
  expect(z.startsWith("^XA") && z.endsWith("^XZ\n")).toBe(true);
});
