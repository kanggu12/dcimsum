// A room in the middle of the screen, turning slowly all the way round. Over the racks that something is wrong with stands a
// sign with the name of each, and when one of them has a new critical issue the view goes up to it, stays, and goes back. What
// turns it is the graphics card: where there is none it stands still, and is drawn once at the rack and once as it was.
import { useQuery } from "@tanstack/react-query";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { ask } from "../../api/ask";
import type { S } from "../../api/client";
import { useT } from "../../i18n";
import { blank, drawn, type Item } from "../../lib/draft";
import { kwText } from "../../lib/facts";
import { footprint } from "../../lib/floor";
import { useHeat } from "../../lib/heat";
import { calm } from "../../lib/motion";
import { useSize } from "../../lib/size";
import { look, rackStats, slatsOf } from "../plan/paint";
import { camHome, Plan3D, type Cam, type Hand, type Where } from "../plan/Plan3D";
import { unitsByObject, usePlant } from "../plan/plant";
import { between, closeTo, inWay, ROUND, round, step } from "./orbit";

const asLaid = (i: Item) => i.pos;
const nothing = () => {};
const LOOKED_AT = "looked at";
const none = new Set<string>();
const apart = new Map<string, readonly string[]>();
// As many racks have a sign as can be told apart, the worst of them; how high over its top a sign stands at least, and how far
// one is from the next.
const SIGNS = 6;
const HIGH = 34;
const ROW = 38;
const GAP = 8;

// How much of the view at a rack is under the card that tells of it.
const CARD = 190;
type Goal = { id: number; key: string; close: Cam };

// at is the rack that the view goes up to, for as long as it is given.
export function HallStage({ id, at, by, tall }: { id: number; at?: number | null; by: number; tall?: boolean }) {
  const { t, locale } = useT();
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
  // At a rack the others step back, and those that stand before it are seen through.
  const [near, setNear] = useState<number | null>(null);
  const shown = useMemo(() => {
    const it = items.find((i) => i.rack && i.rack.id === near);
    if (!it) return { looks, slats, spot: null };
    const box = footprint(it.pos, it.size);
    const through = items.filter((i) => i.rack && i !== it && inWay(box, it.pos.rotation, footprint(i.pos, i.size))).map((i) => i.id);
    return {
      looks: new Map([...looks].map(([k, l]) => [k, k === it.id ? { ...l, key: LOOKED_AT } : through.includes(k) ? { key: "through", dashed: true } : l])),
      slats: new Map([...slats].filter(([k]) => !through.includes(k))),
      spot: LOOKED_AT,
    };
  }, [items, near, looks, slats]);
  const ill = useMemo(() => signsOf(racks ?? [], devices ?? [], at).filter((r) => near === null || r.id === near), [racks, devices, at, near]);

  const [box, { w, h }] = useSize<HTMLDivElement>();
  const [cam, setCam] = useState<Cam>(() => round(camHome.yaw));
  const hand = useRef<Hand | null>(null);
  const over = useRef<HTMLDivElement>(null);
  const signs = useRef<{ key: string; el: HTMLElement; wide: number }[]>([]);
  const drawnAt = useRef<Where | null>(null);
  const target = at != null ? items.find((i) => i.rack?.id === at) : undefined;
  const goal = useRef<Goal | null>(null);
  goal.current = target && room ? { id: target.id, key: target.key, close: closeTo(target.pos.rotation, room) } : null;

  // How far round it is, and how far on the way to the rack it is or was last at.
  const stage = useRef<HTMLDivElement>(null);
  const now = useRef({ yaw: camHome.yaw, share: 0, last: null as Goal | null });
  const size = useRef("");
  size.current = `${w} ${h}`;
  const set = useCallback(() => {
    const n = now.current;
    const far = round(n.yaw);
    const near = n.share > 0 && n.last && hand.current;
    setCam(near ? between(far, near.see(n.last!.key, n.last!.close, CARD), n.share) : far);
    // Close to it the room goes on past the view, and fades out at its edges.
    stage.current?.toggleAttribute("data-near", n.share > 0);
    setNear(n.share > 0.5 ? n.last!.id : null);
  }, []);
  useEffect(() => {
    const moves = () => !calm() && !!box.current?.querySelector("[data-lit]");
    let was = performance.now();
    let odd = false;
    let stood = "";
    let frame = requestAnimationFrame(function next(time) {
      frame = requestAnimationFrame(next);
      const n = now.current;
      const to = goal.current;
      if (to) n.last = to;
      // Every second frame of it is enough for so slow a turn, and every one on the way to a rack.
      const going = to ? n.share < 1 : n.share > 0;
      odd = !odd;
      if (odd && !going) return;
      // Where each picture takes long it is at the rack in time all the same, and the turn is not seen to jump.
      const passed = time - was;
      const ms = Math.min(100, passed);
      was = time;
      if (!moves()) {
        // Drawn anew for another rack or size, and once there is a view to move: the issue can be known before the room is.
        const stands = `${to?.key} ${size.current} ${!!hand.current}`;
        if (stands !== stood) ((stood = stands), (n.share = to ? 1 : 0), set());
        return;
      }
      stood = "";
      n.share = step(n.share, Math.min(600, passed), !!to);
      // At a rack the room stands still, and goes on from there.
      n.yaw = (n.yaw + (360 * ms * (1 - n.share)) / ROUND) % 360;
      set();
    });
    return () => cancelAnimationFrame(frame);
  }, [id, box, set]);

  // The signs go along with each drawing of the room. They pass each other as it turns: one that would be over another is moved
  // up until it is over none, the nearest to the eye first.
  const place = useCallback((where: Where) => {
    drawnAt.current = where;
    const put: { x: number; y: number; wide: number }[] = [];
    const seen = signs.current.flatMap((s) => {
      const p = where(s.key);
      s.el.style.visibility = p ? "visible" : "hidden";
      return p ? [{ ...s, ...p }] : [];
    });
    for (const s of seen.sort((a, b) => b.y - a.y)) {
      let y = s.y - HIGH;
      for (let under; (under = put.find((o) => Math.abs(o.x - s.x) < (o.wide + s.wide) / 2 + GAP && Math.abs(o.y - y) < ROW)); ) y = under.y - ROW;
      put.push({ x: s.x, y, wide: s.wide });
      s.el.style.transform = `translate(${s.x}px, ${s.y}px)`;
      s.el.style.setProperty("--high", `${Math.round(s.y - y)}px`);
    }
  }, []);
  useLayoutEffect(() => {
    signs.current = [...(over.current?.querySelectorAll<HTMLElement>("[data-key]") ?? [])].map((el) => ({ key: el.dataset.key!, el, wide: (el.firstElementChild as HTMLElement).offsetWidth }));
    if (drawnAt.current) place(drawnAt.current);
  }, [ill, items, place, w]);

  const own = (counted ?? []).filter((r) => r.room_id === id);
  const watts = own.reduce((a, r) => a + (r.stats?.power_w ?? 0), 0);
  const inlet = own.reduce<number | null>((a, r) => (r.stats?.inlet_max_c != null && (a === null || r.stats.inlet_max_c > a) ? r.stats.inlet_max_c : a), null);
  const ready = room && racks && objects && devices;
  // Under the room its name and what it comes to, on one line.
  const foot = tall ? 64 : 76;
  return (
    <section ref={box} className="display-hall relative min-h-0 min-w-0" data-hall={id} aria-label={room?.name}>
      {ready && w > 0 && (
        <>
          <div ref={stage} className="display-stage absolute inset-0 [animation:fade-in_900ms_ease-out]">
            <Plan3D
              room={room}
              items={items}
              posOf={asLaid}
              looks={shown.looks}
              slats={shown.slats}
              spot={shown.spot}
              selected={none}
              clashes={apart}
              width={w}
              height={h}
              left={0}
              top={HIGH + ROW}
              bottom={foot}
              maxZoom={1}
              letters={1.8}
              named={false}
              shownAt={by}
              cam={cam}
              setCam={setCam}
              hand={hand}
              onDrawn={place}
              onPick={nothing}
              onHover={nothing}
              onOpen={nothing}
              onMenu={nothing}
              onNotes={nothing}
              plant={units}
            />
            <div ref={over} className="pointer-events-none absolute inset-0" aria-hidden="true">
              {ill.map((r) => (
                <span key={r.id} className="display-sign" data-key={items.find((x) => x.rack?.id === r.id)?.key} data-level={r.critical ? "critical" : "warning"} data-at={r.id === at || undefined}>
                  <span className="display-sign-plate">
                    <span className="mono">{r.name}</span>
                    <span>{r.critical || r.warning}</span>
                  </span>
                </span>
              ))}
            </div>
          </div>
          <div className="absolute inset-x-0 bottom-0 flex items-baseline justify-center gap-7 whitespace-nowrap" style={{ height: foot - 24 }}>
            <h2 className="truncate text-[26px] leading-10 font-semibold">{room.name}</h2>
            <span className="text-[20px] text-ink-2">{t("display.hall.racks", { n: own.length })}</span>
            {watts > 0 && <span className="text-[20px] tabular-nums text-ink-2">{kwText(locale, watts)} kW</span>}
            {inlet !== null && <span className="text-[20px] tabular-nums text-ink-2">{t("display.hall.inlet", { c: inlet.toFixed(1) })}</span>}
          </div>
        </>
      )}
    </section>
  );
}

// signsOf are the racks with something wrong in them, the worst first, and before them the one that the view is at.
function signsOf(racks: S["Rack"][], devices: S["Device"][], at?: number | null) {
  const of = new Map(racks.map((r) => [r.id, { id: r.id, name: r.name, critical: 0, warning: 0 }]));
  for (const d of devices) {
    const r = d.rack_id != null ? of.get(d.rack_id) : undefined;
    if (r && (d.health === "critical" || d.health === "warning")) r[d.health]++;
  }
  return [...of.values()]
    .filter((r) => r.critical || r.warning || r.id === at)
    .sort((a, b) => +(b.id === at) - +(a.id === at) || b.critical - a.critical || b.warning - a.warning || a.name.localeCompare(b.name))
    .slice(0, SIGNS);
}
