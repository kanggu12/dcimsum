// A room as it stands, turning slowly, and beside it the open issues in it. What turns it is the graphics card:
// where there is none it stands still.
import { useQuery } from "@tanstack/react-query";
import { useEffect, useMemo, useRef, useState } from "react";
import { ask } from "../../api/ask";
import type { S } from "../../api/client";
import { Figure } from "../../components/Mini";
import { useT } from "../../i18n";
import { blank, drawn, type Item } from "../../lib/draft";
import { useHeat } from "../../lib/heat";
import { calm } from "../../lib/motion";
import { look, rackStats, slatsOf } from "../plan/paint";
import { camHome, Plan3D, type Cam, type Hand } from "../plan/Plan3D";
import { unitsByObject, usePlant } from "../plan/plant";
import { useSize } from "../../lib/size";
import { Issues } from "./Issues";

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
            letters={1.8}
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
      <Beside room={id} racks={(counted ?? []).filter((r) => r.room_id === id)} />
    </div>
  );
}

// Beside is what the racks of the room come to, and the open issues in it.
function Beside({ room, racks }: { room: number; racks: S["Rack"][] }) {
  const { t } = useT();
  const issues = useQuery(ask.issues({ state: "open", acked: "no", room, limit: 40 })).data;
  // Those of all rooms are there already: until this room's have come, the ones of them that are of it.
  const front = useQuery(ask.front()).data?.items.filter((i) => i.room_id === room);
  const watts = racks.reduce((a, r) => a + (r.stats?.power_w ?? 0), 0);
  const inlet = racks.reduce<number | null>((a, r) => (r.stats?.inlet_max_c != null && (a === null || r.stats.inlet_max_c > a) ? r.stats.inlet_max_c : a), null);
  const [used, all] = [racks.reduce((a, r) => a + r.used_u, 0), racks.reduce((a, r) => a + r.height_u, 0)];
  const figure = (label: string, value: number | null, unit: string, digits = 0) => (
    <div className="flex min-w-0 flex-1 flex-col gap-1.5 border-r border-line-soft px-6 py-5 last:border-r-0">
      <span className="truncate text-[17px] text-ink-2">{label}</span>
      {value === null ? <span className="readout text-[32px] leading-8 text-ink-3">-</span> : <Figure value={value} unit={unit} digits={digits} className="text-[32px]" />}
    </div>
  );
  return (
    <div className="flex min-h-0 min-w-0 flex-col gap-5">
      <section className="panel flex flex-none">
        {figure(t("place.power"), watts > 0 ? watts / 1000 : null, "kW", 1)}
        {figure(t("place.inlet"), inlet, "°C", 1)}
        {figure(t("overview.space"), all > 0 ? Math.round((100 * used) / all) : null, "%")}
      </section>
      <div className="grid min-h-0 flex-1">
        <Issues of={issues ?? (front?.length ? { items: front, total: front.length } : undefined)} />
      </div>
    </div>
  );
}
