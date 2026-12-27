// The spare parts kept in each server room: what, how many, the minimum to keep and where they are.
// Taking some out (into a device or not) and putting them back are steps of their own, each in the
// audit log; the count itself is changed only after counting the shelf. The filters live in the
// address bar, so a list can be sent as a link.
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { Minus, Plus, Search, Trash2 } from "lucide-react";
import { Fragment, useEffect, useMemo, useState } from "react";
import { useSearchParams } from "react-router";
import { ask } from "../api/ask";
import { ApiError, api, call, ifMatch, type S } from "../api/client";
import { Empty, ErrorNote, PageHead } from "../components/Bits";
import { DevicePicker } from "../components/DevicePicker";
import { EditSheet, FormSection, useSave } from "../components/EditSheet";
import { Combo, Field, Toggle, withGone } from "../components/Fields";
import { can } from "../components/Header";
import { Confirm, Dialog, useToast } from "../components/Layer";
import { ListBox } from "../components/ListBox";
import { SkText, SkeletonRows, useArrive } from "../components/Skeleton";
import { SpareMoves } from "../components/SpareMoves";
import { useT } from "../i18n";
import { useSought } from "../lib/listquery";
import { everywhere, mayAt, noneFor, placesFor } from "../lib/where";

type Spare = S["Spare"];
type In = S["SpareInput"];

export default function Spares({ me }: { me: S["Me"] }) {
  const { t } = useT();
  const operator = can(me, "operator");
  const [params, setParams] = useSearchParams();
  const get = (k: string) => params.get(k) ?? "";
  const room = Number(get("room")) || 0;
  const low = get("low") === "1";
  const q = get("q");
  const update = (changes: Record<string, string | number | null>) => {
    const next = new URLSearchParams(params);
    for (const [k, v] of Object.entries(changes)) {
      if (v === null || v === "" || v === 0) next.delete(k);
      else next.set(k, String(v));
    }
    setParams(next, { replace: true });
  };
  const [text, setText] = useSought(q, (typed) => update({ q: typed }));
  const query = { room: room || undefined, low: low || undefined, q: q || undefined, limit: 5000 };
  const list = useQuery({ ...ask.spares(query), placeholderData: keepPreviousData });
  const rooms = useQuery(ask.rooms());
  // How many are short is counted over every room, whatever the list shows.
  const short = useQuery(ask.spares({ low: true, limit: 5000 }));
  const items = list.data?.items ?? [];
  const arrive = useArrive(!!list.data);
  const [editing, setEditing] = useState<Spare | null>(null);
  const [adding, setAdding] = useState(false);
  const [moving, setMoving] = useState<{ spare: Spare; way: "take" | "put" } | null>(null);
  // One part, as the search and a link name it: its sheet opens over the list, and who may not change
  // it has the list of it alone.
  const part = Number(get("part")) || 0;
  const one = useQuery({ queryKey: ["spares", "one", part], queryFn: () => call(api.GET("/spares/{id}", { params: { path: { id: part } } })), enabled: part > 0, retry: false });
  useEffect(() => {
    if (!part || one.isFetching || (!one.data && !one.error)) return;
    if (one.data && mayAt(me, "operator", one.data)) setEditing(one.data);
    update({ part: null, ...(one.data && !mayAt(me, "operator", one.data) ? { q: one.data.name } : {}) });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [part, one.isFetching, one.data, one.error]);
  const filtered = !!(room || low || q);
  // clear takes every filter away, the words typed too.
  const clear = () => {
    setText("");
    update({ room: null, low: null, q: null });
  };
  const manyRooms = (rooms.data?.items.length ?? 0) > 1;
  // Parts are kept in a room, and so take the role for one: who has a team alone adds none.
  const mine = useMemo(() => placesFor(me, "operator", rooms.data?.items ?? []), [me, rooms.data]);
  const adds = operator && (everywhere(me, "operator") || mine.length > 0);
  // The parts by room, in the order the server sends them: by room, then by name.
  const byRoom = useMemo(() => {
    const out: { room: string; site: string; parts: Spare[] }[] = [];
    for (const p of items) {
      const last = out[out.length - 1];
      if (last && last.room === p.room_name && last.site === p.site_name) last.parts.push(p);
      else out.push({ room: p.room_name, site: p.site_name, parts: [p] });
    }
    return out;
  }, [items]);
  const cols = operator ? 8 : 7;

  return (
    <>
      <PageHead
        title={t("spares.title")}
        facts={
          list.data ? (
            <>
              <span>{t("spares.count", { n: list.data.total })}</span>
              {(short.data?.total ?? 0) > 0 && (
                <button type="button" className="inline-flex items-center gap-2 hover:text-ink" onClick={() => update({ low: low ? null : "1" })}>
                  <span className="dot dot-warn" />
                  {t("spares.short", { n: short.data!.total })}
                </button>
              )}
            </>
          ) : (
            !list.error && <SkText w={120} />
          )
        }
        actions={
          // One primary button on a screen: with nothing kept yet, the empty list's own is the one.
          adds &&
          !(list.data && list.data.total === 0 && !filtered) && (
            <button className="btn btn-primary" onClick={() => setAdding(true)}>
              <Plus size={14} /> {t("spares.add")}
            </button>
          )
        }
      />
      <div className="mb-3 flex flex-wrap items-center gap-2.5">
        <div className="relative min-w-0 basis-full md:max-w-[420px] md:flex-[2_1_240px]">
          <Search size={14} className="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-ink-3" />
          <input className="field pl-8" placeholder={t("spares.search")} value={text} onChange={(e) => setText(e.target.value)} aria-label={t("spares.search")} />
        </div>
        {(manyRooms || room > 0) && rooms.data && (
          <div className="min-w-0 flex-[1_1_160px] sm:flex-[0_1_180px]">
            <Combo
              value={room}
              onChange={(v) => update({ room: v })}
              options={withGone([{ value: 0, label: t("devices.any_room") }, ...rooms.data.items.map((r) => ({ value: r.id, label: r.name, text: r.name, hint: r.site_name }))], room, true, t("views.gone"))}
            />
          </div>
        )}
        <Toggle checked={low} onChange={(v) => update({ low: v ? "1" : null })} label={t("spares.only_short")} />
      </div>

      {list.error && !list.data ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      ) : (
        <div className="panel overflow-clip">
          <ListBox>
            <table className="table">
              <thead>
                <tr>
                  <th>{t("spares.col.part")}</th>
                  <th className="hidden md:table-cell">{t("device.manufacturer")}</th>
                  <th className="hidden md:table-cell">{t("spares.col.number")}</th>
                  <th className="num">{t("spares.col.kept")}</th>
                  <th className="num hidden sm:table-cell">{t("spares.col.fewest")}</th>
                  <th className="hidden xl:table-cell" aria-hidden="true" />
                  <th className="hidden lg:table-cell">{t("spares.col.where")}</th>
                  {operator && <th className="w-[1%]" aria-label={t("spares.col.move")} />}
                </tr>
              </thead>
              <tbody className={`${arrive} ${list.isPlaceholderData ? "opacity-60 transition-opacity" : ""}`}>
                {!list.data && <SkeletonRows rows={6} cols={["", "hidden md:table-cell", "hidden md:table-cell", "num", "num hidden sm:table-cell", { cls: "hidden xl:table-cell", w: 129 }, "hidden lg:table-cell", ...(operator ? [""] : [])]} />}
                {byRoom.map((g) => (
                  <Fragment key={`${g.site}/${g.room}`}>
                    {/* Each room a band of its own over its parts, with its site where rooms share names. */}
                    <tr className="row-group">
                      <th colSpan={cols} scope="rowgroup">
                        {g.room}
                        {manyRooms && <span className="ml-2 font-normal text-ink-3">{g.site}</span>}
                      </th>
                    </tr>
                    {g.parts.map((p) => {
                      const may = mayAt(me, "operator", p);
                      return (
                      <tr
                        key={p.id}
                        className={may ? "cursor-default" : ""}
                        onClick={may ? () => setEditing(p) : undefined}
                        tabIndex={may ? 0 : undefined}
                        onKeyDown={may ? (e) => e.key === "Enter" && e.target === e.currentTarget && setEditing(p) : undefined}
                      >
                        {/* On a narrow window the maker and the number go under the name, and the
                            row grows to hold the two lines; on a wide one each has its column. The
                            lines wrap: held on one, they pushed the buttons past the phone's edge. */}
                        <td className="whitespace-normal max-md:py-2">
                          <span className="block font-medium break-words">{p.name}</span>
                          {(p.manufacturer || p.part_number) && (
                            <span className="block text-xs text-ink-3 md:hidden">
                              {p.manufacturer}
                              {/* The number goes to the next line whole (inline-block) rather than break after a dash
                                  as "EM-" and "64D5R"; one longer than the line still breaks. */}
                              {p.manufacturer && p.part_number && " "}
                              {p.part_number && <span className="mono inline-block max-w-full break-words">{p.part_number}</span>}
                            </span>
                          )}
                        </td>
                        <td className="hidden text-ink-2 md:table-cell">{p.manufacturer}</td>
                        <td className="mono hidden text-ink-2 md:table-cell">{p.part_number}</td>
                        <td className="num max-sm:py-2">
                          {/* Fewer than the fewest to keep: amber, with its word. */}
                          <span className={`inline-flex items-center gap-2 ${p.low ? "text-warn" : ""}`}>
                            {p.low && <span className="dot dot-warn" />}
                            {p.quantity}
                          </span>
                          {/* On one line: the name's column gives way instead (whitespace-normal there). */}
                          {p.low && <span className="block text-xs text-warn sm:hidden">{t("spares.low", { n: p.minimum ?? 0 })}</span>}
                        </td>
                        <td className="num hidden text-ink-2 sm:table-cell">{p.minimum || <span className="text-ink-3">-</span>}</td>
                        <td className="hidden xl:table-cell">
                          <Stock n={p.quantity} least={p.minimum ?? 0} />
                        </td>
                        <td className="hidden break-words text-ink-2 lg:table-cell">{p.location}</td>
                        {operator && !may && <td />}
                        {may && (
                          <td onClick={(e) => e.stopPropagation()}>
                            {/* At least 10 px between the two buttons' edges; on a phone each is its sign alone. */}
                            <span className="flex justify-end gap-2.5">
                              <button className="btn btn-sm btn-icon-phone whitespace-nowrap" disabled={p.quantity === 0} onClick={() => setMoving({ spare: p, way: "take" })} aria-label={t("spares.take_of", { name: p.name })}>
                                <Minus size={14} /> <span className="max-sm:hidden">{t("spares.take")}</span>
                              </button>
                              <button className="btn btn-sm btn-icon-phone whitespace-nowrap" onClick={() => setMoving({ spare: p, way: "put" })} aria-label={t("spares.put_of", { name: p.name })}>
                                <Plus size={14} /> <span className="max-sm:hidden">{t("spares.put")}</span>
                              </button>
                            </span>
                          </td>
                        )}
                      </tr>
                      );
                    })}
                  </Fragment>
                ))}
              </tbody>
            </table>
            {list.data && items.length === 0 && (
              <Empty
                of={filtered ? "search" : "spares"}
                title={filtered ? t("spares.none_match") : t(noneFor(me, "spares.none"))}
                action={
                  // A list the filters left empty is cleared from here, as the other lists are.
                  filtered ? (
                    <button className="btn" onClick={clear}>
                      {t("devices.clear_filters")}
                    </button>
                  ) : (
                    adds && (
                      <button className="btn btn-primary" onClick={() => setAdding(true)}>
                        <Plus size={14} /> {t("spares.add")}
                      </button>
                    )
                  )
                }
              />
            )}
          </ListBox>
        </div>
      )}
      {(adding || editing) && <SpareForm spare={editing ?? undefined} room={mine.some((r) => r.id === room) ? room : 0} rooms={mine} onClose={() => (setAdding(false), setEditing(null))} />}
      {moving && <MoveDialog spare={items.find((p) => p.id === moving.spare.id) ?? moving.spare} way={moving.way} onClose={() => setMoving(null)} />}
    </>
  );
}

// What a change of a spare part has the pages read again.
const touched = ["spares", "overview"];

const shapeOf = (p?: Spare, room = 0): In => ({
  room_id: p?.room_id ?? room,
  name: p?.name ?? "",
  manufacturer: p?.manufacturer ?? "",
  part_number: p?.part_number ?? "",
  quantity: p?.quantity ?? 0,
  minimum: p?.minimum ?? 0,
  location: p?.location ?? "",
  description: p?.description ?? "",
});

// SpareForm adds a spare part to a room, or changes one: also its count, after counting the shelf.
function SpareForm({ spare, room, rooms, onClose }: { spare?: Spare; room: number; rooms: S["Room"][]; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  // A new part goes into the room the list shows, or the only one there is.
  const start = useMemo(() => shapeOf(spare, room || (rooms.length === 1 ? rooms[0]!.id : 0)), [spare, room, rooms]);
  const [f, setF] = useState<In>(start);
  // The rooms may come after the form was opened: the only one there is was left out then, and the
  // part could not be created without a look at a field that seemed to have no other answer.
  useEffect(() => {
    if (!spare && start.room_id) setF((x) => (x.room_id ? x : { ...x, room_id: start.room_id }));
  }, [spare, start]);
  const [deleting, setDeleting] = useState(false);
  const set = <K extends keyof In>(k: K, v: In[K]) => setF((x) => ({ ...x, [k]: v }));
  const state = useSave({
    version: spare?.version,
    form: { start, value: f, set: setF, from: shapeOf as (p: never) => In },
    run: (version, f) => {
      const body: In = { ...f, name: f.name.trim() };
      return spare ? call(api.PUT("/spares/{id}", { params: { path: { id: spare.id } }, body, headers: ifMatch(version) })) : call(api.POST("/spares", { body }));
    },
    done: () => {
      toast(spare ? t("spares.saved", { name: f.name.trim() }) : t("spares.created", { name: f.name.trim() }));
      for (const k of touched) void qc.invalidateQueries({ queryKey: [k] });
      onClose();
    },
    words: (field, code) => {
      if (field === "name" && code === "taken") return t("spares.error.taken");
      if ((field === "quantity" || field === "minimum") && code === "invalid") return t("field.range", { min: 0, max: 1000000 });
      return undefined;
    },
  });
  const fe = state.fe;
  const number = (k: "quantity" | "minimum") => (e: React.ChangeEvent<HTMLInputElement>) => set(k, e.target.value === "" ? 0 : Math.max(0, Math.trunc(Number(e.target.value)) || 0));
  return (
    <EditSheet
      title={spare ? spare.name : t("spares.add")}
      subtitle={spare ? spare.room_name : undefined}
      onClose={onClose}
      dirty={JSON.stringify(f) !== JSON.stringify(start)}
      state={state}
      canSave={f.name.trim() !== "" && f.room_id > 0}
      creating={!spare}
      footerStart={
        spare && (
          <button className="btn btn-quiet btn-danger" onClick={() => setDeleting(true)}>
            <Trash2 size={14} /> {t("action.delete")}
          </button>
        )
      }
    >
      <FormSection>
        <Field label={t("spares.field.room")} error={fe("room_id")} className="col-span-2">
          {(id) => (
            <Combo
              id={id}
              value={f.room_id}
              onChange={(v) => set("room_id", v)}
              invalid={!!fe("room_id")}
              placeholder={t("spares.field.room.choose")}
              options={rooms.map((r) => ({ value: r.id, label: r.name, text: r.name, hint: r.site_name }))}
            />
          )}
        </Field>
        <Field label={t("spares.field.name")} hint={spare ? undefined : t("spares.field.name.hint")} error={fe("name")} className="col-span-2">
          {(id) => <input id={id} className="field" autoFocus={!spare} autoComplete="off" value={f.name} onChange={(e) => set("name", e.target.value)} aria-invalid={!!fe("name")} />}
        </Field>
        <Field label={t("device.manufacturer")} optional error={fe("manufacturer")}>
          {(id) => <input id={id} className="field" value={f.manufacturer ?? ""} onChange={(e) => set("manufacturer", e.target.value)} aria-invalid={!!fe("manufacturer")} />}
        </Field>
        <Field label={t("spares.col.number")} optional error={fe("part_number")}>
          {(id) => <input id={id} className="field mono" spellCheck={false} value={f.part_number ?? ""} onChange={(e) => set("part_number", e.target.value)} aria-invalid={!!fe("part_number")} />}
        </Field>
        <Field label={t("spares.col.kept")} hint={spare ? t("spares.field.kept.hint") : undefined} error={fe("quantity")}>
          {(id) => <input id={id} className="field mono" type="number" min={0} max={1000000} step={1} value={f.quantity} onChange={number("quantity")} aria-invalid={!!fe("quantity")} />}
        </Field>
        <Field label={t("spares.col.fewest")} optional error={fe("minimum")}>
          {(id) => <input id={id} className="field mono" type="number" min={0} max={1000000} step={1} value={f.minimum ?? 0} onChange={number("minimum")} aria-invalid={!!fe("minimum")} />}
        </Field>
        <Field label={t("spares.col.where")} optional hint={t("spares.field.where.hint")} error={fe("location")} className="col-span-2">
          {(id) => <input id={id} className="field" value={f.location ?? ""} onChange={(e) => set("location", e.target.value)} aria-invalid={!!fe("location")} />}
        </Field>
        <Field label={t("device.description")} optional error={fe("description")} className="col-span-2">
          {(id) => <textarea id={id} className="field" rows={2} value={f.description ?? ""} onChange={(e) => set("description", e.target.value)} aria-invalid={!!fe("description")} />}
        </Field>
      </FormSection>
      {spare && <SpareMoves spare={spare.id} />}
      {deleting && spare && (
        <Confirm
          title={t("spares.delete.title", { name: spare.name })}
          body={t("spares.delete.body")}
          action={t("action.delete")}
          onClose={() => setDeleting(false)}
          onConfirm={async () => {
            await call(api.DELETE("/spares/{id}", { params: { path: { id: spare.id } }, headers: ifMatch(spare.version) }));
            toast(t("spares.deleted", { name: spare.name }));
            for (const k of touched) void qc.invalidateQueries({ queryKey: [k] });
            onClose();
          }}
        />
      )}
    </EditSheet>
  );
}

// MoveDialog takes some of a part out, into a device or not, or puts some back: counted from what
// is there when it is saved, so two people who each take one have taken two.
function MoveDialog({ spare, way, onClose }: { spare: Spare; way: "take" | "put"; onClose: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const [count, setCount] = useState("1");
  const [device, setDevice] = useState<{ id: number; name: string } | null>(null);
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  // A part is whole: 2.7 was taken for 2, and two were gone from the shelf's count.
  const n = Number(count);
  const whole = count.trim() !== "" && Number.isInteger(n);
  const most = way === "take" ? Math.min(spare.quantity, 10000) : 10000;
  const good = whole && n >= 1 && n <= 10000 && (way === "put" || n <= spare.quantity);
  const save = async () => {
    setBusy(true);
    setErr(null);
    const body = { count: n, device_id: device?.id ?? null, note: note.trim() };
    try {
      const path = { params: { path: { id: spare.id } }, body };
      await call(way === "take" ? api.POST("/spares/{id}/take", path) : api.POST("/spares/{id}/put", path));
      toast(t(way === "take" ? "spares.taken" : "spares.put_back", { n, name: spare.name }));
      for (const k of touched) void qc.invalidateQueries({ queryKey: [k] });
      onClose();
    } catch (e) {
      setErr(e);
      setBusy(false);
      // Someone else took some meanwhile: how many there are now is what the refusal says.
      void qc.invalidateQueries({ queryKey: ["spares"] });
    }
  };
  // Fewer kept than asked for, when someone took some meanwhile: said at the count.
  const notEnough = err instanceof ApiError && err.problem.fields?.some((f) => f.code === "too_many");
  return (
    <Dialog
      title={t(way === "take" ? "spares.take.title" : "spares.put.title", { name: spare.name })}
      onClose={onClose}
      hold={() => busy}
      actions={
        <>
          <button className="btn" onClick={onClose} disabled={busy}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" onClick={save} disabled={busy || !good}>
            {t(way === "take" ? "spares.take" : "spares.put")}
          </button>
        </>
      }
    >
      {err != null && !notEnough && (
        <div className="mb-4">
          <ErrorNote error={err} />
        </div>
      )}
      <div className="grid gap-4">
        <Field
          label={t("spares.field.count")}
          hint={way === "take" ? t("spares.field.count.kept", { n: spare.quantity }) : undefined}
          error={
            (whole && way === "take" && n > spare.quantity) || (notEnough && n > spare.quantity)
              ? t("spares.error.not_enough", { n: spare.quantity })
              : count.trim() !== "" && !good
                ? t("spares.error.whole", { min: 1, max: Math.max(1, most) })
                : undefined
          }
        >
          {(id) => <input id={id} className="field mono" type="number" min={1} max={way === "take" ? spare.quantity : 10000} step={1} autoFocus value={count} onChange={(e) => setCount(e.target.value)} aria-invalid={!good} />}
        </Field>
        <Field label={t(way === "take" ? "spares.field.into" : "spares.field.from")} optional>
          {(id) => <DevicePicker id={id} value={device?.id ?? null} name={device?.name} clearable onChange={(id, name) => setDevice(id ? { id, name } : null)} />}
        </Field>
        <Field label={t("spares.field.note")} optional>
          {(id) => <input id={id} className="field" maxLength={500} value={note} onChange={(e) => setNote(e.target.value)} />}
        </Field>
      </div>
    </Dialog>
  );
}

// Stock is the tray that a part is kept in: a slot for each that is there, and an empty one in amber for each that is missing
// to the fewest there should be. Where there are more than fit, a slot stands for several.
const SLOTS = 12;
function Stock({ n, least }: { n: number; least: number }) {
  const step = Math.max(1, Math.ceil(Math.max(n, least) / SLOTS));
  // Rounded so that too few never look like enough, and one that is there is seen.
  const have = n < least ? Math.max(Math.min(n, 1), Math.floor(n / step)) : Math.ceil(n / step);
  const want = Math.ceil(least / step);
  return (
    <span data-drawing aria-hidden="true" className="flex w-[129px] gap-[3px]">
      {Array.from({ length: SLOTS }, (_, i) => (
        <span
          key={i}
          className={`h-3 w-2 flex-none ${i < have ? "bg-ink-3" : i < want ? "border border-[var(--warn-dot)]" : "bg-[var(--track)]"}`}
        />
      ))}
    </span>
  );
}
