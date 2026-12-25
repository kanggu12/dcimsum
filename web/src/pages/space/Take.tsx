// What is done with a place that was found: its units reserved, the devices added or put there, or the work
// of it planned, in one sheet with the names and where each run of them goes.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { ApiError, api, call, ifMatch, type S } from "../../api/client";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { DateField, MomentField } from "../../components/Calendar";
import { Combo, Field, Toggle } from "../../components/Fields";
import { KindIcon } from "../../components/KindIcon";
import { useToast } from "../../components/Layer";
import { useNavigateHere } from "../../components/Leave";
import { useT } from "../../i18n";
import { addressesFrom } from "../../lib/ip";
import { wallOf, readTime } from "../../lib/quiet";
import { namesFrom } from "../../lib/rackfit";
import { namesText, reserveFound, spanOf, type Found, type Wish } from "../../lib/reserve";
import { besidePath, MOST } from "../rack/Beside";
import { DayPicks, useReservedChanged, useToday, WhoField } from "../rack/Reservation";
import { kinds, type Kind } from "../../lib/kinds";

export type Taking = { racks: Found[]; as: "reserve" | "add" | "put" | "work" };

type Form = { first: string; host: string; bmc: string; name: string; by: string; until: string; note: string; kind: Kind; title: string; who: number | null; start: string; hold: boolean };

export function Take({ taking, wish, devices, onClose }: { taking: Taking; wish: Wish; devices?: S["Device"][]; onClose: () => void }) {
  const { t, tz } = useT();
  const { racks, as } = taking;
  const toast = useToast();
  const nav = useNavigateHere();
  const qc = useQueryClient();
  const changed = useReservedChanged();
  const today = useToday();
  const [start] = useState<Form>({ first: "", host: "", bmc: "", name: "", by: "", until: "", note: "", kind: (kinds as readonly string[]).includes(wish.kind) ? (wish.kind as Kind) : "server", title: "", who: null, start: "", hold: true });
  const [f, setF] = useState(start);
  const set = (v: Partial<Form>) => setF((x) => ({ ...x, ...v }));
  const total = racks.reduce((n, r) => n + r.devices, 0);
  // Devices on record have names of their own; new ones are counted on from the first.
  const own = !!devices?.length;
  const names = own ? racks.flatMap((r) => r.places.map((p) => p.name ?? "")) : f.first.trim() ? namesFrom(f.first.trim(), total) : [];
  const title = f.title.trim() || t("take.work.title.value", { names: namesText(names) || wish.model || t("plan.racks.devices", { n: total }) });
  const at = readTime(f.start, tz, new Date());
  const example = `${wallOf(new Date(Date.now() + 86_400_000), tz).slice(0, 10)} 09:00`;
  const people = useQuery({ queryKey: ["work-orders", "people"], queryFn: () => call(api.GET("/work-orders/people")), enabled: as === "work" });

  // The addresses are counted on from the first as the names are.
  const asks = { host: f.kind !== "patch_panel", bmc: ["server", "storage", "other"].includes(f.kind) };
  const hosts = asks.host && f.host.trim() ? addressesFrom(f.host, total) : [];
  const bmcs = asks.bmc && f.bmc.trim() ? addressesFrom(f.bmc, total) : [];
  // placed is every device with its place, in the order of the names.
  let i = 0;
  const placed = racks.flatMap((r) => r.places.map((p) => ({ rack: r, p, name: names[i++] ?? "" })));
  const inputs = (kind: Kind): S["DeviceInput"][] =>
    placed.map(({ rack, p, name }, i) => ({
      name,
      kind,
      host_ip: hosts?.[i] ?? null,
      bmc_address: bmcs?.[i] ?? null,
      rack_id: rack.rack_id,
      position_u: p.position_u,
      height_u: p.height_u,
      bays: p.bays,
      bay: p.bay,
      face: wish.face,
      full_depth: wish.full_depth,
      weight_kg: wish.weight_kg,
      power_inlets: wish.power_inlets,
      recorded_manufacturer: wish.manufacturer,
      recorded_model: wish.model,
    })) as S["DeviceInput"][];
  const held = { name: f.name, kept_by: f.by, until: f.until, note: f.note, first: own ? "" : f.first };
  // Where to look at what was made: the rack, or those it went into side by side.
  const there = () => (racks.length === 1 ? `/racks/${racks[0]!.rack_id}` : racks.length <= MOST ? besidePath(racks.map((r) => r.rack_id)) : "/racks");

  const plan = async (): Promise<S["WorkOrder"]> => {
    // The units first, as they are what somebody else may have taken; whatever fails after it leaves nothing.
    const day = at && f.hold ? wallOf(at, tz).slice(0, 10) : "";
    const kept = f.hold ? (await call(api.POST("/rack-reservations/batch", { body: { items: reserveFound(racks, wish, { ...held, name: title.slice(0, 100), until: day }) } }))).items : [];
    let order: S["WorkOrder"] | undefined;
    try {
      order = await call(api.POST("/work-orders", { body: { title, kind: own ? "move" : "install", state: "planned", assignee_id: f.who, starts_at: at?.toISOString() } }));
      const steps: S["WorkStepInput"][] = own
        ? placed.map(({ rack, p }) => ({ kind: "move", device_id: p.device_id, rack_id: rack.rack_id, position_u: p.position_u, face: wish.face }))
        : inputs(f.kind).map((device) => ({ kind: "install", face: "front", device }));
      await call(api.POST("/work-orders/{id}/steps/batch", { params: { path: { id: order.id } }, body: { steps } }));
      return order;
    } catch (e) {
      if (order) await call(api.DELETE("/work-orders/{id}", { params: { path: { id: order.id } }, headers: ifMatch(order.version) })).catch(() => undefined);
      if (kept.length) await call(api.POST("/rack-reservations/delete", { body: { items: kept.map((r) => ({ id: r.id, version: r.version })) } })).catch(() => undefined);
      throw e;
    }
  };

  const state = useSave<string, Form>({
    run: async () => {
      if (as === "reserve") {
        await call(api.POST("/rack-reservations/batch", { body: { items: reserveFound(racks, wish, held) } }));
        toast(t("take.reserved", { name: f.name.trim() }), "ok", { action: { label: t("take.reserved.show"), run: () => nav("/racks/reserved") } });
        return there();
      }
      if (as === "add") {
        await call(api.POST("/devices/batch", { body: { items: inputs(f.kind) } }));
        toast(t("take.added", { n: total }));
        return there();
      }
      if (as === "put") {
        const versions = new Map(devices!.map((d) => [d.id, d.version]));
        await call(api.POST("/devices/move", { body: { items: placed.map(({ rack, p }) => ({ id: p.device_id!, version: versions.get(p.device_id!) ?? 0, rack_id: rack.rack_id, position_u: p.position_u, bay: p.bay })) } }));
        toast(t("take.put", { n: total }));
        return there();
      }
      const order = await plan();
      for (const k of ["work-orders", "work-order", "calendar"]) void qc.invalidateQueries({ queryKey: [k] });
      toast(t("work.created"));
      return `/work/${order.id}`;
    },
    done: (to) => {
      void changed();
      onClose();
      nav(to);
    },
    words: (field, code) => (field === "until" && code === "invalid" ? t("life.error.day") : undefined),
  });
  const { err, fe } = state;
  // The names that others have, said by name: the server says which of the row they are.
  const taken = (err?.problem.fields ?? []).flatMap((p) => (p.code === "taken" && !/\.(host_ip|bmc_address)$/.test(p.field) ? (names[Number(/\[(\d+)\]/.exec(p.field)?.[1] ?? -1)] ?? []) : []));
  // Units that somebody took since the racks were looked for: another search is what helps.
  const late = err instanceof ApiError && (err.code === "reserved" || err.code === "overlap" || !!err.problem.fields?.some((p) => p.code === "overlap" || p.code === "reserved"));

  const used = (err?.problem.fields ?? []).flatMap((p) => (p.code === "taken" && /\.(host_ip|bmc_address)$/.test(p.field) ? ((p.field.endsWith("host_ip") ? hosts : bmcs)?.[Number(/\[(\d+)\]/.exec(p.field)?.[1] ?? -1)] ?? []) : []));
  // Said under the field, and not by the server's own name of it at the top as well.
  placed.forEach((_, i) => (fe(`items[${i}].host_ip`), fe(`items[${i}].bmc_address`)));
  const address = (key: "host" | "bmc", list: string[] | null, label: string) => (
    <Field
      label={label}
      optional
      className={asks.host && asks.bmc ? "" : "col-span-2"}
      error={!list ? t("field.ip") : used.some((x) => list.includes(x)) ? t("rack.many.address_taken", { names: used.filter((x) => list.includes(x)).join(", ") }) : undefined}
      hint={list && list.length > 1 ? t("rack.many.names", { first: list[0]!, last: list[list.length - 1]! }) : undefined}
    >
      {(id) => <input id={id} className="field mono" spellCheck={false} autoComplete="off" value={f[key]} onChange={(e) => set({ [key]: e.target.value })} aria-invalid={!list || used.some((x) => list.includes(x)) || undefined} />}
    </Field>
  );
  const addresses = (
    <>
      {asks.host && address("host", hosts, t("rack.many.host"))}
      {asks.bmc && address("bmc", bmcs, t("rack.many.bmc"))}
    </>
  );

  const needsNames = as === "add" || (as === "work" && !own);
  const first = (
    <Field
      label={t("take.first")}
      optional={!needsNames}
      hint={names.length > 1 ? t("take.first.hint", { first: names[0]!, last: names[names.length - 1]! }) : !needsNames ? t("take.first.later") : undefined}
      error={taken.length ? t("take.error.names", { names: taken.join(", ") }) : undefined}
      className="col-span-2"
    >
      {(id) => <input id={id} className="field mono" autoFocus={needsNames} spellCheck={false} autoComplete="off" maxLength={100} value={f.first} onChange={(e) => set({ first: e.target.value })} aria-invalid={taken.length > 0 || undefined} />}
    </Field>
  );
  // What a thing without a model on record is, for its picture and its lists.
  const kind = !own && !wish.kind && (
    <Field label={t("device.kind")} className="col-span-2">
      {(id) => <Combo id={id} value={f.kind} onChange={(v) => set({ kind: v })} options={kinds.map((k) => ({ value: k, label: t(`kind.${k}`), icon: <KindIcon kind={k} plain className="text-ink-3" /> }))} />}
    </Field>
  );

  return (
    <EditSheet
      title={t(`take.title.${as}`)}
      onClose={onClose}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={!late && !!hosts && !!bmcs && (as !== "reserve" || !!f.name.trim()) && (!needsNames || names.length === total) && (as !== "work" || !f.start.trim() || !!at)}
      saveLabel={t(as === "reserve" ? "take.reserve.go" : `take.${as}.go`, { n: total })}
    >
      {late && (
        <div className="mb-4">
          <button className="btn" onClick={() => (void qc.invalidateQueries({ queryKey: ["space"] }), onClose())}>
            {t("take.again")}
          </button>
        </div>
      )}
      {/* Devices that go into the rack as they are have nothing to be filled in. */}
      {as !== "put" && (
      <FormSection>
        {as === "reserve" && (
          <>
            <Field label={t("take.name")} hint={t("take.name.hint")} error={fe("name")} className="col-span-2">
              {(id) => <input id={id} className="field" autoFocus maxLength={100} value={f.name} onChange={(e) => set({ name: e.target.value })} />}
            </Field>
            <Field label={t("take.until")} optional error={fe("until")} className="col-span-2">
              {(id) => (
                <>
                  <DateField id={id} value={f.until} onChange={(v) => set({ until: v })} invalid={!!fe("until")} />
                  <span className="mt-2.5 flex flex-wrap gap-2.5">
                    <DayPicks from={today} value={f.until} onPick={(v) => set({ until: v })} />
                  </span>
                </>
              )}
            </Field>
            <Field label={t("take.by")} error={fe("kept_by")} className="col-span-2">
              {(id) => <WhoField id={id} value={f.by} onChange={(v) => set({ by: v })} mine />}
            </Field>
            {!own && first}
            {kind}
            <Field label={t("take.note")} optional error={fe("note")} className="col-span-2">
              {(id) => <textarea id={id} className="field" rows={2} maxLength={2000} value={f.note} onChange={(e) => set({ note: e.target.value })} />}
            </Field>
          </>
        )}
        {as === "add" && (
          <>
            {first}
            {kind}
            {addresses}
          </>
        )}
        {as === "work" && (
          <>
            {!own && first}
            {kind}
            {!own && addresses}
            <Field label={t("take.work.title")} optional error={fe("title")} className="col-span-2">
              {(id) => <input id={id} className="field" maxLength={200} placeholder={title} value={f.title} onChange={(e) => set({ title: e.target.value })} />}
            </Field>
            {/* One over the other on a phone, where half the width cut the last figures of the time. */}
            <Field label={t("take.work.who")} optional className="max-sm:col-span-2" error={fe("assignee_id")}>
              {(id) => <Combo id={id} value={f.who} onChange={(v) => set({ who: v })} options={[{ value: null as number | null, label: t("take.work.nobody") }, ...(people.data?.items ?? []).map((p) => ({ value: p.id as number | null, label: p.name, text: `${p.name} ${p.username}` }))]} />}
            </Field>
            <Field label={t("take.work.when")} optional className="max-sm:col-span-2" error={f.start.trim() && !at ? t("work.error.time", { example }) : fe("starts_at")}>
              {(id) => <MomentField id={id} placeholder={example} value={f.start} invalid={!!f.start.trim() && !at} onChange={(v) => set({ start: v })} />}
            </Field>
            <div className="col-span-2">
              <Toggle checked={f.hold} onChange={(v) => set({ hold: v })} label={t(at ? "take.work.hold" : "take.work.hold.open")} />
            </div>
          </>
        )}
      </FormSection>
      )}
      <FormSection title={t("take.places")}>
        <Places racks={racks} names={names} />
      </FormSection>
    </EditSheet>
  );
}

// Places is each run of units with the devices that go into it, by name once they have one.
function Places({ racks, names }: { racks: Found[]; names: string[] }) {
  const { t } = useT();
  let at = 0;
  return (
    <ul className="col-span-2 flex flex-col gap-1.5">
      {racks.flatMap((r) =>
        r.runs.map((g) => {
          const mine = names.slice(at, at + g.devices);
          at += g.devices;
          return (
            <li key={`${r.rack_id}/${g.position_u}`} className="flex items-baseline gap-4">
              <span className="mono flex-none">
                {r.rack_name} {spanOf(g)}
              </span>
              <span className="mono ml-auto min-w-0 truncate text-ink-2">{namesText(mine) || t("plan.racks.devices", { n: g.devices })}</span>
            </li>
          );
        }),
      )}
    </ul>
  );
}
