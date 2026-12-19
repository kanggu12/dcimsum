// Copying a rack: the new one's name, and whether its devices come along, named after it. It goes
// to the nearest free place in the same room.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo, useState } from "react";
import { useNavigate } from "react-router";
import { ApiError, api, call, type S } from "../../api/client";
import { ProblemLine } from "../../components/Bits";
import { Field, Toggle } from "../../components/Fields";
import { Dialog, useToast } from "../../components/Layer";
import { useT } from "../../i18n";
import { namesFrom } from "../../lib/rackfit";
import { copyName } from "../../lib/rackview";
import { rackKeys } from "./move";

export function CopyRack({ rack, devices, onClose }: { rack: S["Rack"]; devices: S["Device"][]; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  // The note with the way to the copy outlives this dialog.
  const nav = useNavigate();
  // A02 after A01, or the first after it that the room does not have: most often the one wanted.
  const racks = useQuery({ queryKey: ["racks"], queryFn: () => call(api.GET("/racks")) });
  const [typed, setName] = useState<string | null>(null);
  const next = useMemo(() => {
    if (!racks.data || !/\d/.test(rack.name)) return "";
    const there = new Set(racks.data.items.filter((r) => r.room_id === rack.room_id).map((r) => r.name.toLowerCase()));
    return namesFrom(rack.name, there.size + 2).find((n) => !there.has(n.toLowerCase())) ?? "";
  }, [racks.data, rack]);
  const name = typed ?? next;
  const [along, setAlong] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<ApiError | null>(null);
  const to = name.trim();
  const copies = devices.map((d) => ({ id: d.id, name: copyName(d.name, rack.name, to) }));
  const go = async () => {
    setBusy(true);
    setErr(null);
    try {
      const made = await call(api.POST("/racks/{id}/copy", { params: { path: { id: rack.id } }, body: { name: to, ...(along ? { devices: copies } : {}) } }));
      for (const k of [...rackKeys, "rooms"]) void qc.invalidateQueries({ queryKey: [k] });
      toast(t("rack.copy.done", { name: made.rack.name }), "ok", { action: { label: t("rack.copy.open"), run: () => nav(`/racks/${made.rack.id}`) } });
      onClose();
    } catch (e) {
      setErr(e instanceof ApiError ? e : null);
      setBusy(false);
    }
  };
  // The copies whose names others have, said by name.
  const taken = (err?.problem.fields ?? [])
    .map((f) => (f.code === "taken" ? copies[Number(/^devices\[(\d+)\]/.exec(f.field)?.[1] ?? -1)]?.name : undefined))
    .filter(Boolean);
  const own = err?.field("name");
  return (
    <Dialog
      title={t("rack.copy.title", { name: rack.name })}
      onClose={onClose}
      hold={() => busy}
      actions={
        <>
          <button className="btn" onClick={onClose} disabled={busy}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" onClick={go} disabled={busy || !to}>
            {t("rack.copy.go")}
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-4 pt-1">
        <Field label={t("rack.copy.name")} error={own ? t(`error.${own.code}`) : undefined}>
          {(id) => <input id={id} className="field mono" autoFocus value={name} onChange={(e) => setName(e.target.value)} onKeyDown={(e) => e.key === "Enter" && to && !busy && go()} />}
        </Field>
        {devices.length > 0 && (
          <div>
            <Toggle checked={along} onChange={setAlong} label={t("rack.copy.devices", { n: devices.length })} />
            {along && (
              <p className="mt-2 text-ink-3">
                {t("rack.copy.note")} {to && <span className="mono">{t("rack.copy.names", { first: copies[0]!.name })}</span>}
              </p>
            )}
          </div>
        )}
        {taken.length > 0 ? <p className="text-bad [overflow-wrap:anywhere]">{t("rack.many.taken", { names: taken.join(", ") })}</p> : err && !own && <ProblemLine error={err} />}
      </div>
    </Dialog>
  );
}
