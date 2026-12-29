// The first server room: a site, a room and rows of racks from a few numbers, drawn as they are
// typed with their lengths, as the plan has them. The room's size follows the racks until somebody types their own. It can be passed over;
// the plan page does the same and more later.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo, useState, type FormEvent } from "react";
import { api, call, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { Field } from "../../components/Fields";
import { useT } from "../../i18n";
import { firstRacks, fits, MOST_EACH, MOST_ROWS, roomFor } from "../../lib/firstplan";
import { Blueprint } from "./Blueprint";
import { Foot, Unread, unread } from "./Foot";
import { Split } from "./Split";

const TILE = 600;

// over passes the step by. done is whether it was gone through before.
export function RoomStep({ done, next, over, back }: { done: boolean; next: () => void; over: () => void; back: () => void }) {
  const rooms = useQuery({ queryKey: ["rooms"], queryFn: () => call(api.GET("/rooms")) });
  const racks = useQuery({ queryKey: ["racks", {}], queryFn: () => call(api.GET("/racks")) });
  // While it is being made the form stays, though the room is there before its racks are.
  const [making, setMaking] = useState(false);
  const failed = unread([rooms, racks]);
  if (failed) return <Unread of={failed} back={back} over={over} />;
  // As high as the form that comes, so that the card does not grow under the pointer.
  if (!rooms.data || !racks.data) return <div className="min-h-[470px]" aria-busy="true" />;
  const room = rooms.data.items[0];
  const mine = racks.data.items.filter((r) => r.room_id === room?.id);
  // A room without racks is one whose making was cut short, or that was wanted so: its racks can still be put in.
  return room && mine.length && !making ? <Made room={room} racks={mine} next={next} /> : <NewRoom room={room} rows={room && done ? 0 : 2} busy={making} setBusy={setMaking} next={next} over={over} back={back} />;
}

// Made is the step for someone who comes back to it: the room is there, and is shown.
function Made({ room, racks, next }: { room: S["Room"]; racks: S["Rack"][]; next: () => void }) {
  const { t } = useT();
  const metres = (mm: number) => `${mm / 1000} m`;
  return (
    <div className="flex flex-col gap-4">
      <Split picture={<Blueprint className="flex-1" room={room} racks={racks} />}>
        <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-6 gap-y-2.5">
          <dt className="text-ink-3">{t("plan.site.name")}</dt>
          <dd className="truncate">{room.site_name}</dd>
          <dt className="text-ink-3">{t("plan.room.name")}</dt>
          <dd className="truncate">{room.name}</dd>
          <dt className="text-ink-3">{t("nav.racks")}</dt>
          <dd>{t("plan.racks.count", { n: racks.length })}</dd>
          <dt className="text-ink-3">{t("setup.room.size.short")}</dt>
          <dd className="tabular-nums">
            {metres(room.width_mm)} × {metres(room.depth_mm)}
          </dd>
        </dl>
      </Split>
      <Foot>
        <button className="btn btn-primary" onClick={next} autoFocus>
          {t("action.next")}
        </button>
      </Foot>
    </div>
  );
}

// whole reads a whole number out of a field; null while the field is empty. One that is too many
// stays as it was typed, and the line under the fields says how many go.
const whole = (v: string) => (v === "" ? null : Math.min(999, Math.max(0, Math.round(Number(v)) || 0)));
// metres is a size in millimetres as it is typed.
const metres = (mm: number) => String(Math.round(mm / 100) / 10);

// room is one that is there already without a rack: only its racks are to be made. rows is how many are offered: none where
// the room was wanted without.
function NewRoom({ room: there, rows: offer, busy, setBusy, next, over, back }: { room?: S["Room"]; rows: number; busy: boolean; setBusy: (on: boolean) => void; next: () => void; over: () => void; back: () => void }) {
  const { t } = useT();
  const qc = useQueryClient();
  // Names that do for a first room, to be typed over by someone who has others.
  const [site, setSite] = useState(() => t("plan.site.name.example"));
  const [name, setName] = useState(() => t("plan.room.name.example"));
  const [rows, setRows] = useState<number | null>(offer);
  const [each, setEach] = useState<number | null>(6);
  const [height, setHeight] = useState<number | null>(42);
  const [first, setFirst] = useState("A01");
  // The sizes somebody typed; empty while they follow the racks.
  const [own, setOwn] = useState<{ w?: string; d?: string }>({});
  const [err, setErr] = useState<unknown>(null);
  // What was made before something failed is not made again on the next try.
  const [made, setMade] = useState<{ site?: number; room?: S["Room"] }>({});
  // The room as it is, however it came to be known: made here, found when the step was opened, or made on another page.
  const room = made.room ?? there;

  const many = (rows ?? 0) > MOST_ROWS || (each ?? 0) > MOST_EACH;
  const high = (height ?? 0) > 100;
  const plan = { rows: Math.min(MOST_ROWS, rows ?? 0), each: Math.min(MOST_EACH, each ?? 0), height: Math.min(100, height ?? 42) };
  const offered = roomFor(plan);
  const w = room ? room.width_mm : own.w === undefined ? offered.w : Math.round(Number(own.w) * 1000);
  const d = room ? room.depth_mm : own.d === undefined ? offered.d : Math.round(Number(own.d) * 1000);
  const sized = w >= 1000 && d >= 1000 && w <= 1_000_000 && d <= 1_000_000;
  const fit = !sized || fits(plan, { w, d });
  const racks = useMemo(
    () => (sized ? firstRacks({ rows: plan.rows, each: plan.each, height: plan.height, first }, { w, d, tile: TILE }) : []),
    [sized, plan.rows, plan.each, plan.height, first, w, d],
  );
  const drawnRacks = useMemo(() => racks.map((r) => ({ ...r, width_mm: r.width_mm ?? 0, depth_mm: r.depth_mm ?? 0 })), [racks]);
  const drawn = { width_mm: sized ? w : offered.w, depth_mm: sized ? d : offered.d, tile_mm: TILE };
  const ok = (!!room || (!!site.trim() && !!name.trim())) && sized && fit && !many && !high && (height ?? 0) >= 1;
  const wrong = many ? t("setup.room.most", { rows: MOST_ROWS, each: MOST_EACH }) : high ? t("setup.room.high") : !sized ? t("setup.room.size") : !fit ? t("setup.room.tight") : "";

  const reread = () => Promise.all(["sites", "rooms", "racks", "overview"].map((k) => qc.invalidateQueries({ queryKey: [k] })));
  const save = async (e: FormEvent) => {
    e.preventDefault();
    if (!ok || busy) return;
    setBusy(true);
    setErr(null);
    const done = { site: made.site ?? room?.site_id, room };
    try {
      // What is there of these names is what an earlier try has made, when it was cut short or its answer was lost.
      done.site ??= (await call(api.GET("/sites"))).items.find((s) => s.name.toLowerCase() === site.trim().toLowerCase())?.id;
      done.site ??= (await call(api.POST("/sites", { body: { name: site.trim() } }))).id;
      if (!done.room) {
        done.room = (await call(api.GET("/rooms"))).items.find((r) => r.site_id === done.site && r.name.toLowerCase() === name.trim().toLowerCase());
        // Of another size than the one drawn here it is shown first: racks laid out for this one would stand outside its walls.
        if (done.room && racks.length && (done.room.width_mm !== w || done.room.depth_mm !== d)) {
          setMade(done);
          await reread();
          setBusy(false);
          return;
        }
      }
      done.room ??= await call(api.POST("/rooms", { body: { site_id: done.site, name: name.trim(), width_mm: w, depth_mm: d, tile_mm: TILE } }));
      const room_id = done.room.id;
      const stand = (await call(api.GET("/racks"))).items.some((r) => r.room_id === room_id);
      if (racks.length && !stand) await call(api.POST("/rooms/{id}/layout", { params: { path: { id: room_id } }, body: { add_racks: racks.map((r) => ({ ...r, room_id })) } }));
      // With the room and its racks known before the next step, which feeds them.
      await reread();
      next();
    } catch (e) {
      setMade(done);
      setErr(e);
      // The other steps go by what there is, and so does this one when it is opened again: nobody goes on before it is known.
      await reread();
      setBusy(false);
    }
  };
  const number = (label: string, value: string | number, set: (v: string) => void, o: { min: number; max: number; step?: number; unit?: string; invalid?: boolean; disabled?: boolean; focus?: boolean }) => (
    <Field label={label}>
      {(id) => (
        <div className={o.unit ? "with-unit" : undefined}>
          <input id={id} className="field" type="number" autoFocus={o.focus} min={o.min} max={o.max} step={o.step ?? 1} value={value} disabled={o.disabled} aria-invalid={o.invalid} onChange={(e) => set(e.target.value)} />
          {o.unit && <span className="unit">{o.unit}</span>}
        </div>
      )}
    </Field>
  );
  const text = (label: string, value: string, set: (v: string) => void, o: { most: number; disabled?: boolean; focus?: boolean; mono?: boolean }) => (
    <Field label={label}>
      {(id) => <input id={id} className={`field ${o.mono ? "mono" : ""}`} maxLength={o.most} autoComplete="off" autoFocus={o.focus} value={value} disabled={o.disabled} onFocus={(e) => e.target.select()} onChange={(e) => set(e.target.value)} />}
    </Field>
  );
  return (
    <form onSubmit={save} className="flex flex-col gap-4">
      <Split picture={<Blueprint className="flex-1" room={drawn} racks={drawnRacks} />}>
        <div className="grid grid-cols-2 items-end gap-4">
          {text(t("plan.site.name"), room?.site_name ?? site, setSite, { most: 100, disabled: !!room || !!made.site })}
          {text(t("plan.room.name"), room?.name ?? name, setName, { most: 100, disabled: !!room, focus: !room })}
          {number(t("setup.room.rows"), rows ?? "", (v) => setRows(whole(v)), { min: 0, max: MOST_ROWS, invalid: !fit || (rows ?? 0) > MOST_ROWS, focus: !!room })}
          {number(t("setup.room.each"), each ?? "", (v) => setEach(whole(v)), { min: 0, max: MOST_EACH, invalid: !fit || (each ?? 0) > MOST_EACH })}
          {text(t("setup.room.first"), first, setFirst, { most: 40, mono: true })}
          {number(t("plan.rack.height"), height ?? "", (v) => setHeight(whole(v)), { min: 1, max: 100, unit: "U", invalid: high })}
          {number(t("plan.room.width"), room ? metres(room.width_mm) : (own.w ?? metres(offered.w)), (v) => setOwn({ ...own, w: v }), { min: 1, max: 1000, step: 0.1, unit: "m", disabled: !!room, invalid: !fit })}
          {number(t("plan.room.depth"), room ? metres(room.depth_mm) : (own.d ?? metres(offered.d)), (v) => setOwn({ ...own, d: v }), { min: 1, max: 1000, step: 0.1, unit: "m", disabled: !!room, invalid: !fit })}
        </div>
        {/* Under the numbers, always there: how many racks, or what does not go. */}
        <p className={`mt-4 min-h-10 text-balance ${wrong ? "text-bad" : "text-ink-3"}`} role={wrong ? "alert" : undefined}>
          {wrong || (racks.length ? t("setup.room.sum", { n: racks.length, first: racks[0]!.name, last: racks.at(-1)!.name }) : t("setup.room.none"))}
        </p>
        {err != null && (
          <div className="mt-2">
            <ErrorNote error={err} />
          </div>
        )}
      </Split>
      {/* Until something was made: with a site there, the example has no place any more. */}
      <Foot back={room || made.site ? undefined : back} busy={busy}>
        <button type="button" className="btn btn-quiet" disabled={busy} onClick={over}>
          {t("setup.skip")}
        </button>
        <button className="btn btn-primary" disabled={!ok || busy}>
          {/* In a room that is there only the racks are still to come. */}
          {t(!room ? "setup.room.make" : plan.rows && plan.each ? "setup.room.make.racks" : "action.next")}
        </button>
      </Foot>
    </form>
  );
}
