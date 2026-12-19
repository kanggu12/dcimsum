// The network tab: each port with the cable on record beside what LLDP sees there, then the
// interfaces collection read, by the catalog.
import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router";
import { api, call, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { SkeletonSections, useArrive } from "../../components/Skeleton";
import { useT } from "../../i18n";
import { useCatalog } from "../../lib/facts";
import { FactSections } from "./Facts";
import { CollectState, Section, StaleNote, useDevice, useFacts, useRuns } from "./parts";
import { inOrder } from "../../lib/text";

// LLDP neighbors are shown in the table of ports, against the cables; the same list again as a
// table of its own would only repeat it.
const shownWithPorts = new Set(["lldp.neighbors"]);

type Port = {
  port: string;
  cable?: S["Cable"];
  peer?: S["CableEnd"];
  neighbor?: S["ObservedNeighbor"];
  drift?: S["DriftItem"];
};

// ports joins the recorded cables and the neighbors LLDP saw on the local port's name.
export function ports(deviceID: number, cables: S["Cable"][], neighbors: S["ObservedNeighbor"][], drift: S["DriftItem"][]): Port[] {
  const by = new Map<string, Port>();
  const at = (name: string) => {
    // Port names are compared as the drift check compares them: without case.
    const k = name.toLowerCase();
    let p = by.get(k);
    if (!p) by.set(k, (p = { port: name }));
    return p;
  };
  for (const c of cables) {
    // A cable between two ports of this device is at both of them.
    if (c.a.device_id === deviceID) Object.assign(at(c.a.port), { cable: c, peer: c.b });
    if (c.b?.device_id === deviceID) Object.assign(at(c.b.port), { cable: c, peer: c.a });
  }
  for (const n of neighbors) at(n.local_port).neighbor = n;
  for (const x of drift) if (x.kind === "cable" || x.kind === "neighbor") at(x.field).drift = x;
  return [...by.values()].sort((a, b) => inOrder(a.port, b.port));
}

export function NetworkTab() {
  const { t } = useT();
  const { device: d } = useDevice();
  const facts = useFacts(d.id);
  const runs = useRuns(d.id);
  const catalog = useCatalog();
  const cables = useQuery({
    queryKey: ["cables", { device_id: d.id }],
    queryFn: () => call(api.GET("/cables", { params: { query: { device_id: d.id, limit: 1000 } } })),
  });
  const error = facts.data && catalog.data && cables.data ? null : facts.error || catalog.error || cables.error;
  // The tab fades in where its skeleton stood, when it had to wait.
  const arrive = useArrive(!!(facts.data && catalog.data && cables.data));
  if (error) return <ErrorNote error={error} retry={() => (facts.refetch(), catalog.refetch(), cables.refetch())} />;
  // Waiting: the ports and the interfaces as sections of lines.
  if (!facts.data || !catalog.data || !cables.data) return <SkeletonSections n={2} />;

  const list = ports(d.id, cables.data.items, facts.data.neighbors, facts.data.drift);
  const address = facts.data.drift.find((x) => x.kind === "address");
  const keys = new Set(catalog.data.filter((c) => c.group === "network" && !shownWithPorts.has(c.key)).map((c) => c.key));
  const anyFacts = facts.data.facts.some((f) => keys.has(f.key)) || facts.data.missing.some((m) => keys.has(m.key));

  return (
    <div className={`panel ${arrive}`}>
      <StaleNote source="ssh" runs={runs.data?.items} />
      {address && (
        <div className="flex items-start gap-2.5 border-b border-line bg-[color-mix(in_oklab,var(--warn-dot),transparent_91%)] px-4 py-2.5 sm:px-5">
          <span className="dot dot-warn mt-1.5" />
          <span className="min-w-0 flex-1 break-words">
            {t("detail.net.address_drift", { recorded: address.recorded })} <span className="mono text-warn">{address.observed}</span>
          </span>
        </div>
      )}
      <Section title={t("detail.net.ports")} extra={list.length > 0 ? t("detail.net.cables", { n: cables.data.items.length }) : undefined}>
        {list.length === 0 ? (
          <p className="text-ink-2">{t("detail.net.none")}</p>
        ) : (
          <div className="-mx-2.5 overflow-x-auto">
            <table className="table">
              <thead>
                <tr>
                  <th>{t("detail.net.port")}</th>
                  <th>{t("detail.net.cable")}</th>
                  <th>{t("detail.net.lldp")}</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {list.map((p) => (
                  <PortRow key={p.port} p={p} />
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Section>
      {anyFacts ? (
        <FactSections groups={["network"]} data={facts.data} catalog={catalog.data} skip={shownWithPorts} splitTables />
      ) : (
        <Section title={t("fact.net.interfaces")}>
          <CollectState source="ssh" runs={runs.data?.items} compact />
        </Section>
      )}
    </div>
  );
}

function PortRow({ p }: { p: Port }) {
  const { t } = useT();
  const c = p.cable;
  const n = p.neighbor;
  const differs = p.drift?.kind === "cable";
  const unrecorded = p.drift?.kind === "neighbor";
  const matches = !p.drift && c && n;
  const cableMeta = c && [c.label, t(`detail.cable.kind.${c.kind}`), c.length_m ? `${c.length_m} m` : ""].filter(Boolean).join(", ");
  return (
    <tr className={p.drift ? "bg-[color-mix(in_oklab,var(--warn-dot),transparent_91%)]" : ""}>
      <td className="mono align-top !h-auto py-2">{p.port}</td>
      <td className="align-top !h-auto py-2">
        {c ? (
          <span className="flex flex-col">
            <span className="flex items-center gap-1.5">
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
      <td className="align-top !h-auto py-2">
        {n ? (
          <span className="flex flex-col">
            <span className="flex items-center gap-1.5">
              {n.system_name ? (
                <Link to={`/devices?q=${encodeURIComponent(n.system_name)}`} className={`hover:underline ${differs ? "text-warn" : ""}`}>
                  {n.system_name}
                </Link>
              ) : (
                <span className="mono text-ink-2">{n.chassis_id}</span>
              )}
              <span className={`mono ${differs ? "text-warn" : "text-ink-2"}`}>{n.port_id || n.port_descr}</span>
            </span>
            {n.mgmt_address && <span className="mono text-xs text-ink-3">{n.mgmt_address}</span>}
          </span>
        ) : (
          <span className="text-ink-3">-</span>
        )}
      </td>
      <td className="align-top !h-auto py-2">
        {differs ? (
          <span className="tag tag-warn">{t("detail.differs")}</span>
        ) : unrecorded ? (
          <span className="tag tag-warn">{t("detail.net.unrecorded")}</span>
        ) : matches ? (
          <span className="inline-flex items-center gap-1.5 text-ink-2">
            <span className="dot dot-ok" />
            {t("detail.net.matches")}
          </span>
        ) : null}
      </td>
    </tr>
  );
}
