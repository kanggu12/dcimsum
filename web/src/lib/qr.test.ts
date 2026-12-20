import { describe, expect, it } from "vitest";
import codes from "./qr.codes.json";
import { qr, qrPath } from "./qr";

// read takes a code apart again: the format bits for the mask, the codewords off the modules, the
// blocks out of their turns, and the bytes. It knows nothing of the drawing but the standard's
// layout, so that a wrong step on either side shows.
function read(code: boolean[][]): string {
  const size = code.length;
  const version = (size - 17) / 4;
  const at = (x: number, y: number) => (code[y]![x] ? 1 : 0);
  let format = 0;
  for (let i = 0; i <= 5; i++) format |= at(8, i) << i;
  format |= (at(8, 7) << 6) | (at(8, 8) << 7) | (at(7, 8) << 8);
  for (let i = 9; i < 15; i++) format |= at(14 - i, 8) << i;
  const mask = ((format ^ 0x5412) >>> 10) & 7;
  // The level is M.
  expect((format ^ 0x5412) >>> 13).toBe(0);
  const marks: Record<number, number[]> = { 1: [], 2: [6, 18], 3: [6, 22], 4: [6, 26], 5: [6, 30], 6: [6, 34], 7: [6, 22, 38], 8: [6, 24, 42], 9: [6, 26, 46], 10: [6, 28, 50] };
  const set = marks[version]!;
  const fixed = (x: number, y: number) => {
    if (x === 6 || y === 6) return true;
    if ((x < 9 && y < 9) || (x >= size - 8 && y < 9) || (x < 9 && y >= size - 8)) return true;
    if (version >= 7 && ((x >= size - 11 && y < 6) || (y >= size - 11 && x < 6))) return true;
    const last = set[set.length - 1];
    return set.some((ax) => set.some((ay) => !((ax === 6 && ay === 6) || (ax === 6 && ay === last) || (ax === last && ay === 6)) && Math.abs(x - ax) <= 2 && Math.abs(y - ay) <= 2));
  };
  const flip = [
    (i: number, j: number) => (i + j) % 2,
    (i: number) => i % 2,
    (_: number, j: number) => j % 3,
    (i: number, j: number) => (i + j) % 3,
    (i: number, j: number) => ((i >> 1) + Math.floor(j / 3)) % 2,
    (i: number, j: number) => ((i * j) % 2) + ((i * j) % 3),
    (i: number, j: number) => (((i * j) % 2) + ((i * j) % 3)) % 2,
    (i: number, j: number) => (((i + j) % 2) + ((i * j) % 3)) % 2,
  ][mask]!;
  const bits: number[] = [];
  let up = true;
  for (let x = size - 1; x > 0; x -= 2, up = !up) {
    if (x === 6) x--;
    for (let k = 0; k < size; k++) {
      const y = up ? size - 1 - k : k;
      for (const c of [x, x - 1]) if (!fixed(c, y)) bits.push(at(c, y) ^ (flip(y, c) === 0 ? 1 : 0));
    }
  }
  const words: number[] = [];
  for (let i = 0; i + 8 <= bits.length; i += 8) words.push(parseInt(bits.slice(i, i + 8).join(""), 2));
  // Data codewords of level M, and its blocks, from the standard's table.
  const table: Record<number, [number, number]> = { 1: [16, 1], 2: [28, 1], 3: [44, 1], 4: [64, 2], 5: [86, 2], 6: [108, 4], 7: [124, 4], 8: [154, 4], 9: [182, 5], 10: [216, 5] };
  const [data, blocks] = table[version]!;
  const short = Math.floor(data / blocks);
  const long = data % blocks;
  const parts: number[][] = Array.from({ length: blocks }, () => []);
  let w = 0;
  for (let i = 0; i <= short; i++) for (let b = 0; b < blocks; b++) if (i < short || b >= blocks - long) parts[b]!.push(words[w++]!);
  const all = parts.flat().map((v) => v.toString(2).padStart(8, "0")).join("");
  expect(all.slice(0, 4)).toBe("0100");
  const wide = version > 9 ? 16 : 8;
  const n = parseInt(all.slice(4, 4 + wide), 2);
  const bytes = Uint8Array.from({ length: n }, (_, i) => parseInt(all.slice(4 + wide + i * 8, 12 + wide + i * 8), 2));
  return new TextDecoder().decode(bytes);
}

describe("a QR code", () => {
  it("holds the text it was made of, in every version", () => {
    for (const n of [5, 14, 20, 42, 62, 84, 106, 122, 152, 180, 213]) {
      const text = "http://dcim.example/racks/12?".padEnd(n, "abc/").slice(0, n);
      const code = qr(text)!;
      expect(read(code), `${n} bytes`).toBe(text);
    }
    expect(read(qr("서버룸")!)).toBe("서버룸");
  });

  it("is as small as the text allows, and not made for one that is too long", () => {
    expect(qr("x".repeat(14))!.length).toBe(21);
    expect(qr("x".repeat(15))!.length).toBe(25);
    expect(qr("x".repeat(213))!.length).toBe(57);
    expect(qr("x".repeat(214))).toBeNull();
  });

  // The command line makes codes too (internal/qr), and its test holds it to the same list.
  it("is the one the command line makes", () => {
    const hex = (row: boolean[]) => Array.from({ length: Math.ceil(row.length / 4) }, (_, i) => [0, 1, 2, 3].reduce((n, k) => n * 2 + (row[i * 4 + k] ? 1 : 0), 0).toString(16)).join("");
    for (const { text, rows } of codes) expect(qr(text)!.map(hex).join(" "), text).toBe(rows);
  });

  it("is drawn with its light edge", () => {
    const { d, side } = qrPath(qr("a")!);
    expect(side).toBe(29);
    // The first finder's top line, four modules in from the corner.
    expect(d.startsWith("M4 4h7v1h-7z")).toBe(true);
  });
});
