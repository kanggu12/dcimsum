// What a switch says of itself over SNMP on its network tab: each port with how it is doing, the
// VLANs it is in and how many addresses it has learned, as one table where the switch has six; and
// the learned addresses with whose they are, which is where a machine is plugged in when no LLDP
// tells of it.
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Fragment, useMemo, useState, type ReactNode } from "react";
import { Link } from "react-router";
import { api, call, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { Pager } from "../../components/Pager";
import { SearchField, Segmented, useDebounced } from "../../components/Fields";
import { HealthDot } from "../../components/Health";
import { ListBox } from "../../components/ListBox";
import { SkeletonRows } from "../../components/Skeleton";
import { formatTime, useT } from "../../i18n";
import { withUnit } from "../../lib/facts";
import { bits } from "../../lib/format";
import { findPorts, portsNow, type PortNow } from "../../lib/ports";
import { Dash, Section, useDevice } from "./parts";
import { useStand } from "../../components/Few";

// The tables of facts the two sections here stand for.
export const ofSwitch = new Set(["net.interfaces", "net.traffic", "switch.ports", "switch.port_vlans", "switch.macs", "switch.poe", "switch.poe_watts", "switch.poe_budget_watts"]);

// tellsPorts tells whether a device said over SNMP how its ports are.
export const tellsPorts = (facts: S["DeviceFacts"]) => facts.facts.some((f) => f.key === "switch.ports");

// How many ports are shown before "show all", as in the tables of facts.
const SHOWN = 12;
const PAGE = 12;

export function SwitchPorts({ facts }: { facts: S["DeviceFacts"] }) {
  const { t, locale } = useT();
  const { device: d } = useDevice();
  const [typed, setTyped] = useState("");
  const [which, setWhich] = useState<"all" | "up" | "down">("all");
  const [all, setAll] = useState(false);
  const { at: line, stand } = useStand<HTMLButtonElement>();
  const [open, setOpen] = useState("");
  const value = (k: string) => facts.facts.find((f) => f.key === k)?.value;
  const ports = useMemo(() => portsNow(value), [facts]); // eslint-disable-line react-hooks/exhaustive-deps
  const up = ports.filter((p) => p.state === "up").length;
  // A port with a fault open comes first: in a table cut at its twelfth row it was out of sight.
  const fault = new Map(d.issues.filter((i) => i.code === "link").map((i) => [i.subject, i.level]));
  const found = findPorts(ports, typed)
    .filter((p) => which === "all" || (p.state === "up") === (which === "up"))
    .sort((a, b) => Number(fault.has(b.port)) - Number(fault.has(a.port)));
  const rows = all ? found : found.slice(0, SHOWN);
  // A column the switch says nothing of on any port is left out.
  const has = (k: keyof PortNow) => ports.some((p) => p[k] !== null && p[k] !== "");
  const poe = value("switch.poe_watts");
  const budget = value("switch.poe_budget_watts");
  const cols = 5 + [has("alias"), has("vlan") || has("tagged"), has("rx"), has("rx"), has("faulty"), has("macs"), has("poe")].filter(Boolean).length;
  return (
    <Section
      id="switch-ports"
      title={t("detail.net.states")}
      extra={
        <>
          <span className="block">{t("detail.net.states.count", { n: up, of: ports.length })}</span>
          {typeof poe === "number" && (
            <span className="block">PoE {typeof budget === "number" ? t("now.of", { used: withUnit(locale, poe, "watts"), total: withUnit(locale, budget, "watts") }) : withUnit(locale, poe, "watts")}</span>
          )}
        </>
      }
    >
      <div data-filters className="mb-3 flex flex-wrap items-center gap-2.5">
        <SearchField label={t("detail.net.states.search")} text={typed} setText={setTyped} className="max-sm:basis-full" />
        <Segmented value={which} onChange={setWhich} label={t("detail.net.states")} options={(["all", "up", "down"] as const).map((v) => ({ value: v, label: t(v === "all" ? "detail.net.states.all" : `factval.${v}`) }))} />
      </div>
      {found.length === 0 ? (
        <p className="text-ink-2">{t("detail.net.states.none")}</p>
      ) : (
        <ListBox of="" className="-mx-2.5">
          <table className="table table-fit">
            <thead>
              <tr>
                <th>{t("detail.net.port")}</th>
                {has("alias") && <th className="max-sm:hidden">{t("factcol.alias")}</th>}
                <th>{t("factcol.state")}</th>
                <th className="num">{t("factcol.speed_mbps")}</th>
                {(has("vlan") || has("tagged")) && <th className="max-sm:hidden">VLAN</th>}
                {has("rx") && <th className="num max-sm:hidden">{t("detail.net.states.in")}</th>}
                {has("rx") && <th className="num max-sm:hidden">{t("detail.net.states.out")}</th>}
                {has("faulty") && <th className="num max-sm:hidden">{t("detail.net.states.faulty")}</th>}
                {has("macs") && <th className="num max-sm:hidden">MAC</th>}
                {has("poe") && <th className="max-sm:hidden">PoE</th>}
                <th className="w-[1%]" />
              </tr>
            </thead>
            <tbody>
              {rows.map((p) => (
                <Fragment key={p.port}>
                  <tr>
                    <td className="mono">{p.port}</td>
                    {has("alias") && <td className="max-w-[220px] truncate max-sm:hidden">{p.alias}</td>}
                    <td>
                      <State p={p} level={fault.get(p.port)} />
                    </td>
                    <td className="num">{p.speed && p.state === "up" ? withUnit(locale, p.speed, "mbps") : <Dash />}</td>
                    {(has("vlan") || has("tagged")) && (
                      <td className="max-sm:hidden">
                        <Vlans p={p} />
                      </td>
                    )}
                    {has("rx") && <td className="num tabular-nums max-sm:hidden">{p.rx === null ? <Dash /> : bits(p.rx)}</td>}
                    {has("rx") && <td className="num tabular-nums max-sm:hidden">{p.tx === null ? <Dash /> : bits(p.tx)}</td>}
                    {has("faulty") && <td className="num tabular-nums max-sm:hidden">{p.faulty === null ? <Dash /> : withUnit(locale, p.faulty, undefined)}</td>}
                    {has("macs") && <td className="num tabular-nums max-sm:hidden">{p.macs ? withUnit(locale, p.macs, undefined) : <Dash />}</td>}
                    {has("poe") && <td className="max-sm:hidden">{p.poe ? <Poe p={p} /> : <Dash />}</td>}
                    <td className="text-right pointer-coarse:py-1.5">
                      <button className="btn btn-quiet btn-sm" aria-expanded={open === p.port} onClick={() => setOpen(open === p.port ? "" : p.port)}>
                        {t(open === p.port ? "detail.history.hide" : "detail.history.show")}
                      </button>
                    </td>
                  </tr>
                  {open === p.port && (
                    <tr>
                      <td colSpan={cols} className="!h-auto !whitespace-normal pt-1 pb-3">
                        <More p={p} />
                      </td>
                    </tr>
                  )}
                </Fragment>
              ))}
            </tbody>
          </table>
        </ListBox>
      )}
      {found.length > SHOWN && (
        <button ref={line} className="btn btn-quiet btn-sm mt-1.5 -mb-1 -ml-[9px]" onClick={() => (all && stand(), setAll((a) => !a))}>
          {all ? t("detail.rows.fewer") : t("detail.rows.all", { n: found.length })}
        </button>
      )}
    </Section>
  );
}

// State is the port's light and word. Down is grey, as most ports of a switch have nothing in
// them; a port that should be up and is not has a fault open, and that gives the light.
function State({ p, level }: { p: PortNow; level?: string }) {
  const { t } = useT();
  if (!p.state) return <Dash />;
  const word = t(p.state === "off" ? "detail.net.states.off" : `factval.${p.state}`);
  if (level)
    return (
      <span className={`inline-flex items-center gap-2 ${level === "critical" ? "text-bad" : "text-warn"}`}>
        <HealthDot state={level} />
        {word}
      </span>
    );
  return (
    <span className={`inline-flex items-center gap-2 ${p.state === "up" ? "" : "text-ink-3"}`}>
      <span className={`dot ${p.state === "up" ? "dot-ok" : ""}`} />
      {word}
    </span>
  );
}

// Vlans is the VLAN a port's own traffic is in, and those it carries with their tag.
function Vlans({ p }: { p: PortNow }) {
  const { t } = useT();
  return (
    <>
      {p.vlan !== null && <span className="tabular-nums">{p.vlan}</span>}
      {p.tagged && <span className={`text-ink-2 tabular-nums ${p.vlan !== null ? "ml-2" : ""}`}>{t("detail.net.states.tagged", { vlans: p.tagged.replaceAll(",", ", ") })}</span>}
    </>
  );
}

function Poe({ p }: { p: PortNow }) {
  const { t } = useT();
  return <span className={p.poe === "fault" ? "text-bad" : ""}>{t(`factval.${p.poe}`)}</span>;
}

// More is the rest of a port, under its row. On a phone that is most of it: the table keeps the
// port in sight with its state and speed, and the columns a wider screen has are here.
function More({ p }: { p: PortNow }) {
  const ctx = useT();
  const { t, locale } = ctx;
  const narrow: [string, ReactNode][] = [
    [t("factcol.alias"), p.alias],
    ["VLAN", (p.vlan !== null || p.tagged) && <Vlans p={p} />],
    [t("detail.net.states.in"), p.rx !== null && bits(p.rx)],
    [t("detail.net.states.out"), p.tx !== null && bits(p.tx)],
    [t("detail.net.states.faulty"), p.faulty !== null && withUnit(locale, p.faulty, undefined)],
    ["PoE", p.poe && <Poe p={p} />],
  ];
  const items: [string, ReactNode][] = [
    [t("factcol.last_change"), p.since && formatTime(ctx, p.since, "long")],
    [t("factcol.addresses"), p.addresses.length > 0 && <span className="mono">{p.addresses.join(", ")}</span>],
    [t("factcol.mac"), p.mac && <span className="mono">{p.mac}</span>],
    [t("factcol.mtu"), p.mtu !== null && withUnit(locale, p.mtu, undefined)],
    [t("factcol.duplex"), p.duplex && t(`factval.${p.duplex}`)],
  ];
  const under = narrow.filter(([, v]) => v).length;
  return (
    <dl className="flex flex-wrap gap-x-8 gap-y-1.5">
      {[...narrow, ...items]
        .filter(([, v]) => v)
        .map(([k, v], i) => (
          <div key={k} className={`flex items-baseline gap-2 ${i < under ? "sm:hidden" : ""}`}>
            <dt className="text-ink-3">{k}</dt>
            <dd>{v}</dd>
          </div>
        ))}
    </dl>
  );
}

// Learned is the MAC address table: who is behind which port. A port that leads to other switches
// has learned everything there is, and its addresses are left out by the server.
export function Learned() {
  const { t } = useT();
  const { device: d } = useDevice();
  const [typed, setTyped] = useState("");
  const [offset, setOffset] = useState(0);
  const q = useDebounced(typed.trim());
  const list = useQuery({
    queryKey: ["device", d.id, "macs", q, offset],
    queryFn: () => call(api.GET("/devices/{id}/macs", { params: { path: { id: d.id }, query: { q: q || undefined, limit: PAGE, offset } } })),
    placeholderData: keepPreviousData,
  });
  if (list.error && !list.data)
    return (
      <Section name="macs" title={t("detail.net.macs")}>
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      </Section>
    );
  // Nothing learned: no section, as there is none for the other tables a switch does not have.
  if (list.data && list.data.total === 0 && !q) return null;
  return (
    <Section name="macs" title={t("detail.net.macs")} extra={list.data && t("detail.net.macs.n", { n: list.data.total })}>
      <div data-filters className="mb-3 flex flex-wrap items-center gap-2.5">
        <SearchField
          label={t("detail.net.macs.search")}
          text={typed}
          setText={(v) => {
            setTyped(v);
            setOffset(0);
          }}
          className="max-sm:basis-full"
        />
        <span className="flex-1" />
        {list.data && <Pager offset={offset} limit={PAGE} total={list.data.total} onChange={setOffset} />}
      </div>
      {list.data?.items.length === 0 ? (
        <p className="text-ink-2">{t("detail.net.macs.none")}</p>
      ) : (
        <ListBox of="" className="-mx-2.5">
          <table className="table table-fit">
            <thead>
              <tr>
                <th>{t("detail.net.port")}</th>
                <th>{t("factcol.mac")}</th>
                <th className="hidden sm:table-cell">VLAN</th>
                <th>{t("detail.net.macs.whose")}</th>
              </tr>
            </thead>
            <tbody className={list.isPlaceholderData ? "opacity-60" : ""}>
              {!list.data && <SkeletonRows rows={4} cols={["", "", "hidden sm:table-cell", ""]} />}
              {list.data?.items.map((m) => (
                <tr key={`${m.port} ${m.vlan} ${m.mac}`}>
                  <td className="mono">{m.port}</td>
                  <td className="mono">{m.mac}</td>
                  <td className="hidden tabular-nums sm:table-cell">{m.vlan || <Dash />}</td>
                  {/* On a phone the port of the device goes under its name when the row is full: the
                      three columns were a few pixels wider than the pane, and the port was cut. */}
                  <td className="max-sm:py-2 max-sm:whitespace-normal">
                    {m.owner_id ? (
                      <>
                        <Link to={`/devices/${m.owner_id}`} className="font-medium hover:underline">
                          {m.owner_name}
                        </Link>
                        {/* A space, where the line may break: a margin alone kept the two as one word. */}
                        {m.interface && (
                          <>
                            {" "}
                            <span className="mono ml-0.5 text-ink-2">{m.interface}</span>
                          </>
                        )}
                      </>
                    ) : (
                      <span className="text-ink-3">{t("detail.net.macs.unknown")}</span>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </ListBox>
      )}
    </Section>
  );
}
