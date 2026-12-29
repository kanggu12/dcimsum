// What the racks of the plan are painted by, in words: the chooser, a line for each kind of rack
// with how many there are, the scale of a measure, and the switch of what is in sight. It is a card
// at the left where the room leaves the space, as the drawing is then as tall as the window lets
// it be, and a bar along the foot of the window where it does not. Pointing at a line makes the
// other racks step back, and a press keeps them there.
import type { Ref } from "react";
import { HATCH, KEPT_LINE } from "../../components/Elevation";
import { Combo } from "../../components/Fields";
import { SkText } from "../../components/Skeleton";
import { useT } from "../../i18n";
import { numberText, withUnit } from "../../lib/facts";
import type { Heat } from "../../lib/heat";
import { heatOf, shadeOf } from "../../lib/hues";
import { LayerSwitch } from "./Layers";
import type { Layer } from "./layers";
import { COLD, paints, topOf, type LegendRow, type Paint } from "./paint";
import { Swatch } from "./RackTop";
import { useTeams } from "../../components/Teams";

// KEY is how wide the card is, with the space to its left and right.
export const KEY = 244;
// What the strip of shortcuts takes of the drawing at its foot, with 12 px under it and over it; and with the legend on it.
export const STRIP = 60;
export const UNDER = STRIP + 56;

export function Legend({
  aside,
  top,
  narrow,
  within,
  box,
  racks,
  paint,
  onPaint,
  rows,
  waiting,
  failed,
  notes,
  reserved,
  heat,
  densest,
  pinned,
  onPoint,
  onPin,
  there,
  hidden,
  onHide,
}: {
  aside: boolean;
  top: number;
  narrow: boolean;
  // within is how wide it is at the most where it stands under the tools and beside the drawing.
  within?: number;
  box: Ref<HTMLDivElement>;
  // racks is whether there is any: a room without one has nothing to paint.
  racks: boolean;
  paint: Paint;
  onPaint: (p: Paint) => void;
  rows: LegendRow[];
  waiting: boolean;
  failed: boolean;
  notes: string[];
  // reserved is how many units of the room's racks are, for what the hatched ones are.
  reserved: number;
  heat: Heat;
  densest: number;
  pinned: string | null;
  onPoint: (key: string | null) => void;
  onPin: (key: string) => void;
  there: ReadonlySet<Layer>;
  hidden: ReadonlySet<Layer>;
  onHide: (l: Layer, hide: boolean) => void;
}) {
  const { t } = useT();
  const teamed = !!useTeams().data?.items.length;
  const layers = <LayerSwitch there={there} hidden={hidden} onHide={onHide} />;
  const chooser = (
    <Combo label={t("plan.paint")} value={paint} onChange={onPaint} options={paints.filter((p) => p !== "team" || teamed || paint === "team").map((p) => ({ value: p, label: t(`plan.paint.by.${p}`) }))} />
  );
  const lines = rows.map((r) => r.devices ? (
    // No rack is of it, and so there is none to show.
    <span key={r.key} className={`flex items-center gap-2 whitespace-nowrap text-ink-2 ${aside ? "h-8" : "h-7"}`}>
      <Swatch row={r} />
      <span className={aside ? "min-w-0 flex-1 truncate" : ""}>{r.label}</span>
      <span className="text-ink-3">{t("plan.legend.devices", { n: r.devices })}</span>
    </span>
  ) : (
    <button
      key={r.key}
      type="button"
      // Lined up with the field over them in the card; close together in the bar.
      className={`flex items-center gap-2 text-left whitespace-nowrap text-ink-2 hover:text-ink aria-pressed:text-ink ${aside ? "-mx-2 h-8 px-2 hover:bg-[var(--hover)] aria-pressed:bg-[var(--press)]" : "h-7 aria-pressed:underline aria-pressed:decoration-2 aria-pressed:underline-offset-4"}`}
      aria-pressed={pinned === r.key}
      onClick={() => onPin(r.key)}
      // By a pointer that moves: one that rests where the list over it has just closed points at
      // nothing, and the plan went dim.
      onPointerMove={(e) => e.pointerType === "mouse" && (e.movementX !== 0 || e.movementY !== 0) && onPoint(r.key)}
      onPointerLeave={() => onPoint(null)}
      onFocus={(e) => e.currentTarget.matches(":focus-visible") && onPoint(r.key)}
      onBlur={() => onPoint(null)}
    >
      <Swatch row={r} />
      <span className={aside ? "min-w-0 flex-1 truncate" : ""}>{r.label}</span>
      <span className="font-medium text-ink tabular-nums">{r.count}</span>
    </button>
  ));
  // The hatched units, which are no colour of any kind of rack.
  const hatched = reserved > 0 && (
    <span className={`flex items-center gap-2 whitespace-nowrap text-ink-2 ${aside ? "h-8" : "h-7"}`}>
      <span className="cabinet inline-block h-[18px] w-[13px] flex-none border" style={{ borderColor: KEPT_LINE, backgroundColor: "var(--bay)", backgroundImage: HATCH }} aria-hidden="true" />
      <span className={aside ? "min-w-0 flex-1 truncate" : ""}>{t("rack.legend.reserved")}</span>
      <span className="font-medium text-ink tabular-nums">{reserved} U</span>
    </span>
  );
  // Until the devices have come there is nothing to count: counted then, every rack was one
  // without devices.
  const body = failed ? <span className="text-ink-3">{t("plan.legend.no_devices")}</span> : waiting ? <SkText w={180} /> : lines;
  const scale = !waiting && !failed && <Scale paint={paint} heat={heat} densest={densest} wide={aside} />;
  if (aside)
    return (
      <div ref={box} data-legend="" className="glass absolute left-3 flex flex-col gap-3 overflow-y-auto rounded-[var(--r-lg)] p-3.5 select-none" style={{ top, width: KEY - 24, maxHeight: `calc(100% - ${top + 48}px)`, background: "var(--glass-strong)" }}>
        {racks && (
          <>
            <div className="flex flex-col gap-1.5">
              <span className="text-xs text-ink-2">{t("plan.paint")}</span>
              {chooser}
            </div>
            <div className="flex flex-col">
              {body}
              {hatched}
            </div>
            {scale}
            {notes.length > 0 && !waiting && (
              <div className="flex flex-col gap-1 border-t border-line pt-2.5 text-xs text-ink-2">
                {notes.map((n) => (
                  <span key={n}>{n}</span>
                ))}
              </div>
            )}
          </>
        )}
        {/* Its sign and its words under the swatches and their words. */}
        <div className="-mb-1.5 -ml-1.5">{layers}</div>
      </div>
    );
  return (
    <div
      ref={box}
      data-legend=""
      // 14 px between entries and a 150 px chooser, so that the whole legend keeps one line beside
      // the open side panel at 1280. Editing on a phone that lies on its side it is one line, to be pushed along: in two it
      // left the drawing half of its height.
      className={`glass absolute left-3 flex flex-wrap items-center [scrollbar-width:none] [&>*]:flex-none ${within ? "overflow-y-auto" : "[@media(max-height:480px)]:flex-nowrap [@media(max-height:480px)]:overflow-x-auto [@media(max-height:480px)]:py-1.5"} gap-x-3.5 gap-y-1.5 rounded-[var(--r-lg)] px-3 py-2.5 select-none ${narrow ? "bottom-3" : "bottom-15"}`}
      // The strong glass: the racks' colours under it read as stains through the light one.
      style={{ maxWidth: within ?? "calc(100% - 24px)", maxHeight: within && `calc(100% - ${top + 12}px)`, background: "var(--glass-strong)" }}
    >
      {racks && (
        <>
          <div className="flex items-center gap-2">
            {/* One inset for the whole legend, so a line it wraps onto starts under this word. */}
            <span className="text-ink-2">{t("plan.paint")}</span>
            <div className="w-[150px]">{chooser}</div>
          </div>
          {body}
          {hatched}
          {scale}
        </>
      )}
      {/* A button without edges: its words end where the legend does, or begin where its lines do. */}
      <div className="-mx-1.5">{layers}</div>
      {/* What the numbers are, last: where one line is too short it is this that goes to the next, and not the button alone. */}
      {racks &&
        !waiting &&
        notes.map((n) => (
          <span key={n} className="whitespace-nowrap text-ink-2">
            {n}
          </span>
        ))}
    </div>
  );
}

// Scale is the colours of a measure from its least to its most, as the slats of the racks have
// them: of the air up to where it is critical, and of power and weight up to the densest machine of
// the room.
function Scale({ paint, heat, densest, wide }: { paint: Paint; heat: Heat; densest: number; wide: boolean }) {
  const { t, locale } = useT();
  if (paint !== "temp" && ((paint !== "power" && paint !== "weight") || densest <= 0)) return null;
  const n = wide ? 24 : 14;
  const top = topOf(heat);
  const css = (k: number) => (paint === "temp" ? heatOf(COLD + ((top - COLD) * k) / (n - 1), { low: COLD, ...heat }).css : shadeOf(paint === "weight" ? "steel" : "watt", k / (n - 1)).css);
  const [from, to] = paint === "temp" ? [withUnit(locale, COLD, "celsius"), withUnit(locale, top, "celsius")] : ["0", paint === "weight" ? t("plan.legend.kg_per_u", { n: numberText(locale, densest, 1) }) : t("plan.legend.per_u", { n: Math.round(densest) })];
  const cells = (
    <svg width={wide ? "100%" : 84} height={10} viewBox={`0 0 ${n * 4 - 1} 10`} preserveAspectRatio="none" className="cabinet" aria-hidden="true">
      {Array.from({ length: n }, (_, k) => (
        <rect key={k} x={k * 4} width={3} height={10} style={{ fill: css(k) }} />
      ))}
    </svg>
  );
  if (wide)
    return (
      <div className="flex flex-col gap-1">
        {cells}
        <div className="flex justify-between text-xs text-ink-2 tabular-nums">
          <span>{from}</span>
          <span>{to}</span>
        </div>
      </div>
    );
  return (
    <span className="flex items-center gap-2 text-xs whitespace-nowrap text-ink-2 tabular-nums">
      {from}
      {cells}
      {to}
    </span>
  );
}
