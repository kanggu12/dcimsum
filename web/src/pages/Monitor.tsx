// Monitoring: all machines at once, by each of the two that watch them. The operating system says how busy a machine is
// and what it waits for; the BMC how its hardware is, also when the system is gone. They have a page each, as what is
// looked for differs: work on the one, what wears out on the other.
import { useQuery } from "@tanstack/react-query";
import { useMemo, useRef } from "react";
import { Navigate, useParams, useSearchParams } from "react-router";
import { ask } from "../api/ask";
import type { S } from "../api/client";
import { Empty, ErrorNote, PageHead } from "../components/Bits";
import { Combo } from "../components/Fields";
import { NothingYet } from "../components/NothingYet";
import { Pulse } from "../components/Pulse";
import { SkeletonSections, SkJump, SkText, useArrive } from "../components/Skeleton";
import { Tabs } from "../components/Tabs";
import { useT } from "../i18n";
import { roomNames } from "../lib/rooms";
import { Bmcs } from "./monitor/Bmcs";
import { Systems } from "./monitor/Systems";
import { Jump } from "../components/Jump";

// Of thousands of machines a few are read at every moment: asked for again with each, the page did nothing else.
const EVERY = 60_000;

export default function Monitor({ me }: { me: S["Me"] }) {
  const { t } = useT();
  const { side } = useParams();
  const [params, setParams] = useSearchParams();
  const room = Number(params.get("room")) || 0;
  const query = { room: room || undefined };
  const rooms = useQuery(ask.rooms());
  const settings = useQuery(ask.settings());
  const systems = useQuery({ ...ask.systems(query), enabled: side === "os", refetchInterval: EVERY });
  const bmcs = useQuery({ ...ask.bmcs(query), enabled: side === "bmc", refetchInterval: EVERY });
  const q = side === "bmc" ? bmcs : systems;
  const items = q.data?.items;
  // With nothing read, whether there is anything that could be.
  const overview = useQuery({ ...ask.overview(), enabled: items?.length === 0 && !room });
  const arrive = useArrive(!!items);
  const part = useRef<HTMLDivElement>(null);
  const names = useMemo(() => roomNames(rooms.data?.items), [rooms.data]);
  if (side !== "os" && side !== "bmc") return <Navigate to="/monitor/os" replace />;
  const limit = (key: string) => {
    const v = settings.data?.items.find((s) => s.key === key)?.value;
    return typeof v === "number" ? v : undefined;
  };
  const answering = items?.filter((r) => r.answers).length ?? 0;
  const search = room ? `?room=${room}` : "";
  return (
    <>
      <PageHead
        title={t("nav.monitor")}
        live={!!items?.length && <Pulse />}
        facts={items ? items.length > 0 && <span>{t("monitor.answering", { n: answering, all: items.length })}</span> : !q.error && <SkText w={140} />}
        actions={
          (rooms.data?.items.length ?? 0) > 1 && (
            <div className="w-full sm:w-[200px]">
              <Combo<number>
                value={room}
                onChange={(v) => {
                  const n = new URLSearchParams(params);
                  if (v) n.set("room", String(v));
                  else n.delete("room");
                  setParams(n, { replace: true });
                }}
                options={[{ value: 0, label: t("devices.any_room") }, ...(rooms.data?.items ?? []).map((r) => ({ value: r.id, label: names.of(r.id, r.name) }))]}
                label={t("monitor.room")}
              />
            </div>
          )
        }
      />
      <Tabs label={t("nav.monitor")} items={[{ to: `/monitor/os${search}`, label: t("monitor.tab.os") }, { to: `/monitor/bmc${search}`, label: t("monitor.tab.bmc") }]} />
      {q.error && !q.data ? (
        <ErrorNote error={q.error} retry={() => q.refetch()} />
      ) : !items ? (
        <>
          <SkJump />
          <SkeletonSections n={3} lines={5} />
        </>
      ) : (
        <>
        {items.length > 0 && <Jump key={side} of={part} />}
        <div ref={part} className={arrive}>
          {items.length === 0 ? (
            <div className="panel">{room ? <Empty of="readings" title={t(`monitor.none.${side}.room`)} /> : overview.data && <NothingYet me={me} devices={overview.data.devices} words={t(`monitor.none.${side}`)} />}</div>
          ) : side === "bmc" ? (
            <Bmcs rows={bmcs.data!.items} room={room} />
          ) : (
            <Systems rows={systems.data!.items} limits={limit} room={room} rooms={names} />
          )}
        </div>
        </>
      )}
    </>
  );
}
