// The first tab of a device: what is wrong with it and how it is doing now, what was recorded
// beside what collection saw, where the two disagree, how collection of it goes, and the notes
// people keep on it.
import { useQuery } from "@tanstack/react-query";
import { ExternalLink } from "lucide-react";
import { Fragment, useEffect, useState, type ReactNode } from "react";
import { Link, useLocation } from "react-router";
import { api, call, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { ModelDays } from "../../components/ModelDays";
import { Copyable } from "../../components/Copyable";
import { PhotoPane } from "../../components/photos/album";
import { ShellCopy } from "../../components/ShellCopy";
import { formatTime, useT } from "../../i18n";
import { bytes } from "../../lib/format";
import { driftWhat } from "../../lib/drift";
import { duration, isData, rowsOf } from "../../lib/facts";
import { useMatch } from "../../lib/match";
import { kgText } from "../../lib/weight";
import { hasWay, isPassive, lastTry, sourceNames, systemWay, ways, type Way } from "../../lib/ways";
import { CheckFinding } from "../rack/Checked";
import { webPage } from "./BmcControl";
import { Knock } from "./Knock";
import { PanelPairs } from "./NetworkTab";
import { Now } from "./Now";
import { Outlets } from "./Outlets";
import { Seat } from "./Seat";
import { CollectState, collectState, Dash, Outcome, Since, useDevice, useErrorText, useFacts, useRuns, lastRun, noWay, Why } from "./parts";

// Addresses a machine always has, which say nothing about where it is reached.
const local = (a: string) => a.startsWith("127.") || a === "::1" || a.toLowerCase().startsWith("fe80:");

// seenAddresses are the addresses collection saw on the interfaces, without their prefix length.
export function seenAddresses(facts: S["DeviceFacts"] | undefined): string[] {
  const iface = facts?.facts.find((f) => f.key === "net.interfaces");
  const out: string[] = [];
  for (const r of rowsOf(iface?.value)) {
    const list = Array.isArray(r.addresses) ? r.addresses : [];
    for (const a of list) {
      const addr = String(a).split("/")[0] ?? "";
      if (addr && !local(addr) && !out.includes(addr)) out.push(addr);
    }
  }
  return out;
}

// emptyWhy tells whether the table has to say why its seen side is empty or stale.
const emptyWhy = (d: S["Device"]) => ["never", "failed", "no_address"].includes(collectState(d, "any"));

export function OverviewTab() {
  const ctx = useT();
  const { t } = ctx;
  const { device: d, operator, album } = useDevice();
  const facts = useFacts(d.id);
  const runs = useRuns(d.id);
  const o = d.observed;
  const drift = facts.data?.drift ?? [];
  const find = (kind: string, field: string) => drift.find((x) => x.kind === kind && x.field === field);
  const bmcIP = facts.data?.facts.find((f) => f.key === "bmc.ip")?.value;

  // The host address, against the addresses the system has.
  const addrs = seenAddresses(facts.data);
  const others = addrs.filter((a) => a !== d.host_ip);
  const addressSeen = addrs.length ? (
    <span title={addrs.join(", ")}>
      {d.host_ip && addrs.includes(d.host_ip) ? (
        <Copyable className="mono" text={d.host_ip} />
      ) : (
        others.slice(0, 2).map((a, i) => (
          <span key={a} className="mono">
            {i > 0 && ", "}
            <Copyable text={a} />
          </span>
        ))
      )}
      {d.host_ip && addrs.includes(d.host_ip) && others.length > 0 && <span className="ml-1.5 text-ink-3">{t("detail.more", { n: others.length })}</span>}
    </span>
  ) : d.host_ip && ["ok", "partial"].includes(lastTry(o, systemWay(d)).outcome) && (systemWay(d) === "ssh" || !d.snmp_address) ? (
    // No list of addresses was read, but the device answered on its host address.
    <Copyable className="mono" text={d.host_ip} />
  ) : null;

  const rows: { key: string; label: string; rec: ReactNode; seen: ReactNode; drift?: S["DriftItem"]; mono?: boolean }[] = [
    { key: "manufacturer", label: t("device.manufacturer"), rec: d.recorded_manufacturer, seen: o.manufacturer, drift: find("identity", "manufacturer") },
    { key: "model", label: t("device.model"), rec: d.recorded_model, seen: o.model, drift: find("identity", "model") },
    { key: "serial", label: t("device.serial"), rec: d.recorded_serial && <Copyable text={d.recorded_serial} />, seen: o.serial && <Copyable text={o.serial} />, drift: find("identity", "serial"), mono: true },
    { key: "hostname", label: t("device.hostname"), rec: d.recorded_hostname && <Copyable text={d.recorded_hostname} />, seen: o.hostname && <Copyable text={o.hostname} />, drift: find("hostname", "hostname"), mono: true },
    {
      key: "address",
      label: t("device.host_ip"),
      rec: d.host_ip && (
        <Copyable className="mono" text={d.host_ip} extra={hasWay(d, "ssh") && <ShellCopy device={d} operator={operator} />}>
          {d.host_ip}
          {d.ssh_port !== 22 && <span className="text-ink-3">:{d.ssh_port}</span>}
        </Copyable>
      ),
      seen: addressSeen,
      drift: find("address", "host_ip"),
    },
    ...(hasWay(d, "snmp") && !d.bmc_address ? [] : [{
      key: "bmc",
      label: t("device.bmc_address"),
      rec: d.bmc_protocol === "none" ? <span className="text-ink-3">{t("device.bmc_protocol.none")}</span> : d.bmc_address && (
        // The machine's own page is beside its address: the next thing one does with it.
        <Copyable className="mono" text={d.bmc_address} extra={<a href={webPage(d)} target="_blank" rel="noreferrer" className="-my-0.5 flex size-5 flex-none items-center justify-center rounded-xs text-ink-3 hover:bg-[var(--hover)] hover:text-ink" aria-label={t("bmcctl.web")} title={t("bmcctl.web")}>
            <ExternalLink size={14} />
          </a>} />
      ),
      seen: typeof bmcIP === "string" && bmcIP ? <Copyable className="mono" text={bmcIP} /> : null,
    }]),
    // Only one that is not the host address: most switches and PDUs have the one.
    ...(d.snmp_enabled && d.snmp_address
      ? [{ key: "snmp", label: t("device.snmp_address"), rec: <span className="mono">{d.snmp_address}</span>, seen: ["ok", "partial"].includes(o.last_snmp) ? <span className="mono">{d.snmp_address}</span> : null }]
      : []),
  ];

  const fact = (k: string) => facts.data?.facts.find((f) => f.key === k)?.value;
  const up = fact("uptime.seconds");
  // "8 x EX-G80": the GPUs by their names.
  const cards = new Map<string, number>();
  for (const r of rowsOf(fact("gpu.devices"))) cards.set(String(r.name ?? ""), (cards.get(String(r.name ?? "")) ?? 0) + 1);
  const gpus = [...cards].filter(([name]) => name).map(([name, n]) => `${n} x ${name}`);

  const all: [string, ReactNode][] = [
    [t("device.os"), o.os],
    [t("device.cpu"), o.cpu],
    [t("device.memory"), o.memory_bytes ? bytes(o.memory_bytes) : ""],
    ...(gpus.length ? [[t("factgroup.gpu"), gpus.join(", ")] as [string, ReactNode]] : []),
    [t("fact.uptime.seconds"), typeof up === "number" ? <span title={formatTime(ctx, new Date(Date.now() - up * 1000).toISOString(), "long")}>{duration(ctx.locale, up)}</span> : ""],
  ];
  // A PDU or a patch panel has no processor or operating system to miss, and of what nothing
  // reaches nothing is seen: dashes there would only ask why.
  const bare = d.kind === "patch_panel" || noWay(d);
  const passive = isPassive(d);
  const seenOnly = d.kind === "pdu" || bare ? all.filter(([, v]) => v) : all;

  // A few differences go into the column on the right, which is the shorter one by about as much.
  const two = useMatch("(min-width: 1024px)");
  const beside = two && d.rack_id != null && d.kind !== "pdu" && drift.length > 0 && drift.length <= 3;

  return (
    <>
    <Now />
    <div className="grid gap-4 lg:grid-cols-[minmax(0,3fr)_minmax(300px,2fr)] xl:grid-cols-[minmax(0,2fr)_minmax(340px,1fr)]">
      <div className="flex min-w-0 flex-col gap-4">
        {/* What a PDU is asked about first. */}
        {d.kind === "pdu" && <Outlets />}
        {/* And what a patch panel is for. */}
        {d.kind === "patch_panel" && <PanelPairs />}
        {/* Nothing is ever seen of a panel: what is recorded of it stands with what people wrote, and
            what a check at the rack found of it here. */}
        {passive && <CheckFinding device={d.id} alone />}
        {!passive && (
          <section className={`panel ${drift.length || d.rack_id != null ? "" : "flex-1"}`}>
            {/* Headings here sit 12 px down: their capitals then stand as far from the top as the
                last row's words from the foot. */}
            <h2 className="px-4 pt-3 pb-2 sm:px-5">{t("detail.compare")}</h2>
            {facts.error && !facts.data && (
              <div className="px-4 pb-3 sm:px-5">
                <ErrorNote error={facts.error} retry={() => facts.refetch()} />
              </div>
            )}
            <CheckFinding device={d.id} />
            {/* Why the seen side is empty, and what to do about it. */}
            {emptyWhy(d) && (
              <div className="border-t border-line px-4 py-3 sm:px-5">
                <CollectState source="any" runs={runs.data?.items} compact />
              </div>
            )}
            {/* On a phone each name goes on a line of its own above its two values, so that the
                values keep the width an address needs. */}
            <table className="w-full table-fixed border-t border-line">
              <thead>
                <tr className="text-left text-ink-2">
                  <th className="hidden w-[24%] py-2 pr-3 pl-5 font-[550] sm:table-cell" />
                  <th className="py-2 pr-3 pl-4 font-[550] sm:pl-0">{t("detail.recorded")}</th>
                  <th className="py-2 pr-4 font-[550] sm:pr-5">{t("detail.seen")}</th>
                </tr>
              </thead>
              <tbody>
                {[
                  ...(bare ? rows.filter((r) => r.rec || r.seen || ["manufacturer", "model", "serial"].includes(r.key)) : rows),
                  ...seenOnly.map(([label, v]) => ({ key: label, label, rec: null, seen: v || null, drift: undefined, mono: false })),
                ].map((r) => {
                  const bg = r.drift ? "bg-[color-mix(in_oklab,var(--warn-dot),transparent_91%)]" : "";
                  return (
                    <Fragment key={r.key}>
                      <tr className={`border-t border-line sm:hidden ${bg}`}>
                        <td colSpan={2} className="px-4 pt-2 text-ink-3">
                          {r.label}
                        </td>
                      </tr>
                      <tr className={`align-top sm:border-t sm:border-line ${bg}`}>
                        <td className="hidden py-2 pr-3 pl-5 text-ink-3 sm:table-cell">{r.label}</td>
                        <td className={`pt-0.5 pr-3 pb-2 pl-4 break-words sm:pt-2 sm:pl-0 ${r.mono && r.rec ? "mono" : ""}`}>{r.rec || <Dash />}</td>
                        <td className="pt-0.5 pr-4 pb-2 break-words sm:pt-2 sm:pr-5">
                          {r.drift ? (
                            <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
                              <Copyable className={`text-warn ${r.mono || isData(r.drift.observed) ? "mono" : ""}`} text={r.drift.observed} />
                              <span className="tag tag-warn">{t("detail.differs")}</span>
                            </span>
                          ) : r.seen ? (
                            <span className={r.mono ? "mono" : ""}>{r.seen}</span>
                          ) : (
                            <Dash />
                          )}
                        </td>
                      </tr>
                    </Fragment>
                  );
                })}
              </tbody>
            </table>
          </section>
        )}
        {drift.length > 0 && !beside && <Differences items={drift} />}
        {d.rack_id != null && d.kind !== "pdu" && !passive && <About wide />}
      </div>
      <div className="flex min-w-0 flex-col gap-4">
        {/* In a rack: where it stands first, and the notes under the record, so that the two
            columns come out about as long as each other. */}
        <Seat />
        {beside && <Differences items={drift} />}
        {!passive && <Collection />}
        {/* A PDU's outlets already make the left column the long one, and so do a panel's pairs. */}
        {(d.rack_id == null || d.kind === "pdu" || passive) && <About />}
      </div>
    </div>
    <PhotoPane album={album} className="mt-4" />
    </>
  );
}

// Differences lists every disagreement of the device, each with where to look at it.
function Differences({ items }: { items: S["DriftItem"][] }) {
  const { t } = useT();
  const { device: d } = useDevice();
  return (
    <section className={`panel ${d.rack_id == null ? "flex-1" : ""}`}>
      <div className="flex items-center gap-2.5 px-4 pt-3 pb-2 sm:px-5">
        <span className="dot dot-warn" />
        <h2 className="flex-1">{t("detail.differences", { n: items.length })}</h2>
      </div>
      <ul>
        {items.map((x) => {
          const tab = x.kind === "identity" || x.kind === "hostname" ? "hardware" : "network";
          return (
            <li key={`${x.kind}-${x.field}`} className="border-t border-line">
              <Link to={`/devices/${d.id}/${tab}`} className="grid gap-x-4 gap-y-0.5 px-4 py-2.5 hover:bg-[var(--hover)] sm:grid-cols-[minmax(0,1fr)_auto] sm:px-5">
                <span className="min-w-0">
                  <span className="font-medium">{driftWhat(t, x)}</span>
                  {/* Each with its word, also where the two do not fit on one line. */}
                  <span className="mt-0.5 flex flex-wrap gap-x-4 text-ink-2">
                    {x.recorded && (
                      <span className="min-w-0 break-words">
                        {t("detail.recorded")} <span className="mono text-ink">{x.recorded}</span>
                      </span>
                    )}
                    <span className="min-w-0 break-words">
                      {t("detail.seen")} <span className="mono text-warn">{x.observed}</span>
                    </span>
                  </span>
                </span>
                <Since at={x.since} className="text-ink-3" />
              </Link>
            </li>
          );
        })}
      </ul>
    </section>
  );
}

// Collection is how collecting from the device goes: the last try of each way, how often, by
// which path and credential, and the button to collect now.
function Collection() {
  const { t, locale } = useT();
  const { device: d, operator, collectOff, enableCollect } = useDevice();
  const errorText = useErrorText();
  const runs = useRuns(d.id);
  const settings = useQuery({ queryKey: ["settings"], queryFn: () => call(api.GET("/settings")) });
  // Which credential each way uses is for operators: the API does not tell viewers. Its key is
  // its own kind, as the events of credentials and rules name it (api/queries.ts).
  const creds = useQuery({
    queryKey: ["device-credentials", d.id],
    queryFn: () => call(api.GET("/devices/{id}/credentials", { params: { path: { id: d.id } } })),
    enabled: operator,
  });
  const o = d.observed;
  // How often everything is read: a switch nobody signs in to goes by the interval of SNMP.
  const key = systemWay(d) === "snmp" ? "collect.snmp_full_interval_min" : "collect.ssh_interval_min";
  const every = d.collect_interval_min ?? (settings.data?.items.find((s) => s.key === key)?.value as number | undefined);
  // SNMP stands here only for a device it is turned on for: most devices do not answer it, and a
  // line on each of them would say nothing.
  const shown = ways.filter((w) => w !== "snmp" || d.snmp_enabled);

  const line = (source: Way) => {
    if (!hasWay(d, source)) return <span className="text-ink-3">{t(source === "bmc" ? "detail.no_bmc" : "detail.no_host_ip")}</span>;
    const { at, outcome, error: cls } = lastTry(o, source);
    // A refusal for a connection that waits for an admin is amber and says only that.
    const held = cls === "reach_unconfirmed";
    if (!at) return <span className="text-ink-3">{t("detail.never")}</span>;
    const run = lastRun(runs.data?.items, source);
    return (
      <span className="flex flex-col gap-0.5">
        <span className="flex flex-wrap items-center gap-x-2">
          <Outcome outcome={outcome} cls={cls} className={outcome === "failed" ? (held ? "text-warn" : "text-bad") : ""} />
          {outcome === "failed" && cls && !held && <span className="text-bad">{errorText(cls)}</span>}
          <Since at={at} className="text-ink-3" />
          {source === "bmc" && run && <span className="text-ink-3">{sourceNames[run.source]}</span>}
        </span>
        {/* Why in the page's language, with the link to put it right; the server's sentence
            folded under it. */}
        {outcome === "failed" && <Why cls={cls} detail={run?.error_detail} source={source} />}
      </span>
    );
  };
  const cred = (purpose: string) => {
    const c = creds.data?.items.find((x) => x.purpose === purpose);
    if (!c || !c.name) return <span className="text-ink-3">{t("detail.no_credential")}</span>;
    return (
      <span>
        {c.name} <span className="text-ink-3">{t(c.via === "device" ? "detail.cred.device" : "detail.cred.rule")}</span>
      </span>
    );
  };

  return (
    // The last of its column where the notes are in the other one: it ends with that.
    <section className={`panel ${d.rack_id != null && d.kind !== "pdu" ? "flex-1" : ""}`}>
      <h2 className="px-4 pt-3 pb-2 sm:px-5">{t("detail.collection")}</h2>
      {noWay(d) ? (
        <p className="border-t border-line px-4 pt-3 pb-3 text-ink-2 sm:px-5">{t("detail.state.no_address_any")}</p>
      ) : !d.collect_enabled ? (
        // The button under the words, so that it is always what ends the pane: 16 px under it
        // match the heading's capitals over the words. Without it the words end the pane, 12 px
        // under them as over the heading.
        <div className={`flex flex-wrap items-center gap-3 border-t border-line px-4 pt-3 sm:px-5 ${operator ? "pb-4" : "pb-3"}`}>
          <span className="basis-full text-ink-2">{t("detail.state.off")}</span>
          {operator && (
            <button className="btn btn-sm" onClick={enableCollect}>
              {t("detail.state.turn_on")}
            </button>
          )}
        </div>
      ) : (
        <dl className="grid grid-cols-[128px_minmax(0,1fr)] gap-x-4 gap-y-2.5 border-t border-line px-4 py-3 sm:px-5">
          {shown.map((w) => (
            <Fragment key={w}>
              <dt className="text-ink-3">{t(`collect.source.${w}`)}</dt>
              <dd className="min-w-0">{line(w)}</dd>
            </Fragment>
          ))}
          <dt className="text-ink-3">{t("detail.every")}</dt>
          <dd>
            {every ? duration(locale, every * 60) : <Dash />}
            {d.collect_interval_min == null && <span className="ml-1.5 text-ink-3">{t("detail.every.default")}</span>}
          </dd>
          <dt className="text-ink-3">{t("device.access_path")}</dt>
          <dd>{d.access_path_name || t("device.direct")}</dd>
          {d.bmc_protocol !== "none" && d.bmc_access_path_id != null && (
            <>
              <dt className="text-ink-3">{t("device.bmc_access_path")}</dt>
              <dd>{d.bmc_access_path_name}</dd>
            </>
          )}
          {operator && (
            <>
              <dt className="text-ink-3">{t("detail.credentials")}</dt>
              <dd className="grid grid-cols-[44px_minmax(0,1fr)] gap-y-0.5">
                {shown
                  // A rule for every device gives one to a PDU as well, for ways it does not have.
                  .filter((w) => hasWay(d, w) || (!hasWay(d, "snmp") && (w !== "bmc" || d.bmc_protocol !== "none")))
                  .map((w) => (
                    <Fragment key={w}>
                      <span className="text-ink-2">{w.toUpperCase()}</span>
                      {cred(w)}
                    </Fragment>
                  ))}
              </dd>
              {shown.some((w) => hasWay(d, w)) && (
                <>
                  <dt className="text-ink-3">{t("knock.title")}</dt>
                  <dd>
                    <Knock id={d.id} />
                  </dd>
                </>
              )}
            </>
          )}
        </dl>
      )}
      {/* A credential refused three times in a row is not tried again by the schedule, so that a
          wrong password does not lock the account; collecting now tries it again. */}
      {d.collect_enabled &&
        creds.data?.paused.map((p) => (
          <p key={p.credential_id} className="flex items-start gap-2.5 border-t border-line px-4 py-2.5 sm:px-5">
            <span className="dot dot-bad mt-1.5" />
            <span>{t("detail.paused", { name: p.name, n: p.failures })}</span>
          </p>
        ))}
      {/* Said once: beside the table when that says why the seen side is empty, else here. */}
      {collectOff && !emptyWhy(d) && <p className="border-t border-line px-4 py-2.5 text-ink-2 sm:px-5">{t("detail.state.server_off")}</p>}
    </section>
  );
}

// LifeRows are the days of the device's life in the list of what people wrote about it: when it
// was bought, the end of its warranty, its support contract, and the days kept for its model, which
// an operator changes here for all the devices of the model at once.
function LifeRows() {
  const { t } = useT();
  const { device: d, operator } = useDevice();
  const [editing, setEditing] = useState(false);
  // How long is left is the server's word, in the device's issue: from the days of the settings on.
  const soon = d.issues.find((i) => i.code === "life.warranty_ending");
  const ended = !soon && !!d.warranty_ends && d.warranty_ends < today();
  const unsupported = d.issues.some((i) => i.code === "life.end_of_support");
  const contract = [d.support_contract, d.support_number].filter(Boolean);
  // An issue of the warranty or of the model's support leads here.
  const { hash } = useLocation();
  useEffect(() => {
    if (hash === "#life") document.getElementById("life")?.scrollIntoView({ block: "center" });
  }, [hash]);
  return (
    <>
      <dt className="text-ink-3">{t("life.bought")}</dt>
      <dd className={d.bought_on ? "mono" : ""}>{d.bought_on || <Dash />}</dd>
      <dt className="text-ink-3">{t("life.warranty")}</dt>
      <dd className="flex flex-wrap items-center gap-x-2 gap-y-1">
        {d.warranty_ends ? <span className="mono">{d.warranty_ends}</span> : <Dash />}
        {soon && <span className="tag tag-warn">{soon.value ? t("life.left", { n: soon.value }) : t("life.today")}</span>}
        {ended && <span className="tag">{t("life.ended")}</span>}
      </dd>
      <dt className="text-ink-3">{t("life.contract")}</dt>
      <dd className="break-words">
        {contract.length ? (
          <>
            {d.support_contract}
            {d.support_number && <span className={`mono ${d.support_contract ? "ml-2 text-ink-2" : ""}`}>{d.support_number}</span>}
          </>
        ) : (
          <Dash />
        )}
      </dd>
      {/* A model's days belong to its maker and model as recorded: none without a model. */}
      {d.recorded_model && (
        <>
          <dt className="text-ink-3">{t("life.model_support")}</dt>
          <dd className="flex flex-wrap items-center gap-x-2 gap-y-1">
            {d.end_of_support ? <span className="mono">{d.end_of_support}</span> : <Dash />}
            {unsupported && <span className="tag tag-warn">{t("life.unsupported")}</span>}
            {d.end_of_sale && <span className="text-ink-3">{t("life.sold_until", { day: d.end_of_sale })}</span>}
            {operator && (
              // Named for what it edits: the device's own Edit is on the same page.
              <button className="btn btn-quiet btn-sm -my-1" onClick={() => setEditing(true)} aria-label={t("life.model.edit", { model: d.recorded_model })}>
                {t("action.edit")}
              </button>
            )}
          </dd>
        </>
      )}
      {editing && <ModelDays maker={d.recorded_manufacturer ?? ""} model={d.recorded_model ?? ""} onClose={() => setEditing(false)} />}
    </>
  );
}

// today is this browser's day, written as the days are: the end of a warranty is said as ended from
// the day after it.
const today = () => {
  const n = new Date();
  return `${n.getFullYear()}-${String(n.getMonth() + 1).padStart(2, "0")}-${String(n.getDate()).padStart(2, "0")}`;
};

// About is what people wrote about the device beyond what it is: role, tags, asset tag, notes.
// wide lays it out in two columns, where it has the room.
function About({ wide = false }: { wide?: boolean }) {
  const ctx = useT();
  const { t } = ctx;
  const { device: d } = useDevice();
  const place = [t(`device.face.${d.face}`), d.full_depth ? t("device.full_depth") : "", d.bays > 1 ? t("device.bay.n", { n: d.bay, of: d.bays }) : "", d.height_u ? `${d.height_u} U` : ""].filter(Boolean).join(", ");
  return (
    // An issue of its warranty or its model's support leads here.
    <section id="life" className={`panel ${d.kind === "pdu" || d.kind === "patch_panel" ? "" : "flex-1"}`}>
      <h2 className="px-4 pt-3 pb-2 sm:px-5">{t("detail.about")}</h2>
      <dl className={`grid grid-cols-[128px_minmax(0,1fr)] gap-x-4 gap-y-2.5 border-t border-line px-4 py-3 sm:px-5 ${wide ? "md:grid-cols-[104px_minmax(0,1fr)_104px_minmax(0,1fr)]" : ""}`}>
        <dt className="text-ink-3">{t("device.kind")}</dt>
        <dd>{t(`kind.${d.kind}`)}</dd>
        <dt className="text-ink-3">{t("device.role")}</dt>
        <dd>{d.role_name || <Dash />}</dd>
        {isPassive(d) && (
          <>
            <dt className="text-ink-3">{t("device.manufacturer")}</dt>
            <dd className="break-words">{d.recorded_manufacturer || <Dash />}</dd>
            <dt className="text-ink-3">{t("device.model")}</dt>
            <dd className="break-words">{d.recorded_model || <Dash />}</dd>
            <dt className="text-ink-3">{t("device.serial")}</dt>
            <dd className={d.recorded_serial ? "mono break-words" : ""}>{d.recorded_serial ? <Copyable text={d.recorded_serial} /> : <Dash />}</dd>
          </>
        )}
        <dt className="text-ink-3">{t("device.tags")}</dt>
        <dd className="flex flex-wrap gap-1.5">{d.tags?.length ? d.tags.map((x) => <span key={x} className="tag max-w-full" title={x}><span className="truncate">{x}</span></span>) : <Dash />}</dd>
        <dt className="text-ink-3">{t("device.asset_tag")}</dt>
        <dd className={d.asset_tag ? "mono" : ""}>{d.asset_tag || <Dash />}</dd>
        {d.rack_id && (
          <>
            <dt className="text-ink-3">{t("detail.mounting")}</dt>
            <dd>{place}</dd>
          </>
        )}
        {d.weight_kg != null && (
          <>
            <dt className="text-ink-3">{t("device.weight")}</dt>
            <dd>{kgText(ctx.locale, d.weight_kg, 3)} kg</dd>
          </>
        )}
        <LifeRows />
        <dt className="text-ink-3">{t("detail.edited")}</dt>
        <dd title={formatTime(ctx, d.updated_at, "long")}>
          <Since at={d.updated_at} />
        </dd>
        {/* On a line of its own: after an odd number of facts its text came under its name. */}
        <dt className={`text-ink-3 ${wide ? "md:col-start-1" : ""}`}>{t("device.description")}</dt>
        <dd className={`break-words whitespace-pre-wrap ${wide ? "md:col-span-3" : ""}`}>{d.description || <Dash />}</dd>
      </dl>
    </section>
  );
}
