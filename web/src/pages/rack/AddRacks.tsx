// Adding racks from the list of racks, without drawing them: their room, the first one's name, how
// many and how high. They go to the next free places of the room, beside the last rack there and
// of its size, and are moved on the plan afterwards.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useNavigate } from "react-router";
import { ApiError, api, call, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { Combo, Field } from "../../components/Fields";
import { Dialog, useToast } from "../../components/Layer";
import { useUnsaved } from "../../components/Unsaved";
import { useT } from "../../i18n";
import { namesFrom } from "../../lib/rackfit";
import { inOrder } from "../../lib/text";

// The most the server adds in one go.
const MOST = 50;

export function AddRacks({ racks, rooms, room, onClose }: { racks: S["Rack"][]; rooms: S["Room"][]; room?: number; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  // The note with the way to the plan outlives this dialog.
  const nav = useNavigate();
  const [to, setTo] = useState(room || rooms[0]!.id);
  const [typed, setName] = useState<string | null>(null);
  const [count, setCount] = useState<number | null>(1);
  const [height, setHeight] = useState<number | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<ApiError | null>(null);
  // The name after the room's last one, as a row of racks is most often counted on.
  const there = racks.filter((r) => r.room_id === to).sort((a, b) => inOrder(a.name, b.name));
  const last = there[there.length - 1];
  const names = new Set(there.map((r) => r.name.toLowerCase()));
  const next = last && /\d/.test(last.name) ? (namesFrom(last.name, there.length + 2).find((x) => !names.has(x.toLowerCase())) ?? "") : last ? "" : "A01";
  const name = (typed ?? next).trim();
  const n = Math.min(MOST, Math.max(0, Math.floor(count ?? 0)));
  const list = namesFrom(name, n);
  const { hold, close, question } = useUnsaved(typed !== null || count !== 1 || height !== null, busy, onClose);
  const go = async () => {
    setBusy(true);
    setErr(null);
    try {
      const made = await call(api.POST("/rooms/{id}/racks", { params: { path: { id: to } }, body: { names: list, status: "active", ...(height ? { height_u: height } : {}) } }));
      for (const k of ["racks", "rooms", "overview"]) void qc.invalidateQueries({ queryKey: [k] });
      const first = made.items[0]!;
      toast(made.items.length === 1 ? t("racks.add.done", { name: first.name }) : t("racks.add.done.n", { n: made.items.length }), "ok", {
        action: { label: t("racks.add.plan"), run: () => nav(`/plan/${to}?rack=${first.id}`) },
      });
      onClose();
    } catch (e) {
      setErr(e instanceof ApiError ? e : new ApiError(0, { status: 0, title: "", detail: "", code: "internal" } as S["Problem"]));
      setBusy(false);
    }
  };
  // The names others have, said by name.
  const taken = (err?.problem.fields ?? []).map((f) => (f.code === "taken" ? list[Number(/^names\[(\d+)\]/.exec(f.field)?.[1] ?? -1)] : undefined)).filter(Boolean);
  const manySites = new Set(rooms.map((r) => r.site_id)).size > 1;
  return (
    <Dialog
      title={t("racks.add")}
      onClose={onClose}
      hold={hold}
      actions={
        <>
          <button className="btn" onClick={close} disabled={busy}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" onClick={go} disabled={busy || !name || n < 1}>
            {busy ? t("action.saving") : t("racks.add.go", { n })}
          </button>
        </>
      }
    >
      <form
        className="grid grid-cols-2 gap-4 pt-1"
        onSubmit={(e) => {
          e.preventDefault();
          if (name && n > 0 && !busy) void go();
        }}
      >
        <Field label={t("racks.col.room")} className="col-span-2">
          {(id) => <Combo id={id} value={to} onChange={(v) => (setTo(v), setName(null), setErr(null))} options={rooms.map((r) => ({ value: r.id, label: manySites ? `${r.site_name} / ${r.name}` : r.name }))} />}
        </Field>
        <Field label={t("rack.many.first_rack")} hint={n > 1 && name ? t("rack.many.names", { first: list[0]!, last: list[n - 1]! }) : undefined} error={taken.length ? t("rack.many.taken", { names: taken.join(", ") }) : undefined} className="col-span-2">
          {(id) => <input id={id} className="field mono" autoFocus spellCheck={false} value={typed ?? next} onChange={(e) => setName(e.target.value)} />}
        </Field>
        <Field label={t("racks.add.count")}>
          {(id) => <input id={id} className="field mono" type="number" min={1} max={MOST} value={count ?? ""} onChange={(e) => setCount(e.target.value === "" ? null : Number(e.target.value))} />}
        </Field>
        <Field label={t("device.height")}>
          {(id) => (
            <div className="with-unit">
              <input id={id} className="field mono" type="number" min={1} max={100} placeholder={String(last?.height_u ?? 42)} value={height ?? ""} onChange={(e) => setHeight(e.target.value === "" ? null : Number(e.target.value))} />
              <span className="unit">U</span>
            </div>
          )}
        </Field>
        <p className="col-span-2 text-ink-3">{t("racks.add.note")}</p>
        {err && !taken.length && (
          <div className="col-span-2">
            <ErrorNote error={err} />
          </div>
        )}
        <button type="submit" hidden />
      </form>
      {question}
    </Dialog>
  );
}

// useRooms is every server room, to choose one from.
export const useRooms = (on: boolean) => useQuery({ queryKey: ["rooms"], queryFn: () => call(api.GET("/rooms")), enabled: on }).data?.items;
