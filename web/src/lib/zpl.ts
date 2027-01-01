// Labels as the dots of a label printer, in ZPL, the language that most of them read. They are drawn by the browser, which
// has every letter that people write with: a printer's own font knows no Hangul.

// Dots are a label: a bit for each dot, 1 for a black one, the first the highest of its byte; each line begins with a new one.
export type Dots = { width: number; height: number; data: Uint8Array };
type Box = { x: number; y: number; w: number; h: number };

export const perMM = (dpi: number) => dpi / 25.4;

// dotsOf makes dots of the points of a picture. Words and codes are black or white by half; in the boxes, where a logo
// is, what is grey is given by how close the black dots stand (Floyd and Steinberg).
export function dotsOf(rgba: ArrayLike<number>, width: number, height: number, grey: Box[] = []): Dots {
  const line = Math.ceil(width / 8);
  const data = new Uint8Array(line * height);
  const light = new Float32Array(width * height);
  for (let i = 0; i < light.length; i++) {
    const a = rgba[i * 4 + 3]! / 255;
    light[i] = a * (0.299 * rgba[i * 4]! + 0.587 * rgba[i * 4 + 1]! + 0.114 * rgba[i * 4 + 2]!) + (1 - a) * 255;
  }
  // What is nearly black or nearly white is that: a mark in dark blue would come out with white specks in it.
  for (const b of grey)
    for (let y = Math.max(0, b.y); y < Math.min(height, b.y + b.h); y++) for (let x = Math.max(0, b.x); x < Math.min(width, b.x + b.w); x++) light[y * width + x] = ((light[y * width + x]! - 32) * 255) / (223 - 32);
  const inBox = (x: number, y: number) => grey.find((b) => x >= b.x && x < b.x + b.w && y >= b.y && y < b.y + b.h);
  for (let y = 0; y < height; y++) {
    for (let x = 0; x < width; x++) {
      const at = y * width + x;
      const dark = light[at]! < 128;
      if (dark) data[y * line + (x >> 3)]! |= 0x80 >> (x & 7);
      const box = grey.length ? inBox(x, y) : undefined;
      if (!box) continue;
      const rest = light[at]! - (dark ? 0 : 255);
      const give = (dx: number, dy: number, part: number) => {
        if (inBox(x + dx, y + dy) === box) light[at + dy * width + dx]! += rest * part;
      };
      give(1, 0, 7 / 16);
      give(-1, 1, 3 / 16);
      give(0, 1, 5 / 16);
      give(1, 1, 1 / 16);
    }
  }
  return { width, height, data };
}

// A digit that comes more than twice is written once with how often: G to Y are 1 to 19, and g to z 20 to 400 by twenties.
const often = (n: number) => (n >= 20 ? String.fromCharCode(102 + Math.floor(n / 20)) : "") + (n % 20 ? String.fromCharCode(70 + (n % 20)) : "");
const runs = (s: string) => s.replace(/(.)\1{2,399}/g, (m, c: string) => often(m.length) + c);

// packed writes dots in hex, a line that is as the one before it as a colon, and the white to its end as a comma.
export function packed({ width, data }: Dots): string {
  const line = Math.ceil(width / 8);
  let out = "";
  let last = "";
  for (let at = 0; at < data.length; at += line) {
    let s = "";
    for (let i = at; i < at + line; i++) s += data[i]!.toString(16).padStart(2, "0");
    s = s.toUpperCase();
    if (s === last) out += ":";
    else {
      last = s;
      const cut = s.replace(/0+$/, "");
      out += cut.length < s.length ? `${runs(cut)},` : runs(s);
    }
  }
  return out;
}

// zplOf is a label for the printer, copies of it.
export function zplOf(d: Dots, copies = 1): string {
  const line = Math.ceil(d.width / 8);
  return `^XA\n^PW${d.width}\n^LL${d.height}\n^LH0,0\n^FO0,0^GFA,${d.data.length},${d.data.length},${line},${packed(d)}^FS\n${copies > 1 ? `^PQ${copies}\n` : ""}^XZ\n`;
}

// picture is a label's SVG as an image's address: drawn as a picture, its words are never read as part of the page.
export const picture = (svg: string) => `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`;

// drawDots draws a label of w by h millimetres at the printer's dots to an inch.
export async function drawDots(svg: string, w: number, h: number, dpi: number): Promise<Dots> {
  const width = Math.round(w * perMM(dpi));
  const height = Math.round(h * perMM(dpi));
  const img = new Image();
  img.src = picture(svg);
  await img.decode();
  const canvas = document.createElement("canvas");
  canvas.width = width;
  canvas.height = height;
  const draw = canvas.getContext("2d", { willReadFrequently: true })!;
  draw.fillStyle = "#fff";
  draw.fillRect(0, 0, width, height);
  draw.drawImage(img, 0, 0, width, height);
  // Its logo, in millimetres as the server wrote it.
  const logos = [...svg.matchAll(/<image x="([\d.]+)" y="([\d.]+)" width="([\d.]+)" height="([\d.]+)"/g)].map((m) => {
    const [x, y, bw, bh] = m.slice(1).map((v) => Number(v) * perMM(dpi)) as [number, number, number, number];
    return { x: Math.floor(x), y: Math.floor(y), w: Math.ceil(bw), h: Math.ceil(bh) };
  });
  return dotsOf(draw.getImageData(0, 0, width, height).data, width, height, logos);
}

// inText is dots as the API takes them.
export function inText(data: Uint8Array): string {
  let s = "";
  for (let i = 0; i < data.length; i += 0x8000) s += String.fromCharCode(...data.subarray(i, i + 0x8000));
  return btoa(s);
}
