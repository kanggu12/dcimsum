// The machines as their operating systems say they are: how they are spread over each measure, each of them in its rack, and
// those that have the most to do.
import type { S } from "../../api/client";
import { useT } from "../../i18n";
import type { RoomNames } from "../../lib/rooms";
import { Figures, pct, Racks, useMeasured, waitsFor } from "../monitor/Systems";
import { useSize } from "../../lib/size";
import { Big } from "./Big";
import { slat } from "../../lib/slat";

const nothing = () => {};
const ROW = 64;

export function MonitorScene({ rows, limits, rooms, tall }: { rows: S["SystemRow"][]; limits: (key: string) => number | undefined; rooms: RoomNames; tall: boolean }) {
  const { t } = useT();
  const of = useMeasured(rows, limits, rooms);
  const [box, { h }] = useSize<HTMLOListElement>();
  const most = Math.max(1, Math.floor(h / ROW));
  const high = Math.max(ROW, Math.min(76, Math.floor(h / most)));
  return (
    <div className="flex h-full flex-col gap-5">
      <Big by={tall ? 1.14 : 1.42} className={`flex-none ${tall ? "h-[220px]" : "h-[272px]"}`}>
        {() => <Figures of={of} brief={tall} />}
      </Big>
      <div className={`grid min-h-0 flex-1 gap-5 ${tall ? "grid-rows-[minmax(0,1fr)_minmax(0,1fr)]" : "grid-cols-[minmax(0,19fr)_minmax(0,10fr)]"}`}>
        <section className="panel flex min-h-0 min-w-0 flex-col">
          <h2 className="flex h-[68px] flex-none items-center px-7 text-[22px]">{t("monitor.os.each", { what: t(`monitor.os.${of.m}`) })}</h2>
          {/* As large as all of it goes into the pane. */}
          <div className="flex min-h-0 flex-1 border-t border-line-soft px-7 py-6">
            <Big by={2} least={0.4} className="flex-1">
              {() => <Racks bare halls={of.halls} value={of.value} shade={of.shade} onOver={nothing} onOpen={nothing} />}
            </Big>
          </div>
        </section>
        <section className="panel flex min-h-0 min-w-0 flex-col">
          <h2 className="flex h-[68px] flex-none items-center px-7 text-[22px]">{t("monitor.ranked")}</h2>
          <ol ref={box} className="min-h-0 flex-1 overflow-hidden border-t border-line-soft">
            {of.ranked.slice(0, most).map((r) => {
              const v = of.value(r)!;
              return (
                <li key={r.id} className="grid grid-cols-[minmax(0,1fr)_auto] content-center gap-x-4 gap-y-1.5 border-b border-line-soft px-7 last:border-b-0" style={{ height: high }}>
                  <span className="flex min-w-0 items-baseline gap-3">
                    <span className="truncate text-[22px] font-semibold">{r.name}</span>
                    <span className="mono flex-none text-[18px] text-ink-3">{of.m === "disk" ? r.disk_mount : of.m === "wait" ? t(`trends.wait.${waitsFor(r)}`) : of.placeOf(r)}</span>
                  </span>
                  <span className="text-[22px] font-medium tabular-nums">{pct(v)}</span>
                  <span data-drawing aria-hidden="true" className="track col-span-2 block h-2">
                    <span className="block h-full [transition:width_600ms_var(--glide)]" style={{ width: slat(v), background: of.shade(Math.max(45, v)).css }} />
                  </span>
                </li>
              );
            })}
          </ol>
        </section>
      </div>
    </div>
  );
}
