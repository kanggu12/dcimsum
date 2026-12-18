// The mark: a bamboo steamer of two baskets under a domed lid, steam rising from it. Each basket
// has a server's light, so the steamer is also a rack of two units, running warm. The shapes are
// drawn once, by one script, for these pages and the README alike (logoArt.ts).
import type { CSSProperties } from "react";
import { markFull, markSmall, nameBox, nameLetters, type Shape } from "./logoArt";

// Each shape's paint is a theme variable: the straw and its rim and slats keep their colour in
// both themes, the steam is a grey that reads on either, and the light is a fine device's.
const paints: Record<string, string> = {
  steam: "var(--steam)",
  straw: "var(--straw)",
  rim: "var(--straw-rim)",
  line: "var(--straw-line)",
  knob: "var(--straw-rim)",
  led: "var(--ok-dot)",
};

function Shapes({ list }: { list: Shape[] }) {
  return (
    <>
      {list.map(({ tag: Tag, attrs, paint }, i) => {
        // The file keeps SVG's attribute names; React wants camelCase for the hyphenated ones.
        const a: Record<string, string | number> = {};
        for (const [k, v] of Object.entries(attrs)) a[k.replace(/-(\w)/g, (_, c: string) => c.toUpperCase())] = v;
        return <Tag key={i} {...a} {...(paint === "steam" ? { stroke: paints[paint], className: "logo-steam" } : { fill: paints[paint] })} />;
      })}
    </>
  );
}

// Logo is the mark alone. Below 40 px it is drawn without the bamboo's slats and with bolder
// steam, which at that size would be lines thinner than a pixel. busy: work is running (a
// collection), and the steam rises; at rest it stands still.
export function Logo({ size = 24, steam = true, busy = false }: { size?: number; steam?: boolean; busy?: boolean }) {
  const list = size >= 40 ? markFull : markSmall;
  return (
    <svg width={size} height={size} viewBox="0 0 64 64" aria-hidden="true" className={`flex-none ${busy ? "logo-busy" : ""}`}>
      <Shapes list={steam ? list : list.filter((s) => s.paint !== "steam")} />
    </svg>
  );
}

// Wordmark is the mark with the name: "dcim" in ink and "sum" in the steamer's straw, set in
// Unbounded and kept as outlines, so the pages carry no extra font for six letters.
export function Wordmark({ height = 40, style }: { height?: number; style?: CSSProperties }) {
  const w = nameBox.x + nameBox.width + 1;
  return (
    <svg height={height} width={(height * w) / 64} viewBox={`0 0 ${w} 64`} role="img" aria-label="dcimsum" className="flex-none" style={style}>
      <Shapes list={height >= 40 ? markFull : markSmall} />
      {nameLetters.map((d, i) => (
        <path key={i} d={d} fill={i >= 4 ? "var(--brand-ink)" : "var(--ink)"} />
      ))}
    </svg>
  );
}
