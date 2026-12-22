// The days a model is sold and supported until, kept once for all its devices: asked where a model
// is shown, and saved for every device of it at once. A model is its maker and its name as the
// devices are recorded with them, in any case.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api, ApiError, call, ifMatch, type S } from "../api/client";
import { useT } from "../i18n";
import { ErrorNote } from "./Bits";
import { useFieldText } from "./EditSheet";
import { DateField, Field } from "./Fields";
import { Dialog, useToast } from "./Layer";
import { useUnsaved } from "./Unsaved";

// What a page that shows a model's days reads again once they change.
const touched = ["device-models", "devices", "device", "issues", "overview", "warranties"];

// sameModel finds a model of the list by its maker and its name, in any case, as the server does.
export const sameModel = (list: readonly S["DeviceModel"][] | undefined, maker: string, model: string) =>
  list?.find((m) => m.model.toLowerCase() === model.toLowerCase() && (m.manufacturer ?? "").toLowerCase() === maker.toLowerCase());

export function ModelDays({ maker, model, onClose }: { maker: string; model: string; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const models = useQuery({ queryKey: ["device-models"], queryFn: () => call(api.GET("/device-models")) });
  const kept = sameModel(models.data?.items, maker, model);
  const name = [maker, model].filter(Boolean).join(" ");
  // What was typed, over what is kept: until something is typed, the field shows what is kept.
  const [sale, setSale] = useState<string | null>(null);
  const [support, setSupport] = useState<string | null>(null);
  const saleNow = sale ?? kept?.end_of_sale ?? "";
  const supportNow = support ?? kept?.end_of_support ?? "";
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const save = async () => {
    setBusy(true);
    setErr(null);
    const body: S["DeviceModelInput"] = { manufacturer: maker, model, end_of_sale: saleNow || null, end_of_support: supportNow || null };
    try {
      const id = kept?.id ?? 0;
      // Nothing kept yet is made; both days taken away forget the model; else the days change.
      if (!id) await call(api.POST("/device-models", { body }));
      else if (!body.end_of_sale && !body.end_of_support) await call(api.DELETE("/device-models/{id}", { params: { path: { id } }, headers: ifMatch(kept!.version) }));
      else await call(api.PUT("/device-models/{id}", { params: { path: { id } }, body, headers: ifMatch(kept!.version) }));
      toast(t("life.model.saved", { model: name }));
      for (const k of touched) void qc.invalidateQueries({ queryKey: [k] });
      onClose();
    } catch (e) {
      setErr(e);
      setBusy(false);
    }
  };
  // A day that is none is said at its field, in the device form's words.
  const { fe, stray } = useFieldText(err instanceof ApiError ? err : null, () => t("life.error.day"));
  const atFields = err instanceof ApiError && (err.problem.fields?.length ?? 0) > 0 && stray().length === 0;
  const changed = saleNow !== (kept?.end_of_sale ?? "") || supportNow !== (kept?.end_of_support ?? "");
  const { hold, close, question } = useUnsaved(changed, busy, onClose);
  return (
    <Dialog
      title={t("life.model.title", { model: name })}
      onClose={onClose}
      hold={hold}
      actions={
        <>
          <button className="btn" onClick={close} disabled={busy}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" onClick={save} disabled={busy || !models.data || !changed}>
            {t("action.save")}
          </button>
        </>
      }
    >
      {((err != null && !atFields) || (models.error && !models.data)) && (
        <div className="mb-4">
          <ErrorNote error={err ?? models.error} retry={err == null ? () => models.refetch() : undefined} />
        </div>
      )}
      <p className="mb-4">{t("life.model.all", { n: kept?.devices ?? 0 })}</p>
      <div className="grid gap-x-4 gap-y-4 sm:grid-cols-2">
        <Field label={t("life.end_of_sale")} optional error={fe("end_of_sale")}>
          {(id) => <DateField id={id} value={saleNow} onChange={setSale} disabled={!models.data} invalid={!!fe("end_of_sale")} />}
        </Field>
        <Field label={t("life.end_of_support")} optional hint={t("life.end_of_support.hint")} error={fe("end_of_support")}>
          {(id) => <DateField id={id} value={supportNow} onChange={setSupport} disabled={!models.data} invalid={!!fe("end_of_support")} />}
        </Field>
      </div>
      {question}
    </Dialog>
  );
}
