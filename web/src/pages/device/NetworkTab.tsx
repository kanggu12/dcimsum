// The network tab: each port with the cable on record beside what is seen there, from this
// device and from the ones plugged into it, so that a switch nobody collects from has its ports
// too; then how a switch says its ports are doing, or the interfaces collection read, by the
// catalog. A cable is recorded and put right from its port, and followed from it through the patch
// panels it goes through. A patch panel with paired ports has its ports as pairs, front beside rear; a
// switch or a PDU that nothing is read from has all the ports of its model.
import { useQuery } from "@tanstack/react-query";
import { Plus } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Link, useLocation } from "react-router";
import { api, call, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { CableForm } from "../../components/CableForm";
import { LinksButton } from "../../components/CableLinks";
import { ListBox } from "../../components/ListBox";
import { SkeletonSections, useArrive } from "../../components/Skeleton";
import { FollowButton, TraceSheet, type TraceOf } from "../../components/Trace";
import { useT } from "../../i18n";
import { useCatalog } from "../../lib/facts";
import { portAt } from "../../lib/health";
import { portType } from "../../lib/models";
import { cableStart, type CableStart } from "../../lib/ports";
import { isPassive, systemWay } from "../../lib/ways";
import { FactSections } from "./Facts";
import { Learned, ofSwitch, SwitchPorts, tellsPorts } from "./SwitchPorts";
import { CollectState, Section, StaleNote, useDevice, useFacts, useRuns } from "./parts";
import { reveal } from "../../lib/parts";

// Neighbors are shown in the table of ports, against the cables; the same list again as a table of
// its own would only repeat it.
export const shownWithPorts = new Set(["lldp.neighbors", "ib.neighbors"]);

export function NetworkTab() {
  const { t } = useT();
  const { device: d, operator } = useDevice();
  const [form, setForm] = useState<CableStart | null>(null);
  const [follow, setFollow] = useState<TraceOf | null>(null);
  const facts = useFacts(d.id);
  const runs = useRuns(d.id);
  const catalog = useCatalog();
  // A panel with paired ports shows them as pairs, and any other port it has a cable in apart.
  const pairs = d.kind === "patch_panel" && d.panel_ports ? d.panel_ports : 0;
  // A machine has other names for its ports than its model has, and is read as a rule.
  const whole = d.kind !== "server" && !pairs;
  const ports = useQuery({
    queryKey: ["device", d.id, "ports", ...(whole ? [{ free: true }] : [])],
    queryFn: () => call(api.GET("/devices/{id}/ports", { params: { path: { id: d.id }, query: { free: whole || undefined } } })),
  });
  const error = facts.data && catalog.data && ports.data ? null : facts.error || catalog.error || ports.error;
  // The tab fades in where its skeleton stood, when it had to wait.
  const arrive = useArrive(!!(facts.data && catalog.data && ports.data));
  if (error) return <ErrorNote error={error} retry={() => (facts.refetch(), catalog.refetch(), ports.refetch())} />;
  // Waiting: the ports and the interfaces as sections of lines.
  if (!facts.data || !catalog.data || !ports.data) return <SkeletonSections n={2} />;

  // Its free ports are shown while nothing is read from it: what is read says them itself, further down.
  const unread = facts.data.facts.length === 0;
  const list = ports.data.items.filter((p) => p.state !== "free" || unread);
  // A cable between two ports of this device is at two of them and still one.
  const cables = new Set(list.flatMap((p) => (p.cable ? [p.cable.id] : []))).size;
  // How a switch says its ports are doing is one table here, not the catalog's six.
  const told = tellsPorts(facts.data);
  const skip = told ? new Set([...shownWithPorts, ...ofSwitch]) : shownWithPorts;
  // What stands in the column of what is seen: a MAC address table and InfiniBand see as well.
  const besides = list.some((p) => p.seen.some((n) => n.by === "mac" || n.medium === "infiniband"));
  const address = facts.data.drift.find((x) => x.kind === "address");
  const keys = new Set(catalog.data.filter((c) => c.group === "network" && !skip.has(c.key)).map((c) => c.key));
  const anyFacts = facts.data.facts.some((f) => keys.has(f.key)) || facts.data.missing.some((m) => keys.has(m.key));
  const paired = (p: S["DevicePort"]) => pairs > 0 && /^[FR]\d+$/.test(p.port);
  const others = list.filter((p) => !paired(p));
  const onFollow = (port: string) => setFollow({ device: d.id, port });
  const table = (rows: S["DevicePort"][]) => (
    <ListBox of="" className="-mx-2.5">
      <table className="table">
        <thead>
          <tr>
            <th>{t("detail.net.port")}</th>
            <th>{t("detail.net.cable")}</th>
            <th>{t(besides ? "detail.net.seen" : "detail.net.lldp")}</th>
            <th className="hidden sm:table-cell" />
            {operator && <th className="hidden w-[1%] sm:table-cell" />}
          </tr>
        </thead>
        <tbody>
          {rows.map((p) => (
            <PortRow key={p.port} p={p} onCable={operator ? () => setForm(cableStart(d, p)) : undefined} onFollow={p.cable ? () => onFollow(p.port) : undefined} />
          ))}
        </tbody>
      </table>
    </ListBox>
  );

  return (
    <div className={`panel ${arrive}`}>
      <StaleNote source={systemWay(d)} runs={runs.data?.items} />
      {address && (
        <div className="flex items-start gap-2.5 border-b border-line bg-[color-mix(in_oklab,var(--warn-dot),transparent_91%)] px-4 py-2.5 sm:px-5">
          <span className="dot dot-warn mt-1.5" />
          <span className="min-w-0 flex-1 break-words">
            {t("detail.net.address_drift", { recorded: address.recorded })} <span className="mono text-warn">{address.observed}</span>
          </span>
        </div>
      )}
      <Section
        title={t("detail.net.ports")}
        extra={
          (list.length > 0 || operator) && (
            <>
              {list.length > 0 && t("detail.net.cables", { n: cables })}
              {operator && (
                <div className="mt-3 flex flex-wrap gap-2.5 text-ink lg:flex-col lg:items-start">
                  <button className="btn btn-sm" onClick={() => setForm({ from: { a: { device_id: d.id, device_name: d.name, port: "" } } })}>
                    <Plus size={14} /> {t("cables.add")}
                  </button>
                  <LinksButton device={d.id} small />
                </div>
              )}
              {cables > 0 && (
                <Link to={`/cables/map?device=${d.id}`} className="mt-2.5 block w-fit underline decoration-line-2 underline-offset-2 hover:text-ink">
                  {t("detail.net.map")}
                </Link>
              )}
            </>
          )
        }
      >
        {/* A panel's pairs are there before its first cable, each the way to add it. */}
        {list.length === 0 && !pairs ? (
          <p className="text-ink-2">{t("detail.net.none")}</p>
        ) : pairs > 0 ? (
          <>
            <PairTable pairs={pairs} list={list} onCable={operator ? (p) => setForm(cableStart(d, p)) : undefined} onFollow={onFollow} />
            {others.length > 0 && (
              <>
                <h3 className="mt-5 mb-2 text-ink-2">{t("patch.other_ports")}</h3>
                {table(others)}
              </>
            )}
          </>
        ) : (
          table(list)
        )}
      </Section>
      {told && <SwitchPorts facts={facts.data} />}
      {told && <Learned />}
      {anyFacts && <FactSections groups={["network"]} data={facts.data} catalog={catalog.data} skip={skip} splitTables />}
      {!anyFacts && !told && !isPassive(d) && (
        <Section title={t("fact.net.interfaces")}>
          <CollectState source={systemWay(d)} runs={runs.data?.items} compact />
        </Section>
      )}
      {form && <CableForm {...form} onClose={() => setForm(null)} />}
      {follow && <TraceSheet of={follow} onClose={() => setFollow(null)} />}
    </div>
  );
}

// PanelPairs is the pairs of a patch panel on its overview: which of them are taken, by what, and the
// way to record a cable or follow one.
export function PanelPairs() {
  const { t } = useT();
  const { device: d, operator, edit } = useDevice();
  const [form, setForm] = useState<CableStart | null>(null);
  const [follow, setFollow] = useState<TraceOf | null>(null);
  const ports = useQuery({
    queryKey: ["device", d.id, "ports"],
    queryFn: () => call(api.GET("/devices/{id}/ports", { params: { path: { id: d.id } } })),
  });
  const pairs = d.panel_ports ?? 0;
  return (
    <section className="panel overflow-hidden">
      <div className="pane-head">
        <h2>{t("patch.pairs")}</h2>
        {operator && (
          <button className="btn btn-sm ml-auto" onClick={() => setForm({ from: { a: { device_id: d.id, device_name: d.name, port: "" } } })}>
            <Plus size={14} /> {t("cables.add")}
          </button>
        )}
      </div>
      {/* The last row's own line would run a few pixels over the pane's edge. */}
      <div className="border-t border-line px-4 pt-4 sm:px-5 [&_tbody>tr:last-child>td]:border-b-0">
        {ports.error && !ports.data ? (
          <ErrorNote error={ports.error} retry={() => ports.refetch()} />
        ) : pairs === 0 ? (
          <div className="flex flex-wrap items-center gap-3 pb-4">
            <span className="text-ink-2">{t("patch.pairs_unknown")}</span>
            {operator && (
              <button className="btn btn-sm" onClick={() => edit()}>
                {t("action.edit")}
              </button>
            )}
          </div>
        ) : (
          // The pairs are known before what is in them: the rows stand from the first drawing.
          <PairTable pairs={pairs} list={ports.data?.items ?? []} onCable={operator && ports.data ? (p) => setForm(cableStart(d, p)) : undefined} onFollow={(port) => setFollow({ device: d.id, port })} />
        )}
      </div>
      {form && <CableForm {...form} onClose={() => setForm(null)} />}
      {follow && <TraceSheet of={follow} onClose={() => setFollow(null)} />}
    </section>
  );
}

// PairTable is the ports of a patch panel by pair: front N beside rear N, each with what its cable
// leads to, and the way through the pair to follow.
function PairTable({ pairs, list, onCable, onFollow }: { pairs: number; list: S["DevicePort"][]; onCable?: (p: S["DevicePort"]) => void; onFollow: (port: string) => void }) {
  const { t } = useT();
  const at = new Map(list.map((p) => [p.port, p]));
  // A port with no cable and nothing seen at it is not in the list: it is one all the same, and a
  // cable can be recorded into it.
  const port = (name: string) => at.get(name) ?? ({ port: name, seen: [], state: "unseen" } as unknown as S["DevicePort"]);
  const rows = Array.from({ length: pairs }, (_, i) => ({ n: i + 1, front: port(`F${i + 1}`), rear: port(`R${i + 1}`) }));
  const used = rows.filter((r) => r.front?.cable || r.rear?.cable).length;
  const side = (p: S["DevicePort"] | undefined) =>
    p?.cable ? (
      <span className="flex flex-wrap items-baseline gap-x-1.5">
        {p.peer ? (
          <>
            <Link to={`/devices/${p.peer.device_id}`} className="font-medium hover:underline">
              {p.peer.device_name}
            </Link>
            <span className="mono text-ink-2">{p.peer.port}</span>
          </>
        ) : (
          <span className="text-ink-2">{t(p.cable?.elsewhere ? "teams.elsewhere.device" : "detail.net.open_end")}</span>
        )}
      </span>
    ) : p && onCable ? (
      <span className="flex items-baseline gap-x-3">
        <span className="text-ink-3">-</span>
        {/* Shown on the row under the pointer or with the key focus: two dozen of them at once would
            bury the pairs in use. A touch screen records with Add cable. */}
        <button className="btn btn-sm btn-quiet btn-flush -my-1 text-ink-3 opacity-0 transition-opacity duration-100 group-hover/pair:opacity-100 focus-visible:opacity-100" onClick={() => onCable(p)} aria-label={`${t("detail.net.record_cable")} ${p.port}`}>
          {t("detail.net.record_cable.short")}
        </button>
      </span>
    ) : (
      <span className="text-ink-3">-</span>
    );
  return (
    <>
      <p className="mb-3 text-ink-2">{t("patch.pairs_count", { n: pairs, used })}</p>
      <ListBox of="" className="-mx-2.5">
        <table className="table" aria-label={t("patch.pairs")}>
          <thead>
            <tr>
              <th className="num w-[1%]">{t("patch.pair")}</th>
              <th>{t("patch.front")}</th>
              <th>{t("patch.rear")}</th>
              <th className="w-[1%]" />
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => (
              <tr key={r.n} data-pair={r.n} className="group/pair">
                <td className="num mono align-top !h-auto py-2">{r.n}</td>
                <td className="align-top !h-auto py-2 max-sm:!whitespace-normal">{side(r.front)}</td>
                <td className="align-top !h-auto py-2 max-sm:!whitespace-normal">{side(r.rear)}</td>
                {/* As high as the words of the row's first line. */}
                <td className="align-top !h-auto pt-[5px] pb-1 text-right">{(r.front?.cable || r.rear?.cable) && <FollowButton onClick={() => onFollow(r.front?.cable ? `F${r.n}` : `R${r.n}`)} of={`${t("patch.pair")} ${r.n}`} />}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </ListBox>
    </>
  );
}

function PortRow({ p, onCable, onFollow }: { p: S["DevicePort"]; onCable?: () => void; onFollow?: () => void }) {
  const { t } = useT();
  // The port an issue led to.
  const marked = portAt(useLocation().hash) === p.port;
  const row = useRef<HTMLTableRowElement>(null);
  useEffect(() => {
    if (marked) reveal(row.current);
  }, [marked]);
  const c = p.cable;
  const differs = p.state === "differs";
  const state = differs ? (
    <span className="tag tag-warn">{t("detail.differs")}</span>
  ) : p.state === "unrecorded" ? (
    <span className="tag tag-warn">{t("detail.net.unrecorded")}</span>
  ) : p.state === "learned" ? (
    // A MAC address table says only that the device is somewhere behind the port: no warning.
    <span className="tag">{t("detail.net.unrecorded")}</span>
  ) : p.state === "matches" ? (
    <span className="inline-flex items-center gap-1.5 text-ink-2">
      <span className="dot dot-ok" />
      {t("detail.net.matches")}
    </span>
  ) : null;
  const free = p.state === "free";
  const action = t(c ? "detail.net.edit_cable" : free ? "cables.add" : "detail.net.record_cable");
  // Of a free port it is shown on the row under the pointer or with the key focus, as in a panel's pairs.
  // A cable whose other end is of others takes somebody who sees both.
  const button = (className = "") => onCable && !c?.elsewhere && (
    <button className={`btn btn-sm btn-quiet ${className} ${free ? "text-ink-3 opacity-0 transition-opacity duration-100 group-hover/port:opacity-100 focus-visible:opacity-100" : p.state === "matches" || p.state === "unseen" ? "" : "text-[var(--accent)]"}`} onClick={onCable} aria-label={free ? `${action} ${p.port}` : action}>
      {/* In full it ran past the edge of the table on a phone and on a narrow tablet. */}
      {c || free ? (
        action
      ) : (
        <>
          <span className="max-md:hidden">{action}</span>
          <span className="md:hidden">{t("detail.net.record_cable.short")}</span>
        </>
      )}
    </button>
  );
  const cableMeta = c && [c.label, t(`detail.cable.kind.${c.kind}`), c.length_m ? `${c.length_m} m` : ""].filter(Boolean).join(", ");
  return (
    <tr ref={row} data-port={p.port} className={`group/port ${marked ? "row-marked" : differs || p.state === "unrecorded" ? "bg-[color-mix(in_oklab,var(--warn-dot),transparent_91%)]" : ""}`}>
      <td className="align-top !h-auto py-2">
        <span className="mono">{p.port}</span>
        {p.type && <span className="ml-2 text-xs text-ink-3 max-sm:ml-0 max-sm:block">{portType(p.type)}</span>}
      </td>
      <td className="align-top !h-auto py-2 max-sm:!whitespace-normal">
        {c ? (
          <span className="flex flex-col">
            {/* The cable's state goes under the device when the table has no room for it beside:
                in full beside it, Edit cable was past the side at 744 and 1024 px. */}
            <span className="flex flex-wrap items-center gap-x-1.5 sm:gap-y-1">
              {p.peer ? (
                <>
                  <Link to={`/devices/${p.peer.device_id}`} className="font-medium hover:underline">
                    {p.peer.device_name}
                  </Link>
                  <span className="mono text-ink-2">{p.peer.port}</span>
                </>
              ) : (
                <span className="text-ink-2">{t(p.cable?.elsewhere ? "teams.elsewhere.device" : "detail.net.open_end")}</span>
              )}
              {c.status !== "connected" && <span className="tag">{t(`detail.cable.status.${c.status}`)}</span>}
              {/* Its 26 px stand in the 20 px of the line, as the button of the last column does. */}
              {/* On a phone it can come to a line of its own, and its sign then begins the line. */}
              {onFollow && <FollowButton onClick={onFollow} of={p.port} className="-my-[3px] max-sm:-ml-[5px]" />}
            </span>
            {/* Where the way comes out beyond the patch panels the cable goes into. */}
            {p.far && (
              <span className="flex flex-wrap items-baseline gap-x-1.5 text-xs text-ink-3">
                {t("patch.beyond")}
                <Link to={`/devices/${p.far.device_id}`} className="text-ink-2 hover:underline">
                  {p.far.device_name}
                </Link>
                <span className="mono">{p.far.port}</span>
              </span>
            )}
            {cableMeta && <span className="text-xs text-ink-3">{cableMeta}</span>}
          </span>
        ) : (
          <span className="text-ink-3">{free ? "-" : t("detail.net.no_cable")}</span>
        )}
      </td>
      <td className="align-top !h-auto py-2 max-sm:!whitespace-normal">
        {p.seen.length > 0 ? (
          <span className="flex flex-col gap-1">
            {p.seen.map((n, i) => (
              <Seen key={i} n={n} differs={differs} />
            ))}
          </span>
        ) : (
          <span className="text-ink-3">-</span>
        )}
        {/* On a phone there is no room for two more columns: the button goes under what is seen,
            and the row's tint says the state. */}
        {onCable && !free && <span className="block sm:hidden">{button("btn-flush")}</span>}
      </td>
      <td className="align-top !h-auto hidden py-2 sm:table-cell">{state}</td>
      {/* As high as the words of the row's first line. */}
      {onCable && <td className="align-top !h-auto hidden pt-[5px] pb-1 text-right sm:table-cell">{button()}</td>}
    </tr>
  );
}

// Seen is one neighbor seen at the port: the device it is, linked when it is on record, with
// its port, and where that comes from when it is not this device's own last collection.
function Seen({ n, differs }: { n: S["SeenPeer"]; differs: boolean }) {
  const { t } = useT();
  const name = n.device_name || n.system_name;
  const notes = [n.mgmt_address, n.by === "peer" && t("detail.net.by_peer"), n.by === "mac" && t("detail.net.by_mac"), n.stale && t("detail.net.stale")].filter(Boolean) as string[];
  return (
    <span className={`flex flex-col ${n.stale ? "text-ink-2" : ""}`}>
      <span className="flex items-center gap-x-1.5 max-sm:flex-wrap">
        {n.device_id ? (
          <Link to={`/devices/${n.device_id}`} className={`hover:underline ${differs ? "text-warn" : ""}`}>
            {name}
          </Link>
        ) : name ? (
          <span className={differs ? "text-warn" : ""}>{name}</span>
        ) : (
          <span className="mono text-ink-2">{n.chassis_id}</span>
        )}
        <span className={`mono ${differs ? "text-warn" : "text-ink-2"}`}>{n.port}</span>
      </span>
      {notes.length > 0 && <span className="text-xs text-ink-3">{notes.join(", ")}</span>}
    </span>
  );
}
