// The colours of what is measured. Each nature of a number has one, wherever it is drawn: work
// (a processor in use), room (what fills up), power, weight, the air that fans move, what goes in
// and out, and heat. A shade is always of one colour, from little to much; heat goes from cold over mild and takes the colours
// of a warning and of trouble exactly where the settings have their limits.
export type Hue = "load" | "room" | "watt" | "steel" | "air" | "heat";

// restOf is the colour of columns that nothing points at. Gold with the page showing through it is khaki, so power has a
// deeper gold for it; what else stands in columns only fades.
export const restOf = (hue: Hue): string | null => (hue === "watt" ? "var(--watt-rest)" : null);

// How many steps a shade is cut into: few enough that cells of one step can be drawn as one
// shape, and enough that the steps are not seen.
export const STEPS = 14;

export type Shade = { key: string; css: string };

// shadeOf is the colour of a share from 0 to 1.
export function shadeOf(hue: Exclude<Hue, "heat">, share: number): Shade {
  const step = Math.round(Math.max(0, Math.min(1, share)) * STEPS);
  return { key: `${hue}${step}`, css: `color-mix(in oklab, var(--${hue}-hi) ${Math.round((step / STEPS) * 100)}%, var(--${hue}-lo))` };
}

// Warmth is where a temperature is cold (low), a warning (warm) and critical (hot). Where there is
// no limit, top is as warm as it usually gets.
export type Warmth = { low: number; warm?: number; hot?: number; top?: number };

// heatOf is the colour of a temperature: cold at low, mild just under the first limit, and past a
// limit the colour of what it is. With neither a limit nor a top, mild is thirty degrees over low.
export function heatOf(c: number, w: Warmth): Shade {
  if (w.hot !== undefined && c >= w.hot) return { key: "hot", css: "var(--bad-dot)" };
  if (w.warm !== undefined && c >= w.warm) return { key: "warm", css: "var(--warn-dot)" };
  const top = w.warm ?? w.hot ?? w.top ?? w.low + 30;
  // Not evenly: what is far from a limit stays cold, and the last degrees before one turn pale, as
  // it is there that a degree matters.
  const step = Math.round(Math.max(0, Math.min(1, (c - w.low) / (top - w.low))) ** 2 * STEPS);
  return { key: `heat${step}`, css: `color-mix(in oklab, var(--mild) ${Math.round((step / STEPS) * 100)}%, var(--cold))` };
}

// heatStops are the same colours as the stops of a line that runs from hi down to lo: hard edges
// at the limits, as the colour there says that one was passed.
export function heatStops(lo: number, hi: number, w: Warmth): { at: number; css: string }[] {
  const span = hi - lo || 1;
  const at = (c: number) => Math.max(0, Math.min(1, (hi - c) / span));
  const out: { at: number; css: string }[] = [];
  const cut = (c: number | undefined, over: string, under: string) => {
    // A limit at the very top still parts the colours: what is under it is under it.
    if (c === undefined || c <= lo || c > hi) return;
    out.push({ at: at(c), css: over }, { at: at(c), css: under });
  };
  out.push({ at: 0, css: heatOf(hi, w).css });
  cut(w.hot, "var(--bad-dot)", w.warm !== undefined && w.hot !== undefined && w.warm < w.hot ? "var(--warn-dot)" : "var(--mild)");
  cut(w.warm, "var(--warn-dot)", "var(--mild)");
  if (w.low > lo && w.low < hi) out.push({ at: at(w.low), css: "var(--cold)" });
  out.push({ at: 1, css: heatOf(lo, w).css });
  return out;
}
