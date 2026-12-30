// Saying that devices have left: the day, who handed them over and who got them, and what of them goes off the record.
import { useQueries, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api, call } from "../../api/client";
import { DateField, useThisDay } from "../../components/Calendar";
import { Field, Toggle } from "../../components/Fields";
import { Dialog, useToast } from "../../components/Layer";
import { ErrorNote } from "../../components/Bits";
import { useT } from "../../i18n";
import type { Disposal } from "./Certificate";
import { touched } from "./Form";

export function Finish({ of, onClose, onDone }: { of: Disposal[]; onClose: () => void; onDone: (done: Disposal[]) => void }) {
  const { t } = useT();
  const today = useThisDay();
  const qc = useQueryClient();
  const toast = useToast();
  // What all of them say already stands in the fields.
  const same = (k: "receiver" | "document" | "done_by") => (of.every((d) => d[k] === of[0]![k]) ? (of[0]![k] ?? "") : "");
  const [f, setF] = useState({ done_on: today, done_by: same("done_by"), receiver: same("receiver"), document: same("document") });
  const [off, setOff] = useState(true);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const here = of.filter((d) => d.device_id);
  const cables = useQueries({
    queries: here.slice(0, 50).map((d) => ({ queryKey: ["cables", { device_id: d.device_id!, limit: 1 }], queryFn: () => call(api.GET("/cables", { params: { query: { device_id: d.device_id!, limit: 1 } } })) })),
    combine: (all) => all.reduce((n, q) => n + (q.data?.total ?? 0), 0),
  });
  const left = of.reduce((n, d) => n + d.unerased, 0);
  const save = async () => {
    setBusy(true);
    setErr(null);
    try {
      const r = await call(api.POST("/disposals/finish", { body: { items: of.map((d) => ({ id: d.id, version: d.version })), ...f, keep_devices: !off, with_cables: off } }));
      toast(t("disposal.finished", { n: r.items.length }));
      for (const k of [...touched, "racks", "rack", "cables", "overview"]) void qc.invalidateQueries({ queryKey: [k] });
      onDone(r.items);
      onClose();
    } catch (e) {
      setErr(e);
      setBusy(false);
    }
  };
  const line = (k: "receiver" | "document" | "done_by", label: string) => (
    <Field label={label} optional className="max-sm:col-span-2">
      {(id) => <input id={id} className="field" value={f[k]} onChange={(e) => setF((x) => ({ ...x, [k]: e.target.value }))} />}
    </Field>
  );
  return (
    <Dialog
      title={of.length === 1 ? t("disposal.finish.title", { name: of[0]!.name ?? "" }) : t("disposal.finish.title.many", { n: of.length })}
      width={520}
      onClose={onClose}
      hold={() => busy}
      actions={
        <>
          <button className="btn" disabled={busy} onClick={onClose}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" disabled={busy || !f.done_on} onClick={() => void save()}>
            {t("disposal.finish")}
          </button>
        </>
      }
    >
      <div className="grid grid-cols-2 gap-x-4 gap-y-4">
        {of.length > 1 && <p className="col-span-2 max-h-[20vh] overflow-y-auto text-ink [overflow-wrap:anywhere]">{of.map((d) => d.name).join(", ")}</p>}
        <Field label={t("disposal.field.done_on")} className="max-sm:col-span-2">
          {(id) => <DateField id={id} value={f.done_on} onChange={(done_on) => setF((x) => ({ ...x, done_on }))} />}
        </Field>
        {line("done_by", t("disposal.field.done_by"))}
        {line("receiver", t("disposal.field.receiver"))}
        {line("document", t("disposal.field.document"))}
        {left > 0 && <p className="col-span-2 text-ink-2">{t("disposal.unerased", { n: left })}</p>}
        {here.length > 0 && (
          <div className="col-span-2">
            <Toggle checked={off} onChange={setOff} label={cables > 0 ? t("disposal.finish.off.cables", { n: here.length, cables }) : t("disposal.finish.off", { n: here.length })} />
          </div>
        )}
        {err != null && (
          <div className="col-span-2">
            <ErrorNote error={err} />
          </div>
        )}
      </div>
    </Dialog>
  );
}
