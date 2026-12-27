// The letters that the pages themselves are written in, as one small font. Pretendard comes in 92 pieces by how common
// letters are, and a page took a dozen of them, each when a letter of it was first drawn: the words changed their face
// while they were read. What people type and machines say still comes in those pieces.
//
// Made anew for every build from the words as they are, into node_modules/.letters (app.css imports it).
import { mkdirSync, readFileSync, readdirSync, writeFileSync } from "node:fs";
import { convert } from "fontverter";
import subsetFont from "subset-font";

const here = new URL("./", import.meta.url);
const letters = new Set();
for (const f of readdirSync(new URL("src", here), { recursive: true })) {
  if (/\.tsx?$/.test(f) && !f.includes(".test.")) for (const c of readFileSync(new URL(`src/${f}`, here), "utf8")) letters.add(c.codePointAt(0));
}
// All of plain text and of Latin, whether a word of the pages has it yet or not.
for (let c = 0x20; c < 0x180; c++) letters.add(c);
for (const c of [...letters]) if (c < 0x20 || (c >= 0x7f && c < 0xa0)) letters.delete(c);

const whole = readFileSync(new URL("node_modules/pretendard/dist/web/variable/woff2/PretendardVariable.woff2", here));
const wide = await subsetFont(whole, String.fromCodePoint(...letters), { targetFormat: "sfnt", variationAxes: { wght: { min: 400, max: 750, default: 400 } } });
const font = Buffer.from(wide);

// Pretendard is a reserved name (SIL OFL 1.1, 3): a font made from it has another. It is as long, so that nothing in the file
// moves. The notice of its copyright, name 0, stays as it is.
const [reserved, name] = ["Pretendard", "DcimsumKor"];
const tables = font.readUInt16BE(4);
const at = Array.from({ length: tables }, (_, i) => 12 + 16 * i).find((o) => font.toString("latin1", o, o + 4) === "name");
const table = font.readUInt32BE(at + 8);
const strings = table + font.readUInt16BE(table + 4);
for (let i = 0; i < font.readUInt16BE(table + 2); i++) {
  const record = table + 6 + 12 * i;
  if (font.readUInt16BE(record + 6) === 0) continue;
  const from = strings + font.readUInt16BE(record + 10);
  const to = from + font.readUInt16BE(record + 8);
  for (const wideLetters of [false, true]) {
    const write = (s) => (wideLetters ? Buffer.from(s, "utf16le").swap16() : Buffer.from(s, "latin1"));
    for (let p = font.indexOf(write(reserved), from); p >= 0 && p < to; p = font.indexOf(write(reserved), p + 1)) write(name).copy(font, p);
  }
}

// The letters the font has, as the ranges that a style names: those of the words that Pretendard has not are drawn by another.
const has = await covered(font);
const ranges = [];
for (const c of [...letters].filter((c) => has.has(c)).sort((a, b) => a - b)) {
  const last = ranges.at(-1);
  if (last && last[1] === c - 1) last[1] = c;
  else ranges.push([c, c]);
}
const hex = (c) => c.toString(16);

mkdirSync(new URL("node_modules/.letters", here), { recursive: true });
const made = await convert(font, "woff2");
writeFileSync(new URL("node_modules/.letters/letters.woff2", here), made);
writeFileSync(
  new URL("node_modules/.letters/letters.css", here),
  `@font-face {
  font-family: "${name}";
  src: url("./letters.woff2") format("woff2");
  font-weight: 400 750;
  font-display: swap;
  unicode-range: ${ranges.map(([a, b]) => (a === b ? `U+${hex(a)}` : `U+${hex(a)}-${hex(b)}`)).join(", ")};
}
`,
);
console.log(`letters: ${has.size} in ${Math.round(made.length / 1024)} KB`);

// covered reads which letters a font has out of its table of them (cmap, formats 4 and 12).
async function covered(b) {
  const out = new Set();
  const o = Array.from({ length: b.readUInt16BE(4) }, (_, i) => 12 + 16 * i).find((x) => b.toString("latin1", x, x + 4) === "cmap");
  const cmap = b.readUInt32BE(o + 8);
  for (let i = 0; i < b.readUInt16BE(cmap + 2); i++) {
    const t = cmap + b.readUInt32BE(cmap + 4 + 8 * i + 4);
    const format = b.readUInt16BE(t);
    if (format === 12) {
      for (let g = 0; g < b.readUInt32BE(t + 12); g++) {
        const r = t + 16 + 12 * g;
        for (let c = b.readUInt32BE(r); c <= b.readUInt32BE(r + 4); c++) out.add(c);
      }
    } else if (format === 4) {
      const n = b.readUInt16BE(t + 6) / 2;
      for (let s = 0; s < n; s++) {
        const end = b.readUInt16BE(t + 14 + 2 * s);
        const start = b.readUInt16BE(t + 16 + 2 * n + 2 * s);
        for (let c = start; c <= end && c < 0xffff; c++) out.add(c);
      }
    }
  }
  return out;
}
