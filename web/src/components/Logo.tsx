// The mark: a steamer as a composition of plain shapes on one grid, as on a modern art poster: a half disc of two facets of ice
// for the lid, a dot for its knob thrown up to the right, and two bars for the baskets, each with a server's light, so the
// steamer is also a rack of two units. The shapes are the same here and in the README's pictures (logoArt.ts).
import { markFull, markSmall, markTiny, nameBox, nameShapes, type Shape } from "./logoArt";

const paints = { ink: "var(--ink)", lit: "var(--brand-lit)", deep: "var(--brand-deep)" };

const draw = (list: Shape[]) => list.map((s, i) => <path key={i} d={s.d} fill={paints[s.paint]} fillRule="evenodd" />);

// The lid and its knob in a group of their own, which the pages lift (app.css, .logo-lid).
const Mark = ({ list }: { list: Shape[] }) => (
  <>
    <g className="logo-lid">{draw(list.filter((s) => s.part === "lid"))}</g>
    {draw(list.filter((s) => s.part !== "lid"))}
  </>
);

// Logo is the mark alone, in the drawing whose edges fall on whole pixels at its size: with that of 64 units a small one was
// blurred. busy: work is running (a collection, an import), and the lid hops now and then.
export function Logo({ size = 24, busy = false }: { size?: number; busy?: boolean }) {
  const [list, box] = size >= 40 ? [markFull, 64] : size % 16 === 0 ? [markTiny, 16] : [markSmall, 24];
  return (
    <svg width={size} height={size} viewBox={`0 0 ${box} ${box}`} aria-hidden="true" className={`logo flex-none ${busy ? "logo-busy" : ""}`}>
      <Mark list={list} />
    </svg>
  );
}

// Wordmark is the mark with the name, kept as outlines, so that the name is there before any font is.
export function Wordmark({ height = 40 }: { height?: number }) {
  // Cut to what is drawn: it stands on the edge that the words under it have.
  const [left, top, high] = [8, 8, 47];
  const wide = nameBox.x + nameBox.width - left;
  return (
    <svg height={height} width={(height * wide) / high} viewBox={`${left} ${top} ${wide} ${high}`} role="img" aria-label="dcimsum" className="logo flex-none">
      <Mark list={markFull} />
      {draw(nameShapes)}
    </svg>
  );
}

// Called is what this installation is called: in its own words, or by the product's name, which is drawn.
export const Called = ({ name, high }: { name?: string; high?: number }) => (name && name !== "dcimsum" ? name : <Name high={high} />);

// Name is the name alone, small letters high, beside a mark that has its own size: as a letter of the line it stands in, its foot
// on the line's.
export function Name({ high = 8 }: { high?: number }) {
  const { x, width, top, foot } = nameBox;
  const k = high / 22;
  // A little under the foot, as the round letters reach there.
  const tall = foot + 1 - top;
  return (
    <svg width={width * k} height={tall * k} viewBox={`${x} ${top} ${width} ${tall}`} role="img" aria-label="dcimsum" className="inline-block flex-none align-baseline" style={{ marginBottom: -k }}>
      {draw(nameShapes)}
    </svg>
  );
}
