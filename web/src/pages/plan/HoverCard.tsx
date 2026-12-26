// The card of what the pointer rests on: a rack's numbers without opening its panel, which picks
// it and moves the plan aside. It takes no press and goes with the first move off the thing.
// Nothing of it on a touch screen, where a press picks.
import { useEffect, useLayoutEffect, useRef, useState, type ReactNode, type RefObject } from "react";
import { Status } from "../../components/Bits";
import { useT } from "../../i18n";
import { kwText } from "../../lib/facts";
import { BAR } from "../../lib/bar";
import type { Item } from "../../lib/draft";
import { inkOf, toneOf, useHeat } from "../../lib/heat";
import { tooHeavy, weightText } from "../../lib/weight";
import { nameOf } from "./Drawing";
import { rackState, type RackStats } from "./paint";

// How long the pointer rests before the card comes: less, and it flickered over every rack on the
// way across the hall.
const REST = 280;
// How often it is looked again where nothing was found, and until when: the pointer does not move any more, and what lay over
// the plan as it came to rest, a list that was closing or a page still coming in, kept the card away for good.
const AGAIN = 160;
const LONGEST = 1600;

// keyAt is what is drawn at a point of the window. about is the card of it, null for none.
export function HoverCard({ area, keyAt, about }: { area: RefObject<HTMLElement | null>; keyAt: (x: number, y: number) => string | null; about: (key: string) => ReactNode }) {
  const [at, setAt] = useState<{ key: string; x: number; y: number } | null>(null);
  const card = useRef<HTMLDivElement>(null);
  const [place, setPlace] = useState<{ left: number; top: number } | null>(null);
  // Read when the pointer has come to rest, so that the listeners stand once.
  const find = useRef(keyAt);
  find.current = keyAt;
  useEffect(() => {
    const el = area.current;
    if (!el) return;
    let timer = 0;
    let on: string | null = null;
    // The last place that is known of the pointer at all.
    let last = { x: NaN, y: NaN };
    const away = () => {
      window.clearTimeout(timer);
      if (on !== null) setAt(null);
      on = null;
    };
    // Where the pointer was moved to last, and null once something was pressed, turned or typed: the plan goes on under it then,
    // and what comes to lie under a pointer that nobody moved is not asked about.
    let moved: { x: number; y: number } | null = null;
    const over = (e: PointerEvent) => void (moved?.x === e.clientX && moved.y === e.clientY && move(e));
    const acts = () => {
      moved = null;
      away();
    };
    const move = (e: PointerEvent) => {
      // A browser may tell of a move as the plan goes on under a pointer that stands still.
      if (e.type === "pointermove") {
        if (moved === null && last.x === e.clientX && last.y === e.clientY) return;
        moved = last = { x: e.clientX, y: e.clientY };
      }
      window.clearTimeout(timer);
      // Over a button of the toolbar or while something is dragged there is nothing to tell.
      if (e.pointerType !== "mouse" || e.buttons || !(e.target as Element).closest?.("[data-drawing], svg[role=img]")) return away();
      const { clientX: x, clientY: y } = e;
      if (on !== null) {
        if (find.current(x, y) !== on) away();
        else return;
      }
      const look = (rested: number) => {
        on = find.current(x, y);
        setAt(on === null ? null : { key: on, x, y });
        if (on === null && rested < LONGEST) timer = window.setTimeout(() => look(rested + AGAIN), AGAIN);
      };
      timer = window.setTimeout(() => look(REST), REST);
    };
    el.addEventListener("pointermove", move);
    // Uncovered again the plan is told that the pointer is over it, and of no move.
    el.addEventListener("pointerover", over);
    el.addEventListener("pointerleave", away);
    for (const act of ["pointerdown", "wheel"]) el.addEventListener(act, acts, { passive: true });
    window.addEventListener("keydown", acts);
    return () => {
      window.clearTimeout(timer);
      el.removeEventListener("pointermove", move);
      el.removeEventListener("pointerover", over);
      el.removeEventListener("pointerleave", away);
      for (const act of ["pointerdown", "wheel"]) el.removeEventListener(act, acts);
      window.removeEventListener("keydown", acts);
    };
  }, [area]);
  const body = at ? about(at.key) : null;
  const shown = !!body;
  // Beside the pointer, and on its other side where the window ends.
  useLayoutEffect(() => {
    if (!at || !card.current) return setPlace(null);
    const { width, height } = card.current.getBoundingClientRect();
    setPlace({
      left: at.x + 16 + width > window.innerWidth - 8 ? at.x - 12 - width : at.x + 16,
      top: at.y + 16 + height > window.innerHeight - 8 ? Math.max(BAR + 8, at.y - 12 - height) : at.y + 16,
    });
  }, [at, shown]);
  if (!at || !body) return null;
  return (
    <div
      ref={card}
      role="tooltip"
      data-hover-card=""
      className="panel pointer-events-none fixed z-30 w-[228px] rounded-[var(--r-md)] px-3 py-2.5"
      style={{ left: place?.left ?? 0, top: place?.top ?? 0, visibility: place ? undefined : "hidden", boxShadow: "var(--shadow)" }}
    >
      {body}
    </div>
  );
}

// About is what the card says of a thing: of a rack its state and its numbers, as far as anything
// was read of them, and of the rest what it is and its size.
export function About({ item, stats }: { item: Item; stats?: RackStats }) {
  const { t, locale } = useT();
  const heat = useHeat();
  const r = item.rack;
  const rows: [string, ReactNode][] = r
    ? [
        [t("plan.rack.units"), `${r.used_u} / ${r.height_u} U`],
        [t("rack.vital.reserved"), r.reserved_u > 0 ? `${r.reserved_u} U` : null],
        [t("plan.rack.devices"), r.devices],
        [t("teams.one"), r.team?.name ?? null],
        // What the rack is painted by, where a device in it is worse off than the rack is said to be.
        [t("plan.rack.worst"), rackState(r.status, stats?.worst) !== (r.status ?? "active") ? <Status status={rackState(r.status, stats?.worst)} /> : null],
        [t("plan.rack.critical"), stats?.critical ? <span className="text-bad">{stats.critical}</span> : null],
        [t("plan.rack.warning"), stats?.warning ? <span className="text-warn">{stats.warning}</span> : null],
        [t("plan.rack.drift"), stats?.drift ? <span className="text-warn">{stats.drift}</span> : null],
        [
          t("plan.rack.power"),
          stats?.watts != null ? (
            <span className={r.power_budget_w && stats.watts > r.power_budget_w ? "text-bad" : undefined}>
              {kwText(locale, stats.watts)}
              {r.power_budget_w ? ` / ${kwText(locale, r.power_budget_w)}` : ""} kW
            </span>
          ) : null,
        ],
        [
          t("rack.weight"),
          // Where some have no weight the number is the least it can be, and is written so.
          stats?.kg != null ? (
            <span className={tooHeavy(stats.kg, r.max_weight_kg) ? "text-bad" : undefined}>
              {weightText(locale, stats, r.max_weight_kg)}
            </span>
          ) : null,
        ],
        [t("plan.rack.unweighed"), stats?.kg != null && stats.unweighed > 0 ? stats.unweighed : null],
        [t("plan.rack.inlet"), stats?.inlet != null ? <span className={inkOf(toneOf(stats.inlet, heat))}>{Math.round(stats.inlet)} °C</span> : null],
      ]
    : [[t("plan.size"), t("plan.mm", { w: item.size.w, d: item.size.d })]];
  return (
    <>
      <div className="flex items-baseline justify-between gap-3">
        <span className={`min-w-0 truncate font-semibold ${r ? "mono" : ""}`}>{nameOf(item, t)}</span>
        <span className="flex-none text-ink-2">{r ? r.status && r.status !== "active" ? <Status status={r.status} /> : null : item.obj!.label ? t(`plan.obj.${item.obj!.kind}`) : null}</span>
      </div>
      <dl className="mt-2 grid grid-cols-[1fr_auto] gap-x-4 gap-y-1">
        {rows
          .filter(([, v]) => v !== null)
          .map(([k, v]) => (
            <div key={k} className="contents">
              <dt className="text-ink-2">{k}</dt>
              <dd className="text-right">{v}</dd>
            </div>
          ))}
      </dl>
    </>
  );
}
