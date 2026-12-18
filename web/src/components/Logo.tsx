// The mark: a steamer as a composition of plain shapes, as on a modern art poster: a celadon half
// disc for the lid, set off to the left, a dot for its knob thrown up to the right, and two bars
// for the baskets, each with a server's light, so the steamer is also a rack of two units. The
// shapes are drawn once, by
// one script, for these pages and the README alike (logoArt.ts).
import type { CSSProperties } from "react";
import { markFull, markSmall, nameBox, nameLetters, type Shape } from "./logoArt";

// Each shape's paint is a theme variable: the lid and its knob in celadon, the baskets in the ink
// (white in the black bar).
const paints: Record<string, string> = {
  brand: "var(--brand)",
  ink: "var(--ink)",
};

function Shape({ tag: Tag, attrs, paint }: Shape) {
  // The file keeps SVG's attribute names; React wants camelCase for the hyphenated ones.
  const a: Record<string, string | number> = {};
  for (const [k, v] of Object.entries(attrs)) a[k.replace(/-(\w)/g, (_, c: string) => c.toUpperCase())] = v;
  return <Tag {...a} fill={paints[paint]} />;
}

// The lid and its knob in a group of their own, which the pages lift (app.css, .logo-lid).
function Shapes({ list }: { list: Shape[] }) {
  return (
    <>
      <g className="logo-lid">
        {list.map((s, i) => s.part === "lid" && <Shape key={i} {...s} />)}
      </g>
      {list.map((s, i) => s.part !== "lid" && <Shape key={i} {...s} />)}
    </>
  );
}

// Logo is the mark alone; below 40 px it is the small drawing, its gaps a whole pixel at 24. busy: work is running (a collection, an import), and the lid hops now and then.
export function Logo({ size = 24, busy = false }: { size?: number; busy?: boolean }) {
  const big = size >= 40;
  return (
    <svg width={size} height={size} viewBox={big ? "0 0 64 64" : "0 0 24 24"} aria-hidden="true" className={`logo flex-none ${busy ? "logo-busy" : ""}`}>
      <Shapes list={big ? markFull : markSmall} />
    </svg>
  );
}

// Wordmark is the mark with the name, in ink, set in Unbounded 500 and kept as outlines, so the
// pages carry no extra font for seven letters.
export function Wordmark({ height = 40, style }: { height?: number; style?: CSSProperties }) {
  const w = nameBox.x + nameBox.width + 1;
  return (
    <svg height={height} width={(height * w) / nameBox.height} viewBox={`0 ${nameBox.top} ${w} ${nameBox.height}`} role="img" aria-label="dcimsum" className="logo flex-none" style={style}>
      <Shapes list={markFull} />
      {nameLetters.map((d, i) => (
        <path key={i} d={d} fill="var(--ink)" />
      ))}
    </svg>
  );
}
