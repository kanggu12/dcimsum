// Monitoring: all machines at once, by each of the two that watch them. The operating system says how busy a machine is
// and what it waits for; the BMC how its hardware is, also when the system is gone. They have a page each, as what is
// looked for differs: work on the one, what wears out on the other. What both wrote down is a third.
import { useQuery } from "@tanstack/react-query";
import { useMemo } from "react";
import { Navigate, useParams, useSearchParams } from "react-router";
import { ask } from "../api/ask";
import type { S } from "../api/client";
import { Empty, ErrorNote, PageHead } from "../components/Bits";
import { Fact, Flag } from "../components/Emphasis";
import { EventLog } from "../components/EventLog";
import { Combo, Segmented } from "../components/Fields";
import { NothingYet } from "../components/NothingYet";
import { Pulse } from "../components/Pulse";
import { SkeletonSections, SkText, useArrive } from "../components/Skeleton";
import { Tabs } from "../components/Tabs";
import { useT } from "../i18n";
import { roomNames } from "../lib/rooms";
import { Bmcs } from "./monitor/Bmcs";
import { Systems } from "./monitor/Systems";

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
  const systems = useQuery({ ...ask.systems(query), enabled: side !== "bmc", refetchInterval: EVERY });
  const bmcs = useQuery({ ...ask.bmcs(query), enabled: side === "bmc", refetchInterval: EVERY });
  const q = side === "bmc" ? bmcs : systems;
  const items = q.data?.items;
  // With nothing read, whether there is anything that could be.
  const overview = useQuery({ ...ask.overview(), enabled: items?.length === 0 && !room });
  const arrive = useArrive(!!items);
  // Whose log is read: what the kernels wrote, or the BMCs.
  const source = params.get("of") === "bmc" ? "bmc" : "os";
  const names = useMemo(() => roomNames(rooms.data?.items), [rooms.data]);
  if (side !== "os" && side !== "bmc" && side !== "log") return <Navigate to="/monitor/os" replace />;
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
        facts={items ? items.length > 0 && (
              <>
                <Fact of="monitor.answering" with={{ n: answering, all: items.length }} />
                {answering < items.length && <Flag level="warn" of={side === "bmc" ? "monitor.silent.bmc" : "monitor.silent.os"} with={{ n: items.length - answering }} />}
              </>
            ) : !q.error && <SkText w={140} />}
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
      <Tabs label={t("nav.monitor")} items={[{ to: `/monitor/os${search}`, label: t("monitor.tab.os") }, { to: `/monitor/bmc${search}`, label: t("monitor.tab.bmc") }, { to: `/monitor/log${search}`, label: t("monitor.tab.log") }]} />
      {side === "log" ? (
        <EventLog
          key={source}
          whole
          page={50}
          source={source}
          title={t(`monitor.${source}.log`)}
          room={room}
          aside={
            <Segmented
              value={source}
              onChange={(v) => setParams(new URLSearchParams({ ...(room ? { room: String(room) } : {}), ...(v === "bmc" ? { of: v } : {}) }), { replace: true })}
              label={t("monitor.log.of")}
              options={(["os", "bmc"] as const).map((v) => ({ value: v, label: t(`monitor.tab.${v}`) }))}
            />
          }
        />
      ) : q.error && !q.data ? (
        <ErrorNote error={q.error} retry={() => q.refetch()} />
      ) : !items ? (
        <SkeletonSections n={3} lines={5} />
      ) : (
        <div className={arrive}>
          {items.length === 0 ? (
            <div className="panel">{room ? <Empty of="readings" title={t(`monitor.none.${side}.room`)} /> : overview.data && <NothingYet me={me} devices={overview.data.devices} words={t(`monitor.none.${side}`)} />}</div>
          ) : side === "bmc" ? (
            <Bmcs rows={bmcs.data!.items} />
          ) : (
            <Systems rows={systems.data!.items} limits={limit} rooms={names} />
          )}
        </div>
      )}
    </>
  );
}
