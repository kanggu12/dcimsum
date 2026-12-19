// QuickLook is a device at a glance in a sheet at the right edge, without leaving the list or the
// rack it was picked in.
import { useQuery } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import { Link } from "react-router";
import { api, call, type S } from "../api/client";
import { formatTime, useT } from "../i18n";
import { withUnit } from "../lib/facts";
import { bytes } from "../lib/format";
import { tabOf } from "../lib/health";
import { useErrorText } from "../pages/device/parts";
import { Status } from "./Bits";
import { DeviceForm } from "./DeviceForm";
import { can } from "./Header";
import { FaultText, HealthDot, HealthWord } from "./Health";
import { Sheet } from "./Layer";

// more is another action for its foot, beside Edit.
export function QuickLook({ device, me, onClose, onOpen, more }: { device: S["Device"]; me: S["Me"]; onClose: () => void; onOpen: () => void; more?: ReactNode }) {
  const ctx = useT();
  const { t, locale } = ctx;
  const [editing, setEditing] = useState(false);
  // The list's row may be older than the device; the sheet shows the newest.
  const fresh = useQuery({ queryKey: ["device", device.id], queryFn: () => call(api.GET("/devices/{id}", { params: { path: { id: device.id } } })) });
  const d = fresh.data ?? device;
  const o = d.observed;
  const live = !o.reading_stale;
  const pct = (v: number | null | undefined) => (v == null ? "" : `${Math.round(v)}%`);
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
    [t("device.host_ip"), d.host_ip && <span className="mono">{d.host_ip}</span>],
    [t("device.bmc_address"), d.bmc_address && <span className="mono">{d.bmc_address}</span>],
    [t("device.snmp_address"), d.snmp_enabled && d.snmp_address && <span className="mono">{d.snmp_address}</span>],
    [t("device.model"), [o.manufacturer || d.recorded_manufacturer, o.model || d.recorded_model].filter(Boolean).join(" ")],
    [t("device.serial"), (o.serial || d.recorded_serial) && <span className="mono">{o.serial || d.recorded_serial}</span>],
    [t("device.os"), o.os],
    [t("device.cpu"), o.cpu],
    [t("device.memory"), o.memory_bytes ? bytes(o.memory_bytes) : ""],
    // Nothing of what it said before it stopped answering stands here as what is now.
    [t("now.cpu"), live && o.cpu_busy != null && [pct(o.cpu_busy), o.load_1m != null ? t("now.load_only", { load: Math.round(o.load_1m * 10) / 10 }) : ""].filter(Boolean).join(", ")],
    [t("trends.memory"), live && pct(o.memory_used)],
    [t("now.disk"), live && o.disk_used != null && <span>{pct(o.disk_used)} <span className="mono text-ink-3">{o.disk_mount}</span></span>],
    [t("now.gpu"), live && o.gpu_busy != null && [pct(o.gpu_busy), o.gpu_temp != null ? withUnit(locale, o.gpu_temp, "celsius") : ""].filter(Boolean).join(", ")],
    // The BMC's likewise.
    [t("device.inlet"), o.inlet_c != null && !o.power_stale ? withUnit(locale, o.inlet_c, "celsius") : ""],
    [t("device.watts"), o.power_watts != null && !o.power_stale ? withUnit(locale, o.power_watts, "watts") : ""],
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
        <ul className="mb-5 rounded-[var(--r-md)] border border-line">
          {d.issues.map((i) => (
            <li key={i.id} className="border-t border-line-soft first:border-t-0">
              <Link to={`/devices/${d.id}/${tabOf(i.code, d)}`} className={`flex items-center gap-2.5 px-3 py-2 hover:bg-[var(--hover)] ${i.acked ? "text-ink-2" : ""}`}>
                <HealthDot state={i.level} />
                <FaultText fault={i} />
              </Link>
            </li>
          ))}
        </ul>
      )}
      <dl className="grid grid-cols-[minmax(120px,auto)_1fr] gap-x-4 gap-y-2.5">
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
