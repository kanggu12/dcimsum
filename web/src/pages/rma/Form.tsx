// The form of a return: what goes back, and to whom. Begun from a device, one of its parts or an issue it has the part, its
// numbers and what is wrong with it already; who it goes to is as the last return to them was.
import { useQueries, useQuery, useQueryClient } from "@tanstack/react-query";
import { Plus, Trash2 } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { ask } from "../../api/ask";
import { api, call, ifMatch, type S } from "../../api/client";
import { DateField } from "../../components/Calendar";
import { DevicePicker } from "../../components/DevicePicker";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { Combo, Field, Segmented, Toggle, type Option } from "../../components/Fields";
import { useToast } from "../../components/Layer";
import { Typed, type Offer } from "../../components/ModelField";
import { Sign } from "../../components/Signs";
import { Write } from "../../components/Write";
import { useT } from "../../i18n";
import { faultLine } from "../../lib/health";
import { endOf, modelOf, partName, parts as partKinds, guess, issueOf, itemOf, kinds, outcomes, stepName, stepsOf, type Item, type Kind, type Part, type Rma } from "../../lib/rma";
import { placesFor } from "../../lib/where";

type In = S["RMAInput"];
export type From = { device?: number; serial?: string; issue?: number };

export const touched = ["rmas", "rma", "spares", "issues", "device", "overview"];

const text = ["vendor", "case_number", "rma_number", "contract", "contact", "vendor_contact", "ship_to", "return_to", "sent_carrier", "sent_tracking", "received_carrier", "received_tracking", "note"] as const;
const days = ["requested_on", "approved_on", "sent_on", "received_on", "closed_on", "return_due"] as const;
// What the vendor's return is filled in from: the last one that went to them.
const theirs = ["contact", "vendor_contact", "ship_to", "return_to"] as const;

// inputOf is what is written of a return, without what the server works out.
export function inputOf(r?: Rma): In {
  const out = { kind: r?.kind ?? "advance", outcome: r?.outcome ?? "", items: (r?.items ?? []).map(({ found: _found, ...it }) => it) } as In;
  for (const k of text) out[k] = r?.[k] ?? "";
  for (const k of days) out[k] = r?.[k] ?? null;
  return out;
}

export function RmaForm({ me, rma, from = {}, onClose, onDone, onDeleting }: { me: S["Me"]; rma?: Rma; from?: From; onClose: () => void; onDone: (r: Rma) => void; onDeleting?: () => void }) {
  const { t, locale } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  // Who asks is whoever writes it down, until the vendor is one that somebody was named to before.
  const mine = me.user.display_name || me.user.username;
  const start = useMemo<In>(() => (rma ? inputOf(rma) : { ...inputOf(), contact: mine, items: [itemOf(from.device ? { id: from.device } : null)] }), [rma, from, mine]);
  const [f, setF] = useState<In>(start);
  const [at, setAt] = useState(0);
  const [takes, setTakes] = useState(true);
  const set = <K extends keyof In>(k: K, v: In[K]) => setF((x) => ({ ...x, [k]: v }));
  const setItem = (i: number, change: Partial<Item>) => setF((x) => ({ ...x, items: x.items.map((it, n) => (n === i ? { ...it, ...change } : it)) }));

  // What each device in the form has in it.
  const ids = [...new Set(f.items.map((i) => i.device_id).filter((id): id is number => !!id))];
  const held = useQueries({ queries: ids.map((id) => ask.parts(id)) });
  const partsOf = (id: number | null | undefined): Part[] => held[ids.indexOf(id ?? 0)]?.data?.parts ?? [];

  // Begun elsewhere, the part is filled in once the parts of the device are known.
  const device = useQuery({ ...ask.device(from.device ?? 0), enabled: !rma && !!from.device });
  const issue = device.data?.issues?.find((i) => i.id === from.issue);
  const begun = useRef(false);
  const first = partsOf(from.device);
  const ready = !rma && !!device.data && !!held[ids.indexOf(from.device ?? 0)]?.data;
  useEffect(() => {
    if (!ready || begun.current) return;
    begun.current = true;
    const part = from.serial ? first.find((p) => p.serial === from.serial) : issue ? guess(first, issue.code, issue.subject) : undefined;
    const said = issue ? faultLine(t, locale, issue) : "";
    setF((x) => (x.items.length === 1 && !x.items[0]!.serial ? { ...x, items: [{ ...itemOf(device.data!, part), fault: said, issue_id: issue?.id ?? null, issue: issue && issueOf(issue), evidence: part?.says?.includes(" ") && part.says !== said ? part.says : "" }] } : x));
  }, [ready, first, issue, from.serial, device.data, t, locale]);

  // Who returns went to before, the last one of each first.
  const before = useQuery({ ...ask.rmas({}), enabled: !rma });
  const last = useMemo(() => {
    const by = new Map<string, Rma>();
    for (const r of [...(before.data?.items ?? [])].sort((a, b) => b.id - a.id)) if (!by.has(r.vendor.toLowerCase())) by.set(r.vendor.toLowerCase(), r);
    return by;
  }, [before.data]);
  const makers = [...new Set(f.items.flatMap((i) => [i.manufacturer, device.data?.recorded_manufacturer]).filter((m): m is string => !!m))];
  const pickVendor = (name: string) => {
    const was = last.get(name.toLowerCase());
    setF((x) => ({ ...x, vendor: name, ...(was && !rma ? { kind: was.kind, ...Object.fromEntries(theirs.map((k) => [k, (k === "contact" && x[k] === mine ? was[k] : "") || x[k] || was[k]])) } : {}) }));
  };
  const offers: Offer[] = [...new Map([...last.values()].map((r) => r.vendor).concat(makers).map((v) => [v.toLowerCase(), v])).values()]
    .filter((v) => v.toLowerCase().includes((f.vendor ?? "").trim().toLowerCase()) && v !== f.vendor)
    .slice(0, 8)
    .map((v) => ({ key: v, label: v, take: () => pickVendor(v) }));

  const state = useSave<Rma, In>({
    version: rma?.version,
    form: { start, value: f, set: setF, from: inputOf as (r: never) => In },
    run: (version, v) => {
      const body = { ...v, vendor: v.vendor.trim() };
      return rma ? call(api.PUT("/rmas/{id}", { params: { path: { id: rma.id } }, body, headers: ifMatch(version) })) : call(api.POST("/rmas", { body: { ...body, take_spares: takes && v.items.some((i) => i.spare_id) } }));
    },
    done: (r) => {
      toast(t(rma ? "rma.saved" : "rma.created", { name: r.name }));
      for (const k of touched) void qc.invalidateQueries({ queryKey: [k] });
      onClose();
      onDone(r);
    },
  });
  const fe = state.fe;
  const kind = (f.kind ?? "advance") as Kind;
  const steps = stepsOf[kind];
  const line = (k: (typeof text)[number], label: string, more: { mono?: boolean; wide?: boolean; rows?: number; hint?: string } = {}) => (
    <Field label={label} optional error={fe(k)} hint={more.hint} className={more.wide ? "col-span-2" : "max-sm:col-span-2"}>
      {(id) =>
        k === "note" ? (
          <Write id={id} rows={more.rows} value={f[k] ?? ""} onChange={(v) => set(k, v)} invalid={!!fe(k)} />
        ) : more.rows ? (
          <textarea id={id} className="field" rows={more.rows} value={f[k] ?? ""} onChange={(e) => set(k, e.target.value)} aria-invalid={!!fe(k)} />
        ) : (
          <input id={id} className={`field ${more.mono ? "mono" : ""}`} spellCheck={!more.mono} autoComplete="off" value={f[k] ?? ""} onChange={(e) => set(k, e.target.value)} aria-invalid={!!fe(k)} />
        )
      }
    </Field>
  );
  const now = Math.min(at, f.items.length - 1);
  return (
    <EditSheet
      title={rma ? t("rma.edit") : t("rma.add")}
      subtitle={rma?.name}
      onClose={onClose}
      width={640}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={f.vendor.trim() !== "" && f.items.every((i) => i.device_id || i.room_id || rma)}
      creating={!rma}
      footerStart={
        rma && onDeleting && (
          <button className="btn btn-quiet btn-danger" onClick={onDeleting}>
            <Trash2 size={14} /> {t("action.delete")}
          </button>
        )
      }
    >
      {/* Who it goes to comes first: begun from an issue, it is all that is left to say. */}
      <FormSection>
        <Field label={t("rma.field.vendor")} error={fe("vendor")} className="col-span-2">
          {(id) => <Typed id={id} value={f.vendor} onChange={(v) => set("vendor", v)} onLeave={() => last.has(f.vendor.trim().toLowerCase()) && pickVendor(f.vendor.trim())} offers={offers} invalid={!!fe("vendor")} />}
        </Field>
        <Field label={t("rma.field.kind")} hint={t(`rma.kind.${kind}.hint`)} className="col-span-2">
          {() => <Segmented<Kind> value={kind} onChange={(v) => set("kind", v)} label={t("rma.field.kind")} options={kinds.map((k) => ({ value: k, label: t(`rma.kind.${k}`) }))} />}
        </Field>
      </FormSection>
      <FormSection title={t("rma.items")}>
        {f.items.length > 1 && (
          <div className="col-span-2 -mt-1 flex flex-col border-y border-line-soft">
            {f.items.map((it, i) => (
              <div key={i} className={`flex items-center gap-2.5 border-b border-line-soft last:border-b-0 ${i === now ? "bg-[var(--hover)]" : ""}`}>
                <button type="button" aria-current={i === now} className="signed min-w-0 flex-1 px-2.5 py-2 text-left" onClick={() => setAt(i)}>
                  <Sign of="part" kind={it.part ?? "other"} />
                  <span className="min-w-0 truncate">
                    <span className="font-medium">{it.device_name || t("rma.no_device")}</span> <span className="text-ink-2">{partName(t, it)}</span>
                  </span>
                  <span className="mono ml-auto truncate pl-3 text-ink-3">{it.serial}</span>
                </button>
                <button type="button" className="btn btn-quiet btn-sm btn-icon" aria-label={t("rma.item.remove", { n: i + 1 })} onClick={() => (setF((x) => ({ ...x, items: x.items.filter((_, n) => n !== i) })), setAt(Math.max(0, now - (i <= now ? 1 : 0))))}>
                  <Trash2 size={14} />
                </button>
              </div>
            ))}
          </div>
        )}
        <ItemFields
          key={now}
          me={me}
          item={f.items[now]!}
          parts={partsOf(f.items[now]!.device_id)}
          fe={(k) => fe(`items[${now}].${k}`) ?? fe(`items.${now}.${k}`) ?? (f.items.length === 1 ? fe(k) : undefined)}
          onChange={(c) => setItem(now, c)}
          takes={takes}
          onTakes={rma ? undefined : setTakes}
          came={!!rma?.received_on}
        />
        <div className="col-span-2">
          <button
            type="button"
            className="btn btn-sm"
            onClick={() => {
              const same = f.items[now]!;
              setF((x) => ({ ...x, items: [...x.items, { ...itemOf(same.device_id ? { id: same.device_id, name: same.device_name } : null), part: same.part, room_id: same.device_id ? null : same.room_id, fault: same.fault, issue: same.issue }] }));
              setAt(f.items.length);
            }}
          >
            <Plus size={14} /> {t("rma.item.add")}
          </button>
        </div>
      </FormSection>
      <FormSection title={t("rma.section.vendor")}>
        {line("case_number", t("rma.field.case"), { mono: true })}
        {line("rma_number", t("rma.field.number"), { mono: true })}
        {line("contract", t("rma.field.contract"), { hint: rma ? undefined : t("rma.field.contract.hint") })}
        {line("vendor_contact", t("rma.field.vendor_contact"))}
        {line("contact", t("rma.field.contact"), { wide: true })}
        {line("ship_to", t("rma.field.ship_to"), { rows: 2, wide: kind === "onsite" || kind === "credit" })}
        {kind !== "onsite" && line("return_to", t("rma.field.return_to"), { rows: 2 })}
        {line("note", t("rma.field.note"), { rows: 2, wide: true })}
      </FormSection>
      {rma && (
        <FormSection title={t("rma.section.days")}>
          {steps.map((s) => (
            <Field key={s} label={stepName(t, kind, s)} optional error={fe(`${s}_on`)} className="max-sm:col-span-2">
              {(id) => <DateField id={id} value={f[`${s}_on`] ?? ""} onChange={(v) => set(`${s}_on`, v || null)} invalid={!!fe(`${s}_on`)} />}
            </Field>
          ))}
          {f.closed_on && (
            <Field label={t("rma.field.outcome")} error={fe("outcome")} className="max-sm:col-span-2">
              {(id) => <Combo id={id} value={(f.outcome || endOf(kind)) as string} onChange={(v) => set("outcome", v as In["outcome"])} options={outcomes.map((o) => ({ value: o as string, label: t(`rma.outcome.${o}`), text: t(`rma.outcome.${o}`) }))} />}
            </Field>
          )}
          {kind === "advance" && (
            <Field label={t("rma.field.return_due")} optional error={fe("return_due")} className="max-sm:col-span-2">
              {(id) => <DateField id={id} value={f.return_due ?? ""} onChange={(v) => set("return_due", v || null)} invalid={!!fe("return_due")} />}
            </Field>
          )}
          {steps.includes("received") && kind !== "onsite" && line("received_carrier", t("rma.field.received_carrier"))}
          {steps.includes("received") && kind !== "onsite" && line("received_tracking", t("rma.field.received_tracking"), { mono: true })}
          {steps.includes("sent") && line("sent_carrier", t("rma.field.sent_carrier"))}
          {steps.includes("sent") && line("sent_tracking", t("rma.field.sent_tracking"), { mono: true })}
        </FormSection>
      )}
    </EditSheet>
  );
}

// ItemFields are those of one thing that goes back. Its part is picked from what collection saw in the device, those that
// are not well first, and what the device does not tell is typed.
function ItemFields({ me, item: it, parts, fe, onChange, takes, onTakes, came }: { me: S["Me"]; item: Item; parts: Part[]; fe: (k: string) => string | undefined; onChange: (c: Partial<Item>) => void; takes: boolean; onTakes?: (v: boolean) => void; came: boolean }) {
  const { t } = useT();
  const rooms = useQuery({ ...ask.rooms(), enabled: !it.device_id }).data?.items ?? [];
  const device = useQuery({ ...ask.device(it.device_id ?? 0), enabled: !!it.device_id }).data;
  const spares = useQuery(ask.spares({})).data?.items ?? [];
  // The parts of a device by their place in the list: two may have no serial number, and nothing else tells them apart.
  const order = useMemo(() => parts.map((p, i) => ({ p, i })).sort((a, b) => Number(b.p.bad) - Number(a.p.bad) || a.i - b.i), [parts]);
  const now = parts.findIndex((p) => p.kind === it.part && (p.slot ?? "") === (it.slot ?? "") && (p.serial ?? "") === (it.serial ?? ""));
  const options: Option<number>[] = order.map(({ p, i }) => ({
    value: i,
    label: p.kind === "device" ? t("rma.part.device") : partName(t, { part: p.kind, slot: p.slot }),
    text: [t(`rma.part.${p.kind}`), p.slot, p.model, p.serial].join(" "),
    hint: (
      <span className="inline-flex items-center gap-2">
        {p.bad && <span className="dot dot-bad" />}
        <span className="mono">{p.serial || modelOf(p)}</span>
      </span>
    ),
  }));
  const room = device?.room_id ?? it.room_id ?? 0;
  const near = spares.filter((s) => s.room_id === room || s.id === it.spare_id);
  const field = (k: "slot" | "manufacturer" | "model" | "part_number" | "serial" | "firmware" | "new_serial", label: string, mono = false) => (
    <Field label={label} optional error={fe(k)} className="max-sm:col-span-2">
      {(id) => <input id={id} className={`field ${mono ? "mono" : ""}`} spellCheck={false} autoComplete="off" value={it[k] ?? ""} onChange={(e) => onChange({ [k]: e.target.value })} aria-invalid={!!fe(k)} />}
    </Field>
  );
  return (
    <>
      <Field label={t("audit.entity.device")} optional error={fe("device_id")} className="max-sm:col-span-2">
        {(id) => <DevicePicker id={id} clearable value={it.device_id ?? null} name={it.device_name} onChange={(v, name) => onChange({ ...itemOf(v ? { id: v, name } : null), part: v ? "device" : it.part, room_id: v ? null : (it.room_id ?? null), fault: it.fault })} invalid={!!fe("device_id")} />}
      </Field>
      {it.device_id ? (
        <Field label={t("rma.field.part")} className="max-sm:col-span-2">
          {(id) => <Combo<number> id={id} value={now} placeholder={t("rma.part.typed")} options={options} onChange={(v) => onChange({ ...itemOf({ id: it.device_id!, name: it.device_name }, parts[v]), fault: it.fault, issue_id: it.issue_id, issue: it.issue, evidence: parts[v]?.says?.includes(" ") ? parts[v].says : it.evidence, spare_id: it.spare_id })} />}
        </Field>
      ) : (
        <Field label={t("spares.field.room")} error={fe("room_id")} className="max-sm:col-span-2">
          {(id) => <Combo<number> id={id} value={it.room_id ?? 0} placeholder={t("spares.field.room.choose")} invalid={!!fe("room_id")} options={placesFor(me, "operator", rooms).map((r) => ({ value: r.id, label: r.name, text: r.name, hint: r.site_name }))} onChange={(v) => onChange({ room_id: v })} />}
        </Field>
      )}
      <Field label={t("rma.field.what")} className="max-sm:col-span-2">
        {(id) => <Combo id={id} value={it.part ?? "other"} onChange={(v) => onChange({ part: v })} options={partKinds.filter((k) => k !== "device" || it.device_id).map((k) => ({ value: k, label: t(`rma.part.${k}`), text: t(`rma.part.${k}`), icon: <Sign of="part" kind={k} /> }))} />}
      </Field>
      {it.part !== "device" ? field("slot", t("rma.field.slot")) : field("firmware", t("rma.field.firmware"), true)}
      {it.part !== "device" && (
        <>
          {field("manufacturer", t("device.manufacturer"))}
          {field("model", t("device.model"))}
          {field("serial", t("device.serial"), true)}
          {field("part_number", t("spares.col.number"), true)}
          {field("firmware", t("rma.field.firmware"), true)}
          {near.length > 0 && (
            <Field label={t("rma.field.spare")} optional error={fe("spare_id")} className="max-sm:col-span-2">
              {(id) => (
                <>
                  <Combo<number>
                    id={id}
                    value={it.spare_id ?? 0}
                    onChange={(v) => onChange({ spare_id: v || null })}
                    options={[{ value: 0, label: t("rma.spare.none"), text: "" }, ...near.map((s) => ({ value: s.id, label: s.name, text: `${s.name} ${s.part_number}`, hint: t("rma.spare.left", { n: s.quantity }) }))]}
                  />
                  {!!it.spare_id && onTakes && (
                    <div className="mt-2.5">
                      <Toggle checked={takes} onChange={onTakes} label={t("rma.spare.take")} />
                    </div>
                  )}
                </>
              )}
            </Field>
          )}
        </>
      )}
      {(came || !!it.new_serial) && field("new_serial", t("rma.field.new_serial"), true)}
      <Field label={t("rma.field.fault")} optional error={fe("fault")} className="col-span-2">
        {(id) => <Write id={id} rows={2} value={it.fault ?? ""} onChange={(v) => onChange({ fault: v })} invalid={!!fe("fault")} />}
      </Field>
      <Field label={t("rma.field.evidence")} optional error={fe("evidence")} className="col-span-2">
        {(id) => <textarea id={id} className="field mono" rows={3} spellCheck={false} value={it.evidence ?? ""} onChange={(e) => onChange({ evidence: e.target.value })} aria-invalid={!!fe("evidence")} />}
      </Field>
    </>
  );
}
