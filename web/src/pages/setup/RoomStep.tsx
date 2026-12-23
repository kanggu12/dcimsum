// The first server room: a site, a room and rows of racks from a few numbers, drawn as they are
// typed. The room's size follows the racks until somebody types their own. It can be passed over;
// the plan page does the same and more later.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo, useState, type FormEvent } from "react";
import { api, call, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { Field } from "../../components/Fields";
import { useT } from "../../i18n";
import { firstRacks, fits, MOST_EACH, MOST_ROWS, roomFor } from "../../lib/firstplan";
import { Floor } from "../plan/FirstRoom";
import { Foot } from "./Foot";

const TILE = 600;

export function RoomStep({ next, back }: { next: () => void; back: () => void }) {
  const rooms = useQuery({ queryKey: ["rooms"], queryFn: () => call(api.GET("/rooms")) });
  if (rooms.error) return <ErrorNote error={rooms.error} retry={() => rooms.refetch()} />;
  // As high as the form that comes, so that the card does not grow under the pointer.
  if (!rooms.data) return <div className="min-h-[470px]" aria-busy="true" />;
  const room = rooms.data.items[0];
  return room ? <Made room={room} next={next} /> : <NewRoom next={next} back={back} />;
}

// Made is the step for someone who comes back to it: the room is there, and is shown.
function Made({ room, next }: { room: S["Room"]; next: () => void }) {
  const { t } = useT();
  const racks = useQuery({ queryKey: ["racks", { room_id: room.id }], queryFn: () => call(api.GET("/racks", { params: { query: { room_id: room.id } } })) });
  return (
    <div className="flex flex-col gap-4">
      <Picture room={room} racks={racks.data?.items ?? []} />
      <p>
        <span className="font-semibold">{room.name}</span>
        <span className="ml-2 text-ink-2">{t("plan.racks.count", { n: racks.data?.items.length ?? 0 })}</span>
      </p>
      <Foot>
        <button className="btn btn-primary" onClick={next} autoFocus>
          {t("action.next")}
        </button>
      </Foot>
    </div>
  );
}

// Picture is the room from above, on the desk's tone to both edges of the card.
function Picture({ room, racks }: { room: { width_mm: number; depth_mm: number; tile_mm: number }; racks: S["Rack"][] }) {
  return (
    <div className="-mx-6 border-y border-line bg-[var(--desk)] px-6 py-4">
      <div className="h-[150px] sm:h-[190px]">
        <Floor room={room} racks={racks} height="100%" />
      </div>
    </div>
  );
}

// whole reads a whole number out of a field; null while the field is empty. One that is too many
// stays as it was typed, and the line under the fields says how many go.
const whole = (v: string) => (v === "" ? null : Math.min(999, Math.max(0, Math.round(Number(v)) || 0)));
// metres is a size in millimetres as it is typed.
const metres = (mm: number) => String(Math.round(mm / 100) / 10);

function NewRoom({ next, back }: { next: () => void; back: () => void }) {
  const { t } = useT();
  const qc = useQueryClient();
  // Names that do for a first room, to be typed over by someone who has others.
  const [site, setSite] = useState(() => t("plan.site.name.example"));
  const [name, setName] = useState(() => t("plan.room.name.example"));
  const [rows, setRows] = useState<number | null>(2);
  const [each, setEach] = useState<number | null>(6);
  const [height, setHeight] = useState<number | null>(42);
  // The sizes somebody typed; empty while they follow the racks.
  const [own, setOwn] = useState<{ w?: string; d?: string }>({});
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  // What was made before something failed is not made again on the next try.
  const [made, setMade] = useState<{ site?: number; room?: S["Room"] }>({});

  const many = (rows ?? 0) > MOST_ROWS || (each ?? 0) > MOST_EACH;
  const high = (height ?? 0) > 100;
  const plan = { rows: Math.min(MOST_ROWS, rows ?? 0), each: Math.min(MOST_EACH, each ?? 0), height: Math.min(100, height ?? 42) };
  const offered = roomFor(plan);
  const w = own.w === undefined ? offered.w : Math.round(Number(own.w) * 1000);
  const d = own.d === undefined ? offered.d : Math.round(Number(own.d) * 1000);
  const sized = w >= 1000 && d >= 1000 && w <= 1_000_000 && d <= 1_000_000;
  const fit = !sized || fits(plan, { w, d });
  const racks = useMemo(
    () => (sized ? firstRacks({ rows: plan.rows, each: plan.each, height: plan.height }, { w, d, tile: TILE }) : []),
    [sized, plan.rows, plan.each, plan.height, w, d],
  );
  const drawn = { width_mm: sized ? w : offered.w, depth_mm: sized ? d : offered.d, tile_mm: TILE };
  const ok = !!site.trim() && !!name.trim() && sized && fit && !many && !high && (height ?? 0) >= 1;
  const wrong = many ? t("setup.room.most", { rows: MOST_ROWS, each: MOST_EACH }) : high ? t("setup.room.high") : !sized ? t("setup.room.size") : !fit ? t("setup.room.tight") : "";

  const save = async (e: FormEvent) => {
    e.preventDefault();
    if (!ok || busy) return;
    setBusy(true);
    setErr(null);
    const done = { ...made };
    try {
      done.site ??= (await call(api.POST("/sites", { body: { name: site.trim() } }))).id;
      done.room ??= await call(api.POST("/rooms", { body: { site_id: done.site, name: name.trim(), width_mm: w, depth_mm: d, tile_mm: TILE } }));
      const room_id = done.room.id;
      if (racks.length) await call(api.POST("/rooms/{id}/layout", { params: { path: { id: room_id } }, body: { add_racks: racks.map((r) => ({ ...r, room_id })) } }));
      for (const k of ["sites", "rooms", "racks", "overview"]) void qc.invalidateQueries({ queryKey: [k] });
      next();
    } catch (e) {
      setMade(done);
      setErr(e);
      setBusy(false);
    }
  };
  const number = (label: string, value: string | number, set: (v: string) => void, o: { min: number; max: number; step?: number; unit?: string; word?: boolean; invalid?: boolean; disabled?: boolean }, half?: boolean) => (
    <Field label={label} className={half ? "max-sm:col-span-3" : "max-sm:col-span-2"}>
      {(id) => (
        <div className={o.unit ? "with-unit" : undefined}>
          <input id={id} className="field" type="number" min={o.min} max={o.max} step={o.step ?? 1} value={value} disabled={o.disabled} aria-invalid={o.invalid} onChange={(e) => set(e.target.value)} />
          {o.unit && <span className="unit">{o.unit}</span>}
        </div>
      )}
    </Field>
  );
  return (
    <form onSubmit={save} className="flex flex-col gap-4">
      <Picture room={drawn} racks={racks.map((r, i) => ({ ...r, id: i + 1, used_u: 0, status: "active" }) as unknown as S["Rack"])} />
      <div className="grid grid-cols-2 gap-4">
        <Field label={t("plan.site.name")}>
          {(id) => <input id={id} className="field" maxLength={100} value={site} disabled={!!made.site} onChange={(e) => setSite(e.target.value)} />}
        </Field>
        <Field label={t("plan.room.name")}>
          {(id) => <input id={id} className="field" maxLength={100} autoFocus value={name} disabled={!!made.room} onFocus={(e) => e.target.select()} onChange={(e) => setName(e.target.value)} />}
        </Field>
      </div>
      {/* On a phone the racks two in a row and the sizes three: in threes the last row was one short, and
          the longest label took two lines. */}
      <div className="grid grid-cols-6 items-end gap-4 sm:grid-cols-5">
        {number(t("setup.room.rows"), rows ?? "", (v) => setRows(whole(v)), { min: 0, max: MOST_ROWS, invalid: !fit || (rows ?? 0) > MOST_ROWS }, true)}
        {number(t("setup.room.each"), each ?? "", (v) => setEach(whole(v)), { min: 0, max: MOST_EACH, invalid: !fit || (each ?? 0) > MOST_EACH }, true)}
        {number(t("plan.rack.height"), height ?? "", (v) => setHeight(whole(v)), { min: 1, max: 100, unit: "U", invalid: high })}
        {number(t("plan.room.width"), own.w ?? metres(offered.w), (v) => setOwn({ ...own, w: v }), { min: 1, max: 1000, step: 0.1, unit: "m", disabled: !!made.room, invalid: !fit })}
        {number(t("plan.room.depth"), own.d ?? metres(offered.d), (v) => setOwn({ ...own, d: v }), { min: 1, max: 1000, step: 0.1, unit: "m", disabled: !!made.room, invalid: !fit })}
      </div>
      {/* One line under the numbers, always there: how many racks, or what does not go. */}
      <p className={wrong ? "text-bad" : "text-ink-3"} role={wrong ? "alert" : undefined}>
        {wrong || (racks.length ? t("setup.room.sum", { n: racks.length }) : t("setup.room.none"))}
      </p>
      {err != null && <ErrorNote error={err} />}
      {/* Until something was made: with a site there, the example has no place any more. */}
      <Foot back={made.site ? undefined : back} busy={busy}>
        <button type="button" className="btn btn-quiet" disabled={busy} onClick={next}>
          {t("setup.skip")}
        </button>
        <button className="btn btn-primary" disabled={!ok || busy}>
          {t("setup.room.make")}
        </button>
      </Foot>
    </form>
  );
}
