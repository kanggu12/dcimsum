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
import { Combo, Field } from "./Fields";
import { Dialog } from "./Layer";

// valuesOf are the values that were given, with none for a field that was picked and left empty.
export const valuesOf = (fields: CustomField[], values: Values): Values => Object.fromEntries(fields.map((f) => [f.key, values[f.key] === "" ? null : (values[f.key] ?? null)]));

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
        const none = v === null || v === undefined || v === "";
        const error = fe(`fields.${f.key}`);
        return (
          <Field key={f.key} label={f.name} hint={none ? t("custom.bulk.empties") : undefined} error={error}>
            {(id) => (
              <div className="flex items-start gap-1.5">
                <div className="min-w-0 flex-1">
                  <CustomControl id={id} f={f} value={v} invalid={!!error || undefined} onChange={(x) => onValues({ ...values, [f.key]: x })} />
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
        <Combo<string>
          label={t(now.length ? "custom.bulk.more" : "custom.bulk.pick")}
          value=""
          placeholder={t(now.length ? "custom.bulk.more" : "custom.bulk.pick")}
          onChange={(k) => k && onPicked([...picked, k])}
          options={rest.map((f) => ({ value: f.key, label: f.name }))}
        />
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
  return (
    <Dialog
      title={t(`custom.bulk.title.${target}`, { n })}
      onClose={onClose}
      hold={() => busy}
      actions={
        <>
          <button className="btn" onClick={onClose} disabled={busy}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" disabled={busy || wrong || !now.length} onClick={go}>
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
    </Dialog>
  );
}
