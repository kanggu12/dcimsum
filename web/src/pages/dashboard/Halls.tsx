// The wall of every rack, on which what is wrong is seen where it stands.
import { useMemo, useState } from "react";
import type { S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { useWidth } from "../../components/Chart";
import { Combo, Segmented } from "../../components/Fields";
import { useWall, Wall, WallKey } from "../../components/Wall";
import { useT } from "../../i18n";
import { keep, recall } from "../../lib/keep";
import { highOf, measures, roomsOf, sizeOf, type Measure } from "../../lib/wall";
import { rackTrouble } from "../plan/paint";

type Rack = S["Rack"];
// With more racks than this the wall shows one room at a time: all of a large site on one page is
// a texture and not a picture.
const WALL = 120;
// What of its pane is not the wall: the head, and the room over and under it.
export const OVER = 74;

// Halls is the wall of racks with the ways to look at it. What was looked at last is kept. high is how high its pane is to be,
// which its racks are drawn for; with more of them than go into that it is higher.
export function Halls({ rooms, racks, high }: { rooms: S["Room"][]; racks: Rack[]; high?: number }) {
  const { t } = useT();
  const [by, setByState] = useState<Measure>(() => measures.find((m) => m === recall("wall")) ?? "health");
  const setBy = (m: Measure) => {
    setByState(m);
    keep("wall", m);
  };
  const withRacks = rooms.filter((r) => racks.some((k) => k.room_id === r.id));
  // So it does where all of them are higher than the window leaves room for.
  const [box, width] = useWidth<HTMLDivElement>();
  const tight = useMemo(() => {
    if (!high || !width || withRacks.length < 2) return false;
    const halls = roomsOf(rooms, racks);
    const size = sizeOf(width, halls, high - OVER);
    return highOf(halls, size) > (high - OVER) * 1.1;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [rooms, racks, width, high]);
  const one = (racks.length > WALL || tight) && withRacks.length > 1;
  // One room at a time on a large site: the one with the worst in it first.
  const worst = useMemo(() => {
    const bad = (id: number) => racks.filter((r) => r.room_id === id).reduce((a, r) => a + (rackTrouble(r) === "critical" ? 100 : rackTrouble(r) ? 1 : 0), 0);
    return [...withRacks].sort((a, b) => bad(b.id) - bad(a.id))[0]?.id ?? 0;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [racks, rooms]);
  const [picked, setPicked] = useState(0);
  const room = one ? (withRacks.some((r) => r.id === picked) ? picked : worst) : 0;
  const wall = useWall(room || undefined, racks.length > 0);
  const devices = wall.data?.items ?? [];
  return (
    <section className="panel min-w-0 max-lg:order-1" style={{ minHeight: high }}>
      <div className="pane-head flex-wrap gap-x-6 gap-y-2 max-sm:pt-3 sm:gap-y-1 sm:py-3">
        <h2>{t("overview.rooms")}</h2>
        {racks.length > 0 && (
          <>
            {one && (
              <span className="w-[200px]">
                <Combo value={room} onChange={setPicked} options={withRacks.map((r) => ({ value: r.id, label: r.name, text: r.name, hint: t("overview.room_racks", { n: r.racks }) }))} />
              </span>
            )}
            <Segmented<Measure> value={by} onChange={setBy} label={t("wall.by")} options={measures.map((m) => ({ value: m, label: t(`wall.${m}`) }))} />
            <span className="sm:ml-auto">
              <WallKey by={by} devices={devices} room={room || undefined} others={racks.some((r) => r.taken?.length && (!room || r.room_id === room))} />
            </span>
          </>
        )}
      </div>
      <div className="px-4 pt-1 pb-4 max-sm:pb-[18px] sm:px-5">
        <div ref={box} />
        {wall.error && !wall.data ? (
          <ErrorNote error={wall.error} retry={() => wall.refetch()} />
        ) : rooms.length === 0 ? (
          <p className="text-ink-2">{t("overview.no_rooms")}</p>
        ) : racks.length === 0 ? (
          <p className="text-ink-2">{t("overview.no_racks")}</p>
        ) : (
          <Wall rooms={room ? rooms.filter((r) => r.id === room) : rooms} racks={racks} devices={devices} by={by} high={high && high - OVER} />
        )}
      </div>
    </section>
  );
}
