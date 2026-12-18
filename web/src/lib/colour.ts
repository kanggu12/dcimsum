// Colours written on records, put in words.

// nearestName is the plain name of the colour a #rgb or #rrggbb code is nearest to, by its hue,
// or "" for anything else (a word is shown as written).
export function nearestName(code: string): string {
  const m = /^#([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(code.trim());
  if (!m) return "";
  const hex = m[1]!.length === 3 ? [...m[1]!].map((c) => c + c).join("") : m[1]!;
  const [r, g, b] = [0, 2, 4].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255) as [number, number, number];
  const max = Math.max(r, g, b);
  const min = Math.min(r, g, b);
  const l = (max + min) / 2;
  const sat = max === min ? 0 : (max - min) / (1 - Math.abs(2 * l - 1));
  // Greys first: with little colour in it, it is named by how light it is.
  if (sat < 0.15 || max - min < 0.08) return l < 0.2 ? "black" : l > 0.85 ? "white" : "grey";
  const d = max - min;
  let hue = max === r ? ((g - b) / d) % 6 : max === g ? (b - r) / d + 2 : (r - g) / d + 4;
  hue = (hue * 60 + 360) % 360;
  if (hue < 15 || hue >= 345) return "red";
  if (hue < 45) return l < 0.35 ? "brown" : "orange";
  if (hue < 70) return "yellow";
  if (hue < 165) return "green";
  if (hue < 200) return "aqua";
  if (hue < 255) return "blue";
  if (hue < 290) return "purple";
  return "pink";
}
