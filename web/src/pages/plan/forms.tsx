// The forms of the places: site, room, rack and floor object, each in a sheet at the right edge.
// They share one way of saving: a change names the version it was made from, a conflict asks
// whether to keep one's own values or take the newer ones, and a field the server refused shows
// its message under the field.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import { Trash2 } from "lucide-react";
import { Link } from "react-router";
import { ApiError, api, call, ifMatch, type S } from "../../api/client";
import { useMe } from "../../api/queries";
import { ErrorNote, Status } from "../../components/Bits";
import { CustomInputs, customWords, useCustomFields } from "../../components/Custom";
import { FieldsNote, useFieldText } from "../../components/EditSheet";
import { Combo, Field, TagInput, type Option } from "../../components/Fields";
import { can } from "../../components/Header";
import { Confirm, Dialog, Sheet, useToast } from "../../components/Layer";
import { Conflict } from "../../components/Conflict";
import { NumberIn } from "../../components/NumberIn";
import { useUnsaved } from "../../components/Unsaved";
import { useT } from "../../i18n";
import { TeamField } from "../../components/Teams";
import { Write } from "../../components/Write";
import type { CustomField } from "../../lib/custom";
import { rackInput } from "../../lib/draft";
import { keptIn, posOfBox } from "../../lib/draw";
import { useSending } from "../../lib/sending";
import { footprint, freeSpot, leftOut, metres, overlaps, sizeOf, type Box } from "../../lib/floor";
import { clash, mergeMine } from "../../lib/merge";
import { mayAt } from "../../lib/where";
import { solid } from "./tools";

export const statuses = ["active", "planned", "staged", "offline", "decommissioning", "failed"] as const;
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
      return true;
    } catch (e) {
      const a = e instanceof ApiError ? e : new ApiError(0, { status: 0, title: "", detail: "", code: "internal" } as S["Problem"]);
      if (a.code === "version_conflict") setConflict(true);
      setErr(a);
      return false;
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
  const keep = (mine: F, theirs: F): F => {
    const merged = mergeMine(origin, mine, theirs);
    setOrigin(theirs);
    return merged;
  };
  // Whether both changed the same of it, by what the server sent back.
  const asks = (mine: F, theirs: F | undefined) => !theirs || clash(origin, mine, theirs);
  return { keep, asks };
}

// useFieldError gives the words for a field the server refused, in the page's language: for a
// value that is not right ("invalid"), the field's rules as the API states them; for another
// code its common words. The server's own detail is English only, and was shown as it came.
function useFieldError(err: ApiError | null, form: "site" | "room" | "rack", custom: CustomField[] = []) {
  const { t } = useT();
  return useFieldText(err, (field, code) => {
    if (field.startsWith("fields.")) return customWords(t, custom, field, code);
    if (code !== "invalid") return undefined;
    switch (field) {
      case "name":
        return t("field.name", { n: 100 });
      case "row_label":
        return t("field.chars", { n: 50 });
      case "description":
        return t("field.chars", { n: 10000 });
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
        return t("field.min", { min: 1 });
      case "max_weight_kg":
        return t("field.range", { min: 1, max: 100000 });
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
  saveText,
  dirty,
  busy,
  canSave,
  err,
  stray,
  conflict,
  asks,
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
  // saveText is the save button's words where they are not the usual ones.
  saveText?: string;
  dirty: boolean;
  busy: boolean;
  canSave: boolean;
  err: ApiError | null;
  // stray is the problems of fields the form does not show (useFieldText).
  stray: () => { field: string; text: string }[];
  conflict: boolean;
  // asks is whether both changed the same.
  asks: boolean;
  onSave: () => void;
  onKeepMine: () => Promise<boolean>;
  onTakeTheirs: () => void;
  // onDropConflict closes the question and leaves the form as it is, as Escape does.
  onDropConflict: () => void;
  onClose: () => void;
  onDelete?: () => void;
  children: ReactNode;
}) {
  const { t } = useT();
  // The question before leaving with changes.
  // A picture that is on its way into the notes is a change, and nothing is saved without it.
  const sending = useSending();
  const { hold, close, question } = useUnsaved(dirty || sending, busy, onClose);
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
            <button className="btn btn-quiet btn-danger" onClick={onDelete}>
              <Trash2 size={14} /> {t("action.delete")}
            </button>
          )}
          <span className="flex-1" />
          <button className="btn" onClick={close} disabled={busy}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" disabled={busy || sending || !canSave || (!creating && !dirty)} onClick={onSave}>
            {busy ? t("action.saving") : (saveText ?? (creating ? t("action.create") : t("action.save")))}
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
      {question}
      {conflict && <Conflict asks={asks} onKeep={onKeepMine} onTake={onTakeTheirs} onClose={onDropConflict} />}
    </Sheet>
  );
}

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
  const { keep, asks } = useKeepMine(start);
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
        asks={asks(f, ((cur?: S["Site"]) => cur && siteShape(cur))(s.err?.problem.current as S["Site"] | undefined))}
        onSave={() => save()}
        onKeepMine={async () => {
          const cur = s.err?.problem.current as S["Site"] | undefined;
          s.setConflict(false);
          if (cur) {
            const merged = keep(f, siteShape(cur));
            setF(merged);
            setBase(cur.version);
            return save(cur.version, merged);
          }
          return false;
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
          {(id) => <Write id={id} value={f.description ?? ""} onChange={(v) => setF({ ...f, description: v })} invalid={!!fe("description")} />}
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

// standing is what stands in a room, by name, with the floor each covers: its racks first.
async function standing(room: number, t: (k: string) => string): Promise<{ name: string; box: Box }[]> {
  const q = { params: { query: { room_id: room } } };
  const [racks, objects] = await Promise.all([call(api.GET("/racks", q)), call(api.GET("/room-objects", q))]);
  return [
    ...racks.items.map((r) => ({ name: r.name, box: footprint({ x: r.x_mm, y: r.y_mm, rotation: r.rotation ?? 0 }, { w: r.width_mm, d: r.depth_mm }) })),
    ...objects.items.map((o) => ({ name: o.label || t(`plan.obj.${o.kind}`), box: footprint({ x: o.x_mm, y: o.y_mm, rotation: o.rotation ?? 0 }, { w: o.w_mm, d: o.d_mm }) })),
  ];
}

export function RoomForm({
  me,
  room,
  sites,
  siteId,
  things,
  onClose,
  onSaved,
  onDeleted,
}: {
  me: S["Me"];
  room?: S["Room"];
  sites: S["Site"][];
  siteId?: number;
  // things is what stands in the room as it is drawn now; left out, it is read.
  things?: { name: string; box: Box }[];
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
  const [stored, setStored] = useState(room);
  const [deleting, setDeleting] = useState(false);
  const s = useSave();
  const { keep, asks } = useKeepMine(start);
  const { fe, stray } = useFieldError(s.err, "room");
  const ok = !!f.name.trim() && !!f.site_id && (f.width ?? 0) >= 1 && (f.depth ?? 0) >= 1 && (f.tile_mm ?? 0) >= 100;
  // The names of what a smaller room would leave outside its walls, asked about before it is saved,
  // with the values to save if the answer is yes.
  const [out, setOut] = useState<{ names: string[]; go: () => void } | null>(null);
  // was is the room that the values are saved over.
  const save = (from = base, v = f, sure = false, was = stored) =>
    s.run(async () => {
      const to = { w: sizeOf(v.width, was?.width_mm), d: sizeOf(v.depth, was?.depth_mm) };
      if (was && !sure && (to.w < was.width_mm || to.d < was.depth_mm)) {
        const names = leftOut(things ?? (await standing(was.id, t)), { w: was.width_mm, d: was.depth_mm }, to);
        if (names.length) return setOut({ names, go: () => save(from, v, true, was) });
      }
      const body: S["RoomInput"] = {
        site_id: v.site_id,
        name: v.name.trim(),
        width_mm: to.w,
        depth_mm: to.d,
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
  // To take a room to another site takes the role for both.
  const who = useMe().data;
  const own = (id: number) => !!who && mayAt(who, "operator", { site_id: id });
  const siteOptions: Option<number>[] = sites.filter((x) => x.id === room?.site_id || (own(x.id) && (!room || own(room.site_id)))).map((x) => ({ value: x.id, label: x.name }));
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
        asks={asks(f, ((cur?: S["Room"]) => cur && roomShape(cur, cur.site_id))(s.err?.problem.current as S["Room"] | undefined))}
        onSave={() => save()}
        onKeepMine={async () => {
          const cur = s.err?.problem.current as S["Room"] | undefined;
          s.setConflict(false);
          if (cur) {
            const merged = keep(f, roomShape(cur, cur.site_id));
            setF(merged);
            setBase(cur.version);
            setStored(cur);
            return save(cur.version, merged, false, cur);
          }
          return false;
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
          {(id) => <Write id={id} value={f.description ?? ""} onChange={(v) => setF({ ...f, description: v })} invalid={!!fe("description")} />}
        </Field>
      </FormSheet>
      {out && (
        <Dialog
          title={t("plan.room.smaller", { n: out.names.length })}
          onClose={() => setOut(null)}
          actions={
            <>
              <button className="btn" onClick={() => setOut(null)} autoFocus>
                {t("plan.room.smaller.back")}
              </button>
              <button className="btn btn-primary" onClick={() => (setOut(null), out.go())}>
                {t("plan.room.smaller.go")}
              </button>
            </>
          }
        >
          <p className="mono max-h-[30vh] overflow-y-auto break-words text-ink">{out.names.slice(0, 60).join(", ")}</p>
          {out.names.length > 60 && <p className="mt-1.5 text-ink-2">{t("plan.picked.more", { n: out.names.length - 60 })}</p>}
        </Dialog>
      )}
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

// rackShape is what the rack form holds of a rack.
const rackShape = rackInput;

// placeIn is where a rack stands that is taken to another room: where it stood in its own, if the
// floor there is free and the room as big, or else the free floor nearest to that. In a full room
// it stands over something, which the plan shows.
async function placeIn(room: S["Room"], r: S["RackInput"]): Promise<{ x_mm: number; y_mm: number }> {
  const q = { params: { query: { room_id: room.id } } };
  const [racks, objects] = await Promise.all([call(api.GET("/racks", q)), call(api.GET("/room-objects", q))]);
  const boxOf = (x: { x_mm: number; y_mm: number; rotation?: number }, w: number, d: number) => footprint({ x: x.x_mm, y: x.y_mm, rotation: x.rotation ?? 0 }, { w, d });
  const taken = [...racks.items.map((x) => boxOf(x, x.width_mm, x.depth_mm)), ...objects.items.filter((o) => solid({ obj: o })).map((o) => boxOf(o, o.w_mm, o.d_mm))];
  const walls = { x: 0, y: 0, w: room.width_mm, d: room.depth_mm };
  let there = keptIn(boxOf(r, r.width_mm, r.depth_mm), walls);
  if (taken.some((b) => overlaps(b, there))) there = { ...there, ...freeSpot(there, there.x + there.w / 2, there.y + there.d / 2, walls, taken, room.tile_mm / 2) };
  const p = posOfBox(there, { w: r.width_mm, d: r.depth_mm }, r.rotation ?? 0);
  return { x_mm: Math.round(p.x), y_mm: Math.round(p.y) };
}

export function RackForm({
  me,
  rack,
  look,
  draft,
  onDraft,
  onClose,
  onSaved,
  onDeleted,
}: {
  me: S["Me"];
  rack?: S["Rack"];
  // look is that rack as it is drawn now, where the plan is being changed: the form shows what is
  // on the screen beside it, but for its place, which is saved with the plan.
  look?: S["Rack"];
  // draft is a rack drawn on the plan and not saved yet: what the form holds goes back to the
  // drawing (onDraft), and to the server with the rest of it.
  draft?: S["RackInput"];
  onDraft?: (r: S["RackInput"]) => void;
  onClose: () => void;
  // onSaved is given the rack as it was saved, and as the form found it.
  onSaved?: (r: S["Rack"], found: S["RackInput"]) => void;
  onDeleted?: () => void;
}) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const stored = rack && rackShape(rack);
  const from: S["RackInput"] = stored ? { ...stored, ...(look && { ...rackShape(look), x_mm: stored.x_mm, y_mm: stored.y_mm, rotation: stored.rotation, locked: stored.locked }) } : draft!;
  const [f, setF] = useState(from);
  const [base, setBase] = useState(rack?.version ?? 0);
  const [deleting, setDeleting] = useState(false);
  const s = useSave();
  const { keep, asks } = useKeepMine(stored ?? from);
  const { fields: custom } = useCustomFields("rack");
  const { fe, stray } = useFieldError(s.err, "rack", custom);
  const set = <K extends keyof S["RackInput"]>(k: K, v: S["RackInput"][K]) => setF((x) => ({ ...x, [k]: v }));
  // What the server takes, said at the field: a rack that is only drawn is not sent until the plan
  // is saved, and was then refused without a word of which value it was.
  const limit = (k: "width_mm" | "depth_mm" | "height_u", min: number, max: number) => fe(k) ?? (f[k] < min || f[k] > max ? t("field.range", { min, max }) : undefined);
  const out = { width: limit("width_mm", 100, 3000), depth: limit("depth_mm", 100, 3000), height: limit("height_u", 1, 100) };
  const ok = !!f.name.trim() && [f.width_mm, f.depth_mm].every((v) => v >= 100 && v <= 3000) && f.height_u >= 1 && f.height_u <= 100;
  // Where a rack stands and how large it is are for who has the room: a team has what it is called and what is in it.
  const floor = !rack || mayAt(me, "operator", { room_id: rack.room_id });
  // The rooms a stored rack can be taken to, by their sites when there are several.
  const all = useQuery({ queryKey: ["rooms"], queryFn: () => call(api.GET("/rooms")), enabled: !!rack }).data?.items ?? [];
  const rooms = all.filter((r) => r.id === rack?.room_id || mayAt(me, "operator", { room_id: r.id }));
  const manySites = new Set(rooms.map((r) => r.site_id)).size > 1;
  // The place on the floor is not in the form: moves are saved with the plan, all at once, so
  // over a newer version the place is the stored one, as for any field not changed here.
  const save = (version = base, v = f) =>
    s.run(async () => {
      // No limit and one of 0 are the same.
      const body = { ...v, name: v.name.trim(), power_budget_w: v.power_budget_w || null, max_weight_kg: v.max_weight_kg || null };
      if (!rack) {
        onDraft?.(body);
        return onClose();
      }
      const to = v.room_id !== rack.room_id ? rooms.find((r) => r.id === v.room_id) : undefined;
      if (to) Object.assign(body, await placeIn(to, body));
      const out = await call(api.PUT("/racks/{id}", { params: { path: { id: rack.id } }, body, headers: ifMatch(version) }));
      qc.invalidateQueries({ queryKey: ["racks"] });
      qc.invalidateQueries({ queryKey: ["rack", out.id] });
      qc.invalidateQueries({ queryKey: ["rooms"] });
      // The devices in it name their room too.
      if (to) qc.invalidateQueries({ queryKey: ["devices"] });
      toast(to ? t("plan.rack.moved", { name: out.name, room: out.room_name }) : t("toast.saved"));
      onSaved?.(out, from);
      onClose();
    });
  const statusOptions: Option<S["RackInput"]["status"]>[] = statuses.map((x) => ({ value: x, label: <Status status={x} />, text: t(`status.${x}`) }));
  return (
    <>
      <FormSheet
        title={from.name}
        subtitle={rack?.room_name}
        creating={false}
        saveText={rack ? undefined : t("action.apply")}
        dirty={JSON.stringify(f) !== JSON.stringify(from)}
        busy={s.busy}
        canSave={ok}
        err={s.err}
        stray={stray}
        conflict={s.conflict}
        asks={asks(f, ((cur?: S["Rack"]) => cur && rackShape(cur))(s.err?.problem.current as S["Rack"] | undefined))}
        onSave={() => save()}
        onKeepMine={async () => {
          const cur = s.err?.problem.current as S["Rack"] | undefined;
          s.setConflict(false);
          if (cur) {
            const merged = keep(f, rackShape(cur));
            setF(merged);
            setBase(cur.version);
            return save(cur.version, merged);
          }
          return false;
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
        <Field label={t("plan.rack.name")} error={fe("name")} className={floor ? undefined : "col-span-2"}>
          {(id) => <input id={id} className="field mono" maxLength={100} value={f.name} onChange={(e) => set("name", e.target.value)} aria-invalid={!!fe("name")} />}
        </Field>
        {floor && (
          <Field label={t("plan.rack.row")} optional error={fe("row_label")}>
            {(id) => <input id={id} className="field mono" maxLength={100} value={f.row_label ?? ""} onChange={(e) => set("row_label", e.target.value)} />}
          </Field>
        )}
        {rack && floor && rooms.length > 1 && (
          <Field label={t("plan.room.name")} error={fe("room_id")} className="col-span-2">
            {(id) => <Combo id={id} value={f.room_id} onChange={(v) => set("room_id", v)} options={rooms.map((r) => ({ value: r.id, label: manySites ? `${r.site_name} / ${r.name}` : r.name }))} />}
          </Field>
        )}
        <TeamField value={f.team_id} onChange={(v) => set("team_id", v)} error={fe("team_id")} className="col-span-2" />
        <Field label={t("plan.rack.status")} className={floor ? undefined : "col-span-2"}>
          {(id) => <Combo id={id} value={f.status} onChange={(v) => set("status", v)} options={statusOptions} />}
        </Field>
        {floor && (
          <>
            <Field label={t("plan.rack.height")} error={out.height}>
              {(id) => <NumberIn id={id} unit="U" min={1} max={100} value={f.height_u} onChange={(v) => set("height_u", v ?? 0)} invalid={!!out.height} />}
            </Field>
            <Field label={t("plan.rack.width")} error={out.width}>
              {(id) => <NumberIn id={id} unit="mm" min={100} max={3000} step={10} value={f.width_mm} onChange={(v) => set("width_mm", v ?? 0)} invalid={!!out.width} />}
            </Field>
            <Field label={t("plan.rack.depth")} error={out.depth}>
              {(id) => <NumberIn id={id} unit="mm" min={100} max={3000} step={10} value={f.depth_mm} onChange={(v) => set("depth_mm", v ?? 0)} invalid={!!out.depth} />}
            </Field>
          </>
        )}
        <Field label={t("plan.rack.budget")} optional hint={t("plan.rack.budget.hint")} error={fe("power_budget_w")}>
          {(id) => <NumberIn id={id} unit="W" min={0} step={100} value={f.power_budget_w ?? null} onChange={(v) => set("power_budget_w", v)} invalid={!!fe("power_budget_w")} />}
        </Field>
        <Field label={t("plan.rack.max_weight")} optional hint={t("plan.rack.max_weight.hint")} error={fe("max_weight_kg")}>
          {(id) => <NumberIn id={id} unit="kg" min={0} step={10} value={f.max_weight_kg ?? null} onChange={(v) => set("max_weight_kg", v)} invalid={!!fe("max_weight_kg")} />}
        </Field>
        <Field label={t("device.tags")} optional hint={t("device.tags.hint")} error={fe("tags")} className="col-span-2">
          {(id) => <TagInput id={id} value={f.tags ?? []} onChange={(v) => set("tags", v)} />}
        </Field>
        <Field label={t("plan.notes")} optional error={fe("description")} className="col-span-2">
          {(id) => <Write id={id} value={f.description ?? ""} onChange={(v) => set("description", v)} invalid={!!fe("description")} />}
        </Field>
        {/* What the company keeps of its own, where it has said what that is. */}
        {custom.length > 0 && (
          <>
            <h2 className="col-span-2 border-t border-line pt-4">{t("custom.section")}</h2>
            <CustomInputs fields={custom} values={f.fields ?? {}} onChange={(v) => set("fields", v)} fe={fe} />
          </>
        )}
      </FormSheet>
      {deleting && rack && <DeleteRack rack={rack} onClose={() => setDeleting(false)} onDeleted={() => (onDeleted?.(), onClose())} />}
    </>
  );
}

// DeleteRack asks for the rack's name before deleting it. A rack with devices in it is not deleted:
// it says so at once, with the devices and the way to them, where it asked for the name first and
// refused after.
export function DeleteRack({ rack, onClose, onDeleted }: { rack: S["Rack"]; onClose: () => void; onDeleted?: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const within = useQuery({
    queryKey: ["devices", { rack: rack.id, limit: 5000 }],
    queryFn: () => call(api.GET("/devices", { params: { query: { rack: rack.id, limit: 5000, sort: "name" } } })),
  });
  const names = within.data?.items.map((d) => d.name) ?? [];
  const n = within.data ? names.length : rack.devices;
  if (n > 0)
    return (
      <Dialog
        title={t("plan.rack.delete", { name: rack.name })}
        onClose={onClose}
        actions={
          <>
            <button className="btn" onClick={onClose} autoFocus>
              {t("action.close")}
            </button>
            <Link to={`/racks/${rack.id}`} className="btn btn-primary" onClick={onClose}>
              {t("plan.rack.open")}
            </Link>
          </>
        }
      >
        <p>{t("plan.rack.delete.full", { n })}</p>
        {names.length > 0 && <p className="mt-2 max-h-[30vh] overflow-y-auto text-ink [overflow-wrap:anywhere]">{names.join(", ")}</p>}
      </Dialog>
    );
  return (
    <Confirm
      title={t("plan.rack.delete", { name: rack.name })}
      body={t("plan.rack.delete.body")}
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
