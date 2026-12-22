// What a failure of one part of the chain does: the devices that go dark, those left on one way,
// the load that moves onto the parts left with each against its rating, and the racks of a
// server room drawn with what happens to each.
import { useQuery } from "@tanstack/react-query";
import { X } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { Link } from "react-router";
import { api, call, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { Segmented } from "../../components/Fields";
import { SkText, Sk } from "../../components/Skeleton";
import { useT } from "../../i18n";
import { kwTenths, kwText } from "../../lib/facts";
import { Floor } from "../plan/FirstRoom";
import { Carry, Share, share } from "./parts";
import type { Level } from "./tree";

export function Failure({ level, id, name, onClose }: { level: Level; id: number; name: string; onClose: () => void }) {
  const { t } = useT();
  const q = useQuery({ queryKey: ["power-failure", level, id], queryFn: () => call(api.GET("/power/failure", { params: { query: { level, id } } })) });
  const f = q.data;
  const box = useRef<HTMLElement>(null);
  const head = useRef<HTMLHeadingElement>(null);
  // Each part asked of brings the panel into sight, its heading taking the keyboard: it stands over
  // the tree, and asked from a row far down or on a phone it came out of sight of the button, which
  // looked as if it had done nothing.
  useEffect(() => {
    head.current?.focus({ preventScroll: true });
    box.current?.scrollIntoView({ block: "nearest" });
  }, [level, id]);
  return (
    // Clipped, not hidden: a box that hides what overflows it holds the plan beside the lists from
    // staying in sight as they scroll.
    <section ref={box} className="panel mb-4 scroll-mt-16 overflow-clip" aria-label={t("chain.fail.title", { name })}>
      <div className="pane-head">
        <h2 ref={head} tabIndex={-1} className="min-w-0 outline-none [overflow-wrap:anywhere]">
          {t("chain.fail.title", { name: `${t(`chain.level.${level}`)} ${name}` })}
        </h2>
        {f && <span className="text-ink-2">{t("chain.fail.sum", { dark: f.dark.length, one: f.one_way.length })}</span>}
        <button className="btn btn-sm btn-icon ml-auto" onClick={onClose} aria-label={t("action.close")} title={t("action.close")}>
          <X size={14} />
        </button>
      </div>
      {q.error && !f ? (
        <div className="px-5 pb-4">
          <ErrorNote error={q.error} retry={() => q.refetch()} />
        </div>
      ) : !f ? (
        <div className="grid gap-4 border-t border-line px-5 py-4 lg:grid-cols-2">
          <div className="flex flex-col gap-2.5">
            <SkText w={180} />
            <SkText w={260} />
            <SkText w={220} />
          </div>
          <Sk h={180} />
        </div>
      ) : f.dark.length === 0 && f.one_way.length === 0 && f.loads.length === 0 ? (
        <p className="flex items-center gap-2.5 px-5 pb-4 text-ink-2">
          <span className="dot dot-ok" />
          {t("chain.fail.none")}
        </p>
      ) : (
        <div className="grid border-t border-line lg:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]">
          <div className="min-w-0">
            {f.dark.length === 0 && f.one_way.length === 0 && (
              <p className="flex items-center gap-2.5 px-5 py-3 text-ink-2">
                <span className="dot dot-ok" />
                {t("chain.fail.none")}
              </p>
            )}
            {f.dark.length > 0 && <Devices title={t("chain.fail.dark")} devices={f.dark} dark />}
            {f.one_way.length > 0 && <Devices title={t("chain.fail.one_way")} devices={f.one_way} />}
            {f.loads.length > 0 && <Loads loads={f.loads} />}
          </div>
          {f.racks.length > 0 && <Rooms failure={f} />}
        </div>
      )}
    </section>
  );
}

// Devices is a list of the devices a failure reaches, with their racks; a long one scrolls in its
// own box, as the loads under it are what is read next.
function Devices({ title, devices, dark }: { title: string; devices: S["PowerDevice"][]; dark?: boolean }) {
  const { t, locale } = useT();
  const [most, setMost] = useState(STEP);
  return (
    <div className="border-b border-line last:border-b-0">
      <h3 className="flex items-center gap-2.5 px-5 pt-3 pb-2">
        <span className={`dot ${dark ? "dot-bad" : "dot-warn"}`} />
        {title}
        <span className="font-normal text-ink-3">{devices.length}</span>
      </h3>
      <div className="max-h-[264px] overflow-y-auto">
        <table className="table">
          <tbody>
            {devices.slice(0, most).map((d) => (
              <tr key={d.id}>
                <td>
                  <Link to={`/devices/${d.id}/hardware#feeds`} className="hover:underline">
                    {d.name}
                  </Link>
                </td>
                <td className="text-ink-2">{d.rack_id ? <Link to={`/racks/${d.rack_id}`} className="mono hover:underline">{d.rack_name}</Link> : null}</td>
                <td className={`text-ink-2 tabular-nums ${d.supplies_out.length > 0 ? "py-1.5" : ""}`}>
                  {dark ? (d.power_w != null ? `${kwText(locale, d.power_w)} kW` : <span className="text-ink-3">{t("chain.fail.unread")}</span>) : t("chain.fail.cords", { left: d.left, n: d.cords })}
                  {/* Why a device with a cable elsewhere goes dark, or has fewer left than it has cables there. */}
                  {d.supplies_out.length > 0 && <span className="block text-warn">{t("chain.supply_out", { name: d.supplies_out.join(", ") })}</span>}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        {devices.length > most && <Rest n={devices.length - most} onMore={() => setMost(most + STEP)} />}
      </div>
    </div>
  );
}

// STEP is how many rows of a list are drawn at first and more each time: a source of a large
// installation feeds thousands of devices.
const STEP = 200;

// Rest is the way to the rows that are not drawn yet.
function Rest({ n, onMore }: { n: number; onMore: () => void }) {
  const { t } = useT();
  return (
    <div className="flex justify-center border-t border-line py-3">
      <button className="btn btn-sm" onClick={onMore}>
        {t("chain.more_rows", { n })}
      </button>
    </div>
  );
}

// Loads is the parts whose load changes: what they carry now and after, against their rating.
function Loads({ loads }: { loads: S["PowerShift"][] }) {
  const { t, locale } = useT();
  const [most, setMost] = useState(STEP);
  return (
    <div>
      <h3 className="px-5 pt-3 pb-2">{t("chain.fail.loads")}</h3>
      <div className="overflow-x-auto">
        <table className="table">
          <thead>
            <tr>
              <th>{t("chain.col.name")}</th>
              <th className="text-right">{t("chain.fail.now")}</th>
              <th className="text-right">{t("chain.fail.after")}</th>
              {/* The share after, in a column of its own: after the load it stood at a new place on each row. */}
              <th />
              <th className="hidden w-[30%] sm:table-cell" />
            </tr>
          </thead>
          <tbody>
            {loads.slice(0, most).map((l) => {
              const pct = share(l.after_w, l.rated_w);
              const over = pct != null && pct > 100;
              return (
                <tr key={`${l.level}:${l.id}`}>
                  <td>
                    <span className="text-ink-3">{t(`chain.level.${l.level ?? "pdu"}`)}</span> {l.name}
                  </td>
                  <td className="text-right tabular-nums text-ink-2">{kwTenths(locale, l.before_w)} kW</td>
                  <td className={`text-right tabular-nums ${over ? "text-bad" : ""}`}>{kwTenths(locale, l.after_w)} kW</td>
                  <td className="text-right">
                    <Share load={l.after_w} rated={l.rated_w} />
                    {over && <span className="sr-only"> {t("chain.fail.over")}</span>}
                  </td>
                  <td className="hidden sm:table-cell">{l.rated_w ? <Carry load={l.after_w} rated={l.rated_w} /> : <span className="text-ink-3">{t("chain.rated.none")}</span>}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      {loads.length > most && <Rest n={loads.length - most} onMore={() => setMost(most + STEP)} />}
    </div>
  );
}

// Rooms draws the racks of a server room with what the failure does to each, the room with the
// most of them first; the others are a choice over the drawing.
function Rooms({ failure: f }: { failure: S["PowerFailure"] }) {
  const { t } = useT();
  const rooms = useQuery({ queryKey: ["rooms"], queryFn: () => call(api.GET("/rooms")) });
  const ids = useMemo(() => {
    const count = new Map<number, number>();
    for (const r of f.racks) count.set(r.room_id, (count.get(r.room_id) ?? 0) + r.dark + r.one_way);
    return [...count.entries()].sort((a, b) => b[1] - a[1]).map(([id]) => id);
  }, [f.racks]);
  const [picked, setPicked] = useState<number | null>(null);
  const roomId = picked && ids.includes(picked) ? picked : ids[0]!;
  const room = rooms.data?.items.find((r) => r.id === roomId);
  const racks = useQuery({ queryKey: ["racks", { room_id: roomId }], queryFn: () => call(api.GET("/racks", { params: { query: { room_id: roomId } } })) });
  const objects = useQuery({ queryKey: ["room-objects", roomId], queryFn: () => call(api.GET("/room-objects", { params: { query: { room_id: roomId } } })) });
  const marks = useMemo(() => new Map(f.racks.map((r) => [r.rack_id, r.dark > 0 ? ("dark" as const) : ("one_way" as const)])), [f.racks]);
  // Any of the three that cannot be read stops the drawing, where its skeleton waited for ever.
  const failed = [racks, objects, rooms].find((x) => x.error && !x.data);
  return (
    <div className="min-w-0 border-t border-line bg-[var(--desk)] px-5 py-4 lg:border-t-0 lg:border-l">
      {/* Beside a long list the plan stays in sight as the page scrolls: at the top of its half it
          left the rest of the column empty. */}
      <div className="flex flex-col gap-3 lg:sticky lg:top-16">
        {ids.length > 1 && rooms.data && (
          <Segmented<string> label={t("chain.room")} value={String(roomId)} onChange={(v) => setPicked(Number(v))} options={ids.map((id) => ({ value: String(id), label: rooms.data.items.find((r) => r.id === id)?.name ?? String(id) }))} />
        )}
        {failed ? (
          <ErrorNote error={failed.error} retry={() => failed.refetch()} />
        ) : room && racks.data && objects.data ? (
          <>
            <Floor room={room} racks={racks.data.items} objects={objects.data.items} height="min(300px, 60vw)" marks={marks} />
            <div className="flex flex-wrap items-center gap-x-5 gap-y-1 text-ink-2">
              {ids.length === 1 && <span className="text-ink">{room.name}</span>}
              <span className="flex items-center gap-2">
                <Swatch dark />
                {t("chain.fail.legend.dark")}
              </span>
              <span className="flex items-center gap-2">
                <Swatch />
                {t("chain.fail.legend.one_way")}
              </span>
            </div>
          </>
        ) : (
          <Sk h={240} />
        )}
      </div>
    </div>
  );
}

// Swatch is the mark of a rack in the drawing, for the legend under it.
function Swatch({ dark }: { dark?: boolean }) {
  return (
    <svg width={10} height={14} viewBox="0 0 10 14" aria-hidden="true" className="flex-none">
      <rect x={0.5} y={0.5} width={9} height={13} style={{ fill: "#0e0e0e", stroke: "#4a4a4a" }} />
      {dark ? (
        <>
          <rect x={0.5} y={0.5} width={9} height={13} style={{ fill: "var(--bad-dot)" }} />
          <path d="M0.5 0.5L9.5 13.5M9.5 0.5L0.5 13.5" style={{ stroke: "#0e0e0e", strokeWidth: 1 }} />
        </>
      ) : (
        <rect x={0.5} y={7} width={9} height={6.5} style={{ fill: "var(--warn-dot)" }} />
      )}
    </svg>
  );
}
