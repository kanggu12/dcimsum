// How far a track of slats (.track in app.css) is filled. A share that ended inside a slat left a sliver of it, and
// where two colours met there, a slat of both; so a fill ends where a slat does.

// A browser of before 2024 does not round in a style, and there a fill ends where it ends.
const rounds = typeof CSS !== "undefined" && !!CSS.supports?.("width", "round(1%, 1px)");

// slat is the width of a fill of so many percent, for the style of what lies in the track. What is there at all has a
// slat, and what is not all leaves one: a rack with one unit left does not look full.
export function slat(pct: number, able = rounds): string {
  if (!(pct > 0)) return "0%";
  if (pct >= 100) return "100%";
  return able ? `clamp(var(--slat), round(${pct}%, var(--slat)), round(up, 100%, var(--slat)) - var(--slat))` : `${pct}%`;
}

// slatFrom is a fill that begins where another ends: from one share of the track to a larger one.
export function slatFrom(from: number, to: number, able = rounds): { left: string; width: string } {
  return { left: slat(from, able), width: to > from ? `calc(${slat(to, able)} - ${slat(from, able)})` : "0%" };
}
