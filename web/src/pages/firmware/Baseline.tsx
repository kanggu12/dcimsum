// The baseline of a model in a sheet: the version that is wanted, whether a newer one is as good, why, and whether the
// devices with another one have an issue.
import { useQueryClient } from "@tanstack/react-query";
import { Trash2 } from "lucide-react";
import { useState } from "react";
import { api, call, ifMatch, type S } from "../../api/client";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { Field, Segmented, Toggle } from "../../components/Fields";
import { Confirm, useToast } from "../../components/Layer";
import { useT } from "../../i18n";
import { newestOf, type FirmwareRow } from "../../lib/firmware";

type In = S["FirmwareWantInput"];

// shapeOf is a baseline as the form holds it.
const shapeOf = (w: In): In => ({ part: w.part, manufacturer: w.manufacturer ?? "", model: w.model, firmware: w.firmware, rule: w.rule ?? "least", note: w.note ?? "", url: w.url ?? "", tell: w.tell ?? false });

// version is what a new one begins with, where one was pressed; still opens it in the place of the sheet it came from.
export function Baseline({ row, version, still, onClose }: { row: FirmwareRow; version?: string; still?: boolean; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const { want } = row;
  const [start] = useState<In>(() => shapeOf(want ?? { part: row.part, manufacturer: row.manufacturer, model: row.model, firmware: version ?? newestOf(row), rule: "least" }));
  const [f, setF] = useState(start);
  const [forgetting, setForgetting] = useState(false);
  const set = <K extends keyof In>(k: K, v: In[K]) => setF((x) => ({ ...x, [k]: v }));
  const again = () => void qc.invalidateQueries({ queryKey: ["firmware"] });
  const state = useSave({
    version: want?.version,
    form: { start, value: f, set: setF, from: shapeOf as (p: never) => In },
    run: (at, f) => (want ? call(api.PUT("/firmware/wants/{id}", { params: { path: { id: want.id } }, body: f, headers: ifMatch(at) })) : call(api.POST("/firmware/wants", { body: f }))),
    done: () => {
      toast(t("firmware.saved", { model: row.model }));
      again();
      onClose();
    },
    words: (field, code) => {
      if (field === "firmware") return t("firmware.error.version");
      if (field === "url") return t("firmware.error.url");
      if (field === "model" && code === "taken") return t("firmware.error.taken");
      return undefined;
    },
  });
  const fe = state.fe;
  return (
    <EditSheet
      title={t("firmware.col.baseline")}
      subtitle={[row.model, t(`firmware.part.${row.part}`)].join(", ")}
      onClose={onClose}
      still={still}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={f.firmware.trim() !== ""}
      creating={!want}
      saveLabel={t("action.save")}
      footerStart={
        want && (
          <button className="btn btn-quiet btn-danger" onClick={() => setForgetting(true)}>
            <Trash2 size={14} /> {t("firmware.forget")}
          </button>
        )
      }
    >
      <FormSection>
        <Field label={t("firmware.form.version")} error={fe("firmware")} className="col-span-2">
          {(id) => <input id={id} className="field mono" autoFocus={!want} autoComplete="off" spellCheck={false} maxLength={191} value={f.firmware} onChange={(e) => set("firmware", e.target.value)} aria-invalid={!!fe("firmware")} />}
        </Field>
        <Field label={t("firmware.form.rule")} error={fe("rule")} className="col-span-2">
          {() => (
            <Segmented
              label={t("firmware.form.rule")}
              value={f.rule ?? "least"}
              onChange={(v) => set("rule", v)}
              options={[
                { value: "least", label: t("firmware.form.least") },
                { value: "exact", label: t("firmware.form.exact") },
              ]}
            />
          )}
        </Field>
        <Field label={t("firmware.form.note")} optional error={fe("note")} className="col-span-2">
          {(id) => <textarea id={id} className="field" rows={3} maxLength={2000} value={f.note ?? ""} onChange={(e) => set("note", e.target.value)} aria-invalid={!!fe("note")} />}
        </Field>
        <Field label={t("firmware.form.url")} optional hint={t("firmware.form.url.hint")} error={fe("url")} className="col-span-2">
          {(id) => <input id={id} className="field mono" type="url" inputMode="url" autoComplete="off" spellCheck={false} maxLength={2000} value={f.url ?? ""} onChange={(e) => set("url", e.target.value)} aria-invalid={!!fe("url")} />}
        </Field>
        <Field label={t("firmware.form.issues")} error={fe("tell")} className="col-span-2">
          {() => <Toggle checked={!!f.tell} onChange={(v) => set("tell", v)} label={t("firmware.form.tell")} />}
        </Field>
      </FormSection>
      {forgetting && want && (
        <Confirm
          title={t("firmware.forget.title", { model: row.model })}
          body={t("firmware.forget.body", { version: want.firmware })}
          action={t("firmware.forget")}
          onClose={() => setForgetting(false)}
          onConfirm={async () => {
            await call(api.DELETE("/firmware/wants/{id}", { params: { path: { id: want.id } }, headers: ifMatch(want.version) }));
            toast(t("firmware.forgotten", { model: row.model }));
            again();
            onClose();
          }}
        />
      )}
    </EditSheet>
  );
}
