// A cause of a report: what it was in the chain of what happened, what it is of, and why it was so, one answer after the
// other down to something that can be changed.
import { Plus, Trash2, X } from "lucide-react";
import { useEffect, useRef } from "react";
import { EditSheet, FormSection } from "../../components/EditSheet";
import { Combo, Field, Segmented } from "../../components/Fields";
import { useT } from "../../i18n";
import { causeKinds, roles, spotOf, type Cause, type In, type Rca } from "../../lib/rca";
import { useOne, useWrite } from "./bits";
import { Sign } from "../../components/Signs";
import { Write } from "../../components/Write";

// without is a report with one cause less, or null where somebody changed or deleted that one meanwhile.
const without = (x: In, one: Cause, at: number): In | null => {
  const k = spotOf(one, at, x.causes);
  return k < 0 ? null : { ...x, causes: x.causes!.filter((_, i) => i !== k) };
};

// How many answers the server takes.
const MOST = 10;

export function CauseSheet({ rca: r, at, onClose }: { rca: Rca; at?: number; onClose: () => void }) {
  const { t } = useT();
  const { one: c, set, fresh, state, dirty } = useOne<"causes", Cause>(
    r,
    "causes",
    at,
    // The first of a report is the root of it, as that is what is asked for.
    (x) => ({ role: x.causes?.some((y) => y.role === "root") ? "factor" : "root", kind: "unknown", text: "", whys: [] }),
    (x) => ({ ...x, text: x.text.trim(), whys: (x.whys ?? []).map((w) => w.trim()).filter(Boolean) }),
    [],
    onClose,
  );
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
      dirty={dirty}
      state={state}
      canSave={c.text.trim() !== ""}
      creating={at === undefined}
      saveLabel={t("action.save")}
      footerStart={
        at !== undefined && (
          <button type="button" className="btn btn-quiet btn-danger" disabled={drop.isPending} onClick={() => drop.mutate((x) => without(x, fresh, at))}>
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
