// The forms of the places: site, room, rack and floor object, each in a sheet at the right edge.
// They share one way of saving: a change names the version it was made from, a conflict asks
// whether to keep one's own values or take the newer ones, and a field the server refused shows
// its message under the field.
import { useQueryClient } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import { ApiError, api, call, ifMatch, type S } from "../../api/client";
import { ErrorNote, Status } from "../../components/Bits";
import { FieldsNote, useFieldText } from "../../components/EditSheet";
import { Combo, Field, TagInput, type Option } from "../../components/Fields";
import { can } from "../../components/Header";
import { Confirm, Dialog, Sheet, useToast } from "../../components/Layer";
import { useLeaveGuard } from "../../components/Leave";
import { useT } from "../../i18n";
import { mergeMine } from "../../lib/merge";

export const statuses = ["active", "planned", "staged", "offline", "decommissioning", "failed"] as const;
export const objectKinds = ["cooling", "ups", "door", "column", "wall", "zone", "label", "other"] as const;
export type ObjectKind = (typeof objectKinds)[number];

// The size a new floor object starts with, in millimetres: a cooling unit and a UPS cabinet of a
// common size, a door leaf, a building column, a stretch of wall, an aisle, a label.
export const objectSizes: Record<ObjectKind, { w: number; d: number }> = {
  cooling: { w: 1800, d: 900 },
  ups: { w: 1200, d: 800 },
  door: { w: 900, d: 900 },
  column: { w: 600, d: 600 },
  wall: { w: 3000, d: 200 },
  zone: { w: 4800, d: 1200 },
  label: { w: 1800, d: 600 },
  other: { w: 600, d: 600 },
};

// useSave runs a save and keeps what went wrong for the form: the error, and whether it was a
// version conflict, for the dialog that asks what to keep.
function useSave() {
  const [err, setErr] = useState<ApiError | null>(null);
  const [busy, setBusy] = useState(false);
  const [conflict, setConflict] = useState(false);
  const run = async (fn: () => Promise<void>) => {
    setBusy(true);
    setErr(null);
    try {
      await fn();
    } catch (e) {
      const a = e instanceof ApiError ? e : new ApiError(0, { status: 0, title: "", detail: "", code: "internal" } as S["Problem"]);
      if (a.code === "version_conflict") setConflict(true);
      setErr(a);
    } finally {
      setBusy(false);
    }
  };
  return { err, busy, conflict, setConflict, run };
}

// useKeepMine holds what a form's changes are counted from (its start, and after "keep my
// changes" the version they were put on) and gives the values to save over a newer version:
// the newer ones, with only the fields changed here put on top (lib/merge.ts). Sending the
// whole form wrote back the old value of a field someone else had changed.
function useKeepMine<F extends object>(start: F) {
  const [origin, setOrigin] = useState(start);
  return (mine: F, theirs: F): F => {
    const merged = mergeMine(origin, mine, theirs);
    setOrigin(theirs);
    return merged;
  };
}

// useFieldError gives the words for a field the server refused, in the page's language: for a
// value that is not right ("invalid"), the field's rules as the API states them; for another
// code its common words. The server's own detail is English only, and was shown as it came.
function useFieldError(err: ApiError | null, form: "site" | "room" | "rack" | "object") {
  const { t } = useT();
  return useFieldText(err, (field, code) => {
    if (code !== "invalid") return undefined;
    switch (field) {
      case "name":
        return t("field.name", { n: 100 });
      case "label":
        return t("field.chars", { n: 100 });
      case "row_label":
        return t("field.chars", { n: 50 });
      case "description":
        return t("field.chars", { n: 2000 });
      case "tags":
        return t("field.tags", { n: 50 });
      case "width_mm":
      case "depth_mm":
        // A room is typed in metres, a rack in millimetres.
        return form === "room" ? t("plan.error.room_size") : t("field.range", { min: 100, max: 3000 });
      case "tile_mm":
        return t("field.range", { min: 100, max: 5000 });
      case "height_u":
        return t("field.range", { min: 1, max: 100 });
      case "power_budget_w":
      case "w_mm":
      case "d_mm":
        return t("field.min", { min: 1 });
    }
    return undefined;
  });
}

// FormSheet is the frame every place form shares: the sheet, its buttons, the error that
// belongs to no field, the question before closing with changes, and the conflict dialog.
function FormSheet({
  title,
  subtitle,
  creating,
  dirty,
  busy,
  canSave,
  err,
  stray,
  conflict,
  onSave,
  onKeepMine,
  onTakeTheirs,
  onDropConflict,
  onClose,
  onDelete,
  children,
}: {
  title: ReactNode;
  subtitle?: ReactNode;
  creating: boolean;
  dirty: boolean;
  busy: boolean;
  canSave: boolean;
  err: ApiError | null;
  // stray is the problems of fields the form does not show (useFieldText).
  stray: () => { field: string; text: string }[];
  conflict: boolean;
  onSave: () => void;
  onKeepMine: () => void;
  onTakeTheirs: () => void;
  // onDropConflict closes the question and leaves the form as it is, as Escape does.
  onDropConflict: () => void;
  onClose: () => void;
  onDelete?: () => void;
  children: ReactNode;
}) {
  const { t } = useT();
  // The question before leaving with changes; go and stay are set when a link or the back
  // button asked it (components/Leave.tsx). While the save is on its way nothing asks.
  const [leaving, setLeaving] = useState<{ go?: () => void; stay?: () => void } | null>(null);
  useLeaveGuard(
    () => dirty && !busy,
    (go, stay) => setLeaving({ go, stay }),
  );
  // hold keeps the form open while its save is on its way, and asks first when it has changes.
  const hold = () => {
    if (busy) return true;
    if (dirty) setLeaving({});
    return dirty;
  };
  const close = () => {
    if (!hold()) onClose();
  };
  // A problem of no field is said at the top; so are the fields the form has no place for.
  const general = err && !err.problem.fields?.length && err.code !== "version_conflict" ? err : null;
  const others = err && err.problem.fields?.length ? stray() : [];
  return (
    <Sheet
      title={title}
      subtitle={subtitle}
      onClose={onClose}
      hold={hold}
      problem={err}
      width={480}
      footer={
        <>
          {onDelete && (
            <button className="btn btn-danger" onClick={onDelete}>
              {t("action.delete")}
            </button>
          )}
          <span className="flex-1" />
          <button className="btn" onClick={close} disabled={busy}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" disabled={busy || !canSave} onClick={onSave}>
            {busy ? t("action.saving") : creating ? t("action.create") : t("action.save")}
          </button>
        </>
      }
    >
      {general && (
        <div className="mb-4">
          <ErrorNote error={general} />
        </div>
      )}
      {err && others.length > 0 && <FieldsNote error={err} stray={others} />}
      <form
        className="grid grid-cols-2 gap-x-4 gap-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          if (canSave && !busy) onSave();
        }}
      >
        {children}
        {/* Enter in a field saves, as in any form. */}
        <button type="submit" hidden />
      </form>
      {leaving && (
        <Dialog
          title={t("unsaved.title")}
          onClose={() => (leaving.stay?.(), setLeaving(null))}
          actions={
            <>
              <button className="btn" onClick={() => (leaving.stay?.(), setLeaving(null))} autoFocus>
                {t("unsaved.stay")}
              </button>
              <button className="btn btn-primary btn-danger" onClick={() => (setLeaving(null), leaving.go?.(), onClose())}>
                {t("unsaved.leave")}
              </button>
            </>
          }
        >
          {t("unsaved.body")}
        </Dialog>
      )}
      {conflict && (
        <Dialog
          title={t("conflict.title")}
          // Escape or a click beside it only closes the question: taking the newer version threw
          // away what was typed, on a key that means "not now".
          onClose={onDropConflict}
          actions={
            <>
              <button className="btn" onClick={onTakeTheirs}>
                {t("action.take_theirs")}
              </button>
              <button className="btn btn-primary" onClick={onKeepMine}>
                {t("action.keep_mine")}
              </button>
            </>
          }
        >
          {t("conflict.body")}
        </Dialog>
      )}
    </Sheet>
  );
}

// NumberIn is a number field with its unit written inside it, at the right.
function NumberIn({
  id,
  value,
  onChange,
  unit,
  min,
  max,
  step,
  invalid,
  placeholder,
}: {
  id: string;
  value: number | null;
  onChange: (v: number | null) => void;
  unit: string;
  min?: number;
  max?: number;
  step?: number;
  invalid?: boolean;
  placeholder?: string;
}) {
  return (
    <div className="with-unit">
      <input
        id={id}
        className="field mono"
        type="number"
        inputMode="decimal"
        min={min}
        max={max}
        step={step}
        placeholder={placeholder}
        value={value ?? ""}
        aria-invalid={invalid || undefined}
        onChange={(e) => onChange(e.target.value === "" ? null : Number(e.target.value))}
      />
      <span className="unit">{unit}</span>
    </div>
  );
}

// metres shows millimetres as metres with at most two decimals, for the room's size fields.
export const metres = (mm: number) => Math.round(mm / 10) / 100;

// Sites

// siteShape is what the site form holds of a site, or of a new one.
const siteShape = (site?: S["Site"]): S["SiteInput"] => ({ name: site?.name ?? "", description: site?.description ?? "" });

export function SiteForm({ me, site, onClose, onSaved }: { me: S["Me"]; site?: S["Site"]; onClose: () => void; onSaved?: (s: S["Site"]) => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const start = siteShape(site);
  const [f, setF] = useState(start);
  const [base, setBase] = useState(site?.version ?? 0);
  const [deleting, setDeleting] = useState(false);
  const s = useSave();
  const keep = useKeepMine(start);
  const { fe, stray } = useFieldError(s.err, "site");
  const save = (from = base, v = f) =>
    s.run(async () => {
      const body = { ...v, name: v.name.trim() };
      const out = site
        ? await call(api.PUT("/sites/{id}", { params: { path: { id: site.id } }, body, headers: ifMatch(from) }))
        : await call(api.POST("/sites", { body }));
      qc.invalidateQueries({ queryKey: ["sites"] });
      qc.invalidateQueries({ queryKey: ["rooms"] });
      toast(site ? t("toast.saved") : t("plan.site.created", { name: out.name }));
      onSaved?.(out);
      onClose();
    });
  return (
    <>
      <FormSheet
        title={site ? site.name : t("plan.site.add")}
        creating={!site}
        dirty={JSON.stringify(f) !== JSON.stringify(start)}
        busy={s.busy}
        canSave={!!f.name.trim()}
        err={s.err}
        stray={stray}
        conflict={s.conflict}
        onSave={() => save()}
        onKeepMine={() => {
          const cur = s.err?.problem.current as S["Site"] | undefined;
          s.setConflict(false);
          if (cur) {
            const merged = keep(f, siteShape(cur));
            setF(merged);
            setBase(cur.version);
            save(cur.version, merged);
          }
        }}
        onTakeTheirs={() => {
          qc.invalidateQueries({ queryKey: ["sites"] });
          onClose();
        }}
        onDropConflict={() => s.setConflict(false)}
        onClose={onClose}
        onDelete={site && can(me, "admin") ? () => setDeleting(true) : undefined}
      >
        <Field label={t("plan.site.name")} error={fe("name")} className="col-span-2">
          {(id) => (
            <input id={id} className="field" autoFocus={!site} value={f.name} placeholder={t("plan.site.name.example")} onChange={(e) => setF({ ...f, name: e.target.value })} />
          )}
        </Field>
        <Field label={t("plan.notes")} optional error={fe("description")} className="col-span-2">
          {(id) => <textarea id={id} className="field" rows={3} value={f.description ?? ""} onChange={(e) => setF({ ...f, description: e.target.value })} aria-invalid={!!fe("description")} />}
        </Field>
      </FormSheet>
      {deleting && site && (
        <Confirm
          title={t("plan.site.delete", { name: site.name })}
          body={t("plan.site.delete.body")}
          action={t("action.delete")}
          name={site.name}
          onClose={() => setDeleting(false)}
          onConfirm={async () => {
            await call(api.DELETE("/sites/{id}", { params: { path: { id: site.id } }, headers: ifMatch(site.version) }));
            qc.invalidateQueries({ queryKey: ["sites"] });
            toast(t("toast.deleted"));
            onClose();
          }}
        />
      )}
    </>
  );
}

// Rooms

// roomShape is what the room form holds of a room, or of a new one in a site. Width and depth
// are typed in metres, as rooms are measured; the API keeps millimetres.
const roomShape = (room: S["Room"] | undefined, siteId: number) => ({
  site_id: room?.site_id ?? siteId,
  name: room?.name ?? "",
  width: room ? metres(room.width_mm) : (12 as number | null),
  depth: room ? metres(room.depth_mm) : (9 as number | null),
  tile_mm: room?.tile_mm ?? (600 as number | null),
  description: room?.description ?? "",
});

export function RoomForm({
  me,
  room,
  sites,
  siteId,
  onClose,
  onSaved,
  onDeleted,
}: {
  me: S["Me"];
  room?: S["Room"];
  sites: S["Site"][];
  siteId?: number;
  onClose: () => void;
  onSaved?: (r: S["Room"]) => void;
  onDeleted?: () => void;
}) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const start = roomShape(room, siteId ?? sites[0]?.id ?? 0);
  const [f, setF] = useState(start);
  const [base, setBase] = useState(room?.version ?? 0);
  const [deleting, setDeleting] = useState(false);
  const s = useSave();
  const keep = useKeepMine(start);
  const { fe, stray } = useFieldError(s.err, "room");
  const ok = !!f.name.trim() && !!f.site_id && (f.width ?? 0) >= 1 && (f.depth ?? 0) >= 1 && (f.tile_mm ?? 0) >= 100;
  const save = (from = base, v = f) =>
    s.run(async () => {
      const body: S["RoomInput"] = {
        site_id: v.site_id,
        name: v.name.trim(),
        width_mm: Math.round((v.width ?? 0) * 1000),
        depth_mm: Math.round((v.depth ?? 0) * 1000),
        tile_mm: v.tile_mm ?? 600,
        description: v.description,
      };
      const out = room
        ? await call(api.PUT("/rooms/{id}", { params: { path: { id: room.id } }, body, headers: ifMatch(from) }))
        : await call(api.POST("/rooms", { body }));
      qc.invalidateQueries({ queryKey: ["rooms"] });
      qc.invalidateQueries({ queryKey: ["room", out.id] });
      qc.invalidateQueries({ queryKey: ["sites"] });
      toast(room ? t("toast.saved") : t("plan.room.created", { name: out.name }));
      onSaved?.(out);
      onClose();
    });
  const siteOptions: Option<number>[] = sites.map((x) => ({ value: x.id, label: x.name }));
  return (
    <>
      <FormSheet
        title={room ? room.name : t("plan.room.add")}
        subtitle={room?.site_name}
        creating={!room}
        dirty={JSON.stringify(f) !== JSON.stringify(start)}
        busy={s.busy}
        canSave={ok}
        err={s.err}
        stray={stray}
        conflict={s.conflict}
        onSave={() => save()}
        onKeepMine={() => {
          const cur = s.err?.problem.current as S["Room"] | undefined;
          s.setConflict(false);
          if (cur) {
            const merged = keep(f, roomShape(cur, cur.site_id));
            setF(merged);
            setBase(cur.version);
            save(cur.version, merged);
          }
        }}
        onTakeTheirs={() => {
          qc.invalidateQueries({ queryKey: ["rooms"] });
          if (room) qc.invalidateQueries({ queryKey: ["room", room.id] });
          onClose();
        }}
        onDropConflict={() => s.setConflict(false)}
        onClose={onClose}
        onDelete={room && can(me, "admin") ? () => setDeleting(true) : undefined}
      >
        <Field label={t("plan.room.name")} error={fe("name")} className="col-span-2">
          {(id) => (
            <input id={id} className="field" autoFocus={!room} value={f.name} placeholder={t("plan.room.name.example")} onChange={(e) => setF({ ...f, name: e.target.value })} />
          )}
        </Field>
        <Field label={t("plan.room.site")} error={fe("site_id")} className="col-span-2">
          {(id) => <Combo id={id} value={f.site_id} onChange={(v) => setF({ ...f, site_id: v })} options={siteOptions} />}
        </Field>
        <Field label={t("plan.room.width")} error={fe("width_mm")}>
          {(id) => <NumberIn id={id} unit="m" min={1} step={0.1} value={f.width} onChange={(v) => setF({ ...f, width: v })} invalid={!!fe("width_mm")} />}
        </Field>
        <Field label={t("plan.room.depth")} error={fe("depth_mm")}>
          {(id) => <NumberIn id={id} unit="m" min={1} step={0.1} value={f.depth} onChange={(v) => setF({ ...f, depth: v })} invalid={!!fe("depth_mm")} />}
        </Field>
        <Field label={t("plan.room.tile")} hint={t("plan.room.tile.hint")} error={fe("tile_mm")}>
          {(id) => <NumberIn id={id} unit="mm" min={100} max={5000} step={10} value={f.tile_mm} onChange={(v) => setF({ ...f, tile_mm: v })} invalid={!!fe("tile_mm")} />}
        </Field>
        <div />
        <Field label={t("plan.notes")} optional error={fe("description")} className="col-span-2">
          {(id) => <textarea id={id} className="field" rows={3} value={f.description ?? ""} onChange={(e) => setF({ ...f, description: e.target.value })} aria-invalid={!!fe("description")} />}
        </Field>
      </FormSheet>
      {deleting && room && (
        <Confirm
          title={t("plan.room.delete", { name: room.name })}
          body={t("plan.room.delete.body")}
          action={t("action.delete")}
          name={room.name}
          onClose={() => setDeleting(false)}
          onConfirm={async () => {
            await call(api.DELETE("/rooms/{id}", { params: { path: { id: room.id } }, headers: ifMatch(room.version) }));
            qc.invalidateQueries({ queryKey: ["rooms"] });
            qc.invalidateQueries({ queryKey: ["sites"] });
            toast(t("toast.deleted"));
            onDeleted?.();
            onClose();
          }}
        />
      )}
    </>
  );
}

// Racks

// nextName guesses the name of the next rack after one: the number at its end goes up by one,
// with the same width ("A08" to "A09"). Without a number there is no guess.
export function nextName(name: string, taken: Set<string>): string {
  const m = /^(.*?)(\d+)$/.exec(name);
  if (!m) return "";
  let n = Number(m[2]);
  for (let i = 0; i < 1000; i++) {
    n++;
    const next = m[1] + String(n).padStart(m[2]!.length, "0");
    if (!taken.has(next.toLowerCase())) return next;
  }
  return "";
}

// rackShape is what the rack form holds of a rack.
const rackShape = (rack: S["Rack"]): S["RackInput"] => ({
  room_id: rack.room_id,
  name: rack.name,
  row_label: rack.row_label ?? "",
  x_mm: rack.x_mm,
  y_mm: rack.y_mm,
  rotation: rack.rotation ?? 0,
  width_mm: rack.width_mm,
  depth_mm: rack.depth_mm,
  height_u: rack.height_u,
  status: rack.status,
  power_budget_w: rack.power_budget_w ?? null,
  description: rack.description ?? "",
  tags: rack.tags ?? [],
});

export function RackForm({
  me,
  rack,
  create,
  onClose,
  onSaved,
  onDeleted,
}: {
  me: S["Me"];
  rack?: S["Rack"];
  // create is the new rack's starting values: room, place and the sizes of its neighbour.
  create?: S["RackInput"];
  onClose: () => void;
  onSaved?: (r: S["Rack"]) => void;
  onDeleted?: () => void;
}) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const from: S["RackInput"] = rack ? rackShape(rack) : create!;
  const [f, setF] = useState(from);
  const [base, setBase] = useState(rack?.version ?? 0);
  const [deleting, setDeleting] = useState(false);
  const s = useSave();
  const keep = useKeepMine(from);
  const { fe, stray } = useFieldError(s.err, "rack");
  const set = <K extends keyof S["RackInput"]>(k: K, v: S["RackInput"][K]) => setF((x) => ({ ...x, [k]: v }));
  const ok = !!f.name.trim() && f.width_mm >= 100 && f.depth_mm >= 100 && f.height_u >= 1;
  // The place on the floor is not in the form: moves are saved with the plan, all at once, so
  // over a newer version the place is the stored one, as for any field not changed here.
  const save = (from = base, v = f) =>
    s.run(async () => {
      const body = { ...v, name: v.name.trim() };
      const out = rack
        ? await call(api.PUT("/racks/{id}", { params: { path: { id: rack.id } }, body, headers: ifMatch(from) }))
        : await call(api.POST("/racks", { body }));
      qc.invalidateQueries({ queryKey: ["racks"] });
      qc.invalidateQueries({ queryKey: ["rack", out.id] });
      qc.invalidateQueries({ queryKey: ["rooms"] });
      toast(rack ? t("toast.saved") : t("plan.rack.created", { name: out.name }));
      onSaved?.(out);
      onClose();
    });
  const statusOptions: Option<S["RackInput"]["status"]>[] = statuses.map((x) => ({ value: x, label: <Status status={x} />, text: t(`status.${x}`) }));
  return (
    <>
      <FormSheet
        title={rack ? rack.name : t("plan.rack.add")}
        subtitle={rack?.room_name}
        creating={!rack}
        dirty={JSON.stringify(f) !== JSON.stringify(from)}
        busy={s.busy}
        canSave={ok}
        err={s.err}
        stray={stray}
        conflict={s.conflict}
        onSave={() => save()}
        onKeepMine={() => {
          const cur = s.err?.problem.current as S["Rack"] | undefined;
          s.setConflict(false);
          if (cur) {
            const merged = keep(f, rackShape(cur));
            setF(merged);
            setBase(cur.version);
            save(cur.version, merged);
          }
        }}
        onTakeTheirs={() => {
          qc.invalidateQueries({ queryKey: ["racks"] });
          if (rack) qc.invalidateQueries({ queryKey: ["rack", rack.id] });
          onClose();
        }}
        onDropConflict={() => s.setConflict(false)}
        onClose={onClose}
        onDelete={rack && can(me, "operator") ? () => setDeleting(true) : undefined}
      >
        <Field label={t("plan.rack.name")} error={fe("name")}>
          {(id) => <input id={id} className="field mono" autoFocus={!rack} value={f.name} onChange={(e) => set("name", e.target.value)} aria-invalid={!!fe("name")} />}
        </Field>
        <Field label={t("plan.rack.row")} optional error={fe("row_label")}>
          {(id) => <input id={id} className="field mono" value={f.row_label ?? ""} onChange={(e) => set("row_label", e.target.value)} />}
        </Field>
        <Field label={t("plan.rack.status")} className="col-span-2">
          {(id) => <Combo id={id} value={f.status} onChange={(v) => set("status", v)} options={statusOptions} />}
        </Field>
        <Field label={t("plan.rack.width")} error={fe("width_mm")}>
          {(id) => <NumberIn id={id} unit="mm" min={100} max={3000} step={10} value={f.width_mm} onChange={(v) => set("width_mm", v ?? 0)} invalid={!!fe("width_mm")} />}
        </Field>
        <Field label={t("plan.rack.depth")} error={fe("depth_mm")}>
          {(id) => <NumberIn id={id} unit="mm" min={100} max={3000} step={10} value={f.depth_mm} onChange={(v) => set("depth_mm", v ?? 0)} invalid={!!fe("depth_mm")} />}
        </Field>
        <Field label={t("plan.rack.height")} error={fe("height_u")}>
          {(id) => <NumberIn id={id} unit="U" min={1} max={100} value={f.height_u} onChange={(v) => set("height_u", v ?? 0)} invalid={!!fe("height_u")} />}
        </Field>
        <Field label={t("plan.rack.budget")} optional hint={t("plan.rack.budget.hint")} error={fe("power_budget_w")}>
          {(id) => <NumberIn id={id} unit="W" min={0} step={100} value={f.power_budget_w ?? null} onChange={(v) => set("power_budget_w", v)} invalid={!!fe("power_budget_w")} />}
        </Field>
        <Field label={t("device.tags")} hint={t("device.tags.hint")} error={fe("tags")} className="col-span-2">
          {(id) => <TagInput id={id} value={f.tags ?? []} onChange={(v) => set("tags", v)} />}
        </Field>
        <Field label={t("plan.notes")} optional error={fe("description")} className="col-span-2">
          {(id) => <textarea id={id} className="field" rows={3} value={f.description ?? ""} onChange={(e) => set("description", e.target.value)} aria-invalid={!!fe("description")} />}
        </Field>
      </FormSheet>
      {deleting && rack && <DeleteRack rack={rack} onClose={() => setDeleting(false)} onDeleted={() => (onDeleted?.(), onClose())} />}
    </>
  );
}

// DeleteRack asks for the rack's name before deleting it. A rack with devices is refused by the
// server, which names them; the dialog shows them as links.
export function DeleteRack({ rack, onClose, onDeleted }: { rack: S["Rack"]; onClose: () => void; onDeleted?: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  return (
    <Confirm
      title={t("plan.rack.delete", { name: rack.name })}
      body={rack.devices > 0 ? t("plan.rack.delete.full", { n: rack.devices }) : t("plan.rack.delete.body")}
      action={t("action.delete")}
      name={rack.name}
      onClose={onClose}
      onConfirm={async () => {
        await call(api.DELETE("/racks/{id}", { params: { path: { id: rack.id } }, headers: ifMatch(rack.version) }));
        qc.invalidateQueries({ queryKey: ["racks"] });
        qc.invalidateQueries({ queryKey: ["rooms"] });
        toast(t("plan.rack.deleted", { name: rack.name }));
        onDeleted?.();
      }}
    />
  );
}

// Floor objects

// objectShape is what the floor object form holds of an object.
const objectShape = (o: S["RoomObject"]): S["RoomObjectInput"] => ({
  room_id: o.room_id,
  kind: o.kind,
  label: o.label ?? "",
  x_mm: o.x_mm,
  y_mm: o.y_mm,
  w_mm: o.w_mm,
  d_mm: o.d_mm,
  rotation: o.rotation ?? 0,
});

export function ObjectForm({
  object,
  create,
  onClose,
  onSaved,
  onDelete,
}: {
  object?: S["RoomObject"];
  create?: S["RoomObjectInput"];
  onClose: () => void;
  onSaved?: (o: S["RoomObject"]) => void;
  onDelete?: () => void;
}) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const from: S["RoomObjectInput"] = object ? objectShape(object) : create!;
  const [f, setF] = useState(from);
  const [base, setBase] = useState(object?.version ?? 0);
  const s = useSave();
  const keep = useKeepMine(from);
  const { fe, stray } = useFieldError(s.err, "object");
  const ok = f.w_mm >= 1 && f.d_mm >= 1;
  // As for a rack, the place over a newer version is the stored one: the form does not move it.
  const save = (from = base, v = f) =>
    s.run(async () => {
      const body = { ...v, label: (v.label ?? "").trim() };
      const out = object
        ? await call(api.PUT("/room-objects/{id}", { params: { path: { id: object.id } }, body, headers: ifMatch(from) }))
        : await call(api.POST("/room-objects", { body }));
      qc.invalidateQueries({ queryKey: ["room-objects"] });
      toast(object ? t("toast.saved") : t("toast.created"));
      onSaved?.(out);
      onClose();
    });
  const kindOptions: Option<ObjectKind>[] = objectKinds.map((k) => ({ value: k, label: t(`plan.obj.${k}`) }));
  return (
    <FormSheet
      title={object ? object.label || t(`plan.obj.${object.kind}`) : t("plan.obj.add")}
      creating={!object}
      dirty={JSON.stringify(f) !== JSON.stringify(from)}
      busy={s.busy}
      canSave={ok}
      err={s.err}
      stray={stray}
      conflict={s.conflict}
      onSave={() => save()}
      onKeepMine={() => {
        const cur = s.err?.problem.current as S["RoomObject"] | undefined;
        s.setConflict(false);
        if (cur) {
          const merged = keep(f, objectShape(cur));
          setF(merged);
          setBase(cur.version);
          save(cur.version, merged);
        }
      }}
      onTakeTheirs={() => {
        qc.invalidateQueries({ queryKey: ["room-objects"] });
        onClose();
      }}
      onDropConflict={() => s.setConflict(false)}
      onClose={onClose}
      onDelete={object ? onDelete : undefined}
    >
      <Field label={t("plan.obj.kind")}>
        {(id) => (
          <Combo
            id={id}
            value={f.kind}
            onChange={(k) =>
              // A new object of another kind takes that kind's usual size; an existing one keeps
              // the size it was given.
              setF((x) => ({ ...x, kind: k, ...(object ? {} : { w_mm: objectSizes[k].w, d_mm: objectSizes[k].d }) }))
            }
            options={kindOptions}
          />
        )}
      </Field>
      <Field label={t("plan.obj.name")} optional error={fe("label")}>
        {(id) => <input id={id} className="field" autoFocus value={f.label ?? ""} placeholder={t(`plan.obj.${f.kind}.example`)} onChange={(e) => setF({ ...f, label: e.target.value })} />}
      </Field>
      <Field label={t("plan.obj.width")} error={fe("w_mm")}>
        {(id) => <NumberIn id={id} unit="mm" min={1} step={10} value={f.w_mm} onChange={(v) => setF({ ...f, w_mm: v ?? 0 })} invalid={!!fe("w_mm")} />}
      </Field>
      <Field label={t("plan.obj.depth")} error={fe("d_mm")}>
        {(id) => <NumberIn id={id} unit="mm" min={1} step={10} value={f.d_mm} onChange={(v) => setF({ ...f, d_mm: v ?? 0 })} invalid={!!fe("d_mm")} />}
      </Field>
    </FormSheet>
  );
}
