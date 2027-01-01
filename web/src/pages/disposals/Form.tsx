// The record of a device that leaves: how it goes and to whom, and what was done with each of its disks.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, FileText, HardDrive, Plus, Trash2 } from "lucide-react";
import { useMemo, useRef, useState } from "react";
import { Link } from "react-router";
import { ask } from "../../api/ask";
import { api, call, ifMatch, type S } from "../../api/client";
import { DateField, useThisDay } from "../../components/Calendar";
import { DevicePicker } from "../../components/DevicePicker";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { Combo, Field } from "../../components/Fields";
import { Confirm, useToast } from "../../components/Layer";
import { Picked } from "../../components/Several";
import { Write } from "../../components/Write";
import { useT } from "../../i18n";
import { withUnit } from "../../lib/facts";
import { modelOf } from "../../lib/rma";
import type { Disposal } from "./Certificate";

type In = S["DisposalInput"];
type Disk = S["DisposalDisk"];
// What a disk is can be typed of one that was written in here by hand; of those that were read, it is as it was read.
type Row = Disk & { byHand?: true };
type Kept = Omit<In, "disks"> & { disks?: Row[] };
export const ways = ["recycled", "sold", "donated", "returned", "destroyed", "other"] as const;
export const erasures = ["none", "wiped", "crypto", "degaussed", "destroyed", "removed"] as const;
export const touched = ["disposals", "disposal", "device", "devices"];

export function inputOf(d?: Disposal): In {
  return {
    device_id: d?.device_id ?? null,
    room_id: d?.room_id ?? null,
    name: d?.name ?? "",
    kind: d?.kind ?? "",
    manufacturer: d?.manufacturer ?? "",
    model: d?.model ?? "",
    serial: d?.serial ?? "",
    asset_tag: d?.asset_tag ?? "",
    bought_on: d?.bought_on ?? null,
    place: d?.place ?? "",
    way: d?.way ?? "recycled",
    planned_on: d?.planned_on ?? null,
    receiver: d?.receiver ?? "",
    document: d?.document ?? "",
    note: d?.note ?? "",
    done_on: d?.done_on ?? null,
    done_by: d?.done_by ?? "",
    disks: d?.disks ?? [],
  };
}

// AddDisposals writes down that devices are to leave: those picked elsewhere, or one picked here.
export function AddDisposals({ devices = [], onClose, onDone }: { devices?: { id: number; name: string }[]; onClose: () => void; onDone: (made: Disposal[]) => void }) {
  const { t } = useT();
  const qc = useQueryClient();
  const toast = useToast();
  const start = useMemo(() => ({ way: "recycled" as NonNullable<In["way"]>, planned_on: null as string | null, receiver: "", document: "", note: "" }), []);
  const [f, setF] = useState(start);
  const [picked, setPicked] = useState(devices);
  const set = (change: Partial<typeof f>) => setF((x) => ({ ...x, ...change }));
  const state = useSave<{ items: Disposal[] }>({
    run: () => call(api.POST("/disposals/batch", { body: { device_ids: picked.map((d) => d.id), ...f } })),
    done: (r) => {
      toast(t("disposal.added", { n: r.items.length }));
      for (const k of touched) void qc.invalidateQueries({ queryKey: [k] });
      onClose();
      onDone(r.items);
    },
  });
  const fe = state.fe;
  return (
    <EditSheet title={t("disposal.add")} onClose={onClose} dirty={JSON.stringify(f) !== JSON.stringify(start) || picked !== devices} state={state} canSave={picked.length > 0} creating>
      <FormSection>
        <Field label={t("disposal.field.devices")} error={fe("device_ids")} className="col-span-2">
          {(id) => (
            <div className="flex flex-col gap-2.5">
              <div className="max-h-[30vh] overflow-y-auto empty:hidden">
                <Picked list={picked.map((d) => ({ value: d.id, label: d.name }))} out={(name) => t("disposal.leave_out", { name })} onRemove={(id) => setPicked((x) => x.filter((p) => p.id !== id))} />
              </div>
              <DevicePicker key={picked.length} id={id} value={null} placeholder={t("disposal.pick_device")} openNow={picked.length === 0} onChange={(v, name) => v && setPicked((x) => (x.some((p) => p.id === v) ? x : [...x, { id: v, name }]))} />
            </div>
          )}
        </Field>
        <Fate f={f} set={set} fe={fe} />
      </FormSection>
    </EditSheet>
  );
}

type FateIn = Pick<In, "way" | "planned_on" | "receiver" | "document" | "note">;

// Fate is what those that leave together have in common.
function Fate({ f, set, fe, disabled }: { f: FateIn; set: (c: Partial<FateIn>) => void; fe: (k: string) => string | undefined; disabled?: boolean }) {
  const { t } = useT();
  return (
    <>
      <Field label={t("disposal.field.way")} className="max-sm:col-span-2">
        {(id) => <Combo id={id} disabled={disabled} value={f.way ?? "recycled"} onChange={(way) => set({ way })} options={ways.map((w) => ({ value: w, label: t(`disposal.way.${w}`), text: t(`disposal.way.${w}`) }))} />}
      </Field>
      <Field label={t("disposal.field.planned_on")} optional error={fe("planned_on")} className="max-sm:col-span-2">
        {(id) => <DateField id={id} value={f.planned_on ?? ""} onChange={(v) => set({ planned_on: v || null })} disabled={disabled} invalid={!!fe("planned_on")} />}
      </Field>
      <Field label={t("disposal.field.receiver")} optional error={fe("receiver")} className="max-sm:col-span-2">
        {(id) => <input id={id} className="field" disabled={disabled} value={f.receiver ?? ""} onChange={(e) => set({ receiver: e.target.value })} />}
      </Field>
      <Field label={t("disposal.field.document")} optional error={fe("document")} className="max-sm:col-span-2">
        {(id) => <input id={id} className="field mono" spellCheck={false} disabled={disabled} value={f.document ?? ""} onChange={(e) => set({ document: e.target.value })} />}
      </Field>
      <Field label={t("spares.field.note")} optional error={fe("note")} className="col-span-2">
        {(id) => <Write id={id} rows={2} disabled={disabled} value={f.note ?? ""} onChange={(v) => set({ note: v })} />}
      </Field>
    </>
  );
}

// EditDisposal reads the whole record, with its disks, and changes it.
export function EditDisposal({ id, may, onClose, onFinish, onPaper }: { id: number; may: (d: Disposal) => boolean; onClose: () => void; onFinish: (d: Disposal) => void; onPaper: (d: Disposal) => void }) {
  const q = useQuery(ask.disposal(id));
  return q.data ? <Form key={q.data.id} d={q.data} may={may(q.data)} onClose={onClose} onFinish={onFinish} onPaper={onPaper} /> : null;
}

function Form({ d, may, onClose, onFinish, onPaper }: { d: Disposal; may: boolean; onClose: () => void; onFinish: (d: Disposal) => void; onPaper: (d: Disposal) => void }) {
  const { t, locale } = useT();
  const today = useThisDay();
  const qc = useQueryClient();
  const toast = useToast();
  const start = useMemo(() => inputOf(d), [d]);
  const [f, setF] = useState<Kept>(start);
  const [deleting, setDeleting] = useState(false);
  const set = (change: Partial<Kept>) => setF((x) => ({ ...x, ...change }));
  const disks = f.disks ?? [];
  // Those that the device has and that are not written down here, as one that was put in since.
  const missing = (d.unlisted_disks ?? []).filter((k) => !disks.some((x) => x.serial === k.serial && x.name === k.name));
  const setDisk = (i: number, change: Partial<Disk>) => set({ disks: disks.map((k, n) => (n === i ? { ...k, ...change } : k)) });
  // What is said once for all of them; the day goes with the first of it.
  const [all, setAll] = useState<Pick<Disk, "erased" | "erased_on" | "erased_by" | "certificate">>({ erased: "wiped", erased_on: today, erased_by: "", certificate: "" });
  // What comes after the save, where another button than Save asked for it.
  const after = useRef<((d: Disposal) => void) | null>(null);
  const state = useSave<Disposal, Kept>({
    version: d.version,
    form: { start, value: f, set: setF, from: inputOf as (r: never) => Kept },
    run: (version, body) => call(api.PUT("/disposals/{id}", { params: { path: { id: d.id } }, body: { ...body, disks: (body.disks ?? []).map(({ byHand: _, ...k }) => k) }, headers: ifMatch(version) })),
    done: (now) => {
      if (!after.current) toast(t("disposal.saved", { name: now.name ?? "" }));
      for (const k of touched) void qc.invalidateQueries({ queryKey: [k] });
      onClose();
      after.current?.(now);
    },
  });
  const fe = state.fe;
  const dirty = JSON.stringify(f) !== JSON.stringify(start);
  const canSave = may && !!(f.name ?? "").trim();
  // The paper and the end of it are of what is written here: what is not saved yet is saved on the way.
  const go = async (to: (d: Disposal) => void) => {
    if (!dirty) return to(d);
    after.current = to;
    await state.save();
    after.current = null;
  };
  const typed = (k: "name" | "manufacturer" | "model" | "serial" | "asset_tag" | "place", label: string, mono = false, wide = false) => (
    <Field label={label} optional={k !== "name"} error={fe(k)} className={wide ? "col-span-2" : "max-sm:col-span-2"}>
      {(id) => <input id={id} className={`field ${mono ? "mono" : ""}`} spellCheck={false} disabled={!may} value={f[k] ?? ""} onChange={(e) => set({ [k]: e.target.value })} aria-invalid={!!fe(k)} />}
    </Field>
  );
  const erasure = (id: string | undefined, v: Disk["erased"], onChange: (v: Disk["erased"]) => void, label?: string) => <Combo id={id} label={label} disabled={!may} value={v ?? "none"} onChange={onChange} options={erasures.map((e) => ({ value: e, label: t(`disposal.erased.${e}`), text: t(`disposal.erased.${e}`) }))} />;
  return (
    <EditSheet
      title={
        d.device_id ? (
          <Link to={`/devices/${d.device_id}`} className="hover:underline">
            {d.name}
          </Link>
        ) : (
          d.name
        )
      }
      subtitle={[modelOf(d), d.serial, d.device_id && d.place].filter(Boolean).join(", ")}
      width={720}
      onClose={onClose}
      dirty={dirty}
      state={state}
      canSave={canSave}
      creating={false}
      reads={!may}
      footerStart={
        <div className="flex gap-3 max-sm:w-full">
          {may && (
            <button className="btn btn-quiet btn-danger btn-lead" onClick={() => setDeleting(true)}>
              <Trash2 size={14} /> {t("action.delete")}
            </button>
          )}
          <button className="btn max-sm:ml-auto" disabled={state.busy || (dirty && !canSave)} onClick={() => void go(onPaper)}>
            <FileText size={14} /> <span className="max-sm:hidden">{t("disposal.paper")}</span>
            <span className="sm:hidden">{t("disposal.paper.short")}</span>
          </button>
          {may && !d.done_on && (
            <button className="btn" disabled={state.busy || (dirty && !canSave)} onClick={() => void go(onFinish)}>
              <Check size={14} /> {t("disposal.finish")}
            </button>
          )}
        </div>
      }
    >
      <FormSection>
        {!d.device_id && (
          <>
            {typed("name", t("device.name"))}
            {typed("asset_tag", t("device.asset_tag"), true)}
            {typed("manufacturer", t("device.manufacturer"))}
            {typed("model", t("device.model"))}
            {typed("serial", t("device.serial"), true)}
            {typed("place", t("disposal.field.place"))}
          </>
        )}
        <Fate f={f} set={set} fe={fe} disabled={!may} />
        {d.done_on && (
          <>
            <Field label={t("disposal.field.done_on")} error={fe("done_on")} className="max-sm:col-span-2">
              {(id) => <DateField id={id} value={f.done_on ?? ""} onChange={(v) => set({ done_on: v || d.done_on })} disabled={!may} />}
            </Field>
            <Field label={t("disposal.field.done_by")} optional error={fe("done_by")} className="max-sm:col-span-2">
              {(id) => <input id={id} className="field" disabled={!may} value={f.done_by ?? ""} onChange={(e) => set({ done_by: e.target.value })} />}
            </Field>
          </>
        )}
      </FormSection>
      <FormSection title={t("disposal.disks")}>
        {may && disks.length > 1 && (
          // One for all of them, in the columns of each: most machines have theirs done together.
          <div className="col-span-2 flex flex-col gap-2.5 border-b border-line-soft pb-4">
            <div className="flex items-center justify-between gap-3">
              <span className="font-medium">{t("disposal.disk.every")}</span>
              <button type="button" className="btn btn-sm" onClick={() => set({ disks: disks.map((k) => ({ ...k, ...all, ...(all.erased === "none" ? { erased_on: null, erased_by: "", certificate: "" } : {}) })) })}>
                {t("disposal.disk.all", { n: disks.length })}
              </button>
            </div>
            <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
              <Field label={t("disposal.disk.erased")}>{(id) => erasure(id, all.erased, (erased) => setAll((x) => ({ ...x, erased })))}</Field>
              {all.erased !== "none" && (
                <>
                  <Field label={t("disposal.disk.on")}>{(id) => <DateField id={id} value={all.erased_on ?? ""} onChange={(v) => setAll((x) => ({ ...x, erased_on: v || null }))} />}</Field>
                  <Field label={t("disposal.disk.by")}>{(id) => <input id={id} className="field" value={all.erased_by ?? ""} onChange={(e) => setAll((x) => ({ ...x, erased_by: e.target.value }))} />}</Field>
                  <Field label={t("disposal.disk.certificate")}>{(id) => <input id={id} className="field mono" value={all.certificate ?? ""} onChange={(e) => setAll((x) => ({ ...x, certificate: e.target.value }))} />}</Field>
                </>
              )}
            </div>
          </div>
        )}
        <div className="col-span-2 flex flex-col">
          {disks.map((k, i) => (
            <div key={i} className="flex flex-col gap-2.5 border-b border-line-soft py-3 first:pt-0 last:border-b-0 last:pb-0">
              <div className="flex min-w-0 items-baseline gap-3">
                <span className="font-medium whitespace-nowrap">{k.name || t("rma.part.disk")}</span>
                <span className="mono min-w-0 truncate text-ink-2">{k.serial}</span>
                <span className="ml-auto truncate text-ink-3">
                  {k.model} {k.size_bytes ? withUnit(locale, k.size_bytes, "bytes") : ""}
                </span>
                {may && (
                  <button type="button" className="btn btn-quiet btn-sm btn-icon -my-1.5" aria-label={t("disposal.disk.remove", { n: i + 1 })} onClick={() => set({ disks: disks.filter((_, n) => n !== i) })}>
                    <Trash2 size={14} />
                  </button>
                )}
              </div>
              {k.byHand && (
                <div className="grid grid-cols-3 gap-3">
                  <input className="field" placeholder={t("rma.field.slot")} aria-label={t("rma.field.slot")} value={k.name ?? ""} onChange={(e) => setDisk(i, { name: e.target.value })} />
                  <input className="field" placeholder={t("device.model")} aria-label={t("device.model")} value={k.model ?? ""} onChange={(e) => setDisk(i, { model: e.target.value })} />
                  <input className="field mono" placeholder={t("device.serial")} aria-label={t("device.serial")} value={k.serial ?? ""} onChange={(e) => setDisk(i, { serial: e.target.value })} />
                </div>
              )}
              <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
                {erasure(undefined, k.erased, (erased) => setDisk(i, erased === "none" ? { erased, erased_on: null, erased_by: "", certificate: "" } : { erased, erased_on: k.erased_on ?? today }), t("disposal.disk.erased"))}
                {(k.erased ?? "none") !== "none" && (
                  <>
                    <DateField value={k.erased_on ?? ""} onChange={(v) => setDisk(i, { erased_on: v || null })} disabled={!may} />
                    <input className="field" disabled={!may} placeholder={t("disposal.disk.by")} aria-label={t("disposal.disk.by")} value={k.erased_by ?? ""} onChange={(e) => setDisk(i, { erased_by: e.target.value })} />
                    <input className="field mono" disabled={!may} placeholder={t("disposal.disk.certificate")} aria-label={t("disposal.disk.certificate")} value={k.certificate ?? ""} onChange={(e) => setDisk(i, { certificate: e.target.value })} />
                  </>
                )}
              </div>
            </div>
          ))}
        </div>
        {may && (
          <div className="col-span-2 flex flex-wrap gap-3">
            {missing.length > 0 && (
              <button type="button" className="btn btn-sm" onClick={() => set({ disks: [...disks, ...missing] })}>
                <HardDrive size={14} /> {t("disposal.disk.missing", { n: missing.length })}
              </button>
            )}
            <button type="button" className="btn btn-sm" onClick={() => set({ disks: [...disks, { name: "", model: "", serial: "", erased: "none", erased_on: null, byHand: true }] })}>
              <Plus size={14} /> {t("disposal.disk.add")}
            </button>
          </div>
        )}
      </FormSection>
      {deleting && (
        <Confirm
          title={t("disposal.delete.title", { name: d.name ?? "" })}
          body={t(d.device_id ? "disposal.delete.body" : "disposal.delete.body.gone")}
          action={t("action.delete")}
          onClose={() => setDeleting(false)}
          onConfirm={async () => {
            await call(api.DELETE("/disposals/{id}", { params: { path: { id: d.id } }, headers: ifMatch(d.version) }));
            toast(t("disposal.deleted", { name: d.name ?? "" }));
            for (const k of touched) void qc.invalidateQueries({ queryKey: [k] });
            onClose();
          }}
        />
      )}
    </EditSheet>
  );
}
