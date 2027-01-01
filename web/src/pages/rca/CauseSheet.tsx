// A cause of a report: what it was in the chain of what happened, what it is of, and why it was so, one answer after the
// other down to something that can be changed.
import { useQueryClient } from "@tanstack/react-query";
import { Plus, Trash2, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { api, call, ifMatch } from "../../api/client";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { Combo, Field, Segmented } from "../../components/Fields";
import { useT } from "../../i18n";
import { causeKinds, inputOf, roles, type Cause, type In, type Rca } from "../../lib/rca";
import { touched, useWrite } from "./bits";
import { Sign } from "../../components/Signs";
import { Write } from "../../components/Write";

// How many answers the server takes.
const MOST = 10;

export function CauseSheet({ rca: r, at, onClose }: { rca: Rca; at?: number; onClose: () => void }) {
  const { t } = useT();
  const qc = useQueryClient();
  const [base] = useState<In>(() => inputOf(r));
  // The first of a report is the root of it, as that is what is asked for.
  const [fresh] = useState<Cause>(() => base.causes?.[at ?? -1] ?? { role: base.causes?.some((c) => c.role === "root") ? "factor" : "root", kind: "unknown", text: "", whys: [] });
  const [c, setC] = useState<Cause>(fresh);
  const set = (change: Partial<Cause>) => setC((x) => ({ ...x, ...change }));
  const put = (x: In, one: Cause): In => ({ ...x, causes: at === undefined ? [...(x.causes ?? []), one] : (x.causes ?? []).map((y, i) => (i === at ? one : y)) });
  const clean: Cause = { ...c, text: c.text.trim(), whys: (c.whys ?? []).map((w) => w.trim()).filter(Boolean) };
  const state = useSave<Rca, In>({
    version: r.version,
    form: { start: base, value: put(base, clean), set: (v) => setC((at === undefined ? v.causes?.at(-1) : v.causes?.[at]) ?? c), from: inputOf as (r: never) => In },
    run: (version, v) => call(api.PUT("/rcas/{id}", { params: { path: { id: r.id } }, body: v, headers: ifMatch(version) })),
    done: (now) => {
      qc.setQueryData(["rca", r.id], now);
      for (const k of touched) void qc.invalidateQueries({ queryKey: [k] });
      onClose();
    },
  });
  const drop = useWrite(r, onClose);
  const whys = c.whys ?? [];
  // The field of an answer that was just asked for has the keyboard.
  const list = useRef<HTMLDivElement>(null);
  const had = useRef(whys.length);
  useEffect(() => {
    if (whys.length > had.current) list.current?.querySelectorAll("textarea")[whys.length - 1]?.focus();
    had.current = whys.length;
  }, [whys.length]);
  return (
    <EditSheet
      title={t(at === undefined ? "rca.cause.add" : "rca.cause.edit")}
      subtitle={r.title}
      onClose={onClose}
      width={560}
      dirty={JSON.stringify(c) !== JSON.stringify(fresh)}
      state={state}
      canSave={clean.text !== ""}
      creating={at === undefined}
      saveLabel={t("action.save")}
      footerStart={
        at !== undefined && (
          <button type="button" className="btn btn-quiet btn-danger" disabled={drop.isPending} onClick={() => drop.mutate((x) => ({ ...x, causes: (x.causes ?? []).filter((_, i) => i !== at) }))}>
            <Trash2 size={14} /> {t("action.delete")}
          </button>
        )
      }
    >
      <FormSection>
        <Field label={t("rca.role")} hint={t(`rca.role.${c.role}.hint`)} className="col-span-2">
          {() => <Segmented<Cause["role"]> label={t("rca.role")} value={c.role} onChange={(role) => set({ role })} options={roles.map((v) => ({ value: v, label: t(`rca.role.${v}`) }))} />}
        </Field>
        <Field label={t("rca.kind")} className="col-span-2">
          {(id) => <Combo<Cause["kind"]> id={id} value={c.kind} onChange={(kind) => set({ kind })} options={causeKinds.map((v) => ({ value: v, label: t(`rca.kind.${v}`), text: t(`rca.kind.${v}`), icon: <Sign of="cause" kind={v} /> }))} />}
        </Field>
        <Field label={t("rca.cause.text")} className="col-span-2">
          {(id) => <Write id={id} autoFocus value={c.text} onChange={(v) => set({ text: v })} />}
        </Field>
      </FormSection>
      <FormSection title={t("rca.cause.whys")}>
        <div ref={list} className="col-span-2 flex flex-col gap-2.5">
          <p className="-mt-1.5 text-ink-3">{t("rca.cause.whys.hint")}</p>
          {whys.map((w, i) => (
            <div key={i} className="flex items-start gap-2.5" style={{ paddingLeft: Math.min(i, 5) * 16 }}>
              <span className="step-stop mt-1.5 flex-none">{i + 1}</span>
              <textarea className="field min-w-0 flex-1" rows={1} maxLength={2000} aria-label={t("rca.cause.why", { n: i + 1 })} value={w} onChange={(e) => set({ whys: whys.map((x, n) => (n === i ? e.target.value : x)) })} />
              {/* On the first line of what is beside it, whatever a button measures on this screen. */}
              <span className="flex h-[34px] flex-none items-center">
                <button type="button" className="btn btn-quiet btn-sm btn-icon" aria-label={t("rca.cause.why.remove", { n: i + 1 })} onClick={() => set({ whys: whys.filter((_, n) => n !== i) })}>
                  <X size={14} />
                </button>
              </span>
            </div>
          ))}
          {whys.length < MOST && (
            <div>
              <button type="button" className="btn btn-sm" onClick={() => set({ whys: [...whys, ""] })}>
                <Plus size={14} /> {t("rca.cause.why.add")}
              </button>
            </div>
          )}
        </div>
      </FormSection>
    </EditSheet>
  );
}
