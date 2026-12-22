// The end of the first run: what is there now, and the next things to do, each a page away.
import { useQuery, type UseQueryResult } from "@tanstack/react-query";
import { ChevronRight, FileSpreadsheet, LayoutDashboard, Map, Radar } from "lucide-react";
import type { ReactNode } from "react";
import { api, call } from "../../api/client";
import { useT } from "../../i18n";
import type { Begun } from "./rest";

export function ReadyStep({ begun, open, back }: { begun: Begun; open: (to: string) => void; back: () => void }) {
  const { t } = useT();
  const rooms = useQuery({ queryKey: ["rooms"], queryFn: () => call(api.GET("/rooms")) });
  const racks = useQuery({ queryKey: ["racks", {}], queryFn: () => call(api.GET("/racks")) });
  const rules = useQuery({ queryKey: ["credential-rules"], queryFn: () => call(api.GET("/credential-rules")) });
  const credentials = useQuery({ queryKey: ["credentials"], queryFn: () => call(api.GET("/credentials")) });
  const info = useQuery({ queryKey: ["info"], queryFn: () => call(api.GET("/info")) });
  const room = rooms.data?.items[0];
  const account = (purpose: string) => {
    const r = rules.data?.items.find((x) => x.purpose === purpose && x.match === "all");
    return credentials.data?.items.find((c) => c.id === r?.credential_id)?.username;
  };
  // A line that is not known yet keeps its place; what was passed over says so.
  const said = (q: UseQueryResult, v: ReactNode) => (q.data === undefined ? " " : v || <span className="text-ink-3">{t("setup.ready.later")}</span>);
  const both = [account("ssh") && `SSH ${account("ssh")}`, account("bmc") && `BMC ${account("bmc")}`].filter(Boolean).join(", ");
  const lines: [string, ReactNode][] = [
    [t("setup.name"), said(info, info.data?.name)],
    [t("setup.timezone"), said(info, info.data?.timezone)],
    ...(begun === "new" ? ([[t("setup.step.room"), said(rooms, room && `${room.name}, ${t("plan.racks.count", { n: racks.data?.total ?? 0 })}`)]] as [string, ReactNode][]) : []),
    [t("setup.step.collect"), said(credentials, both)],
  ];
  const find = { to: "/devices/find", icon: <Radar size={18} />, title: t("setup.next.find"), body: t("setup.next.find.body") };
  const take = { to: "/import", icon: <FileSpreadsheet size={18} />, title: t("setup.next.import"), body: t("setup.next.import.body") };
  const draw = { to: room ? `/plan/${room.id}?edit=1` : "/plan", icon: <Map size={18} />, title: t("setup.next.plan"), body: t("setup.next.plan.body") };
  const ways = begun === "file" ? [take, find, draw] : [find, take, draw];
  return (
    <div className="flex flex-col gap-5">
      <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-6 gap-y-2.5">
        {lines.map(([k, v]) => (
          <div key={k} className="contents">
            <dt className="text-ink-3">{k}</dt>
            <dd className="truncate">{v}</dd>
          </div>
        ))}
      </dl>
      <div>
        <h2 className="mb-2 text-[14px]">{t("setup.next.title")}</h2>
        <ul className="-mx-6 border-y border-line">
          {ways.map((w, i) => (
            <li key={w.to} className="border-b border-line-soft last:border-b-0">
              <button type="button" autoFocus={i === 0} className="group flex w-full items-center gap-4 px-6 py-3 text-left hover:bg-[var(--hover)] focus-visible:outline-offset-[-3px]" onClick={() => open(w.to)}>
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
      </div>
      <div className="flex items-center">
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
