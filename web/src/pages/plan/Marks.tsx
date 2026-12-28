// What editing draws over the plan: the thing about to be put down, the handles of the one
// picked, the lines that show what is in line, the distances to what stands next to it, and the
// tape measure. All of it in screen pixels over the drawing, so that a step of the pointer
// redraws these few marks and not the hall under them.
import { useRef, useState } from "react";
import { useT } from "../../i18n";
import { handleAt, handles, lengthText, type Gap, type Guide, type Handle, type Point } from "../../lib/draw";
import { millimetres } from "../../lib/dims";
import type { Box, View } from "../../lib/floor";
import { textWidth } from "../../lib/text";
import { linkPath, notesApart } from "./links";
import { runs, type Ghost } from "./tools";

const crisp = (v: number) => Math.round(v) + 0.5;

// The way the pointer shows a side or corner can be pulled.
const cursors: Record<Handle, string> = { nw: "nwse-resize", se: "nwse-resize", ne: "nesw-resize", sw: "nesw-resize", n: "ns-resize", s: "ns-resize", e: "ew-resize", w: "ew-resize" };

// handlesFor are the handles one thing gets: a wall, a tray and an arrow are pulled by their two
// ends, a door by its
// corners, as it stays square; what is small on the screen by its corners only, since handles
// closer than they are wide cannot be told apart.
export function handlesFor(kind: string, b: Box, s: number): Handle[] {
  if (runs(kind)) return b.w >= b.d ? ["w", "e"] : ["n", "s"];
  if (kind === "door") return ["nw", "ne", "se", "sw"];
  return handles.filter((h) => h.length === 2 || ((h === "n" || h === "s" ? b.w : b.d) * s >= 44));
}

// noteOf is where the length of a gap is written: in the middle of its line, or beside it where the line is too
// short, and never over the wall at either side. None where there is no line to speak of.
function noteOf(g: Gap, view: View, wide: number): Point | null {
  const at = (p: Point) => ({ x: view.tx + p.x * view.s, y: view.ty + p.y * view.s });
  const [a, b] = [at(g.from), at(g.to)];
  const flat = g.side === "left" || g.side === "right";
  const long = Math.abs(flat ? b.x - a.x : b.y - a.y);
  if (long < 6) return null;
  const half = textWidth(lengthText(g.mm), 6.6) / 2 + 6;
  const fits = long >= (flat ? 2 * half + 8 : 26);
  const x = flat || fits ? (a.x + b.x) / 2 : a.x + half + 6;
  const [lo, hi] = [view.tx + half + 2, view.tx + wide * view.s - half - 2];
  return { x: hi > lo ? Math.min(Math.max(x, lo), hi) : x, y: flat && !fits ? a.y - 16 : (a.y + b.y) / 2 };
}

// GapField is the length of a gap as it is typed, on the plan where it is read: Enter moves what is picked, Escape
// leaves it.
export function GapField({ gap, view, wide, onSet, onDone }: { gap: Gap; view: View; wide: number; onSet: (mm: number) => void; onDone: () => void }) {
  const { t } = useT();
  const [text, setText] = useState(String(gap.mm));
  const left = useRef(false);
  const at = noteOf(gap, view, wide);
  if (!at) return null;
  const mm = Number(text.replace(/[,\s]/g, "").replace(/mm$/i, "") || NaN);
  const done = (take: boolean) => {
    // Taken away as it is done, the field is left once more.
    if (left.current) return;
    left.current = true;
    if (take && Number.isFinite(mm) && mm >= 0) onSet(Math.round(mm));
    onDone();
  };
  return (
    <input
      className="field mono absolute h-7 w-[84px] -translate-x-1/2 -translate-y-1/2 px-2 text-center"
      style={{ left: at.x, top: at.y }}
      autoFocus
      inputMode="numeric"
      aria-label={t("plan.gap")}
      aria-invalid={!(mm >= 0)}
      value={text}
      onFocus={(e) => e.currentTarget.select()}
      onChange={(e) => setText(e.target.value)}
      onBlur={() => done(true)}
      onPointerDown={(e) => e.stopPropagation()}
      onDoubleClick={(e) => e.stopPropagation()}
      onKeyDown={(e) => {
        e.stopPropagation();
        if (e.key === "Enter" || e.key === "Escape") done(e.key === "Enter");
      }}
    />
  );
}

// Note is a few words on a plate of their own, with an edge of the paper round it, so that they
// read over anything: over a row of racks the plate alone ran into their names.
function Note({ x, y, children, onPress, touch }: { x: number; y: number; children: string; onPress?: () => void; touch?: boolean }) {
  const w = Math.round(textWidth(children, 6.6) + 12);
  return (
    <g
      {...(onPress
        ? {
            className: "pl-note",
            // Its press is not one on the floor under it, which would let go of what is picked.
            onPointerDown: (e: React.PointerEvent) => e.stopPropagation(),
            onDoubleClick: (e: React.MouseEvent) => e.stopPropagation(),
            onClick: onPress,
          }
        : { style: { pointerEvents: "none" } })}
    >
      {onPress && touch && <rect x={x - w / 2 - 8} y={y - 20} width={w + 16} height={40} fill="transparent" />}
      <rect x={crisp(x - w / 2)} y={crisp(y - 9)} width={w} height={18} style={{ fill: "var(--ink)", stroke: "var(--panel)", strokeWidth: 1 }} />
      <text className="mono" x={crisp(x - w / 2) + w / 2} y={crisp(y - 9) + 13} textAnchor="middle" style={{ fill: "var(--panel)", fontSize: 11, fontWeight: 500 }}>
        {children}
      </text>
    </g>
  );
}

// CableLines are the cables of the rack picked, a line to each rack of the room they go to, as
// thick as there are many and with their number where more than one goes.
export function CableLines({ view, from, to }: { view: View; from: { box: Box; rotation: number }; to: { key: string; box: Box; rotation: number; count: number; planned: boolean }[] }) {
  const seen = ({ box: b, rotation }: { box: Box; rotation: number }) => ({ box: { x: view.tx + b.x * view.s, y: view.ty + b.y * view.s, w: b.w * view.s, d: b.d * view.s }, rotation });
  const lines = to.map((l) => ({ ...l, ...linkPath(seen(from), seen(l), 5) }));
  const accent = "var(--page-accent)";
  return (
    <g data-cables="" style={{ pointerEvents: "none" }}>
      {lines.map((l) => {
        const wide = Math.min(4, 1.5 + Math.log2(l.count) * 0.5);
        return (
          <g key={l.key} data-to={l.key}>
            <path d={l.d} style={{ fill: "none", stroke: "var(--panel)", strokeWidth: wide + 2 }} />
            <path d={l.d} style={{ fill: "none", stroke: accent, strokeWidth: wide, strokeDasharray: l.planned ? "6 4" : undefined }} />
            {[l.from, l.to].map((p, n) => (
              <circle key={n} cx={p.x} cy={p.y} r={3.5} style={{ fill: accent, stroke: "var(--panel)", strokeWidth: 1.5 }} />
            ))}
          </g>
        );
      })}
      {/* The numbers over all the lines. One cable is the line itself. */}
      {notesApart(lines.filter((l) => l.count > 1), 22, 20).map((l) => <Note key={l.key} x={l.note.x} y={l.note.y}>{String(l.count)}</Note>)}
    </g>
  );
}

export function Marks({
  view,
  ghost,
  guides,
  gaps,
  wide,
  typing,
  onType,
  around,
  pull,
  sized,
  tape,
  touch,
}: {
  view: View;
  ghost: Ghost | null;
  guides: Guide[];
  gaps: Gap[];
  // wide is the room's width, past which no length is written. typing is the side whose length is being typed, and
  // onType what a press on one does.
  wide: number;
  typing?: Gap["side"];
  onType?: (side: Gap["side"]) => void;
  // around is the box about several things picked, drawn so that what moves together is seen.
  around: Box | null;
  // pull is the thing whose handles are shown.
  pull: { box: Box; kind: string } | null;
  // sized is the box being resized or drawn, whose size is written by it.
  sized: Box | null;
  tape: { a: Point; b: Point } | null;
  // touch makes the handles as big as a fingertip needs.
  touch: boolean;
}) {
  const X = (mm: number) => view.tx + mm * view.s;
  const Y = (mm: number) => view.ty + mm * view.s;
  const rect = (b: Box) => ({ x: crisp(X(b.x)), y: crisp(Y(b.y)), width: Math.max(1, Math.round(b.w * view.s)), height: Math.max(1, Math.round(b.d * view.s)) });
  const boxes = ghost ? [...ghost.racks.map((r) => r.box), ...(ghost.thing ? [ghost.thing.box] : [])] : [];
  const tone = ghost?.over ? "var(--bad-dot)" : "var(--accent)";
  return (
    <g data-marks="">
      {/* What would be put down: washed in the accent, in red over something that stands there. */}
      {boxes.map((b, i) => (
        <rect key={`g${i}`} {...rect(b)} style={{ fill: `color-mix(in oklab, ${tone} 26%, transparent)`, stroke: tone, strokeWidth: 1.5, pointerEvents: "none" }} />
      ))}
      {ghost?.racks.map((r) => {
        // The side the front will be on, as the racks themselves show it.
        const { x, y, width, height } = rect(r.box);
        const at = { 0: [x, y + height - 1.5, width, 3], 90: [x, y, 3, height], 180: [x, y, width, 3], 270: [x + width - 2, y, 3, height] }[r.rotation as 0 | 90 | 180 | 270];
        return <rect key={`f${r.name}`} x={at[0]} y={at[1]} width={at[2]} height={at[3]} style={{ fill: tone, pointerEvents: "none" }} />;
      })}
      {ghost?.racks.map((r) => {
        const { x, y, width, height } = rect(r.box);
        if (width < textWidth(r.name, 6.6) + 4 || height < 16) return null;
        return (
          <text key={`n${r.name}`} className="mono" x={x + width / 2} y={y + height / 2 + 4} textAnchor="middle" style={{ fill: "var(--ink)", fontSize: 11, fontWeight: 500, paintOrder: "stroke", stroke: "var(--panel)", strokeWidth: 3, strokeLinejoin: "round", pointerEvents: "none" }}>
            {r.name}
          </text>
        );
      })}

      {around && <rect {...rect(around)} style={{ fill: "none", stroke: "var(--accent)", strokeDasharray: "4 3", pointerEvents: "none" }} />}

      {/* What is in line with what, a little past both. */}
      {guides.map((g, i) =>
        g.axis === "x" ? (
          <line key={`l${i}`} x1={crisp(X(g.at))} x2={crisp(X(g.at))} y1={Y(g.from) - 8} y2={Y(g.to) + 8} style={{ stroke: "var(--accent)", pointerEvents: "none" }} />
        ) : (
          <line key={`l${i}`} y1={crisp(Y(g.at))} y2={crisp(Y(g.at))} x1={X(g.from) - 8} x2={X(g.to) + 8} style={{ stroke: "var(--accent)", pointerEvents: "none" }} />
        ),
      )}

      {/* The free floor on each side, as a draughtsman writes it: a line with a tick at either
          end and the length in its middle, or beside it where the line is too short. */}
      {gaps.map((g) => {
        const x1 = X(g.from.x);
        const y1 = Y(g.from.y);
        const x2 = X(g.to.x);
        const y2 = Y(g.to.y);
        const flat = g.side === "left" || g.side === "right";
        const at = noteOf(g, view, wide);
        if (!at) return null;
        const style = { stroke: "var(--ink-2)", pointerEvents: "none" } as const;
        return (
          <g key={g.side} data-gap={g.side}>
            {flat ? (
              <path d={`M${x1} ${crisp(y1)}H${x2}M${crisp(x1)} ${y1 - 4}V${y1 + 5}M${crisp(x2)} ${y1 - 4}V${y1 + 5}`} style={style} fill="none" />
            ) : (
              <path d={`M${crisp(x1)} ${y1}V${y2}M${x1 - 4} ${crisp(y1)}H${x1 + 5}M${x1 - 4} ${crisp(y2)}H${x1 + 5}`} style={style} fill="none" />
            )}
            {typing !== g.side && (
              <Note x={at.x} y={at.y} touch={touch} onPress={onType && (() => onType(g.side))}>
                {lengthText(g.mm)}
              </Note>
            )}
          </g>
        );
      })}

      {sized && (
        <Note x={X(sized.x + sized.w / 2)} y={Y(sized.y + sized.d) + 16}>
          {`${millimetres(sized.w)} × ${lengthText(sized.d)}`}
        </Note>
      )}

      {tape && (
        <g style={{ pointerEvents: "none" }}>
          <line x1={X(tape.a.x)} y1={Y(tape.a.y)} x2={X(tape.b.x)} y2={Y(tape.b.y)} style={{ stroke: "var(--panel)", strokeWidth: 4 }} />
          <line x1={X(tape.a.x)} y1={Y(tape.a.y)} x2={X(tape.b.x)} y2={Y(tape.b.y)} style={{ stroke: "var(--ink)", strokeWidth: 1.5 }} />
          {[tape.a, tape.b].map((p, i) => (
            <circle key={i} cx={X(p.x)} cy={Y(p.y)} r={3.5} style={{ fill: "var(--panel)", stroke: "var(--ink)", strokeWidth: 1.5 }} />
          ))}
          <Note x={(X(tape.a.x) + X(tape.b.x)) / 2} y={(Y(tape.a.y) + Y(tape.b.y)) / 2}>
            {lengthText(Math.hypot(tape.b.x - tape.a.x, tape.b.y - tape.a.y))}
          </Note>
        </g>
      )}

      {pull &&
        handlesFor(pull.kind, pull.box, view.s).map((h) => {
          const p = handleAt(pull.box, h);
          const x = X(p.x);
          const y = Y(p.y);
          const r = touch ? 14 : 8;
          return (
            <g key={h} data-handle={h} style={{ cursor: cursors[h] }}>
              {/* What takes the press is bigger than what is seen. */}
              <rect x={x - r} y={y - r} width={2 * r} height={2 * r} style={{ fill: "transparent" }} />
              <rect x={crisp(x) - 4} y={crisp(y) - 4} width={8} height={8} style={{ fill: "var(--panel)", stroke: "var(--accent)", strokeWidth: 1.5 }} />
            </g>
          );
        })}
    </g>
  );
}
