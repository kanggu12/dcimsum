// The first tab of a device: what is wrong with it and how it is doing now, what was recorded
// beside what collection saw, where the two disagree, how collection of it goes, and the notes
// people keep on it.
import { useQuery } from "@tanstack/react-query";
import { Fragment, useEffect, useState, type ReactNode } from "react";
import { Link, useLocation } from "react-router";
import { api, call, ifMatch, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { useThisDay } from "../../components/Calendar";
import { LeavingRows } from "../../components/Returns";
import { ModelSheet } from "../../components/ModelForm";
import { Copyable } from "../../components/Copyable";
import { CustomMore } from "../../components/Custom";
import { PhotoPane } from "../../components/photos/album";
import { ShellCopy } from "../../components/ShellCopy";
import { can } from "../../components/Header";
import { formatTime, useT } from "../../i18n";
import { bytes } from "../../lib/format";
import { driftWhat } from "../../lib/drift";
import { duration, isData, rowsOf } from "../../lib/facts";
import { useMatch } from "../../lib/match";
import { kgText } from "../../lib/weight";
import { bySNMP, hasWay, isPassive, lastTry, sourceNames, systemWay, ways, type Way } from "../../lib/ways";
import { CheckFinding } from "../rack/Checked";
import { BmcPage } from "../../components/BmcPage";
import { OwnCredentials } from "../../components/OwnCredentials";
import { behindHosts } from "../../lib/bmc";
import { Knock } from "./Knock";
import { PanelPairs } from "./NetworkTab";
import { Now } from "./Now";
import { Outlets } from "./Outlets";
import { Seat } from "./Seat";
import { CollectState, collectState, Dash, Outcome, Since, useDevice, useErrorText, useFacts, useRuns, lastRun, noWay, useFixLink, Why } from "./parts";
import { Differs } from "../../components/Differs";
import { Prose } from "../../components/Prose";
import { useTicks } from "../../components/ticks";
import { inputOf } from "../../components/DeviceForm";
import { reveal } from "../../lib/parts";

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
    { key: "model", label: t("device.model"), rec: d.recorded_model && <ModelName />, seen: o.model, drift: find("identity", "model") },
    { key: "serial", label: t("device.serial"), rec: d.recorded_serial && <Copyable text={d.recorded_serial} />, seen: o.serial && <Copyable text={o.serial} />, drift: find("identity", "serial"), mono: true },
    { key: "hostname", label: t("device.hostname"), rec: d.recorded_hostname && <Copyable text={d.recorded_hostname} />, seen: o.hostname && <Copyable text={o.hostname} />, drift: find("hostname", "hostname"), mono: true },
    {
      key: "address",
      label: t("device.host_ip"),
      rec: d.host_ip && (
        <Copyable className="mono" text={d.host_ip} wraps={d.gateways.some((g) => g.host)} extra={hasWay(d, "ssh") && <ShellCopy device={d} operator={operator} />}>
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
        <Copyable className="mono" text={d.bmc_address} wraps={behindHosts(d)} extra={<BmcPage device={d} />} />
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
  const seenOnly = ["pdu", "ups", "cooling", "sensor"].includes(d.kind) || bare ? all.filter(([, v]) => v) : all;

  // What it is and how it is collected, beside where it stands: the two are about as long as each
  // other, and what is left over goes into the rows and the drawing of the rack. The rest goes from
  // side to side under them, in as many columns as there is room for. Set into the two columns, it
  // left one of them ending in 100 to 350 px of an empty pane. A PDU has its outlets first, as many
  // as they are, and a patch panel its ports: theirs are columns of what there is.
  const two = useMatch("(min-width: 1024px)");
  const columns = d.kind === "pdu" || passive;
  const racked = d.rack_id != null;
  const differences = !passive && drift.length > 0;

  return (
    <>
    <div data-view={t("detail.view.now")} data-called="now">
      <Now />
    </div>
    {/* What goes from side to side under the two columns is a third one in a wide window. */}
    <div data-flow data-view={t("detail.view.record")} data-called="record" className="grid gap-4 lg:grid-cols-[minmax(0,3fr)_minmax(300px,2fr)] xl:grid-cols-[minmax(0,2fr)_minmax(340px,1fr)] 3xl:grid-cols-[minmax(0,5fr)_minmax(340px,3fr)_minmax(0,4fr)]">
      <div className={`flex min-w-0 flex-col gap-4 ${columns ? "3xl:col-span-2" : ""}`}>
        {/* What a PDU is asked about first. */}
        {d.kind === "pdu" && <Outlets />}
        {/* And what a patch panel is for. */}
        {d.kind === "patch_panel" && <PanelPairs />}
        {/* Nothing is ever seen of a panel: what is recorded of it stands with what people wrote, and
            what a check at the rack found of it here. */}
        {passive && <CheckFinding device={d.id} alone />}
        {!passive && (
          <section className={`panel flex flex-col ${columns ? "" : "grow"}`}>
            <div className="pane-head">
              <h2>{t("detail.compare")}</h2>
            </div>
            {facts.error && !facts.data && (
              <div className="px-4 pb-3 sm:px-5">
                <ErrorNote error={facts.error} retry={() => facts.refetch()} />
              </div>
            )}
            <CheckFinding device={d.id} />
            {/* Why the seen side is empty, and what to do about it. */}
            {emptyWhy(d) && (
              <div className="border-t border-line px-4 py-4 sm:px-5">
                <CollectState source="any" runs={runs.data?.items} compact />
              </div>
            )}
            {/* On a phone each name goes on a line of its own above its two values, so that the
                values keep the width an address needs. Each row is a grid: the words of its cells
                stand on one line however many lines one of them has, and in the middle of a row
                that grew to end where the column beside it does. */}
            <table role="table" className="flex grow flex-col">
              <thead role="rowgroup">
                <tr role="row" className={`${recordRow} text-left text-ink-2`}>
                  <th role="columnheader" className="max-sm:hidden" />
                  <th role="columnheader" className="font-[550]">{t("detail.recorded")}</th>
                  <th role="columnheader" className="font-[550]">{t("detail.seen")}</th>
                </tr>
              </thead>
              <tbody role="rowgroup" className="flex grow flex-col">
                {[
                  ...(bare ? rows.filter((r) => r.rec || r.seen || ["manufacturer", "model", "serial"].includes(r.key)) : rows),
                  ...seenOnly.map(([label, v]) => ({ key: label, label, rec: null, seen: v || null, drift: undefined, mono: false })),
                ].map((r) => (
                  <tr key={r.key} role="row" className={`${recordRow} ${r.drift ? "bg-[color-mix(in_oklab,var(--warn-dot),transparent_91%)]" : ""}`}>
                    <td role="cell" className="text-ink-3 max-sm:col-span-2 max-sm:!pb-0.5">
                      {r.label}
                    </td>
                    <td role="cell" className={`min-w-0 break-words max-sm:!pt-1 ${r.mono && r.rec ? "mono" : ""}`}>
                      {r.rec || <Dash />}
                    </td>
                    <td role="cell" className="min-w-0 break-words max-sm:!pt-1">
                      {r.drift ? (
                        <Copyable className={`flex-wrap text-warn ${r.mono || isData(r.drift.observed) ? "mono" : ""}`} text={r.drift.observed} extra={<span className="tag tag-warn ml-1 font-sans">{t("detail.differs")}</span>} />
                      ) : r.seen ? (
                        <span className={r.mono ? "mono" : ""}>{r.seen}</span>
                      ) : (
                        <Dash />
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </section>
        )}
        {differences && (columns || !two) && <Differences items={drift} />}
      </div>
      <div className="flex min-w-0 flex-col gap-4">
        <Seat grows={!columns} />
        {(columns || racked) && !passive && <Collection />}
        {(columns || !racked) && <About />}
      </div>
      {differences && !columns && two && <Differences items={drift} wide />}
      {!columns && (racked ? <About wide /> : <Collection wide />)}
    </div>
    <div data-view={t("photos.title")} data-called="photos">
      <PhotoPane album={album} />
    </div>
    </>
  );
}

// A row of the record beside what was seen: the names, and the two values in columns of one width.
const recordRow = "grid grow content-center items-baseline gap-x-3 border-t border-line px-4 [&>*]:py-2 grid-cols-2 sm:grid-cols-[minmax(0,9fr)_minmax(0,16fr)_minmax(0,16fr)] sm:px-5";

// Names and values of a panel: in one column, or in as many as fit where it goes from side to side.
const pairs = (wide?: boolean) => `grid items-baseline grid-cols-[112px_minmax(0,1fr)] sm:grid-cols-[136px_minmax(0,1fr)] gap-x-4 gap-y-2.5 border-t border-line px-4 py-4 sm:px-5 ${wide ? "@min-[640px]:grid-cols-[repeat(2,136px_minmax(0,1fr))] @min-[1100px]:grid-cols-[repeat(3,136px_minmax(0,1fr))]" : ""}`;
// The pane of such a list: under the two columns, or the third beside them.
const aside = "@container min-w-0 lg:col-span-full 3xl:col-span-1 3xl:col-start-3 3xl:row-start-1";

// Differences lists every disagreement of the device, each with where to look at it.
// wide has the two values in columns of their own, as in the record over it.
function Differences({ items, wide = false }: { items: S["DriftItem"][]; wide?: boolean }) {
  const { t } = useT();
  const { device: d } = useDevice();
  // Links that are on no record have no first value: a column of none would hold the second far off.
  const both = items.some((x) => x.recorded);
  const columns = both ? "grid-cols-[minmax(0,9fr)_minmax(0,14fr)_minmax(0,14fr)_96px]" : "grid-cols-[minmax(0,9fr)_minmax(0,28fr)_96px]";
  return (
    <section className={`panel ${wide ? "min-w-0 lg:col-span-full" : ""}`}>
      <div className="pane-head gap-2.5">
        <span className="dot dot-warn" />
        <h2 className="min-w-0 flex-1">{t("detail.differences", { n: items.length })}</h2>
      </div>
      <ul>
        {items.map((x) => {
          const tab = x.kind === "identity" || x.kind === "hostname" ? "hardware" : "network";
          return (
            <li key={`${x.kind}-${x.field}`} className="border-t border-line">
              <Link to={`/devices/${d.id}/${tab}`} className={`grid items-baseline gap-x-4 gap-y-0.5 px-4 py-3 hover:bg-[var(--hover)] sm:px-5 ${wide ? columns : "sm:grid-cols-[minmax(0,1fr)_auto]"}`}>
                <span className="min-w-0 font-medium">{driftWhat(t, x)}</span>
                {/* Each with its word, also where the two do not fit on one line. */}
                <span className={wide ? "contents" : "flex min-w-0 flex-wrap gap-x-4 text-ink-2 sm:order-last sm:col-span-2"}>
                  {(x.recorded || (wide && both)) && (
                    <span className="min-w-0 break-words text-ink-2">
                      {x.recorded && (
                        <>
                          {t("detail.recorded")} <span className="mono text-ink">{x.recorded}</span>
                        </>
                      )}
                    </span>
                  )}
                  <span className="min-w-0 break-words text-ink-2">
                    {t("detail.seen")} <span className="mono text-warn">{x.recorded ? <Differs seen={x.observed} recorded={x.recorded} /> : x.observed}</span>
                  </span>
                </span>
                <Since at={x.since} className={`text-ink-3 ${wide ? "text-right" : ""}`} />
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
// wide lays it out in columns, under the record of a device that is in no rack.
function Collection({ wide = false }: { wide?: boolean }) {
  const { t, locale } = useT();
  const { device: d, me, operator, collectOff, enableCollect } = useDevice();
  // Where one that is read over SNMP is given what it takes to be read over SSH too.
  const shell = useFixLink(bySNMP(d) ? "not_configured" : "", "ssh", d.id, can(me, "admin"));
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
  const [choosing, setChoosing] = useState(false);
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
    if (source === "ssh" && bySNMP(d))
      return (
        <span className="text-ink-3">
          {t("detail.by_snmp")}
          {shell && (
            <Link to={shell.to} className="ml-2 whitespace-nowrap text-ink-2 underline decoration-line-2 underline-offset-2 hover:text-ink hover:decoration-[var(--ink)]">
              {t("detail.by_snmp.shell")}
            </Link>
          )}
        </span>
      );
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
    // The last of its column beside a record that is longer: it ends with that.
    <section className={`panel ${wide ? aside : d.rack_id != null && d.kind !== "pdu" ? "grow" : ""}`}>
      <div className="pane-head">
        <h2>{t("detail.collection")}</h2>
      </div>
      {noWay(d) ? (
        <p className="border-t border-line px-4 py-4 text-ink-2 sm:px-5">{t("detail.state.no_address_any")}</p>
      ) : !d.collect_enabled ? (
        // The button under the words, so that it is always what ends the pane.
        <div className={`flex flex-wrap items-center gap-3 border-t border-line px-4 pt-4 sm:px-5 ${operator ? "pb-5" : "pb-4"}`}>
          <span className="basis-full text-ink-2">{t("detail.state.off")}</span>
          {operator && (
            <button className="btn btn-sm" onClick={enableCollect}>
              {t("detail.state.turn_on")}
            </button>
          )}
        </div>
      ) : (
        <dl className={pairs(wide)}>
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
                    <Knock id={d.id}>
                      {/* What a search of a network gave it is its own, and goes before every rule. */}
                      {can(me, "admin") && creds.data && (
                        <button className="btn btn-sm" onClick={() => setChoosing(true)}>
                          {t("creds.own.change")}
                        </button>
                      )}
                    </Knock>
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
          <p key={p.credential_id} className="flex items-start gap-2.5 border-t border-line px-4 py-4 sm:px-5">
            <span className="dot dot-bad mt-1.5" />
            <span>{t("detail.paused", { name: p.name, n: p.failures })}</span>
          </p>
        ))}
      {/* Said once: beside the table when that says why the seen side is empty, else here. */}
      {collectOff && !emptyWhy(d) && <p className="border-t border-line px-4 py-4 text-ink-2 sm:px-5">{t("detail.state.server_off")}</p>}
      {choosing && creds.data && <OwnCredentials device={d} now={creds.data.items} onClose={() => setChoosing(false)} />}
    </section>
  );
}

// ModelName is the model of the device, which opens all that is known of it: an operator changes that there for every
// device of it.
function ModelName() {
  const { t } = useT();
  const { device: d, operator } = useDevice();
  const [open, setOpen] = useState(false);
  return (
    <>
      <button type="button" className="text-left break-words underline decoration-[var(--line-2)] underline-offset-[3px] hover:decoration-current" onClick={() => setOpen(true)} aria-label={`${t("device.model.open")}: ${d.recorded_model}`}>
        {d.recorded_model}
      </button>
      {open && <ModelSheet maker={d.recorded_manufacturer ?? ""} model={d.recorded_model ?? ""} operator={operator} onClose={() => setOpen(false)} />}
    </>
  );
}

// LifeRows are the days of the device's life in the list of what people wrote about it: when it
// was bought, the end of its warranty, its support contract, and the days of its model.
function LifeRows() {
  const { t } = useT();
  const { device: d } = useDevice();
  // How long is left is the server's word, in the device's issue: from the days of the settings on.
  const soon = d.issues.find((i) => i.code === "life.warranty_ending");
  // It is over from the day after its last, as days are where the installation is.
  const today = useThisDay();
  const ended = !soon && !!d.warranty_ends && d.warranty_ends < today;
  const unsupported = d.issues.some((i) => i.code === "life.end_of_support");
  const contract = [d.support_contract, d.support_number].filter(Boolean);
  // An issue of the warranty or of the model's support leads here.
  const { hash } = useLocation();
  useEffect(() => {
    if (hash === "#life") reveal(document.getElementById("life"));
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
          <dd className="flex flex-wrap content-start items-center gap-x-2 gap-y-1">
            {d.end_of_support ? <span className="mono">{d.end_of_support}</span> : <Dash />}
            {unsupported && <span className="tag tag-warn">{t("life.unsupported")}</span>}
            {d.end_of_sale && <span className="text-ink-3">{t("life.sold_until", { day: d.end_of_sale })}</span>}
          </dd>
        </>
      )}
      <LeavingRows device={d.id} />
    </>
  );
}

// About is what people wrote about the device beyond what it is: role, tags, asset tag, notes.
// wide lays it out in columns, where it goes from side to side.
function About({ wide = false }: { wide?: boolean }) {
  const ctx = useT();
  const { t } = ctx;
  const { device: d, operator } = useDevice();
  const tick = useTicks<S["Device"]>(["device", d.id], (now) => call(api.PUT("/devices/{id}", { params: { path: { id: d.id } }, body: inputOf(now), headers: ifMatch(now.version) })), ["devices"]);
  // One that stands along the rack is in no unit and on no face.
  const place = d.height_u === 0 ? [t("detail.mounting.side"), d.stand_side !== "auto" && t(`detail.mounting.side.${d.stand_side}`)].filter(Boolean).join(", ") : [t(`device.face.${d.face}`), d.full_depth ? t("device.full_depth") : "", d.bays > 1 ? t("device.bay.n", { n: d.bay, of: d.bays }) : "", d.height_u ? `${d.height_u} U` : ""].filter(Boolean).join(", ");
  return (
    // An issue of its warranty or its model's support leads here.
    <section id="life" className={`panel ${wide ? aside : d.kind === "pdu" || d.kind === "patch_panel" ? "" : "grow"}`}>
      <div className="pane-head">
        <h2>{t("detail.about")}</h2>
      </div>
      <dl className={pairs(wide)}>
        <dt className="text-ink-3">{t("device.kind")}</dt>
        <dd>{t(`kind.${d.kind}`)}</dd>
        <dt className="text-ink-3">{t("device.role")}</dt>
        <dd>{d.role_name || <Dash />}</dd>
        {d.team && (
          <>
            <dt className="text-ink-3">{t("teams.one")}</dt>
            <dd className="flex items-baseline gap-2">
              <Link to={`/teams/${d.team.id}`} className="min-w-0 truncate hover:underline">
                {d.team.name}
              </Link>
              {d.team.inherited && <span className="flex-none text-ink-3">{t("teams.by_rack")}</span>}
            </dd>
          </>
        )}
        {isPassive(d) && (
          <>
            <dt className="text-ink-3">{t("device.manufacturer")}</dt>
            <dd className="break-words">{d.recorded_manufacturer || <Dash />}</dd>
            <dt className="text-ink-3">{t("device.model")}</dt>
            <dd className="break-words">{d.recorded_model ? <ModelName /> : <Dash />}</dd>
            <dt className="text-ink-3">{t("device.serial")}</dt>
            <dd className={d.recorded_serial ? "mono break-words" : ""}>{d.recorded_serial ? <Copyable text={d.recorded_serial} /> : <Dash />}</dd>
          </>
        )}
        <dt className="text-ink-3">{t("device.tags")}</dt>
        <dd className="flex flex-wrap gap-x-1.5 gap-y-2">{d.tags?.length ? d.tags.map((x) => <span key={x} className="tag max-w-full" title={x}><span className="truncate">{x}</span></span>) : <Dash />}</dd>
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
        {d.power_inlets != null && (
          <>
            <dt className="text-ink-3">{t("device.power_inlets")}</dt>
            <dd>{d.power_inlets}</dd>
          </>
        )}
        <LifeRows />
        <dt className="text-ink-3">{t("detail.edited")}</dt>
        <dd title={formatTime(ctx, d.updated_at, "long")}>
          <Since at={d.updated_at} />
        </dd>
        {/* On a line of its own: after an odd number of facts its text came under its name. */}
        <dt className={`text-ink-3 ${wide ? "@min-[640px]:col-start-1" : ""}`}>{t("device.description")}</dt>
        <dd className={wide ? "@min-[640px]:col-span-3 @min-[1100px]:col-span-5" : ""}>{d.description ? <Prose text={d.description} onChange={operator ? (description) => tick({ description }) : undefined} /> : <Dash />}</dd>
      </dl>
      <CustomMore target="device" values={d.fields} className={pairs(wide)} />
    </section>
  );
}
