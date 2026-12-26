// The front of a model as it stands in a rack, drawn from what kind of device it is and how high it is (lib/front.ts): small
// in a list, true to its width and height, and as wide as its pane over the form of the model.
import { frontOf } from "../lib/front";
import { useWidth } from "./Chart";
import { Front } from "./Front";
import { KindIcon } from "./KindIcon";

// A front is 483 mm wide, a unit of it 44.45 mm high.
const RATIO = 44.45 / 483;
const WIDE = 92;
const HIGH = 34;

const stands = (kind: string, u: number | null | undefined): u is number => !!u && u > 0 && kind !== "sensor" && kind !== "other";

// ModelMini is for a row. It is drawn at twice its size and set down to half, as the disks of one unit have no room in 8 px.
// One higher than a row stands narrower, so that its shape is still its own; what stands in no unit has its kind's picture.
export function ModelMini({ kind, u }: { kind: string; u?: number | null }) {
  const has = stands(kind, u);
  const high = has ? Math.min(HIGH, Math.max(9, Math.round(WIDE * RATIO * u))) : 0;
  const wide = has ? Math.min(WIDE, Math.round(high / (RATIO * u))) : 0;
  const a = has ? frontOf(kind, u, wide * 2 - 16, high * 2 - 4) : null;
  return (
    <span data-drawing aria-hidden="true" className="flex w-[92px] flex-none items-center justify-center">
      {a ? (
        <span className="cabinet flex">
          <svg width={wide} height={high} viewBox={`0 0 ${wide * 2} ${high * 2}`} className="block">
            <path d={`M0 0h${wide * 2}v${high * 2}h${-wide * 2}Z`} style={{ fill: "var(--line-2)" }} />
            <path d={`M2 2h${wide * 2 - 4}v${high * 2 - 4}h${4 - wide * 2}Z`} style={{ fill: "var(--face)" }} />
            <g transform="translate(8 2)">
              <path d={a.cut} style={{ fill: "var(--cut)" }} />
              <path d={a.rim} style={{ fill: "var(--rim)" }} />
            </g>
          </svg>
        </span>
      ) : (
        <KindIcon kind={kind} plain className="text-ink-3" />
      )}
    </span>
  );
}

// ModelFace is as wide as what it is in, up to a height.
export function ModelFace({ kind, u, outlets, high = 120 }: { kind: string; u?: number | null; outlets?: number | null; high?: number }) {
  const [box, width] = useWidth<HTMLDivElement>();
  if (!stands(kind, u)) return null;
  const h = Math.round(Math.min(high, Math.max(26, width * RATIO * u)));
  return (
    <div ref={box} data-drawing aria-hidden="true" className="cabinet w-full">
      {width > 0 && (
        <div className="face flex items-center justify-center rounded-[1px] border border-line-2" style={{ height: h, boxShadow: "inset 5px 0 0 var(--rail), inset -5px 0 0 var(--rail)" }}>
          <Front kind={kind} u={u} w={width - 22} h={h - 2} outlets={outlets} />
        </div>
      )}
    </div>
  );
}
