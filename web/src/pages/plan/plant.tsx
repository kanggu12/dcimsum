// The UPSes and cooling units on the plan: a room object that stands for a device shows what the
// device says, in a line under its name and in the side panel, where an operator also says which
// device it is.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link } from "react-router";
import { api, call, ifMatch, type S } from "../../api/client";
import { ProblemLine, useProblemText } from "../../components/Bits";
import { Combo, Field } from "../../components/Fields";
import { useToast } from "../../components/Layer";
import { SkText } from "../../components/Skeleton";
import { useT } from "../../i18n";
import { objectInput } from "../../lib/draft";
import type { Locale } from "../../i18n";
import { factLabel, numberText, withUnit, type Translate } from "../../lib/facts";

export type Unit = S["PlantUnit"];
// A level of a line: what colours its dot. ok has no dot, as nearly every unit is.
export type UnitLevel = "ok" | "warning" | "critical" | "unknown";

// unitKinds are the kinds of room object that stand for a device of the same kind.
export const unitKinds = ["cooling", "ups"] as const;
export const standsFor = (kind: string) => (unitKinds as readonly string[]).includes(kind);

// unitsByObject is each unit by the room objects that stand for it.
export function unitsByObject(list: Unit[] | undefined): Map<number, Unit> {
  const out = new Map<number, Unit>();
  for (const u of list ?? []) for (const o of u.objects) out.set(o, u);
  return out;
}

// usePlant is the units of a room, read again every minute, as a reading is.
export function usePlant(roomId: number) {
  return useQuery({ queryKey: ["plant", roomId], queryFn: () => call(api.GET("/plant", { params: { query: { room_id: roomId } } })), refetchInterval: 60_000 });
}

// UnitLine is a line of what a unit says: text in full, short for a small box (the reading
// alone, or the same words when they are short already), and how it is doing.
export type UnitLine = { text: string; short: string; level: UnitLevel };

// unitLine is what a unit says in a few words, for the line under its name: a leak, its alarms, a
// UPS on its battery and how long that lasts, or else the air it gives or how full its battery is.
export function unitLine(t: Translate, locale: Locale, u: Unit): UnitLine {
  const silent = { text: t("chain.ups.silent"), short: t("chain.ups.silent"), level: "unknown" as const };
  if (u.ups) {
    const p = u.ups;
    if (!p.at) return silent;
    if (p.on_battery) {
      const left = p.minutes_left != null ? t("chain.ups.left", { min: Math.round(p.minutes_left) }) : "";
      return { text: [t("chain.ups.battery"), left].filter(Boolean).join(", "), short: left || t("chain.ups.battery"), level: u.health === "critical" ? "critical" : "warning" };
    }
    if (p.charge_pct == null) return { text: t("chain.ups.online"), short: t("chain.ups.online"), level: level(u) };
    return { text: t("chain.ups.charge", { pct: Math.round(p.charge_pct) }), short: `${Math.round(p.charge_pct)}%`, level: level(u) };
  }
  const c = u.cooling;
  if (!c?.at) return silent;
  if (c.leak) return { text: t("unit.leak"), short: t("unit.leak"), level: "critical" };
  if (c.alarms.length) {
    const n = t("unit.alarms", { n: c.alarms.length });
    return { text: n, short: t("unit.alarm"), level: u.health === "critical" ? "critical" : "warning" };
  }
  if (c.supply_c == null) return { text: "", short: "", level: level(u) };
  const value = withUnit(locale, c.supply_c, "celsius");
  return { text: t("unit.supply", { value }), short: value, level: level(u) };
}

// level is the unit's health as a line's: one that answers with nothing wrong is ok.
const level = (u: Unit): UnitLevel => (u.health === "unknown" ? "ok" : u.health);

// unitDot is the colour of a line's dot; none for ok.
export const unitDot: Record<UnitLevel, string | null> = { ok: null, warning: "var(--warn-dot)", critical: "var(--bad-dot)", unknown: "var(--off-dot)" };

// UnitBody is what the side panel says of a room object that may stand for a device: the device,
// what it says, and for an operator which one it is.
export function UnitBody({ obj, unit, operator }: { obj: S["RoomObject"]; unit: Unit | undefined; operator: boolean }) {
  const { t, locale } = useT();
  // The plan's own reading of the units, the same one: until it has come, no unit is not yet "no
  // device", and one that cannot be read says so.
  const plant = usePlant(obj.room_id);
  const rows: [string, string][] = [];
  const at = unit?.ups?.at ?? unit?.cooling?.at;
  const num = (v: number | null | undefined, unitName: string) => (v == null ? null : withUnit(locale, v, unitName));
  if (unit?.ups && at) {
    const p = unit.ups;
    rows.push([t("unit.state"), p.on_battery ? t("chain.ups.battery") : t("chain.ups.online")]);
    for (const [key, v] of [
      ["ups.charge_pct", num(p.charge_pct, "percent")],
      ["ups.runtime_seconds", num(p.minutes_left == null ? null : p.minutes_left * 60, "seconds")],
      ["ups.load_pct", num(p.load_pct, "percent")],
    ] as const)
      if (v) rows.push([factLabel(t, key), v]);
  }
  if (unit?.cooling && at) {
    const c = unit.cooling;
    for (const [key, v] of [
      ["cooling.supply_c", num(c.supply_c, "celsius")],
      ["cooling.return_c", num(c.return_c, "celsius")],
      ["cooling.inlet_c", num(c.inlet_c, "celsius")],
      ["cooling.fan_pct", num(c.fan_pct, "percent")],
      ["cooling.output_watts", c.output_w == null ? null : `${numberText(locale, c.output_w / 1000, 1)} kW`],
      ["cooling.leak", c.leak == null ? null : c.leak ? t("unit.leak") : t("unit.dry")],
    ] as const)
      if (v) rows.push([factLabel(t, key), v]);
    if (c.alarms.length) rows.push([factLabel(t, "cooling.alarms"), c.alarms.join(", ")]);
  }
  return (
    <div className="mt-5 border-t border-line pt-5">
      {operator ? (
        <TieField obj={obj} unit={unit} />
      ) : (
        <dl className="grid grid-cols-[110px_1fr] gap-x-4 gap-y-2.5">
          <dt className="text-ink-3">{t("unit.device")}</dt>
          <dd>
            {unit ? (
              <DeviceLink unit={unit} />
            ) : plant.error && !plant.data ? (
              <ProblemLine error={plant.error} />
            ) : plant.isPending ? (
              <SkText w={90} />
            ) : (
              <span className="text-ink-2">{t("unit.none")}</span>
            )}
          </dd>
        </dl>
      )}
      {unit && (
        <dl className="mt-4 grid grid-cols-[110px_1fr] gap-x-4 gap-y-2.5">
          {operator && (
            <>
              <dt className="text-ink-3">{t("unit.open")}</dt>
              <dd>
                <DeviceLink unit={unit} />
              </dd>
            </>
          )}
          {!at && (
            <>
              <dt className="text-ink-3">{t("unit.state")}</dt>
              <dd className="text-ink-2">{t("chain.ups.silent")}</dd>
            </>
          )}
          {rows.map(([k, v]) => (
            <div key={k} className="contents">
              <dt className="text-ink-3">{k}</dt>
              <dd className="tabular-nums">{v}</dd>
            </div>
          ))}
        </dl>
      )}
    </div>
  );
}

function DeviceLink({ unit }: { unit: Unit }) {
  return (
    <Link to={`/devices/${unit.device_id}`} className="mono hover:underline">
      {unit.name}
    </Link>
  );
}

// TieField says which device a room object stands for, and saves it at once: the plan's drawing
// is not what changes, so it does not wait for Save.
function TieField({ obj, unit }: { obj: S["RoomObject"]; unit: Unit | undefined }) {
  const { t } = useT();
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  const [busy, setBusy] = useState(false);
  const kind = obj.kind as (typeof unitKinds)[number];
  const devs = useQuery({
    queryKey: ["devices", { kind, all: true }],
    queryFn: () => call(api.GET("/devices", { params: { query: { kind: [kind], limit: 1000 } } })),
  });
  const set = async (device: number | null) => {
    setBusy(true);
    try {
      // From the object as this page has it, with its version: one someone else changed since is
      // refused, and read again, and not overwritten.
      await call(api.PUT("/room-objects/{id}", { params: { path: { id: obj.id } }, body: { ...objectInput(obj), device_id: device }, headers: ifMatch(obj.version) }));
    } catch (e) {
      toast(problem(e), "bad");
    } finally {
      // The next change is made from the version this one made: let go before it is there, a second one
      // over a slow line was refused as if somebody else had changed it.
      void qc.invalidateQueries({ queryKey: ["plant", obj.room_id] });
      await qc.invalidateQueries({ queryKey: ["room-objects", obj.room_id] });
      setBusy(false);
    }
  };
  const options = [{ value: null as number | null, label: t("unit.none") }, ...(devs.data?.items ?? []).map((d) => ({ value: d.id as number | null, label: d.name }))];
  return (
    <Field label={t("unit.device")}>
      {(id) => <Combo id={id} value={obj.device_id ?? unit?.device_id ?? null} options={options} onChange={(v) => void set(v)} disabled={busy || devs.isPending} />}
    </Field>
  );
}
