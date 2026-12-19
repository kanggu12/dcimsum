// A QR code of an address, as a square of dark and light modules (ISO/IEC 18004). Only what a
// page's address needs: bytes, error correction level M (15 % of the code may be dirty or torn,
// as one on a rack's door gets), and up to version 10, which holds 213 bytes.

// Of level M, per version from 1: the correction codewords of each block, and how many blocks.
const ECC = [10, 16, 26, 18, 24, 16, 18, 22, 22, 26];
const BLOCKS = [1, 1, 1, 2, 2, 4, 4, 4, 5, 5];
// Where the alignment marks stand, per version.
const ALIGN = [[], [6, 18], [6, 22], [6, 26], [6, 30], [6, 34], [6, 22, 38], [6, 24, 42], [6, 26, 46], [6, 28, 50]];
// The format bits of level M.
const LEVEL_M = 0;

// The field of 256 elements the correction codewords are reckoned in.
const EXP = new Uint8Array(512);
const LOG = new Uint8Array(256);
for (let i = 0, x = 1; i < 255; i++) {
  EXP[i] = EXP[i + 255] = x;
  LOG[x] = i;
  x = (x << 1) ^ (x & 0x80 ? 0x11d : 0);
}
const times = (a: number, b: number) => (a && b ? EXP[LOG[a]! + LOG[b]!]! : 0);

// correction is the remainder of a block's data by the generator polynomial of n roots.
function correction(data: Uint8Array, n: number): Uint8Array {
  let gen = [1];
  for (let i = 0; i < n; i++) {
    const next = new Array<number>(gen.length + 1).fill(0);
    gen.forEach((c, j) => {
      next[j]! ^= c;
      next[j + 1]! ^= times(c, EXP[i]!);
    });
    gen = next;
  }
  const rest = new Uint8Array(n);
  for (const b of data) {
    const lead = b ^ rest[0]!;
    rest.copyWithin(0, 1);
    rest[n - 1] = 0;
    for (let i = 0; i < n; i++) rest[i]! ^= times(gen[i + 1]!, lead);
  }
  return rest;
}

// room is how many codewords a version holds, data and correction together.
function room(version: number): number {
  const size = version * 4 + 17;
  // All but the three finder corners with their format bits, the two timing lines, the module
  // that is always dark, and from version 7 the version's own bits.
  let modules = size * size - 3 * 64 - 2 * (size - 16) - 31;
  const n = ALIGN[version - 1]!.length;
  // The alignment marks but for the three under the finders; those on a timing line share 5 of it.
  if (n) modules -= (n * n - 3) * 25 - (n - 2) * 2 * 5;
  if (version >= 7) modules -= 36;
  return Math.floor(modules / 8);
}

// qr is the code of a text, or null when the text is longer than version 10 holds.
export function qr(text: string): boolean[][] | null {
  const bytes = new TextEncoder().encode(text);
  let version = 0;
  let space = 0;
  for (let v = 1; v <= 10 && !version; v++) {
    space = room(v) - ECC[v - 1]! * BLOCKS[v - 1]!;
    // The mode (4 bits) and the length (8 bits, 16 from version 10) go before the bytes.
    if (4 + (v > 9 ? 16 : 8) + bytes.length * 8 <= space * 8) version = v;
  }
  if (!version) return null;
  const size = version * 4 + 17;

  // The data: mode, length, bytes, up to four zero bits, then padding to the end.
  const bits: number[] = [];
  const put = (value: number, n: number) => {
    for (let i = n - 1; i >= 0; i--) bits.push((value >>> i) & 1);
  };
  put(4, 4);
  put(bytes.length, version > 9 ? 16 : 8);
  bytes.forEach((b) => put(b, 8));
  put(0, Math.min(4, space * 8 - bits.length));
  while (bits.length % 8) bits.push(0);
  for (let pad = 0xec; bits.length < space * 8; pad ^= 0xec ^ 0x11) put(pad, 8);
  const data = new Uint8Array(space);
  bits.forEach((b, i) => (data[i >> 3]! |= b << (7 - (i & 7))));

  // Blocks of data with their correction, the short ones first, read out a codeword of each in turn.
  const blocks = BLOCKS[version - 1]!;
  const n = ECC[version - 1]!;
  const short = Math.floor(space / blocks);
  const parts: { data: Uint8Array; ecc: Uint8Array }[] = [];
  for (let i = 0, at = 0; i < blocks; i++) {
    const len = short + (i >= blocks - (space % blocks) ? 1 : 0);
    const d = data.slice(at, at + len);
    at += len;
    parts.push({ data: d, ecc: correction(d, n) });
  }
  const words: number[] = [];
  for (let i = 0; i <= short; i++) for (const p of parts) if (i < p.data.length) words.push(p.data[i]!);
  for (let i = 0; i < n; i++) for (const p of parts) words.push(p.ecc[i]!);

  // The drawing: dark is what is drawn, kept the modules that are not data.
  const dark = Array.from({ length: size }, () => new Array<boolean>(size).fill(false));
  const kept = Array.from({ length: size }, () => new Array<boolean>(size).fill(false));
  const set = (x: number, y: number, on: boolean) => {
    if (x < 0 || y < 0 || x >= size || y >= size) return;
    dark[y]![x] = on;
    kept[y]![x] = true;
  };
  for (let i = 0; i < size; i++) {
    set(6, i, i % 2 === 0);
    set(i, 6, i % 2 === 0);
  }
  // The finders in three corners, each with a light edge.
  for (const [cx, cy] of [
    [3, 3],
    [size - 4, 3],
    [3, size - 4],
  ] as const) {
    for (let dy = -4; dy <= 4; dy++)
      for (let dx = -4; dx <= 4; dx++) {
        const r = Math.max(Math.abs(dx), Math.abs(dy));
        set(cx + dx, cy + dy, r !== 2 && r !== 4);
      }
  }
  const marks = ALIGN[version - 1]!;
  marks.forEach((x, i) =>
    marks.forEach((y, j) => {
      const last = marks.length - 1;
      if ((i === 0 && j === 0) || (i === 0 && j === last) || (i === last && j === 0)) return;
      for (let dy = -2; dy <= 2; dy++) for (let dx = -2; dx <= 2; dx++) set(x + dx, y + dy, Math.max(Math.abs(dx), Math.abs(dy)) !== 1);
    }),
  );
  if (version >= 7) {
    let rem = version;
    for (let i = 0; i < 12; i++) rem = (rem << 1) ^ ((rem >>> 11) * 0x1f25);
    const v = (version << 12) | rem;
    for (let i = 0; i < 18; i++) {
      const on = ((v >>> i) & 1) === 1;
      set(size - 11 + (i % 3), Math.floor(i / 3), on);
      set(Math.floor(i / 3), size - 11 + (i % 3), on);
    }
  }
  const format = (mask: number) => {
    const d = (LEVEL_M << 3) | mask;
    let rem = d;
    for (let i = 0; i < 10; i++) rem = (rem << 1) ^ ((rem >>> 9) * 0x537);
    const f = ((d << 10) | rem) ^ 0x5412;
    const on = (i: number) => ((f >>> i) & 1) === 1;
    for (let i = 0; i <= 5; i++) set(8, i, on(i));
    set(8, 7, on(6));
    set(8, 8, on(7));
    set(7, 8, on(8));
    for (let i = 9; i < 15; i++) set(14 - i, 8, on(i));
    for (let i = 0; i < 8; i++) set(size - 1 - i, 8, on(i));
    for (let i = 8; i < 15; i++) set(8, size - 15 + i, on(i));
    set(8, size - 8, true);
  };
  format(0);

  // The codewords, up and down in columns of two from the right, round the timing column.
  let at = 0;
  for (let right = size - 1; right >= 1; right -= 2) {
    if (right === 6) right = 5;
    for (let i = 0; i < size; i++) {
      for (let j = 0; j < 2; j++) {
        const x = right - j;
        const y = ((right + 1) & 2) === 0 ? size - 1 - i : i;
        if (kept[y]![x] || at >= words.length * 8) continue;
        dark[y]![x] = ((words[at >> 3]! >>> (7 - (at & 7))) & 1) === 1;
        at++;
      }
    }
  }

  // Of the eight masks, the one that leaves the fewest patterns a reader trips over.
  const flips: ((x: number, y: number) => boolean)[] = [
    (x, y) => (x + y) % 2 === 0,
    (_, y) => y % 2 === 0,
    (x) => x % 3 === 0,
    (x, y) => (x + y) % 3 === 0,
    (x, y) => (Math.floor(x / 3) + Math.floor(y / 2)) % 2 === 0,
    (x, y) => ((x * y) % 2) + ((x * y) % 3) === 0,
    (x, y) => (((x * y) % 2) + ((x * y) % 3)) % 2 === 0,
    (x, y) => (((x + y) % 2) + ((x * y) % 3)) % 2 === 0,
  ];
  const flip = (m: number) => {
    for (let y = 0; y < size; y++) for (let x = 0; x < size; x++) if (!kept[y]![x] && flips[m]!(x, y)) dark[y]![x] = !dark[y]![x];
  };
  let best = 0;
  let least = Infinity;
  for (let m = 0; m < 8; m++) {
    flip(m);
    format(m);
    const p = penalty(dark);
    if (p < least) [best, least] = [m, p];
    // Flipped twice a module is as it was.
    flip(m);
  }
  flip(best);
  format(best);
  return dark;
}

// penalty counts what makes a code hard to read: long runs, blocks of one colour, runs that look
// like a finder, and far more of one colour than of the other.
function penalty(m: boolean[][]): number {
  const size = m.length;
  let p = 0;
  const line = (at: (i: number) => boolean) => {
    let run = 1;
    for (let i = 1; i <= size; i++) {
      if (i < size && at(i) === at(i - 1)) run++;
      else {
        if (run >= 5) p += run - 2;
        run = 1;
      }
    }
    // 1:1:3:1:1 with four light modules on either side.
    for (let i = 0; i + 11 <= size; i++) {
      const s = Array.from({ length: 11 }, (_, k) => (at(i + k) ? "1" : "0")).join("");
      if (s === "10111010000" || s === "00001011101") p += 40;
    }
  };
  let on = 0;
  for (let i = 0; i < size; i++) {
    line((k) => m[i]![k]!);
    line((k) => m[k]![i]!);
    for (let k = 0; k < size; k++) {
      if (m[i]![k]) on++;
      if (i && k && m[i]![k] === m[i - 1]![k] && m[i]![k] === m[i]![k - 1] && m[i]![k] === m[i - 1]![k - 1]) p += 3;
    }
  }
  return p + Math.floor(Math.abs((on * 20) / (size * size) - 10)) * 10;
}

// qrPath is a code as the path of an SVG of one unit to a module, with the light edge of four
// modules a reader needs; side is the drawing's width with it.
export function qrPath(code: boolean[][]): { d: string; side: number } {
  let d = "";
  code.forEach((row, y) =>
    row.forEach((on, x) => {
      // A run of dark modules is one box, so that no hairline shows between them.
      if (!on || row[x - 1]) return;
      let w = 1;
      while (row[x + w]) w++;
      d += `M${x + 4} ${y + 4}h${w}v1h-${w}z`;
    }),
  );
  return { d, side: code.length + 8 };
}
