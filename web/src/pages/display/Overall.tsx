// All of it at a glance: the four figures, the wall of the racks, what else needs a look, and the issues.
import { useState } from "react";
import type { S } from "../../api/client";
import { HealthDot } from "../../components/Health";
import { Figure } from "../../components/Mini";
import { Wall, useWall } from "../../components/Wall";
import { useT } from "../../i18n";
import { attentionOf, calmOf, tone } from "../dashboard/attention";
import { Vitals } from "../dashboard/Vitals";
import { Big } from "./Big";
import { Issues } from "./Issues";

export function Overall({ o, me, rooms, racks, issues, tall }: { o: S["Overview"]; me: S["Me"]; rooms: S["Room"][]; racks: S["Rack"][]; issues: { items: S["Issue"][]; total: number }; tall: boolean }) {
  return (
    <div className={`grid h-full gap-5 ${tall ? "grid-rows-[minmax(0,3fr)_minmax(0,2fr)]" : "grid-cols-[minmax(0,19fr)_minmax(0,10fr)]"}`}>
      <div className="flex min-h-0 min-w-0 flex-col gap-5">
        {/* As large as leaves the four in one line. */}
        <Big by={tall ? 1.23 : 1.36} className={`flex-none ${tall ? "h-[188px]" : "h-[207px]"}`}>
          {() => <Vitals o={o} racks={racks} />}
        </Big>
        <Racks rooms={rooms} racks={racks} />
        <More o={o} me={me} />
      </div>
      <Issues items={issues.items} total={issues.total} />
    </div>
  );
}

// Racks is the wall, by the health of the devices. Where not all of the rooms go into it, those are there that have the most
// wrong in them, in their order, and how many others there are is said.
function Racks({ rooms: all, racks }: { rooms: S["Room"][]; racks: S["Rack"][] }) {
  const { t } = useT();
  const devices = useWall(undefined, racks.length > 0).data?.items ?? [];
  const has = all.filter((r) => racks.some((k) => k.room_id === r.id));
  const of = `${has.map((r) => r.id)} ${racks.length} ${window.innerWidth} ${window.innerHeight}`;
  const [most, setMost] = useState({ of: "", n: 0 });
  const n = most.of === of ? most.n : has.length;
  const worst = new Map(has.map((r) => [r.id, 0]));
  const roomOf = new Map(racks.map((k) => [k.id, k.room_id]));
  for (const d of devices) {
    const room = roomOf.get(d.rack_id);
    if (room !== undefined && (d.health === "critical" || d.health === "warning")) worst.set(room, (worst.get(room) ?? 0) + (d.health === "critical" ? 1000 : 1));
  }
  const first = new Set([...has].sort((a, b) => worst.get(b.id)! - worst.get(a.id)!).slice(0, n).map((r) => r.id));
  const rooms = has.filter((r) => first.has(r.id));
  return (
    <section className="panel flex min-h-0 flex-1 flex-col px-7 pb-6">
      <div className="flex h-[68px] flex-none items-center justify-between gap-6">
        <h2 className="text-[22px]">{t("overview.rooms")}</h2>
        {n < has.length && <span className="text-[18px] text-ink-2">{t("display.racks.more", { n: has.length - n })}</span>}
      </div>
      <Big by={1.5} className="flex-1" onOver={(times) => n > 1 && setMost({ of, n: Math.max(1, Math.min(n - 1, Math.ceil(n / times))) })}>
        {({ h }) => (racks.length ? <Wall rooms={rooms} racks={racks.filter((k) => first.has(k.room_id))} devices={devices} by="health" high={h} loose /> : <p className="text-ink-2">{t("overview.no_racks")}</p>)}
      </Big>
    </section>
  );
}

// More is what needs a look besides the issues, a number each.
function More({ o, me }: { o: S["Overview"]; me: S["Me"] }) {
  const { t } = useT();
  const list = attentionOf(o, me);
  const seen = o.collected > 0 || o.failing > 0;
  const rest = list.filter(({ key }) => key !== "overview.critical" && key !== "overview.warning").slice(0, 5);
  return (
    <section className="panel flex h-[136px] flex-none overflow-hidden">
      {rest.length === 0 ? (
        <p className="flex flex-1 items-center justify-center gap-4 px-7 text-[20px] text-ink-2">
          {calmOf(list, seen) && (
            <span className="display-mark">
              <span className="dot dot-ok" />
            </span>
          )}
          {t(seen ? "overview.calm.short" : "overview.nothing_seen")}
        </p>
      ) : (
        rest.map(({ n, key }) => (
          <div key={key} className="flex min-w-0 flex-1 flex-col gap-1.5 border-r border-line-soft px-7 pt-5 last:border-r-0">
            <span className="flex items-center gap-4">
              <span className="display-mark">{key === "overview.warning" ? <HealthDot state="warning" /> : <span className={`dot ${tone(key)}`} />}</span>
              <Figure value={n} className="text-[36px] leading-10!" />
            </span>
            <span className="line-clamp-2 text-[17px] leading-6 text-ink-2">{t(`${key}.tile`)}</span>
          </div>
        ))
      )}
    </section>
  );
}
