// A rack face drawn as it stands: the unit scale (unit 1 at the bottom), the devices as plates
// as tall as they are, half-width devices in their half, the far end of full-depth devices seen
// from the other face, free units hatched, and overlaps outlined in red. Big on the rack's page,
// where a plate can be dragged to another unit and a free unit opens the form to add a device
// there; small and still in the plan's side panel. On a phone the long runs of free units fold.
import { ChevronsUpDown } from "lucide-react";
import { useMemo, useRef, useState, type PointerEvent as ReactPointerEvent } from "react";
import type { S } from "../api/client";
import { useT } from "../i18n";
import { plateRect, type Face, type Plate, type RackFit } from "../lib/rackfit";
import { PowerDot, StatusDot } from "./Bits";

// grab is which unit of the plate the pointer holds, counted down from its top unit.
type Drag = { id: number; startY: number; grab: number; du: number; moved: boolean };

export function Elevation({
  height,
  fit,
  devices,
  face,
  uh,
  compact = false,
  scale = "left",
  fold = false,
  pending,
  onPick,
  onAdd,
  onMove,
}: {
  height: number;
  fit: RackFit;
  devices: Map<number, S["Device"]>;
  face: Face;
  // uh is the height of one unit in pixels.
  uh: number;
  // compact is the small drawing: names only where they fit, nothing to press.
  compact?: boolean;
  scale?: "left" | "right" | "none";
  // fold draws each run of three or more units free on both faces as one row that says so, and
  // opens when pressed: on a phone a rack's first screen was 21 empty units.
  fold?: boolean;
  // pending is a device being moved, drawn where it is going until the server answers.
  pending?: { id: number; position: number } | null;
  onPick?: (d: S["Device"]) => void;
  onAdd?: (u: number, face: Face) => void;
  onMove?: (d: S["Device"], position: number) => void;
}) {
  const { t } = useT();
  const [drag, setDrag] = useState<Drag | null>(null);
  const [hover, setHover] = useState<number | null>(null);
  const dragRef = useRef<Drag | null>(null);
  // The units, for where the pointer is in them.
  const rails = useRef<HTMLDivElement>(null);
  const [opened, setOpened] = useState<Set<number>>(new Set());
  const plates = fit[face];
  const free = fit.free[face];
  // The folded runs, top unit first. Free on both faces, so that a front and a rear drawn side
  // by side fold the same units and stay level.
  const runs = useMemo(() => {
    const out: { top: number; bottom: number }[] = [];
    if (!fold) return out;
    let top = 0;
    for (let u = height; u >= 0; u--) {
      const empty = u >= 1 && fit.free.front.has(u) && fit.free.rear.has(u);
      if (empty && !top) top = u;
      if (!empty && top) {
        if (top - u >= 3 && !opened.has(u + 1)) out.push({ top, bottom: u + 1 });
        top = 0;
      }
    }
    return out;
  }, [fold, height, fit, opened]);
  // Where each unit's row starts, from the top: one row per unit, one per folded run.
  const rows = useMemo(() => {
    const y: number[] = new Array(height + 1).fill(0);
    let at = 0;
    for (let u = height; u >= 1; ) {
      const r = runs.find((x) => x.top === u);
      for (let v = u; v >= (r ? r.bottom : u); v--) y[v] = at;
      at += uh;
      u = r ? r.bottom - 1 : u - 1;
    }
    return { y, h: at };
  }, [runs, height, uh]);
  // yOf is the top of unit u's row; a device that runs over the top of the rack goes on up.
  const yOf = (u: number) => (u > height ? -(u - height) * uh : rows.y[Math.max(1, u)]!);
  const folded = (u: number) => runs.some((r) => u <= r.top && u >= r.bottom);
  // unitAt is the unit whose row is at y pixels from the top of the units: in a folded run, the
  // run's top unit. Above the rack it counts on up, below it on down, for the clamp to stop.
  const unitAt = (y: number) => {
    if (y < 0) return height + Math.ceil(-y / uh);
    for (let u = height; u >= 1; u--) if (y < rows.y[u]! + uh) return u;
    return -Math.floor((y - rows.h) / uh);
  };
  // pointerY is where the pointer is, from the top of the units.
  const pointerY = (e: ReactPointerEvent) => e.clientY - (rails.current?.getBoundingClientRect().top ?? 0);
  const h = rows.h;
  // Unit numbers on every unit when there is room, else every fifth.
  const every = uh >= 13 ? 1 : 5;

  const down = (e: ReactPointerEvent, p: Plate) => {
    if (compact || e.button !== 0) return;
    // A plate's own units are never folded, so the row under the pointer is one of them.
    const grab = Math.max(0, Math.min(p.top - p.bottom, p.top - unitAt(pointerY(e))));
    const d: Drag = { id: p.id, startY: e.clientY, grab, du: 0, moved: false };
    dragRef.current = d;
    setDrag(d);
    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
  };
  const move = (e: ReactPointerEvent, p: Plate) => {
    const d = dragRef.current;
    if (!d || d.id !== p.id || !onMove || !p.mounted) return;
    const dy = e.clientY - d.startY;
    // A few pixels of wobble on a click is not a move.
    const moved = d.moved || Math.abs(dy) > 4;
    // The unit under the pointer, read off the rows as they are drawn, and the plate held by the
    // same unit as when it was picked up. Counting pixels as units moved the plate half as far as
    // the pointer once a folded run (one row for many units) was between them, and dropped it
    // where it had not been drawn.
    let du = unitAt(pointerY(e)) + d.grab - p.top;
    du = Math.max(1 - p.bottom, Math.min(height - p.top, du));
    // A folded run the plate would cover opens, so that what it lands on is drawn as units: the
    // plate drawn over a folded row hid the row and said nothing of the units under it. The rows
    // above an opened run stay where they are, so the pointer stays on the unit it was over.
    const opening = runs.filter((r) => r.bottom <= p.top + du && r.top >= p.bottom + du);
    if (moved && opening.length) setOpened((o) => new Set([...o, ...opening.map((r) => r.bottom)]));
    if (du !== d.du || moved !== d.moved) {
      const next = { ...d, du, moved };
      dragRef.current = next;
      setDrag(next);
    }
  };
  const up = (p: Plate) => {
    const d = dragRef.current;
    dragRef.current = null;
    setDrag(null);
    if (!d || d.id !== p.id) return;
    const dev = devices.get(p.id);
    if (!dev) return;
    if (d.moved && d.du !== 0 && onMove && p.mounted && dev.position_u != null) onMove(dev, dev.position_u + d.du);
    else if (!d.moved) onPick?.(dev);
  };

  const scaleCol = scale !== "none" && (
    <div className="relative w-7 flex-none select-none" style={{ height: h }} aria-hidden="true">
      {Array.from({ length: height }, (_, i) => height - i).map((u) =>
        (u === 1 || u % every === 0) && !folded(u) ? (
          <div
            key={u}
            className={`mono absolute inset-x-0 text-[10.5px] leading-none text-ink-3 ${scale === "left" ? "pr-1.5 text-right" : "pl-1.5 text-left"}`}
            style={{ top: yOf(u) + uh / 2 - 5 }}
          >
            {u}
          </div>
        ) : null,
      )}
    </div>
  );

  // data-drawing: the rack drawn to scale; each device stands where its units put it, so the
  // layout checks (test/ui) leave the drawing out.
  return (
    <div data-drawing className="flex items-start">
      {scale === "left" && scaleCol}
      <div
        className="cabinet relative min-w-0 flex-1 rounded-xs border border-black/60"
        style={{
          // The cabinet stands on the desk: its own shadow, a lit top edge on its frame.
          boxShadow: "inset 0 1px 0 var(--rail-edge), 0 1px 2px rgb(0 0 0 / 0.25), 0 8px 24px -10px rgb(0 0 0 / 0.45)",
          // The frame: two rails of metal, a mounting hole at the middle of each unit.
          backgroundColor: "var(--rail)",
          backgroundImage: `radial-gradient(circle at 3px ${uh / 2}px, var(--rail-hole) 1px, transparent 1.6px), radial-gradient(circle at calc(100% - 3px) ${uh / 2}px, var(--rail-hole) 1px, transparent 1.6px)`,
          backgroundSize: `100% ${uh}px`,
          backgroundRepeat: "repeat-y",
        }}
        onPointerLeave={() => setHover(null)}
      >
        {/* The rails: a strip each side, as on a real frame; between them the units. */}
        <div
          ref={rails}
          className="relative mx-[6px] border-x border-black/50"
          style={{
            height: h,
            // Free units: the dark of the bay, a faint hatch and a hairline between units.
            backgroundColor: "var(--bay)",
            backgroundImage: `repeating-linear-gradient(to bottom, transparent 0 ${uh - 1}px, rgb(255 255 255 / 0.05) ${uh - 1}px ${uh}px), repeating-linear-gradient(135deg, rgb(255 255 255 / 0.045) 0 1px, transparent 1px 6px)`,
          }}
        >
          {runs.map((r) => (
            <button
              key={`run-${r.bottom}`}
              type="button"
              className="absolute inset-x-0 z-[1] flex items-center gap-2 bg-[var(--panel)] px-2 text-left text-xs text-ink-3 transition-colors duration-100 hover:text-ink"
              style={{ top: yOf(r.top), height: uh - 1 }}
              onClick={() => setOpened(new Set(opened).add(r.bottom))}
              title={t("rack.unfold")}
            >
              <span className="mono">
                U{r.bottom}-U{r.top}
              </span>
              <span className="flex-1">{t("rack.folded", { n: r.top - r.bottom + 1 })}</span>
              <ChevronsUpDown size={12} />
            </button>
          ))}
          {onAdd &&
            !compact &&
            [...free].filter((u) => !folded(u)).map((u) => (
              <button
                key={`free-${u}`}
                type="button"
                className={`absolute inset-x-0 flex items-center gap-2 px-2 text-left text-xs transition-colors duration-100 ${hover === u ? "bg-[var(--accent-soft)] text-accent" : "text-transparent"}`}
                style={{ top: yOf(u), height: uh }}
                onPointerEnter={() => setHover(u)}
                onFocus={() => setHover(u)}
                onBlur={() => setHover(null)}
                onClick={() => onAdd(u, face)}
                aria-label={t("rack.add_at", { u })}
              >
                <span className="mono">+ U{u}</span>
                <span>{t("rack.add_here")}</span>
              </button>
            ))}
          {plates.map((p) => {
            const d = devices.get(p.id);
            if (!d) return null;
            const r = plateRect(p, height, uh, 100);
            const moving = drag?.id === p.id && drag.moved && p.mounted;
            const shift = moving ? drag!.du : pending?.id === p.id ? pending.position - (d.position_u ?? 0) : 0;
            const top = yOf(p.top + shift);
            const tall = r.h >= uh * 2;
            const named = !compact || r.h >= 11;
            const tone = p.overlap || p.above ? "border-[var(--bad-dot)] border-[1.5px]" : p.mounted ? "border-line-2" : "border-dashed border-line-2";
            return (
              <div
                key={`${p.id}-${p.mounted}`}
                role={compact ? undefined : "button"}
                tabIndex={compact ? undefined : 0}
                title={
                  p.overlap
                    ? t("rack.overlap_with", { name: d.name })
                    : p.above
                      ? t("rack.above", { name: d.name })
                      : p.mounted
                        ? d.name
                        : t("rack.from_behind", { name: d.name })
                }
                className={`absolute flex overflow-hidden rounded-[1px] border ${tone} ${
                  p.mounted ? "face" : "bg-[color-mix(in_oklab,var(--panel)_55%,transparent)]"
                } ${compact ? "" : "cursor-grab hover:border-[color-mix(in_oklab,var(--line-2),var(--ink)_30%)] focus-visible:outline-2"} ${
                  moving ? "z-10 cursor-grabbing outline-2 outline-[var(--accent)]" : ""
                } ${pending?.id === p.id ? "opacity-70" : ""}`}
                style={{
                  left: `${r.x}%`,
                  width: `${r.w}%`,
                  top: top + 1,
                  height: r.h - 1,
                  // A front plate: its ears at both ends, where it is screwed to the rails, and a lit
                  // top edge.
                  boxShadow: p.mounted ? `inset ${compact ? 3 : 4}px 0 0 var(--face-ear), inset -${compact ? 3 : 4}px 0 0 var(--face-ear), inset 0 1px 0 var(--face-edge), var(--ground)` : undefined,
                  // Half-hidden: the far end of a device is behind the one mounted on this face.
                }}
                onPointerDown={(e) => down(e, p)}
                onPointerMove={(e) => move(e, p)}
                onPointerUp={() => up(p)}
                onPointerCancel={() => (dragRef.current = null, setDrag(null))}
                onKeyDown={(e) => {
                  if (e.key === "Enter" && !compact) onPick?.(d);
                }}
              >
                {named && (
                  <div className={`flex min-w-0 flex-1 gap-2 ${compact ? "items-center px-1" : "px-2"} ${tall && !compact ? "items-start pt-[3px]" : "items-center"}`}>
                    {p.mounted && !compact && (
                      <span className="flex h-4 flex-none items-center">
                        <StatusDot status={d.status} />
                      </span>
                    )}
                    {compact && p.mounted && <span className={`dot led-${d.status} !h-[6px] !w-[6px]`} />}
                    <div className="min-w-0 flex-1">
                      <div className={`truncate ${compact ? "text-[11px] leading-[14px]" : "leading-4 font-medium"} ${p.mounted ? "" : "text-ink-3"}`}>{d.name}</div>
                      {tall && !compact && r.h >= uh * 2 && p.mounted && (
                        <div className="truncate text-xs leading-4 text-ink-3">{d.observed.model || d.recorded_model}</div>
                      )}
                    </div>
                    {p.mounted && !compact && r.w > 40 && (
                      <span className="flex h-4 flex-none items-center gap-2">
                        <PowerDot state={d.observed.power_state} />
                        <span className="mono w-8 text-right text-[11px] text-ink-3">U{d.position_u}</span>
                      </span>
                    )}
                  </div>
                )}
              </div>
            );
          })}
          {drag?.moved &&
            (() => {
              const p = plates.find((x) => x.id === drag.id && x.mounted);
              const d = p && devices.get(p.id);
              if (!p || !d) return null;
              return (
                <div
                  className="mono pointer-events-none absolute right-1 z-20 rounded-xs bg-[var(--ink)] px-1.5 text-[11px] leading-5 text-[var(--panel)]"
                  style={{ top: yOf(p.top + drag.du) + 2 }}
                >
                  U{(d.position_u ?? 0) + drag.du}
                </div>
              );
            })()}
        </div>
      </div>
      {scale === "right" && scaleCol}
    </div>
  );
}
