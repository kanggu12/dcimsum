// How some tables of facts are drawn beyond their columns: a filesystem's share as a bar, a
// sensor's value between its limits, a port that only the machine itself can reach. The catalog
// draws every table; the ones named here read faster with a hand.
import { Fragment, type ReactNode } from "react";
import { HealthDot } from "../../components/Health";
import { useT } from "../../i18n";
import { valueText, withUnit, type Row, type Translate } from "../../lib/facts";
import { bits, bytes } from "../../lib/format";
import { useDevice } from "./parts";

// Extra is a column that the catalog does not have: after which one it stands, and its cell.
// sort is the number it is ordered by, numeric sets it at the right as the numbers are.
export type Extra = { key: string; after: string; numeric?: boolean; label: (t: Translate) => string; cell: (r: Row) => ReactNode; sort?: (r: Row) => number };
export type Look = {
  // hide leaves out columns that an extra one tells better, or that repeat others.
  hide?: string[];
  extra?: Extra[];
  // first is the column the table is ordered by to begin with, the highest on top.
  first?: string;
  // order is a fixed order before any column is picked.
  order?: (a: Row, b: Row) => number;
  // none is a row that stands for nothing there: a memory slot with no module in it.
  none?: (r: Row) => boolean;
  // unfold is the column too long for a row: shown under it when the row is opened.
  unfold?: string;
  // rare is a table that most machines have nothing for: without rows it is left out. With another
  // table's name it is left out too where that one was not read either, which says why for both.
  rare?: boolean | string;
  // label names a column in other words than it has elsewhere, by the key of the text.
  label?: Record<string, string>;
};

const num = (v: unknown) => (typeof v === "number" ? v : null);

// Share is part of a whole as a bar with its number. The bar is in the measure's own colour, and
// in a warning's only where the reading has opened a fault: a GPU at 95 % is doing its work.
function Share({ pct, code, subject, hue = "var(--data)", short }: { pct: number; code?: string; subject?: string; hue?: string; short?: boolean }) {
  const { device: d } = useDevice();
  const fault = code && d.issues.find((i) => i.code === code && i.subject === subject);
  const paint = fault ? (fault.level === "critical" ? "var(--bad-dot)" : "var(--warn-dot)") : hue;
  return (
    <span className="inline-flex items-center gap-2">
      <span data-drawing className={`track block h-1.5 ${short ? "w-12" : "w-20 max-2xl:w-12"}`}>
        <span className="block h-full" style={{ width: `${Math.min(100, pct)}%`, background: paint }} />
      </span>
      <span className="w-9 text-right tabular-nums">{Math.round(pct)}%</span>
      {fault ? <HealthDot state={fault.level} /> : null}
    </span>
  );
}

// Clock is how fast a GPU runs of the fastest it can, and what holds it back.
function Clock({ row: r }: { row: Row }) {
  const { t, locale } = useT();
  const by = Array.isArray(r.limited_by) ? r.limited_by.map((w) => t(`trends.gpu_limit.${String(w)}`)) : [];
  const most = num(r.clock_max_mhz);
  return (
    <span className="inline-flex items-center gap-2">
      {most ? <Share short pct={(100 * num(r.clock_mhz)!) / most} /> : null}
      <span className="text-ink-3">
        {/* On a second line where it has to be, and none of them broken. */}
        {[withUnit(locale, num(r.clock_mhz)!, "mhz"), ...by].map((w, i) => (
          <Fragment key={w}>
            {i > 0 && ", "}
            <span className="whitespace-nowrap">{w}</span>
          </Fragment>
        ))}
      </span>
    </span>
  );
}

// Gauge is a reading between the limits its sensor has: the marks are the warnings and the
// critical limits, the dot the reading. A sensor without limits has none.
export function gaugeRange(r: Row): { lo: number; hi: number; marks: { at: number; critical: boolean }[]; past: "" | "warning" | "critical" } | null {
  const v = num(r.value);
  const lc = num(r.lower_critical);
  const lw = num(r.lower_warning);
  const uw = num(r.upper_warning);
  const uc = num(r.upper_critical);
  const marks = [...(lc !== null ? [{ at: lc, critical: true }] : []), ...(lw !== null ? [{ at: lw, critical: false }] : []), ...(uw !== null ? [{ at: uw, critical: false }] : []), ...(uc !== null ? [{ at: uc, critical: true }] : [])];
  if (v === null || marks.length === 0) return null;
  const all = [v, ...marks.map((m) => m.at)];
  // With only an upper limit the scale starts at zero, as a temperature's or a fan's does.
  let lo = lc ?? lw ?? Math.min(0, v);
  let hi = uc ?? uw ?? Math.max(...all);
  const room = (hi - lo) * 0.1 || 1;
  if (lc !== null || lw !== null) lo -= room;
  hi += room;
  const past = (lc !== null && v <= lc) || (uc !== null && v >= uc) ? "critical" : (lw !== null && v <= lw) || (uw !== null && v >= uw) ? "warning" : "";
  return { lo: Math.min(lo, v), hi: Math.max(hi, v), marks, past };
}

// The width of the gauge's line. With a longer one the last limit was past the edge of a tablet held
// upright.
const GAUGE = 92;

function Gauge({ row }: { row: Row }) {
  const g = gaugeRange(row);
  if (!g) return <span className="text-ink-3">-</span>;
  const x = (v: number) => 4 + ((v - g.lo) / (g.hi - g.lo)) * GAUGE;
  const colour = g.past === "critical" ? "var(--bad-dot)" : g.past === "warning" ? "var(--warn-dot)" : "var(--data)";
  return (
    <svg data-drawing width={GAUGE + 8} height={16} className="block" aria-hidden="true">
      <line x1={4} x2={GAUGE + 4} y1={8} y2={8} stroke="var(--line-2)" strokeWidth={2} />
      {g.marks.map((m, i) => (
        <line key={i} x1={Math.round(x(m.at)) + 0.5} x2={Math.round(x(m.at)) + 0.5} y1={3} y2={13} stroke={m.critical ? "var(--bad-dot)" : "var(--warn-dot)"} strokeWidth={1.5} />
      ))}
      <circle cx={x(num(row.value)!)} cy={8} r={4} fill={colour} stroke="var(--panel)" strokeWidth={1.5} />
    </svg>
  );
}

// An address only the machine itself can reach.
export const onlyHere = (address: unknown) => typeof address === "string" && (/^\[?(127\.|::1|localhost)/.test(address) || address.startsWith("::ffff:127."));

function Reach({ row }: { row: Row }) {
  const { t } = useT();
  return onlyHere(row.address) ? <span className="text-ink-3">{t("look.reach.here")}</span> : <span>{t("look.reach.net")}</span>;
}

// Speed is traffic in bits, as a port's speed is told.
const Speed = ({ v }: { v: unknown }) => <span className="tabular-nums">{num(v) === null ? "-" : bits(num(v)!)}</span>;

// OfRating is what a part of a PDU carries and may carry.
function OfRating({ row: r }: { row: Row }) {
  const { locale } = useT();
  const [amps, rated] = [num(r.current_amps), num(r.rated_amps)];
  return (
    <span className="tabular-nums">
      {amps === null ? "-" : withUnit(locale, amps, "amps")}
      {rated !== null && <span className="text-ink-3"> / {withUnit(locale, rated, "amps")}</span>}
    </span>
  );
}

// Reading is what a sensor of the room says: its number, or its state in a word.
export function Reading({ row: r }: { row: Row }) {
  const { t, locale } = useT();
  if (num(r.value) !== null) return <span className="tabular-nums">{withUnit(locale, num(r.value)!, String(r.unit ?? ""))}</span>;
  return <span>{valueText(r.state, "string", undefined, locale, t, "state") || "-"}</span>;
}

const of = (used: unknown, size: unknown) => (num(used) !== null && num(size) ? (num(used)! / num(size)!) * 100 : null);

export const looks: Record<string, Look> = {
  "storage.filesystems": {
    extra: [
      {
        key: "share", after: "mount", label: (t) => t("look.share"),
        cell: (r) => {
          const p = of(r.used_bytes, r.size_bytes);
          return p === null ? null : <Share pct={p} code="filesystem" subject={String(r.mount)} hue="var(--room)" />;
        },
        sort: (r) => of(r.used_bytes, r.size_bytes) ?? -1,
      },
    ],
  },
  // The driver is a fact of its own above, and the lanes are in the table of what each is doing:
  // with both here the last columns were past the edge of a 1440 px window.
  "gpu.devices": { hide: ["driver_version", "pcie_width_max"] },
  "gpu.state": {
    hide: ["memory_used_bytes", "memory_total_bytes", "uuid", "clock_mhz", "clock_max_mhz", "limited_by", "power_limit_watts"],
    extra: [
      {
        // How fast it runs of the fastest it can, and what holds it back.
        key: "clock", after: "power_watts", label: (t) => t("factcol.clock_mhz"),
        cell: (r) => (num(r.clock_mhz) ? <Clock row={r} /> : null),
        sort: (r) => num(r.clock_mhz) ?? -1,
      },
      { key: "busy", after: "busy_percent", label: (t) => t("factcol.busy_percent"), cell: (r) => (num(r.busy_percent) === null ? null : <Share pct={num(r.busy_percent)!} />), sort: (r) => num(r.busy_percent) ?? -1 },
      {
        key: "memory", after: "busy_percent", label: (t) => t("factgroup.memory"),
        cell: (r) => {
          const p = of(r.memory_used_bytes, r.memory_total_bytes);
          return p === null ? null : (
            <span className="inline-flex items-center gap-2">
              <Share pct={p} hue="var(--room)" />
              <span className="whitespace-nowrap text-ink-3">{bytes(num(r.memory_used_bytes)!)}</span>
            </span>
          );
        },
        sort: (r) => num(r.memory_used_bytes) ?? -1,
      },
    ],
  },
  "storage.io": { first: "busy_percent" },
  "net.traffic": {
    // The errors since the last read are in the graph of them.
    hide: ["rx_bytes_per_sec", "tx_bytes_per_sec", "new_errors", "new_dropped"],
    extra: [
      { key: "rx", after: "name", numeric: true, label: (t) => t("now.in_head"), cell: (r) => <Speed v={r.rx_bytes_per_sec} />, sort: (r) => num(r.rx_bytes_per_sec) ?? -1 },
      { key: "tx", after: "name", numeric: true, label: (t) => t("now.out_head"), cell: (r) => <Speed v={r.tx_bytes_per_sec} />, sort: (r) => num(r.tx_bytes_per_sec) ?? -1 },
    ],
  },
  "memory.dimms": { none: (r) => !num(r.size_bytes) },
  "bmc.sensors": { extra: [{ key: "range", after: "value", label: (t) => t("look.range"), cell: (r) => <Gauge row={r} /> }] },
  "processes.top": { first: "cpu_percent" },
  "ports.listening": {
    hide: ["endpoint"],
    // What the network can reach first, then by number.
    order: (a, b) => Number(onlyHere(a.address)) - Number(onlyHere(b.address)) || Number(a.port) - Number(b.port),
    extra: [{ key: "reach", after: "port", label: (t) => t("look.reach"), cell: (r) => <Reach row={r} />, sort: (r) => Number(!onlyHere(r.address)) }],
  },
  // The session's number says nothing to anybody but the system itself.
  "sessions.signed_in": { hide: ["session"] },
  "storage.raid_controllers": { rare: true },
  "storage.raid_arrays": { rare: "storage.raid_controllers" },
  // How a disk is and what it does in the array are two columns: both would be 상태 in Korean.
  "storage.raid_disks": { rare: "storage.raid_controllers", label: { health: "look.raid.health" } },
  "kernel.errors": { hide: ["entry"] },
  "cron.entries": { hide: ["entry"] },
  "net.routes": { hide: ["route"] },
  "config.files": { unfold: "content" },
};
// The parts of a PDU: how much of what it may carry each does, and the amps behind that.
looks["pdu.loads"] = {
  hide: ["current_amps", "rated_amps", "load_percent"],
  extra: [
    {
      key: "load", after: "name", label: (t) => t("factcol.load_percent"),
      cell: (r) => (num(r.load_percent) === null ? null : <Share pct={num(r.load_percent)!} code="snmp.bank_over" subject={String(r.name)} />),
      sort: (r) => num(r.load_percent) ?? -1,
    },
    { key: "amps", after: "current_amps", numeric: true, label: (t) => t("look.of_rating"), cell: (r) => <OfRating row={r} />, sort: (r) => num(r.current_amps) ?? -1 },
  ],
};
// The sensors of the room: a reading, or the state of one that knows two of them.
looks["env.sensors"] = {
  hide: ["probe", "value", "state"],
  extra: [
    { key: "reading", after: "name", numeric: true, label: (t) => t("factcol.value"), cell: (r) => <Reading row={r} />, sort: (r) => num(r.value) ?? -1 },
    ...looks["bmc.sensors"]!.extra!,
  ],
};
// A switch or a PDU gives its sensors with the same columns.
looks["snmp.sensors"] = looks["bmc.sensors"]!;
// The bar stands for the number: the plain column would say it twice.
looks["gpu.state"]!.hide!.push("busy_percent");
