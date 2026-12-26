// The custom fields of several devices or racks at once: only the fields that are picked change, each to one value or to
// none, and the others stay as they are on each of them.
import { X } from "lucide-react";
import { useState } from "react";
import { useT } from "../i18n";
import { bad, type CustomField, type Target, type Values } from "../lib/custom";
import { ProblemLine } from "./Bits";
import { CustomControl, customWords } from "./Custom";
import { useFieldText } from "./EditSheet";
import { ApiError } from "../api/client";
import { Combo, Field, Toggle } from "./Fields";
import { Dialog } from "./Layer";
import { useUnsaved } from "./Unsaved";

// valuesOf are the values that were given: null for a field whose value is taken away, and nothing for one that was picked
// and left empty, which stays as it is.
export const valuesOf = (fields: CustomField[], values: Values): Values => Object.fromEntries(fields.flatMap((f) => (f.key in values && values[f.key] !== "" ? [[f.key, values[f.key]!]] : [])));

// ManyFields are the fields that were picked, each with its value and a way to leave it as it is, and the list to pick
// another from.
export function ManyFields({ fields, picked, onPicked, values, onValues, fe }: { fields: CustomField[]; picked: string[]; onPicked: (v: string[]) => void; values: Values; onValues: (v: Values) => void; fe: (field: string) => string | undefined }) {
  const { t } = useT();
  const rest = fields.filter((f) => !picked.includes(f.key));
  const now = picked.map((k) => fields.find((f) => f.key === k)).filter((f): f is CustomField => !!f);
  return (
    <div className="flex flex-col gap-4">
      {now.map((f) => {
        const v = values[f.key];
        const error = fe(`fields.${f.key}`);
        return (
          <Field key={f.key} label={f.name} error={error}>
            {(id) => (
              <div className="flex items-start gap-1.5">
                <div className="min-w-0 flex-1">
                  {/* Emptied again it is left as it is; to take the values away is said by its own switch. */}
                  <CustomControl id={id} f={f} value={v} invalid={!!error || undefined} onChange={(x) => onValues({ ...values, [f.key]: x ?? "" })} />
                  <div className="mt-2">
                    <Toggle checked={v === null} onChange={(on) => onValues({ ...values, [f.key]: on ? null : "" })} label={t("custom.bulk.empties")} />
                  </div>
                </div>
                <button type="button" className="btn btn-quiet btn-icon" aria-label={t("custom.bulk.remove", { name: f.name })} title={t("custom.bulk.remove", { name: f.name })} onClick={() => onPicked(picked.filter((k) => k !== f.key))}>
                  <X size={14} />
                </button>
              </div>
            )}
          </Field>
        );
      })}
      {rest.length > 0 && (
        <Field label={t("nav.fields")}>
          {(id) => (
            <Combo<string>
              id={id}
              value=""
              placeholder={t(now.length ? "custom.bulk.more" : "custom.bulk.pick")}
              onChange={(k) => k && onPicked([...picked, k])}
              options={rest.map((f) => ({ value: f.key, label: f.name }))}
            />
          )}
        </Field>
      )}
    </div>
  );
}

export function CustomMany({ target, fields, n, save, onClose }: { target: Target; fields: CustomField[]; n: number; save: (v: Values) => Promise<unknown>; onClose: () => void }) {
  const { t } = useT();
  const [picked, setPicked] = useState<string[]>([]);
  const [values, setValues] = useState<Values>({});
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<ApiError | null>(null);
  const { fe } = useFieldText(err, (field, code) => customWords(t, fields, field, code));
  const now = picked.map((k) => fields.find((f) => f.key === k)).filter((f): f is CustomField => !!f);
  // What is wrong is said once its field was left with it, so not while a day is half typed.
  const wrong = now.some((f) => bad(f, values[f.key]));
  const go = async () => {
    setBusy(true);
    setErr(null);
    try {
      await save(valuesOf(now, values));
      onClose();
    } catch (e) {
      setErr(e instanceof ApiError ? e : null);
      setBusy(false);
    }
  };
  const said = now.some((f) => fe(`fields.${f.key}`));
  const { hold, close, question } = useUnsaved(now.length > 0, busy, onClose);
  return (
    <Dialog
      title={t(`custom.bulk.title.${target}`, { n })}
      onClose={onClose}
      hold={hold}
      actions={
        <>
          <button className="btn" onClick={close} disabled={busy}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" disabled={busy || wrong || !Object.keys(valuesOf(now, values)).length} onClick={go}>
            {busy ? t("action.saving") : t("action.apply")}
          </button>
        </>
      }
    >
      <p className="mb-4 text-ink-2">{t("custom.bulk.hint")}</p>
      <ManyFields fields={fields} picked={picked} onPicked={setPicked} values={values} onValues={setValues} fe={fe} />
      {err && !said && (
        <div className="mt-3">
          <ProblemLine error={err} />
        </div>
      )}
      {question}
    </Dialog>
  );
}
