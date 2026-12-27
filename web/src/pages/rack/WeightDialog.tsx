// WeightDialog asks what the devices of a rack that have no weight weigh: once for each model, as
// devices of one model weigh the same, and by its name for a device without one. A model whose weight is
// known, from its other devices or from the library, comes with it.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo, useRef, useState } from "react";
import { api, call, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { Dialog, useToast } from "../../components/Layer";
import { useUnsaved } from "../../components/Unsaved";
import { useT } from "../../i18n";
import { inOrder } from "../../lib/text";
import { rackKeys } from "./move";

type Device = S["Device"];
type Group = { key: string; name: string; devices: Device[]; known: number | null };

// groupsOf puts devices without a weight together by their model, those of the most devices first.
export function groupsOf(devices: readonly Device[], models: readonly S["DeviceModel"][]): Group[] {
  const out = new Map<string, Group>();
  for (const d of devices) {
    if (d.weight_kg != null) continue;
    const model = d.recorded_model || d.observed.model || "";
    const maker = d.recorded_model ? d.recorded_manufacturer : d.observed.manufacturer;
    // Two makers may each have a "5000"; a device of no known model is asked for alone.
    const key = model ? `${maker ?? ""}\n${model}`.toLowerCase() : `#${d.id}`;
    const g = out.get(key);
    if (g) g.devices.push(d);
    else {
      const same = models.find((m) => m.model.toLowerCase() === model.toLowerCase() && (!maker || !m.manufacturer || m.manufacturer.toLowerCase() === maker.toLowerCase()));
      out.set(key, { key, name: model ? [maker, model].filter(Boolean).join(" ") : d.name, devices: [d], known: (model && same?.weight_kg) || null });
    }
  }
  return [...out.values()].sort((a, b) => b.devices.length - a.devices.length || inOrder(a.name, b.name));
}

export function WeightDialog({ devices, onClose }: { devices: Device[]; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  // With the models that machines say of themselves: a device may have none on record.
  const models = useQuery({ queryKey: ["device-models", { seen: true }], queryFn: () => call(api.GET("/device-models", { params: { query: { seen: true } } })) });
  // As they were when this was opened: a list that is read again meanwhile does not move a field
  // away from under the one who types in it.
  const [those, setThose] = useState(devices);
  const now = useRef(devices);
  now.current = devices;
  const groups = useMemo(() => groupsOf(those, models.data?.items ?? []), [those, models.data]);
  const [typed, setTyped] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const done = useRef(0);
  const [err, setErr] = useState<unknown>(null);
  const valueOf = (g: Group) => typed[g.key] ?? (g.known != null ? String(g.known) : "");
  const given = groups.flatMap((g) => (Number(valueOf(g)) > 0 ? [{ devices: g.devices, kg: Number(valueOf(g)) }] : []));
  // A weight typed that is none (0, or less) is marked, and why Save waits is said under the list:
  // it was passed over without a word.
  const wrong = (g: Group) => valueOf(g).trim() !== "" && !(Number(valueOf(g)) > 0);
  const anyWrong = groups.some(wrong);
  const save = async () => {
    setBusy(true);
    setErr(null);
    try {
      for (const g of given) {
        // As they are now, for after one was refused because someone else had changed it; what got
        // its weight from them meanwhile keeps that.
        const items = g.devices.flatMap(({ id }) => now.current.filter((d) => d.id === id && d.weight_kg == null)).map((d) => ({ id: d.id, version: d.version }));
        if (items.length) done.current += (await call(api.POST("/devices/bulk", { body: { items, set: { weight_kg: g.kg } } }))).items.length;
        // Saved, it is not asked for again when the next one is refused.
        setThose((all) => all.filter((d) => !g.devices.some((x) => x.id === d.id)));
      }
      toast(t("rack.weigh.done", { n: done.current }));
      onClose();
    } catch (e) {
      setErr(e);
      setBusy(false);
    } finally {
      // Also after one of several was refused: those before it are saved.
      for (const k of [...rackKeys, "device-models"]) void qc.invalidateQueries({ queryKey: [k] });
    }
  };
  // One that came with its model is no change of the person's.
  const dirty = groups.some((g) => typed[g.key] !== undefined && typed[g.key] !== (g.known != null ? String(g.known) : ""));
  const { hold, close, question } = useUnsaved(dirty, busy, onClose);
  return (
    <Dialog
      title={t("rack.weigh.title")}
      onClose={onClose}
      hold={hold}
      actions={
        <>
          <button className="btn" onClick={close} disabled={busy}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" onClick={save} disabled={busy || !given.length || anyWrong}>
            {t("action.save")}
          </button>
        </>
      }
    >
      {err != null && (
        <div className="mb-4">
          <ErrorNote error={err} />
        </div>
      )}
      <ul className="-mx-1 max-h-[420px] overflow-y-auto px-1">
        {groups.map((g, i) => (
          <li key={g.key} className="flex min-h-12 items-center gap-3 border-b border-line-soft py-1.5 pointer-coarse:py-2.5">
            <label htmlFor={`weigh-${i}`} className="min-w-0 flex-1 break-words">
              {/* Word by word, so that a model's name breaks between its words, not at its hyphen. */}
              {g.name.split(" ").map((w, j) => (
                <span key={j}>
                  {j > 0 && " "}
                  <span className="whitespace-nowrap">{w}</span>
                </span>
              ))}
              <span className="ml-2 text-ink-3">{t("rack.weigh.count", { n: g.devices.length })}</span>
            </label>
            <div className="with-unit w-[120px] flex-none">
              <input id={`weigh-${i}`} className="field mono" type="number" min={0} max={10_000} step="any" autoFocus={i === 0} value={valueOf(g)} aria-invalid={wrong(g)} onChange={(e) => setTyped((x) => ({ ...x, [g.key]: e.target.value }))} />
              <span className="unit">kg</span>
            </div>
          </li>
        ))}
      </ul>
      {anyWrong && <p className="error-text mt-2">{t("rack.weigh.more_than_none")}</p>}
      {question}
    </Dialog>
  );
}
