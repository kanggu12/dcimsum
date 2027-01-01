// One action of a report: what is done, for what, by whom and by when, and the work order or the return it goes on in.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { ask } from "../../api/ask";
import { api, call, ifMatch } from "../../api/client";
import { DateField } from "../../components/Calendar";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { Combo, Field, Segmented, withGone } from "../../components/Fields";
import { Typed } from "../../components/ModelField";
import { useT } from "../../i18n";
import { inputOf, remedies, type In, type Rca, type Remedy } from "../../lib/rca";
import { touched } from "./bits";

export function ActionSheet({ rca: r, at, onClose }: { rca: Rca; at?: number; onClose: () => void }) {
  const { t } = useT();
  const qc = useQueryClient();
  const [base] = useState<In>(() => inputOf(r));
  const [fresh] = useState<Remedy>(() => base.actions?.[at ?? -1] ?? { kind: base.actions?.some((a) => a.kind === "fix") || !r.ended_at ? "prevent" : "fix", text: "", owner: "", due_on: null, done_on: null, work_order_id: null, rma_id: null });
  const [a, setA] = useState<Remedy>(fresh);
  const set = (change: Partial<Remedy>) => setA((x) => ({ ...x, ...change }));
  const put = (x: In, one: Remedy): In => ({ ...x, actions: at === undefined ? [...(x.actions ?? []), one] : (x.actions ?? []).map((y, i) => (i === at ? one : y)) });
  const clean: Remedy = { ...a, text: a.text.trim(), owner: (a.owner ?? "").trim(), due_on: a.due_on || null, done_on: a.done_on || null };
  const state = useSave<Rca, In>({
    version: r.version,
    form: { start: base, value: put(base, clean), set: (v) => setA((at === undefined ? v.actions?.at(-1) : v.actions?.[at]) ?? a), from: inputOf as (r: never) => In },
    run: (version, v) => call(api.PUT("/rcas/{id}", { params: { path: { id: r.id } }, body: v, headers: ifMatch(version) })),
    done: (now) => {
      qc.setQueryData(["rca", r.id], now);
      for (const k of [...touched, "work-orders"]) void qc.invalidateQueries({ queryKey: [k] });
      onClose();
    },
  });
  // Whoever can be given work, and whoever has an action of a report already.
  const people = useQuery({ queryKey: ["work-orders", "people"], queryFn: () => call(api.GET("/work-orders/people")) }).data?.items ?? [];
  const named = [...new Set([...(r.actions ?? []).map((x) => x.owner ?? ""), ...people.map((p) => p.name)])].filter((n) => n && n !== a.owner && n.toLowerCase().includes((a.owner ?? "").trim().toLowerCase())).slice(0, 8);
  const orders = useQuery(ask.work({ open: true, limit: 50, offset: 0 })).data?.items ?? [];
  const ids = new Set((r.things ?? []).map((x) => x.device_id));
  const returns = (useQuery(ask.rmas({})).data?.items ?? []).filter((x) => x.items.some((i) => i.device_id && ids.has(i.device_id)));
  const was = base.actions?.[at ?? -1];
  const link = r.actions?.[at ?? -1];
  return (
    <EditSheet
      title={t(at === undefined ? "rca.action.add" : "rca.action.edit")}
      subtitle={r.title}
      onClose={onClose}
      width={560}
      dirty={JSON.stringify(a) !== JSON.stringify(fresh)}
      state={state}
      canSave={clean.text !== ""}
      creating={at === undefined}
      saveLabel={t("action.save")}
    >
      <FormSection>
        <Field label={t("rca.kind")} hint={t(`rca.remedy.${a.kind}.hint`)} className="col-span-2">
          {() => <Segmented<Remedy["kind"]> label={t("rca.kind")} value={a.kind} onChange={(kind) => set({ kind })} options={remedies.map((v) => ({ value: v, label: t(`rca.remedy.${v}`) }))} />}
        </Field>
        <Field label={t("rca.action.text")} className="col-span-2">
          {(id) => <textarea id={id} className="field" rows={3} maxLength={2000} autoFocus value={a.text} onChange={(e) => set({ text: e.target.value })} />}
        </Field>
        <Field label={t("rca.action.owner")} optional className="col-span-2">
          {(id) => <Typed id={id} value={a.owner ?? ""} onChange={(owner) => set({ owner })} offers={named.map((n) => ({ key: n, label: n, take: () => set({ owner: n }) }))} />}
        </Field>
        <Field label={t("rca.action.due")} optional error={state.fe("due_on")} className="max-sm:col-span-2">
          {(id) => <DateField id={id} value={a.due_on ?? ""} onChange={(v) => set({ due_on: v || null })} invalid={!!state.fe("due_on")} />}
        </Field>
        <Field label={t("rca.action.done_on")} optional error={state.fe("done_on")} className="max-sm:col-span-2">
          {(id) => <DateField id={id} value={a.done_on ?? ""} onChange={(v) => set({ done_on: v || null })} invalid={!!state.fe("done_on")} />}
        </Field>
        <Field label={t("rca.action.work")} optional className="max-sm:col-span-2">
          {(id) => (
            <Combo<number>
              id={id}
              value={a.work_order_id ?? 0}
              onChange={(v) => set({ work_order_id: v || null })}
              options={withGone<number>([{ value: 0, label: t("rca.action.none"), text: "" }, ...orders.map((w) => ({ value: w.id, label: w.title, text: w.title }))], a.work_order_id ?? 0, true, (a.work_order_id === was?.work_order_id && link?.work?.name) || `#${a.work_order_id}`)}
            />
          )}
        </Field>
        <Field label={t("rca.action.rma")} optional className="max-sm:col-span-2">
          {(id) => (
            <Combo<number>
              id={id}
              value={a.rma_id ?? 0}
              onChange={(v) => set({ rma_id: v || null })}
              options={withGone<number>([{ value: 0, label: t("rca.action.none"), text: "" }, ...returns.map((x) => ({ value: x.id, label: x.name, text: x.name }))], a.rma_id ?? 0, true, (a.rma_id === was?.rma_id && link?.rma?.name) || `#${a.rma_id}`)}
            />
          )}
        </Field>
      </FormSection>
    </EditSheet>
  );
}
