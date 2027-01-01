// A label printer on the network, in a sheet: where it is and how fine it prints.
import { useQueryClient } from "@tanstack/react-query";
import { Trash2 } from "lucide-react";
import { useState } from "react";
import { api, call, ifMatch, type S } from "../../api/client";
import { EditSheet, FormSection, useSave } from "../../components/EditSheet";
import { Field, Segmented } from "../../components/Fields";
import { Confirm, useToast } from "../../components/Layer";
import { useT } from "../../i18n";

type Printer = S["LabelPrinter"];
type Form = { name: string; address: string; dpi: number; font: string };
const shape = (x?: Printer): Form => ({ name: x?.name ?? "", address: x?.address ?? "", dpi: x?.dpi ?? 203, font: x?.font ?? "" });

export function PrinterForm({ of, onClose, onSaved, onDeleted }: { of?: Printer; onClose: () => void; onSaved: (x: Printer) => void; onDeleted: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const [start] = useState(() => shape(of));
  const [f, setF] = useState(start);
  const [deleting, setDeleting] = useState(false);
  const set = (v: Partial<Form>) => setF((x) => ({ ...x, ...v }));
  const again = () => qc.invalidateQueries({ queryKey: ["label-printers"] });
  const state = useSave({
    version: of?.version,
    form: { start, value: f, set: setF, from: (x: Printer) => shape(x) },
    run: (version, f) => {
      const body = { name: f.name.trim(), address: f.address.trim(), dpi: f.dpi as NonNullable<S["LabelPrinterInput"]["dpi"]>, font: f.font.trim().toUpperCase() };
      return of ? call(api.PUT("/label-printers/{id}", { params: { path: { id: of.id } }, body, headers: ifMatch(version) })) : call(api.POST("/label-printers", { body }));
    },
    done: (x) => {
      toast(t(of ? "labels.printer.saved" : "labels.printer.added", { name: x.name }));
      again();
      onClose();
      onSaved(x);
    },
    words: (field, code) => (field === "name" && code === "taken" ? t("labels.printer.taken") : field === "address" ? t(code === "closed_address" ? "error.closed_address" : "labels.printer.error.address") : field === "font" ? t("labels.printer.error.font") : undefined),
  });
  return (
    <EditSheet
      title={of ? of.name : t("labels.printer.add")}
      onClose={onClose}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={f.name.trim() !== "" && f.address.trim() !== ""}
      creating={!of}
      footerStart={
        of && (
          <button className="btn btn-quiet btn-danger" onClick={() => setDeleting(true)}>
            <Trash2 size={14} /> {t("action.delete")}
          </button>
        )
      }
    >
      <FormSection>
        <Field label={t("labels.printer.name")} error={state.fe("name")} className="max-sm:col-span-2">
          {(id) => <input id={id} className="field" autoFocus={!of} autoComplete="off" maxLength={100} value={f.name} onChange={(e) => set({ name: e.target.value })} aria-invalid={!!state.fe("name")} />}
        </Field>
        <Field label={t("labels.printer.address")} error={state.fe("address")} hint={t("labels.printer.address.hint")} className="max-sm:col-span-2">
          {(id) => <input id={id} className="field mono" autoComplete="off" spellCheck={false} maxLength={255} placeholder="10.0.0.40" value={f.address} onChange={(e) => set({ address: e.target.value })} aria-invalid={!!state.fe("address")} />}
        </Field>
        <Field label={t("labels.printer.dpi")} className="col-span-2">
          {() => <Segmented value={String(f.dpi)} onChange={(v) => set({ dpi: Number(v) })} label={t("labels.printer.dpi")} options={["203", "300", "600"].map((v) => ({ value: v, label: `${v} dpi` }))} />}
        </Field>
        <Field label={t("labels.printer.font")} error={state.fe("font")} hint={t("labels.printer.font.hint")} optional className="col-span-2">
          {(id) => <input id={id} className="field mono" autoComplete="off" spellCheck={false} maxLength={40} placeholder="E:ARIALUNI.TTF" value={f.font} onChange={(e) => set({ font: e.target.value })} aria-invalid={!!state.fe("font")} />}
        </Field>
      </FormSection>
      {deleting && of && (
        <Confirm
          title={t("labels.printer.delete", { name: of.name })}
          action={t("action.delete")}
          onConfirm={async () => {
            await call(api.DELETE("/label-printers/{id}", { params: { path: { id: of.id } }, headers: ifMatch(of.version) }));
            toast(t("labels.printer.deleted", { name: of.name }));
            again();
            state.ended.current = true;
            onDeleted();
            onClose();
          }}
          onClose={() => setDeleting(false)}
        />
      )}
    </EditSheet>
  );
}
