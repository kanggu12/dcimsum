// The end of the first run: the room as it is now, what else there is, and the next things to do, each a page away. While
// devices are being collected from, how far that is.
import { useQuery } from "@tanstack/react-query";
import { Cable, ChevronRight, FileSpreadsheet, LayoutDashboard, Map, Radar, Server } from "lucide-react";
import type { ReactNode } from "react";
import { api, call } from "../../api/client";
import { useT } from "../../i18n";
import { MOST, placing } from "../../lib/placing";
import { SIDES } from "../chain/Build";
import { Blueprint } from "./Blueprint";
import { ErrorNote } from "../../components/Bits";
import { useMade } from "./made";
import type { Begun } from "./rest";
import { Split } from "./Split";

export function ReadyStep({ begun, open, back }: { begun: Begun; open: (to: string) => void; back: () => void }) {
  const { t } = useT();
  const made = useMade();
  const info = useQuery({ queryKey: ["info"], queryFn: () => call(api.GET("/info")) });
  const homeless = useQuery({ queryKey: ["devices", { unplaced: true, limit: MOST }], queryFn: () => call(api.GET("/devices", { params: { query: { unplaced: true, limit: MOST } } })), enabled: made.unplaced > 0 });
  const { room, devices } = made;
  // A line that is not known yet keeps its place; what was passed over says so.
  const said = (known: boolean, v: ReactNode) => (!known ? " " : v || <span className="text-ink-3">{t("setup.ready.later")}</span>);
  const going = devices > 0 && !!made.accounts;
  const tried = devices - made.never;
  const lines: [string, ReactNode][] = [
    [t("setup.name"), said(!!info.data, info.data?.name)],
    [t("setup.timezone"), said(!!info.data, info.data?.timezone)],
    ...(begun === "new"
      ? ([
          [t("setup.step.room"), said(made.ready, room && `${room.name}, ${t("plan.racks.count", { n: made.racks.length })}`)],
          [t("setup.step.power"), said(made.ready, made.panels.length > 0 && `${t("chain.panels", { n: made.panels.length })}, ${t("chain.circuits", { n: made.circuits })}`)],
        ] as [string, ReactNode][])
      : []),
    [t("setup.step.collect"), said(made.ready, made.accounts)],
    ...(begun === "new" ? ([[t("nav.devices"), said(made.ready, devices > 0 && t("setup.ready.devices", { n: devices }))]] as [string, ReactNode][]) : []),
  ];
  const find = { to: "/devices/find", icon: <Radar size={18} />, title: t("setup.next.find"), body: t("setup.next.find.body") };
  const take = { to: "/import", icon: <FileSpreadsheet size={18} />, title: t("setup.next.import"), body: t("setup.next.import.body") };
  const draw = { to: room ? `/plan/${room.id}?edit=1` : "/plan", icon: <Map size={18} />, title: t("setup.next.plan"), body: t("setup.next.plan.body") };
  const place = { to: placing(homeless.data?.items.map((d) => d.id) ?? []), icon: <Server size={18} />, title: t("setup.next.place"), body: t("setup.next.place.body", { n: made.unplaced }) };
  const wire = { to: "/cables", icon: <Cable size={18} />, title: t("setup.next.cables"), body: t("setup.next.cables.body") };
  const ways = begun === "file" ? [take, find, draw] : devices ? [...(homeless.data?.items.length ? [place] : []), wire, draw] : [find, take, draw];
  const summary = (
    <>
      <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-6 gap-y-2">
        {lines.map(([k, v]) => (
          <div key={k} className="contents">
            <dt className="text-ink-3">{k}</dt>
            <dd className="truncate">{v}</dd>
          </div>
        ))}
      </dl>
      {going && (
        <div className="mt-3 flex items-center gap-4" role="status">
          <span data-drawing className="h-2 flex-1 overflow-hidden rounded-xs bg-[var(--hover)]" role="progressbar" aria-valuemin={0} aria-valuemax={devices} aria-valuenow={tried}>
            <span className="block h-full bg-[var(--data)] transition-[width] duration-500 ease-out" style={{ width: `${(100 * tried) / devices}%` }} />
          </span>
          <span className="text-ink-2 tabular-nums">{made.never > 0 ? t("setup.ready.collecting", { done: tried, total: devices }) : t("setup.ready.collected")}</span>
          {made.failing > 0 && <span className="text-warn tabular-nums">{t("setup.ready.failed", { n: made.failing })}</span>}
        </div>
      )}
    </>
  );
  const onward = (
    <>
      <h2 className="mt-5 mb-2">{t(devices ? "setup.next.more" : "setup.next.title")}</h2>
      <ul className="-mx-6 -mb-5 border-t border-line">
        {ways.map((w, i) => (
          <li key={w.to} className="border-b border-line-soft last:border-b-0">
            <button type="button" autoFocus={i === 0} className="group flex w-full items-center gap-4 px-6 py-2.5 text-left hover:bg-[var(--hover)] focus-visible:outline-offset-[-3px]" onClick={() => open(w.to)}>
              <span className="flex-none text-ink-3 transition-colors duration-150 group-hover:text-[var(--accent)]">{w.icon}</span>
              <span className="min-w-0 flex-1">
                <span className="block font-semibold">{w.title}</span>
                <span className="block text-ink-2">{w.body}</span>
              </span>
              <ChevronRight size={16} className="flex-none text-ink-3 transition-transform duration-150 group-hover:translate-x-0.5" />
            </button>
          </li>
        ))}
      </ul>
    </>
  );
  return (
    <div className="flex flex-col gap-4">
      {made.unread && <ErrorNote error={made.unread.error} retry={made.unread.retry} />}
      {begun === "new" && room ? (
        <Split picture={<Blueprint className="flex-1" room={room} racks={made.racks} feeds={made.panels.length === 2 ? SIDES : made.panels.slice(0, 4).map((p) => p.name)} />}>
          {summary}
          {onward}
        </Split>
      ) : (
        <div className="-mx-6 border-y border-line px-6 py-5">
          {summary}
          {onward}
        </div>
      )}
      <div className="mt-1 flex items-center">
        <button type="button" className="btn btn-quiet btn-lead" onClick={back}>
          {t("setup.back")}
        </button>
        <button type="button" className="btn btn-primary ml-auto" onClick={() => open("/")}>
          <LayoutDashboard size={14} /> {t("setup.finish")}
        </button>
      </div>
    </div>
  );
}
