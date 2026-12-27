// A room as it stands, turning slowly, and beside it which racks have something wrong. What turns it is the graphics card:
// where there is none it stands still.
import { useQuery } from "@tanstack/react-query";
import { useEffect, useMemo, useRef, useState } from "react";
import { ask } from "../../api/ask";
import type { S } from "../../api/client";
import { HealthDot } from "../../components/Health";
import { Figure } from "../../components/Mini";
import { useT } from "../../i18n";
import { blank, drawn, type Item } from "../../lib/draft";
import { numberText } from "../../lib/facts";
import { useHeat } from "../../lib/heat";
import { calm } from "../../lib/motion";
import { inOrder } from "../../lib/text";
import { look, rackStats, rackTrouble, slatsOf } from "../plan/paint";
import { camHome, Plan3D, type Cam, type Hand } from "../plan/Plan3D";
import { unitsByObject, usePlant } from "../plan/plant";
import { useSize } from "./Big";

const asLaid = (i: Item) => i.pos;
const nothing = () => {};
const none = new Set<string>();
const apart = new Map<string, readonly string[]>();
// How far it turns to either side, and how long there and back takes, in degrees and ms.
const SWAY = 26;
const PERIOD = 80_000;

export function RoomScene({ id, tall }: { id: number; tall: boolean }) {
  const room = useQuery(ask.room(id)).data;
  const racks = useQuery(ask.racksIn(id)).data?.items;
  const counted = useQuery(ask.racksCounted()).data?.items;
  const objects = useQuery(ask.objectsIn(id)).data?.items;
  const devices = useQuery(ask.devicesIn(id)).data?.items;
  const plant = usePlant(id).data?.items;
  const heat = useHeat();
  const items = useMemo(() => (racks && objects ? drawn(racks, objects, blank, room?.name) : []), [racks, objects, room?.name]);
  const stats = useMemo(() => rackStats(devices ?? [], racks ?? []), [devices, racks]);
  const looks = useMemo(() => new Map((racks ?? []).map((r) => [r.id, look("health", r, stats.get(r.id), [], null, heat)])), [racks, stats, heat]);
  const slats = useMemo(() => new Map((racks ?? []).map((r) => [r.id, slatsOf("health", r.height_u, stats.get(r.id)?.devices ?? [], [], 1, heat, r.taken)])), [racks, stats, heat]);
  const units = useMemo(() => unitsByObject(plant, objects), [plant, objects]);
  const [box, { w, h }] = useSize<HTMLDivElement>();
  const [cam, setCam] = useState<Cam>(camHome);
  const hand = useRef<Hand | null>(null);
  // Every second frame of it is enough for so slow a turn.
  useEffect(() => {
    if (calm()) return;
    const begun = performance.now();
    let odd = false;
    let frame = requestAnimationFrame(function next(now) {
      frame = requestAnimationFrame(next);
      odd = !odd;
      if (odd || !box.current?.querySelector("[data-lit]")) return;
      setCam({ ...camHome, yaw: camHome.yaw + SWAY * Math.sin((2 * Math.PI * (now - begun)) / PERIOD) });
    });
    return () => cancelAnimationFrame(frame);
  }, [id, box]);
  const ready = room && racks && objects && devices;
  return (
    <div className={`grid h-full gap-5 ${tall ? "grid-rows-[minmax(0,3fr)_minmax(0,2fr)]" : "grid-cols-[minmax(0,19fr)_minmax(0,8fr)]"}`}>
      <div ref={box} className="relative min-h-0 min-w-0 overflow-hidden">
        {ready && w > 0 && (
          <Plan3D
            key={id}
            room={room}
            items={items}
            posOf={asLaid}
            looks={looks}
            slats={slats}
            spot={null}
            selected={none}
            clashes={apart}
            width={w}
            height={h}
            left={0}
            top={12}
            bottom={12}
            maxZoom={1}
            cam={cam}
            setCam={setCam}
            hand={hand}
            onPick={nothing}
            onHover={nothing}
            onOpen={nothing}
            onMenu={nothing}
            onNotes={nothing}
            plant={units}
          />
        )}
      </div>
      <Beside racks={(counted ?? []).filter((r) => r.room_id === id)} />
    </div>
  );
}

// Beside is what the racks of the room come to, and those with something wrong.
function Beside({ racks }: { racks: S["Rack"][] }) {
  const { t, locale } = useT();
  const [box, { h }] = useSize<HTMLUListElement>();
  const watts = racks.reduce((a, r) => a + (r.stats?.power_w ?? 0), 0);
  const inlet = racks.reduce<number | null>((a, r) => (r.stats?.inlet_max_c != null && (a === null || r.stats.inlet_max_c > a) ? r.stats.inlet_max_c : a), null);
  const [used, all] = [racks.reduce((a, r) => a + r.used_u, 0), racks.reduce((a, r) => a + r.height_u, 0)];
  const wrong = racks
    .filter((r) => rackTrouble(r))
    .sort((a, b) => Number(rackTrouble(b) === "critical") - Number(rackTrouble(a) === "critical") || (b.stats?.critical ?? 0) - (a.stats?.critical ?? 0) || (b.stats?.warning ?? 0) - (a.stats?.warning ?? 0) || inOrder(a.name, b.name));
  const ROW = 62;
  const most = Math.max(1, Math.floor(h / ROW));
  const shown = wrong.slice(0, most);
  const high = Math.max(ROW, Math.min(72, Math.floor(h / most)));
  const figure = (label: string, value: React.ReactNode) => (
    <div className="flex min-w-0 flex-1 flex-col gap-1 border-r border-line-soft px-6 py-5 last:border-r-0">
      <span className="truncate text-[17px] text-ink-2">{label}</span>
      {value}
    </div>
  );
  const big = "text-[32px] leading-10!";
  return (
    <div className="flex min-h-0 min-w-0 flex-col gap-5">
      <section className="panel flex flex-none">
        {figure(t("place.power"), watts > 0 ? <Figure value={watts / 1000} unit="kW" digits={1} className={big} /> : <span className="text-[32px] leading-10 text-ink-3">-</span>)}
        {figure(t("place.inlet"), inlet !== null ? <Figure value={inlet} unit="°C" digits={1} className={big} /> : <span className="text-[32px] leading-10 text-ink-3">-</span>)}
        {figure(t("overview.space"), all > 0 ? <Figure value={Math.round((100 * used) / all)} unit="%" className={big} /> : <span className="text-[32px] leading-10 text-ink-3">-</span>)}
      </section>
      <section className="panel flex min-h-0 flex-1 flex-col">
        <div className="flex h-[68px] flex-none items-center gap-4 px-7">
          <h2 className="text-[22px]">{t("display.racks")}</h2>
          {wrong.length > shown.length && h > 0 && <span className="ml-auto text-[18px] text-ink-3">{t("overview.issues.more", { n: wrong.length - shown.length })}</span>}
        </div>
        <ul ref={box} className="min-h-0 flex-1 overflow-hidden border-t border-line-soft">
          {wrong.length === 0 && (
            <li className="flex h-full items-center justify-center gap-4 text-[20px] text-ink-2">
              <span className="display-mark">
                <span className="dot dot-ok" />
              </span>
              {t("display.racks.none")}
            </li>
          )}
          {shown.map((r) => (
            <li key={r.id} className="grid grid-cols-[92px_72px_72px_minmax(0,1fr)] items-center gap-x-3 border-b border-line-soft px-7" style={{ height: high }}>
              <span className="mono truncate text-[21px] font-semibold">{r.name}</span>
              {(["critical", "warning"] as const).map((level) => {
                const n = r.stats?.[level] ?? 0;
                return (
                  <span key={level} className="flex items-center gap-3 text-[20px] font-medium tabular-nums">
                    {n > 0 && (
                      <>
                        <span className="display-mark">
                          <HealthDot state={level} />
                        </span>
                        {n}
                      </>
                    )}
                  </span>
                );
              })}
              <span className="text-right text-[18px] text-ink-2 tabular-nums">{r.stats?.power_w != null && `${numberText(locale, r.stats.power_w / 1000, 1)} kW`}</span>
            </li>
          ))}
        </ul>
      </section>
    </div>
  );
}
