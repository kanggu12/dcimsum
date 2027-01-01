// QuickLook is a device at a glance in a sheet at the right edge, without leaving the list or the
// rack it was picked in.
import { useQuery } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import { Link } from "react-router";
import { api, call, type S } from "../api/client";
import { Ago } from "./Ago";
import { formatTime, useT } from "../i18n";
import { behindHosts } from "../lib/bmc";
import { withUnit } from "../lib/facts";
import { bytes } from "../lib/format";
import { issuePath } from "../lib/health";
import { useHeat } from "../lib/heat";
import { heatOf } from "../lib/hues";
import { hasWay } from "../lib/ways";
import { useErrorText } from "../pages/device/parts";
import { Status } from "./Bits";
import { BmcPage, NoBmcPage } from "./BmcPage";
import { ConsoleMenu } from "./console/Open";
import { Copyable } from "./Copyable";
import { CustomValue, useCustomFields } from "./Custom";
import { DeviceForm } from "./DeviceForm";
import { Meter } from "./Front";
import { can } from "./Header";
import { FaultText, HealthDot, HealthWord } from "./Health";
import { Sheet } from "./Layer";
import { NodeReason, NodeWord } from "./NodeState";
import { ShellCopy } from "./ShellCopy";
import { Tickets } from "./Tickets";
import { useMeAt } from "../lib/where";

// more is another action for its foot, beside Edit.
export function QuickLook({ device, me: anywhere, onClose, onOpen, more }: { device: S["Device"]; me: S["Me"]; onClose: () => void; onOpen: () => void; more?: ReactNode }) {
  const ctx = useT();
  const { t, locale } = ctx;
  const [editing, setEditing] = useState(false);
  // The list's row may be older than the device; the sheet shows the newest.
  const fresh = useQuery({ queryKey: ["device", device.id], queryFn: () => call(api.GET("/devices/{id}", { params: { path: { id: device.id } } })) });
  const d = fresh.data ?? device;
  const me = useMeAt(anywhere, d);
  const o = d.observed;
  const live = !o.reading_stale;
  const heat = useHeat();
  const custom = useCustomFields("device").fields;
  // What it is doing now, each reading on its own scale in the colour the graphs have for it, and
  // in the colour of the fault it has opened. Nothing of what it said before it stopped answering
  // stands here as what is now.
  const tone = (code: string, own: string) => {
    const level = d.issues.find((i) => i.code === code)?.level;
    return level === "critical" ? "var(--bad-dot)" : level === "warning" ? "var(--warn-dot)" : own;
  };
  const pct = (v: number) => `${Math.round(v)}%`;
  const now: { key: string; label: string; share?: number; colour?: string; value: string; more?: ReactNode }[] = [];
  if (live && o.cpu_busy != null) now.push({ key: "cpu", label: t("now.cpu"), share: o.cpu_busy / 100, colour: tone("load", "var(--load)"), value: pct(o.cpu_busy) });
  if (live && o.gpu_busy != null) now.push({ key: "gpu", label: t("now.gpu"), share: o.gpu_busy / 100, colour: "var(--load)", value: pct(o.gpu_busy) });
  if (live && o.memory_used != null) now.push({ key: "memory", label: t("now.memory"), share: o.memory_used / 100, colour: tone("memory", "var(--room)"), value: pct(o.memory_used) });
  if (live && o.disk_used != null) now.push({ key: "disk", label: t("now.disk"), share: o.disk_used / 100, colour: tone("filesystem", "var(--room)"), value: pct(o.disk_used), more: o.disk_mount && <span className="mono">{o.disk_mount}</span> });
  if (live && o.gpu_temp != null) now.push({ key: "gpu_temp", label: t("trends.gpu_temp"), share: o.gpu_temp / 100, colour: tone("gpu_temp", "var(--load)"), value: withUnit(locale, o.gpu_temp, "celsius") });
  if (o.inlet_c != null && !o.power_stale)
    now.push({ key: "inlet", label: t("device.inlet"), share: Math.max(0, Math.min(1, (o.inlet_c - 15) / (heat.hot + 5 - 15))), colour: heatOf(o.inlet_c, { low: 15, warm: heat.warm, hot: heat.hot }).css, value: withUnit(locale, o.inlet_c, "celsius") });
  if (o.power_watts != null) now.push({ key: "watts", label: t("device.watts"), value: withUnit(locale, o.power_watts, "watts") });
  const rows: [string, ReactNode][] = [
    [t("health"), <HealthWord state={d.health} />],
    [t("device.status"), <Status status={d.status} />],
    [
      t("device.location"),
      d.rack_name ? (
        // As the list under it writes a place.
        <span className="flex items-baseline gap-1.5">
          <span className="min-w-0 truncate">{d.room_name}</span>
          <span className="mono whitespace-nowrap">
            {d.rack_name}
            {d.position_u ? <span className="text-ink-3"> U{d.position_u}</span> : null}
            {d.position_u && d.bays > 1 ? <span className="text-ink-3"> {d.bay}/{d.bays}</span> : null}
          </span>
        </span>
      ) : (
        t("device.no_rack")
      ),
    ],
    [t("teams.one"), d.team && (d.team.inherited ? `${d.team.name} (${t("teams.by_rack")})` : d.team.name)],
    [t("device.host_ip"), d.host_ip && <Copyable className="mono" text={d.host_ip} wraps={d.gateways.some((g) => g.host)} extra={hasWay(d, "ssh") && <ShellCopy device={d} operator={can(me, "operator")} />} />],
    [t("device.bmc_address"), d.bmc_address && <Copyable className="mono" text={d.bmc_address} extra={hasWay(d, "bmc") && !behindHosts(d) && <BmcPage device={d} />} />],
    [t("bmcctl.web.short"), hasWay(d, "bmc") && behindHosts(d) && <NoBmcPage device={d} />],
    [t("device.snmp_address"), d.snmp_enabled && d.snmp_address && <Copyable className="mono" text={d.snmp_address} />],
    [t("device.model"), [o.manufacturer || d.recorded_manufacturer, o.model || d.recorded_model].filter(Boolean).join(" ")],
    [t("device.serial"), (o.serial || d.recorded_serial) && <Copyable className="mono" text={(o.serial || d.recorded_serial)!} />],
    [
      t("detail.nodes"),
      d.nodes.length > 0 && (
        <ul className="grid gap-y-1">
          {d.nodes.map((n) => (
            <li key={`${n.cluster_id} ${n.node}`}>
              <span className="flex flex-wrap items-baseline gap-x-3">
                <span>{n.cluster}</span>
                <NodeWord state={n.state} className={n.stale ? "opacity-60" : "text-ink-2"} />
                {n.stale && <span className="text-ink-3"><Ago at={n.answered_at} say={(at) => t("detail.node.stale", { at })} /></span>}
              </span>
              <NodeReason node={n} className="block text-ink-3" />
            </li>
          ))}
        </ul>
      ),
    ],
    [t("device.os"), o.os],
    [t("device.cpu"), o.cpu],
    [t("device.memory"), o.memory_bytes ? bytes(o.memory_bytes) : ""],
    ...custom.filter((f) => d.fields?.[f.key] != null).map((f): [string, ReactNode] => [f.name, <CustomValue f={f} v={d.fields![f.key]} />]),
    [t("device.last_ssh"), o.last_ssh_at ? <CollectedAt at={o.last_ssh_at} outcome={o.last_ssh} error={o.last_ssh_error} /> : ""],
    [t("device.last_bmc"), o.last_bmc_at ? <CollectedAt at={o.last_bmc_at} outcome={o.last_bmc} error={o.last_bmc_error} /> : ""],
    [t("device.last_snmp"), o.last_snmp_at ? <CollectedAt at={o.last_snmp_at} outcome={o.last_snmp} error={o.last_snmp_error} /> : ""],
  ];
  if (editing) return <DeviceForm device={d} onClose={() => setEditing(false)} />;
  return (
    <Sheet
      title={d.name}
      subtitle={[...new Set([t(`kind.${d.kind}`), d.role_name])].filter(Boolean).join(", ")}
      onClose={onClose}
      width={440}
      footer={
        <>
          {more}
          <ConsoleMenu device={d} me={me} bare="phone" />
          {can(me, "operator") && (
            <button className="btn" onClick={() => setEditing(true)}>
              {t("action.edit")}
            </button>
          )}
          <button className="btn btn-primary" onClick={onOpen}>
            {t("devices.open")}
          </button>
        </>
      }
    >
      {d.issues.length > 0 && (
        <ul className="mb-5 rounded-[var(--r-md)] border border-line" data-lit={d.issues.some((i) => i.level === "critical" && !i.acked) ? "bad" : undefined}>
          {d.issues.map((i) => (
            <li key={i.id} className="flex flex-wrap items-center border-t border-line-soft first:border-t-0">
              <Link to={issuePath(d.id, i, d)} className={`flex min-w-0 flex-1 items-center gap-2.5 px-3 py-2 hover:bg-[var(--hover)] ${i.acked ? "text-ink-2" : ""}`}>
                <HealthDot state={i.level} />
                <FaultText fault={i} />
              </Link>
              <Tickets list={i.tickets} className="px-3 py-2" />
            </li>
          ))}
        </ul>
      )}
      {now.length > 0 && (
        <dl aria-label={t("now.title")} className="mb-5 grid grid-cols-[120px_minmax(0,1fr)_auto] items-center gap-x-4 gap-y-2.5 border-b border-line-soft pb-5">
          {now.map((r) => (
            <div key={r.key} className="contents">
              <dt className="text-ink-3">{r.label}</dt>
              <dd className="text-ink-3">{r.share === undefined ? null : <Meter share={r.share} colour={r.colour!} />}</dd>
              <dd className="text-right font-medium tabular-nums">
                {r.more && <span className="mr-2 font-normal text-ink-3">{r.more}</span>}
                {r.value}
              </dd>
            </div>
          ))}
        </dl>
      )}
      <dl className="grid grid-cols-[120px_minmax(0,1fr)] gap-x-4 gap-y-2.5">
        {rows
          .filter(([, v]) => v)
          .map(([k, v]) => (
            <div key={k} className="contents">
              <dt className="text-ink-3">{k}</dt>
              <dd className="min-w-0 break-words">{v}</dd>
            </div>
          ))}
      </dl>
      {d.drift_count > 0 && (
        // The device's first tab compares the record with what was seen, whatever it is of.
        <Link to={`/devices/${d.id}`} className="mt-5 flex items-center gap-2 rounded-[var(--r-md)] border border-line px-3 py-2 hover:bg-[var(--hover)]">
          <span className="tag tag-warn">{d.drift_count}</span>
          {t("nav.drift")}
        </Link>
      )}
    </Sheet>
  );
}

// CollectedAt is when a way of collecting last ran, and why it failed in words when it did.
function CollectedAt({ at, outcome, error }: { at: string; outcome: string; error: string }) {
  const ctx = useT();
  const errorText = useErrorText();
  return (
    <span className={outcome === "failed" ? (error === "reach_unconfirmed" ? "text-warn" : "text-bad") : ""}>
      {formatTime(ctx, at)}
      {outcome === "failed" && error ? `, ${errorText(error)}` : ""}
    </span>
  );
}
