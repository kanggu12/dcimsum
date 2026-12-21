// The network tab: each port with the cable on record beside what is seen there, from this
// device and from the ones plugged into it, so that a switch nobody collects from has its ports
// too; then how a switch says its ports are doing, or the interfaces collection read, by the
// catalog. A cable is recorded and put right from its port.
import { useQuery } from "@tanstack/react-query";
import { Plus } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Link, useLocation } from "react-router";
import { api, call, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { CableForm } from "../../components/CableForm";
import { LinksButton } from "../../components/CableLinks";
import { SkeletonSections, useArrive } from "../../components/Skeleton";
import { useT } from "../../i18n";
import { useCatalog } from "../../lib/facts";
import { portAt } from "../../lib/health";
import { cableStart, type CableStart } from "../../lib/ports";
import { systemWay } from "../../lib/ways";
import { FactSections } from "./Facts";
import { Learned, ofSwitch, SwitchPorts, tellsPorts } from "./SwitchPorts";
import { CollectState, Section, StaleNote, useDevice, useFacts, useRuns } from "./parts";

// Neighbors are shown in the table of ports, against the cables; the same list again as a table of
// its own would only repeat it.
export const shownWithPorts = new Set(["lldp.neighbors", "ib.neighbors"]);

export function NetworkTab() {
  const { t } = useT();
  const { device: d, operator } = useDevice();
  const [form, setForm] = useState<CableStart | null>(null);
  const facts = useFacts(d.id);
  const runs = useRuns(d.id);
  const catalog = useCatalog();
  const ports = useQuery({
    queryKey: ["device", d.id, "ports"],
    queryFn: () => call(api.GET("/devices/{id}/ports", { params: { path: { id: d.id } } })),
  });
  const error = facts.data && catalog.data && ports.data ? null : facts.error || catalog.error || ports.error;
  // The tab fades in where its skeleton stood, when it had to wait.
  const arrive = useArrive(!!(facts.data && catalog.data && ports.data));
  if (error) return <ErrorNote error={error} retry={() => (facts.refetch(), catalog.refetch(), ports.refetch())} />;
  // Waiting: the ports and the interfaces as sections of lines.
  if (!facts.data || !catalog.data || !ports.data) return <SkeletonSections n={2} />;

  const list = ports.data.items;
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
        {list.length === 0 ? (
          <p className="text-ink-2">{t("detail.net.none")}</p>
        ) : (
          <div className="-mx-2.5 overflow-x-auto">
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
                {list.map((p) => (
                  <PortRow key={p.port} p={p} onCable={operator ? () => setForm(cableStart(d, p)) : undefined} />
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Section>
      {told && <SwitchPorts facts={facts.data} />}
      {told && <Learned />}
      {anyFacts && <FactSections groups={["network"]} data={facts.data} catalog={catalog.data} skip={skip} splitTables />}
      {!anyFacts && !told && (
        <Section title={t("fact.net.interfaces")}>
          {/* Its button stands as far from the foot of the pane as the table of ports from its top. */}
          <div className="lg:pb-1">
            <CollectState source={systemWay(d)} runs={runs.data?.items} compact />
          </div>
        </Section>
      )}
      {form && <CableForm {...form} onClose={() => setForm(null)} />}
    </div>
  );
}

function PortRow({ p, onCable }: { p: S["DevicePort"]; onCable?: () => void }) {
  const { t } = useT();
  // The port an issue led to.
  const marked = portAt(useLocation().hash) === p.port;
  const row = useRef<HTMLTableRowElement>(null);
  useEffect(() => {
    if (marked) row.current?.scrollIntoView({ block: "center" });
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
  const action = t(c ? "detail.net.edit_cable" : "detail.net.record_cable");
  const button = (className = "") => onCable && (
    <button className={`btn btn-sm btn-quiet ${className} ${p.state === "matches" || p.state === "unseen" ? "" : "text-[var(--accent)]"}`} onClick={onCable} aria-label={action}>
      {/* In full it ran past the edge of the table on a phone and on a narrow tablet. */}
      {c ? (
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
    <tr ref={row} className={marked ? "row-marked" : differs || p.state === "unrecorded" ? "bg-[color-mix(in_oklab,var(--warn-dot),transparent_91%)]" : ""}>
      <td className="mono align-top !h-auto py-2">{p.port}</td>
      <td className="align-top !h-auto py-2 max-sm:!whitespace-normal">
        {c ? (
          <span className="flex flex-col">
            {/* The cable's state goes under the device when the table has no room for it beside:
                in full beside it, Edit cable was past the side at 744 and 1024 px. */}
            <span className="flex flex-wrap items-center gap-x-1.5 gap-y-1">
              {p.peer ? (
                <>
                  <Link to={`/devices/${p.peer.device_id}`} className="font-medium hover:underline">
                    {p.peer.device_name}
                  </Link>
                  <span className="mono text-ink-2">{p.peer.port}</span>
                </>
              ) : (
                <span className="text-ink-2">{t("detail.net.open_end")}</span>
              )}
              {c.status !== "connected" && <span className="tag">{t(`detail.cable.status.${c.status}`)}</span>}
            </span>
            {cableMeta && <span className="text-xs text-ink-3">{cableMeta}</span>}
          </span>
        ) : (
          <span className="text-ink-3">{t("detail.net.no_cable")}</span>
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
        {onCable && <span className="-ml-px block sm:hidden">{button("btn-flush")}</span>}
      </td>
      <td className="align-top !h-auto hidden py-2 sm:table-cell">{state}</td>
      {/* As high as the words of the row's first line. */}
      {onCable && <td className="align-top !h-auto hidden py-1 text-right sm:table-cell">{button()}</td>}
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
    <span className={`flex flex-col ${n.stale ? "opacity-70" : ""}`}>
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
