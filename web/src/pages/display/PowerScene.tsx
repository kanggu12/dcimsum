// The power of everything: the last day of it with the air at the racks, and the racks that come nearest to what each may draw.
import { useQuery } from "@tanstack/react-query";
import { ask } from "../../api/ask";
import type { S } from "../../api/client";
import { useT } from "../../i18n";
import { kwText } from "../../lib/facts";
import { Lately } from "../dashboard/DayOfPower";
import { useSize } from "../../lib/size";
import { Big } from "./Big";
import { slat } from "../../lib/slat";

export function PowerScene({ rooms, racks, tall }: { rooms: S["Room"][]; racks: S["Rack"][]; tall: boolean }) {
  const chain = useQuery(ask.chain()).data;
  const { t, locale } = useT();
  const [box, { w, h }] = useSize<HTMLUListElement>();
  const ROW = 58;
  const cols = w > 1200 ? 2 : 1;
  const near = (chain?.racks ?? [])
    .filter((r) => r.load_w != null)
    .map((r) => ({ ...r, share: r.budget_w ? (100 * r.load_w!) / r.budget_w : null }))
    .sort((a, b) => (b.share ?? -1) - (a.share ?? -1) || b.load_w! - a.load_w!);
  const rows = Math.max(1, Math.floor(h / ROW));
  const high = Math.max(ROW, Math.floor(h / rows));
  const shown = near.slice(0, rows * cols);
  const most = Math.max(1, ...near.map((r) => r.load_w!));
  return (
    <div className="grid h-full grid-rows-[minmax(0,5fr)_minmax(0,4fr)] gap-5">
      {/* On a screen that stands upright what the graphs are of takes two lines. */}
      <Big by={1.4}>{({ h }) => <Lately rooms={rooms} racks={racks} high={h - (tall ? 28 : 0)} />}</Big>
      <section className="panel flex min-h-0 flex-col">
        <h2 className="flex h-[68px] flex-none items-center px-7 text-[22px]">{t("overview.heaviest")}</h2>
        <ul ref={box} className="grid min-h-0 flex-1 grid-flow-col content-start gap-x-14 overflow-hidden border-t border-line-soft px-7" style={{ gridTemplateRows: `repeat(${rows}, ${high}px)`, gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))` }}>
          {shown.map((r, i) => {
            const over = r.share != null && r.share > 100;
            return (
              // The last of a column has no line of its own: it lay on the edge of the pane.
              <li key={r.rack_id} className={`grid grid-cols-[minmax(0,170px)_minmax(0,1fr)_190px] items-center gap-x-5 border-line-soft ${i % rows === rows - 1 || i === shown.length - 1 ? "" : "border-b"}`}>
                <span className="truncate text-[19px]">
                  {rooms.length > 1 && <span className="mr-2 text-ink-3">{r.room_name}</span>}
                  <span className="mono text-[19px] font-semibold">{r.rack_name}</span>
                </span>
                <span data-drawing aria-hidden="true" className="track block h-4">
                  <span className="block h-full [transition:width_600ms_var(--glide)]" style={{ width: slat(r.share ?? (100 * r.load_w!) / most), background: over ? "var(--bad-dot)" : "var(--watt)" }} />
                </span>
                <span className={`text-right text-[19px] tabular-nums ${over ? "text-bad" : ""}`}>
                  {kwText(locale, r.load_w!)}
                  {r.budget_w ? ` / ${kwText(locale, r.budget_w)}` : ""} kW
                </span>
              </li>
            );
          })}
        </ul>
      </section>
    </div>
  );
}
