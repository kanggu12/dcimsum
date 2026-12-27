// A work order's own fields in a side sheet: what it is, who does it and when, and its ticket.
// When is a time of its own or one of the maintenance windows, typed in the installation's time
// zone as the windows are.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Trash2 } from "lucide-react";
import { useState } from "react";
import { useNavigate } from "react-router";
import { api, call, ifMatch, type S } from "../../api/client";
import { MomentField } from "../../components/Calendar";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { Combo, Field, Segmented } from "../../components/Fields";
import { Confirm, useToast } from "../../components/Layer";
import { useQuiet } from "../../components/Quiet";
import { useT } from "../../i18n";
import { readTime, spanOf, wallOf } from "../../lib/quiet";
import { orderKinds, orderStates, type Order } from "../../lib/work";
import { useTrackers } from "./Order";

type When = "none" | "set" | "window";
type Form = { title: string; kind: string; state: string; assignee: number | null; when: When; start: string; end: string; window: number | null; ticket: string; notes: string };

// formOf is a work order as the form holds it: its times as the installation's clock shows them.
function formOf(w: Order | undefined, zone: string): Form {
  if (!w) return { title: "", kind: "other", state: "planned", assignee: null, when: "none", start: "", end: "", window: null, ticket: "", notes: "" };
  const wall = (iso: string | null | undefined) => (iso ? wallOf(new Date(iso), zone) : "");
  return {
    title: w.title,
    kind: w.kind ?? "other",
    state: w.state ?? "draft",
    assignee: w.assignee_id ?? null,
    when: w.quiet_time_id ? "window" : w.starts_at ? "set" : "none",
    start: wall(w.starts_at),
    end: wall(w.ends_at),
    window: w.quiet_time_id ?? null,
    ticket: w.ticket_url ?? "",
    notes: w.notes ?? "",
  };
}

export function OrderForm({ order, onClose, onDeleted }: { order?: Order; onClose: () => void; onDeleted?: () => void }) {
  const { t, tz } = useT();
  const [dropping, setDropping] = useState(false);
  const qc = useQueryClient();
  const toast = useToast();
  const go = useNavigate();
  const [start] = useState<Form>(() => formOf(order, tz));
  const [f, setF] = useState(start);
  const set = (v: Partial<Form>) => setF((x) => ({ ...x, ...v }));
  const people = useQuery({ queryKey: ["work-orders", "people"], queryFn: () => call(api.GET("/work-orders/people")) });
  const quiet = useQuiet();
  // The Jiras and ServiceNows whose tickets show their state here.
  const trackers = useTrackers(true);
  // Tomorrow at 09:00, as what a time may look like.
  const example = `${wallOf(new Date(Date.now() + 86_400_000), tz).slice(0, 10)} 09:00`;
  // timesOf reads the times typed: the end counts from the start.
  const timesOf = (f: Form) => {
    const from = f.when === "set" ? readTime(f.start, tz, new Date()) : null;
    return { from, till: from && f.end.trim() ? readTime(f.end, tz, from) : null };
  };
  const { from, till } = timesOf(f);
  const order_ = !!from && !!till && till <= from;
  // A time is found wrong once it is left, not while it is typed.
  const [left, setLeft] = useState({ start: false, end: false });
  const wrong = (text: string, at: Date | null, done: boolean) => (done && text.trim() && !at ? t("work.error.time", { example }) : undefined);
  const timeOk = f.when !== "set" || (!!from && (!f.end.trim() || (!!till && !order_)));

  const state = useSave<Order, Form>({
    version: order?.version ?? 0,
    // What someone else changed meanwhile stays, but for what was changed here: sent whole, the form
    // planned again what had been called off, and took its assignee and its time away.
    form: { start, value: f, set: setF, from: (w: Order) => formOf(w, tz), of: [["when", "start", "end", "window"]] },
    run: (version, f) => {
      const { from, till } = timesOf(f);
      const body: S["WorkOrderInput"] = {
        title: f.title.trim(),
        kind: f.kind as S["WorkOrderInput"]["kind"],
        state: f.state as S["WorkOrderInput"]["state"],
        assignee_id: f.assignee,
        quiet_time_id: f.when === "window" ? f.window : null,
        starts_at: f.when === "set" && from ? from.toISOString() : undefined,
        ends_at: f.when === "set" && till ? till.toISOString() : undefined,
        ticket_url: f.ticket.trim(),
        notes: f.notes,
      };
      return order
        ? call(api.PUT("/work-orders/{id}", { params: { path: { id: order.id } }, body, headers: ifMatch(version) }))
        : call(api.POST("/work-orders", { body }));
    },
    done: (w) => {
      toast(t(order ? "work.saved" : "work.created"));
      for (const k of ["work-orders", "work-order", "calendar"]) qc.invalidateQueries({ queryKey: [k] });
      onClose();
      // A new one is opened, where its steps are planned.
      if (!order) void go(`/work/${w.id}`);
    },
    words: (field) => (field === "ticket_url" ? t(trackers.length ? "work.error.ticket.keys" : "work.error.ticket") : field === "ends_at" ? t("work.error.order") : undefined),
  });

  // The windows to come and the one this order is in, even when it is over.
  const windows = (quiet.data?.items ?? []).map((q) => ({ value: q.id as number | null, label: q.reason || q.name || t("quiet.scope.all"), text: `${q.reason} ${q.name}`, hint: `${spanOf(q.starts_at!, q.ends_at, tz).from}` }));
  if (f.window && !windows.some((w) => w.value === f.window)) windows.push({ value: f.window, label: order?.window || `#${f.window}`, text: "", hint: "" });
  const persons = [{ value: null as number | null, label: t("work.nobody") }, ...(people.data?.items ?? []).map((p) => ({ value: p.id as number | null, label: p.name, text: `${p.name} ${p.username}`, hint: p.name !== p.username ? p.username : undefined }))];
  if (f.assignee && !persons.some((p) => p.value === f.assignee)) persons.push({ value: f.assignee, label: order?.assignee || `#${f.assignee}`, text: "", hint: undefined });
  const zone = t("quiet.zone", { zone: tz, example });

  return (
    <EditSheet
      title={order ? order.title : t("work.form.new")}
      onClose={onClose}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      creating={!order}
      canSave={!!f.title.trim() && timeOk && (f.when !== "window" || !!f.window)}
      footerStart={
        order &&
        onDeleted && (
          <button className="btn btn-quiet btn-danger" onClick={() => setDropping(true)}>
            <Trash2 size={14} /> {t("action.delete")}
          </button>
        )
      }
    >
      {dropping && order && (
        <Confirm
          title={t("work.delete.title")}
          body={t("work.delete.body", { name: order.title })}
          action={t("action.delete")}
          onClose={() => setDropping(false)}
          onConfirm={async () => {
            await call(api.DELETE("/work-orders/{id}", { params: { path: { id: order.id } }, headers: ifMatch(order.version) }));
            toast(t("work.deleted"));
            for (const k of ["work-orders", "calendar"]) qc.invalidateQueries({ queryKey: [k] });
            state.ended.current = true;
            onDeleted?.();
          }}
        />
      )}
      <FormSection>
        <Field label={t("work.field.title")} className="col-span-2" error={state.fe("title")}>
          {(id) => <input id={id} className="field" autoFocus={!order} maxLength={200} value={f.title} onChange={(e) => set({ title: e.target.value })} aria-invalid={!!state.fe("title")} />}
        </Field>
        <Field label={t("work.field.kind")}>
          {(id) => <Combo id={id} value={f.kind} onChange={(v) => set({ kind: v })} options={orderKinds.map((k) => ({ value: k as string, label: t(`work.kind.${k}`) }))} />}
        </Field>
        {/* Called off is the page's own action, which asks first; here only when it is the state
            already, to be put back. */}
        <Field label={t("work.field.state")}>
          {(id) => <Combo id={id} value={f.state} onChange={(v) => set({ state: v })} options={orderStates.filter((s) => s !== "called_off" || start.state === "called_off").map((s) => ({ value: s as string, label: t(`work.state.${s}`) }))} />}
        </Field>
        <Field label={t("work.field.assignee")} optional className="col-span-2" error={state.fe("assignee_id")}>
          {(id) => <Combo id={id} value={f.assignee} onChange={(v) => set({ assignee: v })} options={persons} />}
        </Field>
      </FormSection>
      <FormSection title={t("work.field.when")}>
        <div className="col-span-2">
          <Segmented<When> label={t("work.field.when")} value={f.when} onChange={(v) => set({ when: v })} options={(["none", "set", "window"] as const).map((v) => ({ value: v, label: t(`work.when.${v}`) }))} />
        </div>
        {f.when === "set" && (
          <>
            {/* One over the other on a phone: beside each other the last figures of a time were cut. */}
            <Field label={t("work.field.start")} className="max-sm:col-span-2" hint={zone} error={wrong(f.start, from, left.start) ?? state.fe("starts_at")}>
              {(id) => <MomentField id={id} placeholder={example} value={f.start} invalid={!!(wrong(f.start, from, left.start) ?? state.fe("starts_at"))} onChange={(v) => set({ start: v })} onLeave={() => setLeft((x) => ({ ...x, start: true }))} />}
            </Field>
            <Field label={t("work.field.end")} optional className="max-sm:col-span-2" error={wrong(f.end, till, left.end) ?? (order_ && left.end ? t("work.error.order") : undefined) ?? state.fe("ends_at")}>
              {(id) => <MomentField id={id} placeholder="" after={f.start} value={f.end} invalid={!!(wrong(f.end, till, left.end) ?? state.fe("ends_at")) || (order_ && left.end)} onChange={(v) => set({ end: v })} onLeave={() => setLeft((x) => ({ ...x, end: true }))} />}
            </Field>
          </>
        )}
        {f.when === "window" && (
          <Field label={t("work.field.window")} className="col-span-2" hint={!quiet.isPending && windows.length === 0 ? t("work.no_windows") : undefined} error={state.fe("quiet_time_id")}>
            {(id) => <Combo id={id} value={f.window} onChange={(v) => set({ window: v })} placeholder={t("work.pick.window")} options={windows} />}
          </Field>
        )}
      </FormSection>
      <FormSection>
        <Field label={t("work.field.ticket")} optional className="col-span-2" hint={trackers.length ? t("work.ticket_hint.keys", { names: trackers.map((c) => c.name).join(", ") }) : t("work.ticket_hint")} error={state.fe("ticket_url")}>
          {(id) => <input id={id} className="field mono" autoComplete="off" spellCheck={false} maxLength={2000} placeholder={trackers.length ? undefined : "https://"} value={f.ticket} onChange={(e) => set({ ticket: e.target.value })} aria-invalid={!!state.fe("ticket_url")} />}
        </Field>
        <Field label={t("work.field.notes")} optional className="col-span-2">
          {(id) => <textarea id={id} className="field" rows={4} maxLength={10000} value={f.notes} onChange={(e) => set({ notes: e.target.value })} />}
        </Field>
      </FormSection>
    </EditSheet>
  );
}
