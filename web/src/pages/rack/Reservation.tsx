// Units of a rack that are reserved: the sheet that reserves them, moves and changes them and lets them
// go, with the rack drawn beside its fields; what a viewer reads of one; and the form for the devices
// when they come, filled in with what was reserved for them.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo, useState, type ReactNode } from "react";
import { api, call, ifMatch, type S } from "../../api/client";
import { useMe } from "../../api/queries";
import { ErrorNote } from "../../components/Bits";
import { DeviceForm } from "../../components/DeviceForm";
import { EditSheet, useSave } from "../../components/EditSheet";
import { DateField } from "../../components/Calendar";
import { Combo, Field, Segmented, Toggle } from "../../components/Fields";
import { useKept } from "../../components/kept";
import { Confirm, Sheet, useToast } from "../../components/Layer";
import { ModelField } from "../../components/ModelField";
import type { Spot } from "../../components/Elevation";
import { Write } from "../../components/Write";
import { Prose } from "../../components/Prose";
import { useT } from "../../i18n";
import { kwText } from "../../lib/facts";
import { blockers, freePlace, namesFrom, type Face, type Mount } from "../../lib/rackfit";
import { daysLeft, daysOn, fillOf, keptInput, spanOf, type Kept } from "../../lib/reserve";
import { kgText } from "../../lib/weight";
import { racksFor } from "../../lib/where";
import { ManySheet, PlaceDrawing, Sides, useRackDevices } from "./Place";
import { rackKeys } from "./move";

type In = S["RackReservationInput"];

// useReservedChanged reads again what a change of a reservation changes: the lists and the racks.
export function useReservedChanged() {
  const qc = useQueryClient();
  return () => Promise.all([...rackKeys, "issues"].map((k) => qc.invalidateQueries({ queryKey: [k] })));
}

const blank = (rack: number, spot?: Spot | null): In => ({
  rack_id: rack,
  name: "",
  position_u: spot?.position_u ?? 0,
  height_u: spot?.height_u ?? 1,
  face: spot?.face ?? "front",
  full_depth: true,
  devices: 0,
  device_u: 0,
  device_bays: 1,
  device_name: "",
  kind: "server",
  manufacturer: "",
  model: "",
  power_w: null,
  weight_kg: null,
  until: null,
  note: "",
  kept_by: "",
});

// needed is how many units so many devices of a height need, 0 where that was not said.
const needed = (f: In): number => (f.devices && f.device_u ? Math.ceil(f.devices / Math.max(1, f.device_bays ?? 1)) * f.device_u : 0);

// ReservationSheet reserves units, in the rack and at the units given, or changes a reservation.
export function ReservationSheet({ rack: at, spot, reservation, head, onFill, onClose }: { rack?: number; spot?: Spot | null; reservation?: Kept; head?: (leave: (go: () => void) => void) => ReactNode; onFill?: (r: Kept) => void; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const changed = useReservedChanged();
  const [start] = useState<In>(() => (reservation ? keptInput(reservation) : blank(at ?? 0, spot)));
  const [f, setF] = useState<In>(start);
  // Units that were swept over in the drawing, or typed, are the person's own; else they are as many as
  // the devices need.
  const [own, setOwn] = useState(!!reservation || (spot?.height_u ?? 1) > 1);
  // The lowest unit is looked for until somebody says which.
  const [found, setFound] = useState(!reservation && !spot);
  const [ending, setEnding] = useState(false);
  const today = useToday();
  const who = useMe().data;
  const set = (v: Partial<In>) => setF((x) => ({ ...x, ...v }));
  const racks = useQuery({ queryKey: ["racks"], queryFn: () => call(api.GET("/racks")) }).data?.items;
  const rack = racks?.find((r) => r.id === f.rack_id);
  const there = useRackDevices(f.rack_id || null).data?.items;
  const kept = useKept(f.rack_id || null, reservation?.id);
  const units = own ? (f.height_u ?? 1) : needed(f) || (f.height_u ?? 1);
  const want = { height_u: units, face: f.face ?? "front", full_depth: f.full_depth };
  const taken: Mount[] = useMemo(() => [...(there ?? []), ...kept.mounts], [there, kept.mounts]);
  const next = rack && there ? freePlace(rack.height_u, taken, want) : null;
  const unit = found ? (next?.position_u ?? 0) : f.position_u;
  const me: Mount & { name: string } = { id: 0, name: f.name || t("rack.legend.reserved"), position_u: unit || null, bays: 1, bay: 1, ...want };
  const way = rack && there && unit ? blockers([...there.map((d) => ({ ...d })), ...kept.mounts], [me]) : [];
  // One that stays where it is keeps the devices that someone put into it all the same.
  const stays = !!reservation && reservation.rack_id === f.rack_id && reservation.position_u === unit && reservation.height_u === units && reservation.face === f.face && reservation.full_depth === f.full_depth;
  const above = !!rack && !!unit && unit + units - 1 > rack.height_u;
  const short = own && needed(f) > units;
  const names = f.device_name?.trim() && (f.devices ?? 0) > 1 ? namesFrom(f.device_name.trim(), f.devices!) : [];

  const state = useSave<unknown, In>({
    version: reservation?.version,
    form: { start, value: f, set: setF, from: (cur) => keptInput(cur as Kept) },
    run: (version, v) => {
      const body: In = { ...v, name: v.name.trim(), height_u: units, position_u: found ? unit : v.position_u, power_w: v.power_w || null, weight_kg: v.weight_kg || null, until: v.until || null };
      return reservation ? call(api.PUT("/rack-reservations/{id}", { params: { path: { id: reservation.id } }, body, headers: ifMatch(version) })) : call(api.POST("/rack-reservations", { body }));
    },
    done: () => {
      void changed();
      toast(reservation ? t("reserved.saved") : t("take.reserved", { name: f.name.trim() }));
      onClose();
    },
    words: (field, code) => (field === "until" && code === "invalid" ? t("life.error.day") : field === "position_u" && code === "reserved" ? t("error.reserved") : undefined),
  });
  const fe = state.fe;
  const number = (key: keyof In, more: { min?: number; max?: number; step?: string; unit?: string; value?: number | null; onChange?: (v: number | null) => void }) => (id: string) => {
    const input = (
      <input
        id={id}
        className="field mono"
        type="number"
        min={more.min ?? 0}
        max={more.max}
        step={more.step}
        value={("value" in more ? more.value : (f[key] as number | null)) || ""}
        onChange={(e) => {
          const v = e.target.value === "" ? null : Number(e.target.value);
          if (more.onChange) more.onChange(v);
          else set({ [key]: v });
        }}
        aria-invalid={!!fe(key) || undefined}
      />
    );
    return more.unit ? (
      <div className="with-unit">
        {input}
        <span className="unit">{more.unit}</span>
      </div>
    ) : (
      input
    );
  };

  return (
    <EditSheet
      title={reservation ? t("reserved.edit.title") : head ? t("devices.add") : t("reserved.edit.new")}
      subtitle={reservation ? `${reservation.rack_name} ${spanOf(reservation)}` : undefined}
      onClose={onClose}
      dirty={JSON.stringify(found ? { ...f, position_u: start.position_u } : f) !== JSON.stringify(start)}
      state={state}
      canSave={!!f.name.trim() && !!rack && !!unit && !above && !short && (way.length === 0 || stays)}
      creating={!reservation}
      saveLabel={reservation ? undefined : t("take.reserve.go")}
      // As wide as its fields until there is a rack to be drawn beside them.
      width={rack ? 720 : 440}
      head={head}
      footerStart={
        reservation && (
          <>
            <button className="btn btn-danger" disabled={state.busy} onClick={() => setEnding(true)}>
              {t("reserved.end")}
            </button>
            {onFill && (
              <button className="btn" disabled={state.busy} onClick={() => onFill(reservation)}>
                {t("reserved.fill")}
              </button>
            )}
          </>
        )
      }
    >
      <Sides
        fields={
          <div className="grid grid-cols-2 gap-4">
            <Field label={t("take.name")} hint={reservation ? undefined : t("take.name.hint")} error={fe("name")} className="col-span-2">
              {(id) => <input id={id} className="field" autoFocus={!reservation} maxLength={100} value={f.name} onChange={(e) => set({ name: e.target.value })} aria-invalid={!!fe("name") || undefined} />}
            </Field>
            <Field label={t("take.by")} error={fe("kept_by")}>
              {(id) => <WhoField id={id} value={f.kept_by ?? ""} onChange={(v) => set({ kept_by: v })} mine={!reservation} />}
            </Field>
            <Field label={t("take.until")} optional error={fe("until")}>
              {(id) => <DateField id={id} value={f.until ?? ""} onChange={(v) => set({ until: v || null })} invalid={!!fe("until")} />}
            </Field>
            {!reservation && (
              <div className="col-span-2 -mt-1.5 flex flex-wrap gap-2.5">
                <DayPicks from={today} value={f.until ?? ""} onPick={(v) => set({ until: v })} />
              </div>
            )}
            {/* One past its day is given another by one press, or let go from the foot of the sheet. */}
            {reservation?.over && reservation.until && (
              <div className="col-span-2 flex flex-wrap items-center gap-2.5" data-late="">
                <span className="mr-1 inline-flex items-center gap-2.5 text-warn">
                  <span className="dot dot-warn" />
                  {t("reserved.late", { n: -daysLeft(reservation.until, today) })}
                </span>
                <DayPicks from={today} value={f.until ?? ""} onPick={(v) => set({ until: v })} />
              </div>
            )}
            <Field label={t("reserved.field.rack")} error={fe("rack_id")} className="col-span-2">
              {(id) => (
                <Combo
                  id={id}
                  value={f.rack_id || null}
                  placeholder={t("device.rack")}
                  options={racksFor(who, racks ?? []).map((r) => ({ value: r.id as number | null, label: r.name, text: `${r.name} ${r.room_name}`, hint: r.room_name }))}
                  onChange={(v) => {
                    if (!v || v === f.rack_id) return;
                    // The units were those of the last rack: in another, the first that are free.
                    set({ rack_id: v });
                    setFound(true);
                  }}
                />
              )}
            </Field>
            <Field label={t("reserved.field.unit")} error={fe("position_u")}>
              {number("position_u", { min: 1, max: rack?.height_u, value: unit, onChange: (v) => (setFound(false), set({ position_u: v ?? 0 })) })}
            </Field>
            <Field label={t("reserved.field.units")} error={fe("height_u") ?? (short ? t("reserved.error.fit", { n: f.devices!, u: f.device_u!, need: needed(f) }) : undefined)}>
              {number("height_u", { min: 1, max: rack?.height_u, unit: "U", value: units, onChange: (v) => (setOwn(v !== null), set({ height_u: v ?? 1 })) })}
            </Field>
            {(way.length > 0 && !stays) || above || (found && rack && there && !next) ? (
              <div className="col-span-2 flex items-start gap-2.5" role="status">
                <span className={`dot mt-1.5 ${found && !next ? "dot-warn" : "dot-bad"}`} />
                <span className="min-w-0 [overflow-wrap:anywhere]">{found && !next ? t("rack.place.none", { rack: rack!.name }) : above ? t("rack.place.above") : t("reserved.way", { names: way.map((d) => d.name).join(", ") })}</span>
              </div>
            ) : null}
            <Field label={t("device.model")} optional className="col-span-2">
              {(id) => (
                <ModelField
                  id={id}
                  value={f.model ?? ""}
                  onChange={(v) => set({ model: v })}
                  onTake={(m) => {
                    const n = Math.max(1, f.devices ?? 0);
                    set({ model: m.model, manufacturer: m.manufacturer, kind: (m.kind ?? "server") as In["kind"], devices: n, device_u: m.height_u ?? f.device_u, device_bays: m.bays, full_depth: m.full_depth !== false, weight_kg: m.weight_kg ? Math.round(m.weight_kg * n * 1000) / 1000 : f.weight_kg });
                    void call(api.GET("/device-models/draw", { params: { query: { model: m.model, manufacturer: m.manufacturer || undefined } } }))
                      // What it draws, as measured here or as its maker says; typed by then, it stays.
                      .then((r) => r.draw && setF((x) => (x.power_w ? x : { ...x, power_w: Math.round(r.draw!.watts * Math.max(1, x.devices ?? 0)) })))
                      .catch(() => undefined);
                  }}
                />
              )}
            </Field>
            <Field label={t("reserved.field.devices")} optional error={fe("devices")} className="max-sm:col-span-2">
              {number("devices", {
                max: 500,
                onChange: (v) => {
                  // What they draw and weigh together goes with their number.
                  const [was, n] = [f.devices || 1, v || 1];
                  set({ devices: v ?? 0, power_w: f.power_w ? Math.round((f.power_w * n) / was) : f.power_w, weight_kg: f.weight_kg ? Math.round((f.weight_kg * n * 1000) / was) / 1000 : f.weight_kg });
                },
              })}
            </Field>
            <Field label={t("reserved.field.device_u")} optional error={fe("device_u")} className="max-sm:col-span-2">
              {number("device_u", { max: 100, unit: "U", onChange: (v) => set({ device_u: v ?? 0 }) })}
            </Field>
            <Field label={t("reserved.field.device_name")} optional hint={names.length > 1 ? t("take.first.hint", { first: names[0]!, last: names[names.length - 1]! }) : undefined} error={fe("device_name")} className="col-span-2">
              {(id) => <input id={id} className="field mono" spellCheck={false} autoComplete="off" maxLength={100} value={f.device_name ?? ""} onChange={(e) => set({ device_name: e.target.value })} />}
            </Field>
            <Field label={t("reserved.field.power")} optional error={fe("power_w")} className="max-sm:col-span-2">
              {number("power_w", { unit: "W", max: 1_000_000, step: "any" })}
            </Field>
            <Field label={t("reserved.field.weight")} optional error={fe("weight_kg")} className="max-sm:col-span-2">
              {number("weight_kg", { unit: "kg", max: 100_000, step: "any" })}
            </Field>
            <Field label={t("take.note")} optional error={fe("note")} className="col-span-2">
              {(id) => <Write id={id} rows={2} value={f.note ?? ""} onChange={(v) => set({ note: v })} />}
            </Field>
            <Field label={t("reserved.field.faces")}>{(id) => <Toggle id={id} checked={f.full_depth ?? true} onChange={(v) => set({ full_depth: v })} />}</Field>
            {!f.full_depth && <Field label={t("device.face")}>{() => <Segmented<Face> value={f.face ?? "front"} onChange={(v) => set({ face: v })} options={(["front", "rear"] as const).map((v) => ({ value: v, label: t(`rack.${v}`) }))} />}</Field>}
          </div>
        }
        drawing={
          rack && there ? (
            <PlaceDrawing rack={rack} inRack={there} ghosts={me.position_u ? [me] : []} face={f.face ?? "front"} kept={kept.all} onStart={(s) => (setFound(false), set({ position_u: s.position_u, ...(s.height_u > 1 ? { height_u: s.height_u } : {}) }), s.height_u > 1 && setOwn(true))} />
          ) : null
        }
      />
      {ending && reservation && <EndReservations list={[reservation]} onClose={() => setEnding(false)} onEnded={() => ((state.ended.current = true), onClose())} />}
    </EditSheet>
  );
}

// WhoField is whom units are reserved for: the person who reserves them, until another name is typed.
export function WhoField({ id, value, onChange, mine }: { id: string; value: string; onChange: (v: string) => void; mine: boolean }) {
  const me = useQuery({ queryKey: ["me"], queryFn: () => call(api.GET("/auth/me")), staleTime: Infinity }).data;
  const name = me?.user.display_name || me?.user.username || "";
  // Shown in the field and not stored from here: left empty, the server writes the same name.
  return <input id={id} className="field" maxLength={100} placeholder={mine ? name : undefined} value={value} onChange={(e) => onChange(e.target.value)} />;
}

// The picks of a day: in how many days it is, and its words.
const picks = [
  [7, "take.until.week", 1],
  [14, "take.until.weeks", 2],
  [30, "take.until.month", 1],
  [90, "take.until.months", 3],
] as const;

// DayPicks sets a day some weeks after another by one press.
export function DayPicks({ from, value, onPick }: { from: string; value: string; onPick: (day: string) => void }) {
  const { t } = useT();
  return picks.map(([days, words, n]) => (
    <button key={days} type="button" className="btn btn-pick btn-sm" aria-pressed={value === daysOn(from, days)} onClick={() => onPick(daysOn(from, days))}>
      {t(words, { n })}
    </button>
  ));
}

// EndReservations asks whether reservations are let go, and lets them go together.
export function EndReservations({ list, onClose, onEnded }: { list: Kept[]; onClose: () => void; onEnded: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const changed = useReservedChanged();
  return (
    <Confirm
      title={t("reserved.end.title", { n: list.length, name: list[0]!.name })}
      body={t("reserved.end.body")}
      action={t("reserved.end")}
      onClose={onClose}
      onConfirm={async () => {
        await call(api.POST("/rack-reservations/delete", { body: { items: list.map((r) => ({ id: r.id, version: r.version })) } }));
        void changed();
        toast(t("reserved.ended", { n: list.length }));
        onEnded();
      }}
    />
  );
}

// ReservationFacts is a reservation as it is read by someone who does not change it.
export function ReservationFacts({ reservation: r, onClose }: { reservation: Kept; onClose: () => void }) {
  const { t, locale } = useT();
  const rows: [string, ReactNode][] = [
    [t("take.by"), r.kept_by],
    [t("take.until"), r.until ? <span className="mono">{r.until}</span> : t("reserved.no_end")],
    [t("reserved.col.place"), <span className="mono">{`${r.rack_name} ${spanOf(r)}`}</span>],
    [t("reserved.col.devices"), r.devices ? (r.model ? t("reserved.devices", { n: r.devices, model: r.model }) : r.devices) : null],
    [t("reserved.field.device_name"), r.device_name && <span className="mono">{r.device_name}</span>],
    [t("reserved.field.power"), r.power_w ? `${kwText(locale, r.power_w)} kW` : null],
    [t("reserved.field.weight"), r.weight_kg ? `${kgText(locale, r.weight_kg)} kg` : null],
    [t("take.note"), r.note && <Prose key="note" text={r.note} />],
  ];
  return (
    <Sheet title={r.name} subtitle={t("reserved.edit.title")} onClose={onClose}>
      <dl className="grid grid-cols-[minmax(96px,auto)_minmax(0,1fr)] gap-x-6 gap-y-2.5">
        {rows
          .filter(([, v]) => v)
          .map(([label, v]) => (
            <div key={label} className="contents">
              <dt className="text-ink-2">{label}</dt>
              <dd className="min-w-0 [overflow-wrap:anywhere]">{v}</dd>
            </div>
          ))}
      </dl>
    </Sheet>
  );
}

// FillReservation is the form for the devices of a reservation when they come: that of one device, or
// of a numbered row of them, with their names, units and model filled in. Stored, they end it.
export function FillReservation({ reservation: r, onClose }: { reservation: Kept; onClose: () => void }) {
  // What is known of the model and a reservation does not have: the form says it, as when the model is picked there.
  const facts = useQuery({
    queryKey: ["device-models", "facts", r.manufacturer, r.model],
    queryFn: () => call(api.GET("/device-models/facts", { params: { query: { manufacturer: r.manufacturer || undefined, model: r.model! } } })),
    enabled: !!r.model,
    retry: false,
  });
  const fill = useMemo(() => ({ ...fillOf(r), inlets: facts.data?.power_inlets, weight: fillOf(r).weight ?? facts.data?.weight_kg ?? null }), [r, facts.data]);
  const rack = useQuery({ queryKey: ["rack", r.rack_id], queryFn: () => call(api.GET("/racks/{id}", { params: { path: { id: r.rack_id } } })) });
  const there = useRackDevices(r.rack_id);
  if (facts.isLoading) return null;
  if (fill.count === 1)
    return (
      <DeviceForm
        initial={{ name: fill.name, kind: fill.kind, rack_id: r.rack_id, position_u: fill.start, height_u: fill.height, face: fill.face, full_depth: fill.deep, weight_kg: fill.weight, power_inlets: fill.inlets, recorded_manufacturer: fill.maker, recorded_model: fill.model }}
        reservation={r.id}
        one
        onClose={onClose}
      />
    );
  if (rack.error || there.error)
    return (
      <Sheet title={r.name} onClose={onClose}>
        <ErrorNote error={rack.error ?? there.error} retry={() => void Promise.all([rack.refetch(), there.refetch()])} />
      </Sheet>
    );
  if (!rack.data || !there.data) return null;
  return <ManySheet rack={rack.data} inRack={there.data.items} spot={null} mode="many" onMode={() => undefined} fill={fill} onClose={onClose} />;
}

// useKeptSheets is what a drawing with reservations in it opens: one that is pressed, and the form for
// its devices from there.
export function useKeptSheets(operator: boolean): { open: (r: Kept) => void; sheets: ReactNode } {
  const [at, setAt] = useState<Kept | null>(null);
  const [filling, setFilling] = useState<Kept | null>(null);
  return {
    open: setAt,
    sheets: (
      <>
        {at && (operator ? <ReservationSheet reservation={at} onFill={(r) => (setAt(null), setFilling(r))} onClose={() => setAt(null)} /> : <ReservationFacts reservation={at} onClose={() => setAt(null)} />)}
        {filling && <FillReservation reservation={filling} onClose={() => setFilling(null)} />}
      </>
    ),
  };
}

// useExtend gives reservations another day, all of them the same.
export function useExtend(onDone: () => void) {
  const { t } = useT();
  const toast = useToast();
  const changed = useReservedChanged();
  return useMutation({
    mutationFn: ({ list, until }: { list: Kept[]; until: string | null }) => call(api.POST("/rack-reservations/extend", { body: { items: list.map((r) => ({ id: r.id, version: r.version })), until } })),
    onSuccess: (r) => {
      void changed();
      toast(t("reserved.extended", { n: r.items.length }));
      onDone();
    },
  });
}

// useToday is the installation's day, which a reservation's last day is counted from. The server says
// which it is with the warranties; until it has, that of this browser.
export function useToday(): string {
  const [here] = useState(() => new Date().toISOString().slice(0, 10));
  return useQuery({ queryKey: ["warranties"], queryFn: () => call(api.GET("/warranties")), staleTime: 60_000 }).data?.today ?? here;
}
