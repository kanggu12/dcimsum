// What a PDU carries: its rating, what it measures itself when it is read over SNMP, what the
// devices in its outlets draw of it and would draw if it had to feed them alone, and each outlet
// with the device in it. The outlets are drawn as
// a strip, free ones too, since the question before plugging in is which one is free. Where the PDU
// can switch its outlets, each one with a device in it has its switch.
import { useQuery } from "@tanstack/react-query";
import { Plus, PowerOff } from "lucide-react";
import { useState, type ReactNode } from "react";
import { Link } from "react-router";
import { api, call, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { CableForm } from "../../components/CableForm";
import { useFew } from "../../components/Few";
import { can } from "../../components/Header";
import { OutletSwitch } from "../../components/PowerOutlets";
import { Meter } from "../../components/Front";
import { SkText } from "../../components/Skeleton";
import { useT } from "../../i18n";
import { withUnit } from "../../lib/facts";
import { MoveDialog } from "../chain/forms";
import { PDUWay } from "../chain/parts";
import { Since, useDevice } from "./parts";

export function Outlets() {
  const { t } = useT();
  const { device: d, me } = useDevice();
  const q = useQuery({ queryKey: ["pdu", d.id], queryFn: () => call(api.GET("/devices/{id}/pdu", { params: { path: { id: d.id } } })) });
  const load = q.data;
  const operator = can(me, "operator");
  // The cable being added, into an outlet when it was pressed there; and the circuit being picked.
  const [cable, setCable] = useState<{ port: string } | null>(null);
  const [move, setMove] = useState<{ circuit: number | null } | null>(null);
  const onAdd = operator ? (port: string) => setCable({ port }) : undefined;
  return (
    <section className="panel overflow-hidden">
      <div className="pane-head">
        <h2>{t("pdu.title")}</h2>
        {onAdd && (
          <button className="btn btn-sm ml-auto" onClick={() => onAdd("")}>
            <Plus size={14} /> {t("pdu.add_cable")}
          </button>
        )}
      </div>
      <div className="border-t border-line px-4 py-4 sm:px-5">
        {q.error && !load ? (
          <ErrorNote error={q.error} retry={() => q.refetch()} />
        ) : !load ? (
          <div className="flex flex-col gap-2.5">
            <SkText w={320} />
            <SkText w={260} />
          </div>
        ) : (
          <Load load={load} onAdd={onAdd} onMove={operator ? (circuit) => setMove({ circuit }) : undefined} />
        )}
      </div>
      {load && load.outlets.length > 0 && <Plugged load={load} />}
      {load && load.outlets.length === 0 && <p className="border-t border-line px-4 py-4 text-ink-3 sm:px-5">{t("pdu.none")}</p>}
      {/* From the outlet to the device's power supply, as the hand goes: the device is what is picked. */}
      {cable && <CableForm from={{ b: { device_id: d.id, device_name: d.name, port: cable.port }, kind: "power" }} onClose={() => setCable(null)} />}
      {move && <MoveDialog pdu={{ id: d.id, name: d.name, circuit: move.circuit }} onClose={() => setMove(null)} />}
    </section>
  );
}

function Load({ load, onAdd, onMove }: { load: S["PDULoad"]; onAdd?: (port: string) => void; onMove?: (circuit: number | null) => void }) {
  const { t, locale } = useT();
  const { device: d } = useDevice();
  const kw = (w: number) => `${(w / 1000).toFixed(2)} kW`;
  const unread = load.outlets.length - load.read;
  // A load with the bar of its share of the rating, where the rating is known.
  const line = (label: string, w: number, title?: string, beside?: ReactNode) => {
    const pct = load.rated_w ? Math.round((100 * w) / load.rated_w) : null;
    return (
      <>
        <dt className="text-ink-3" title={title}>
          {label}
        </dt>
        <dd className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <span className={`w-[72px] tabular-nums ${pct != null && pct > 100 ? "text-bad" : ""}`}>{kw(w)}</span>
          {pct != null && (
            <>
              <span className="w-32">
                <Meter share={Math.min(pct, 100) / 100} colour={pct > 100 ? "var(--bad-dot)" : pct > 80 ? "var(--warn-dot)" : "var(--watt)"} />
              </span>
              <span className={pct > 100 ? "text-bad" : pct > 80 ? "text-warn" : "text-ink-2"}>{pct} %</span>
            </>
          )}
          {beside}
        </dd>
      </>
    );
  };
  return (
    <>
      <dl className="grid grid-cols-[136px_minmax(0,1fr)] items-baseline gap-x-4 gap-y-2.5">
        <dt className="text-ink-3">{t("pdu.rated")}</dt>
        <dd>
          {load.rated_w ? (
            <>
              {kw(load.rated_w)}
              <span className="ml-2 text-ink-3">{[`${d.pdu_volts} V`, `${d.pdu_amps} A`, t(`device.pdu_phases.${d.pdu_phases ?? 1}`)].join(", ")}</span>
            </>
          ) : (
            <span className="text-ink-3">{t("pdu.rated.none")}</span>
          )}
        </dd>
        {/* The circuit it is plugged into, and the panel and source above it. */}
        <PDUWay device={d} onChange={onMove} />
        {/* What the PDU measures is what it carries now; the sum of its devices is then one to hold
            against it, as a device nobody put on record shows in the difference. */}
        {load.measured_w != null &&
          line(
            t("pdu.load"),
            load.measured_w,
            undefined,
            <span className="text-ink-3">
              {load.measured_a != null && <span className="mr-2 tabular-nums">{withUnit(locale, load.measured_a, "amps")}</span>}
              <Since at={load.measured_at} />
            </span>,
          )}
        {load.read > 0 && line(t(load.measured_w != null ? "pdu.devices" : "pdu.load"), load.load_w)}
        {load.read > 0 && line(t("pdu.alone"), load.alone_w, t("pdu.alone.hint"))}
        {load.count != null && (
          <>
            <dt className="text-ink-3">{t("pdu.used")}</dt>
            <dd>{t("pdu.used.of", { n: load.outlets.length, of: load.count })}</dd>
          </>
        )}
      </dl>
      {unread > 0 && <p className="mt-2.5 text-ink-3">{t("pdu.unread", { n: unread })}</p>}
      {load.count != null && <Strip load={load} count={load.count} onAdd={onAdd} />}
    </>
  );
}

// Strip draws the outlets in a row, as they are on the PDU's side: each a socket with its number,
// filled where a device is plugged in, and a free one the way to a cable into it. An outlet the PDU says is off is filled faintly and carries
// the sign of power off beside its number, so that it is not told by its shade alone. An outlet
// whose name is no number of the PDU's (A1, L2-3) has no place in the row and is in the table under
// it.
function Strip({ load, count, onAdd }: { load: S["PDULoad"]; count: number; onAdd?: (port: string) => void }) {
  const { t } = useT();
  const at = new Map(load.outlets.map((o) => [outletNumber(o.port), o]));
  // A cable in outlet 9 of a PDU said to have 8: the outlet is drawn, as the cable is there, and
  // the number on record said to be wrong.
  const most = Math.min(200, Math.max(count, ...at.keys()));
  return (
    <>
    {/* Eight or twelve to a row: PDUs have 8, 16, 24 or 48, which then fill their rows from side to
        side of the pane. The cells share their lines: each draws its right and foot, the list its
        left and top. */}
    <ul className={`mt-4 mb-1 grid grid-cols-8 border-t border-l border-line-2 ${most % 8 === 0 && most % 12 ? "" : "sm:grid-cols-12"}`} aria-label={t("pdu.title")}>
      {Array.from({ length: most }, (_, i) => {
        const o = at.get(i + 1);
        const off = o?.state === "off";
        const fill = !o
          ? ""
          : off
            ? "bg-[color-mix(in_oklab,var(--data),transparent_88%)] has-[a:hover]:bg-[color-mix(in_oklab,var(--data),transparent_80%)]"
            : "bg-[color-mix(in_oklab,var(--data),transparent_65%)] has-[a:hover]:bg-[color-mix(in_oklab,var(--data),transparent_56%)]";
        const said = o && t(off ? "pdu.outlet.off" : "pdu.outlet.used", { port: i + 1, name: o.device_name });
        return (
          <li key={i} className={`border-r border-b border-line-2 ${fill}`}>
            {o ? (
              <Link to={`/devices/${o.device_id}`} className={`mono flex h-7 items-center justify-center gap-0.5 text-xs ${off ? "text-ink-2" : "text-ink"}`} title={said} aria-label={said}>
                {i + 1}
                {off && <PowerOff size={12} strokeWidth={2} className="shrink-0" aria-hidden />}
              </Link>
            ) : onAdd ? (
              <button className="mono flex h-7 w-full items-center justify-center text-xs text-ink-3 hover:bg-[var(--hover)] hover:text-ink" onClick={() => onAdd(String(i + 1))} title={t("pdu.outlet.add", { port: i + 1 })} aria-label={t("pdu.outlet.add", { port: i + 1 })}>
                {i + 1}
              </button>
            ) : (
              <span className="mono flex h-7 items-center justify-center text-xs text-ink-3" title={t("pdu.outlet.free", { port: i + 1 })}>
                {i + 1}
              </span>
            )}
          </li>
        );
      })}
    </ul>
    {most > count && <p className="mt-2.5 text-warn">{t("pdu.past", { n: count, most })}</p>}
    </>
  );
}

// outletNumber is an outlet's place on its PDU, as ports are called: 7, outlet 7, Outlet-07.
export function outletNumber(port: string): number {
  const m = /^(?:outlet)?[\s#_-]*0*(\d+)$/i.exec(port.trim());
  return m ? Number(m[1]) : 0;
}

// How many outlets are shown at first: half of a PDU of twenty-four.
const OUTLETS = 12;

function Plugged({ load }: { load: S["PDULoad"] }) {
  const { t } = useT();
  const { device: d, me } = useDevice();
  // Many PDUs measure only the whole: a column of dashes would say nothing.
  const each = load.outlets.some((o) => o.measured_w != null);
  // The switch of each outlet, for those who may give orders, on a PDU that switches them.
  const switches = load.switchable && me.can_power;
  const { shown, more } = useFew(load.outlets, OUTLETS);
  return (
    <>
    <div className="overflow-x-auto border-t border-line">
      <table className="table">
        <thead>
          <tr>
            {/* The switches lead, as a choice in a list does: the table is wider than its pane on
                narrow screens, and a switch is not to be scrolled to. */}
            {switches && <th className="w-px !pr-0" />}
            <th className="w-[88px]">{t("pdu.outlet")}</th>
            <th>{t("pdu.device")}</th>
            <th className="hidden sm:table-cell">{t("pdu.inlet")}</th>
            <th className="num hidden md:table-cell">{t("pdu.cords")}</th>
            {each && <th className="num">{t("pdu.measures")}</th>}
            <th className="num">{t("pdu.draws")}</th>
          </tr>
        </thead>
        <tbody>
          {shown.map((o) => (
            <tr key={o.cable_id}>
              {switches && (
                <td className="!pr-0">
                  <OutletSwitch pdu={d} outlet={o} />
                </td>
              )}
              <td>
                <span className="mono">{o.port}</span>
                {o.state === "off" && <span className="ml-2 text-ink-3">{t("factval.off")}</span>}
              </td>
              <td>
                <Link to={`/devices/${o.device_id}`} className="hover:underline">
                  {o.device_name}
                </Link>
              </td>
              <td className="hidden sm:table-cell">
                <span className="mono">{o.device_port}</span>
                {o.supply_out && <span className="ml-3 inline-flex items-center gap-2 text-warn"><span className="dot dot-warn" />{t("chain.supply_out", { name: o.supply_out })}</span>}
              </td>
              <td className="num hidden md:table-cell">{o.cords}</td>
              {each && <td className="num">{o.measured_w != null ? `${Math.round(o.measured_w)} W` : <span className="text-ink-3">-</span>}</td>}
              <td className="num">{o.power_w != null ? `${Math.round(o.power_w)} W` : <span className="text-ink-3">-</span>}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
    {more}
    </>
  );
}
