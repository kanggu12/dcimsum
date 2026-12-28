// A room drawn small, and the form for the first one: what the plan's front and an empty overview
// begin with.
import { useQueryClient } from "@tanstack/react-query";
import { useMemo, useState, type ReactNode } from "react";
import { api, call, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { Combo, Field } from "../../components/Fields";
import { useToast } from "../../components/Layer";
import { useT } from "../../i18n";
import { footprint } from "../../lib/floor";
import { conditionLight, rackState, rackTrouble } from "./paint";

// Cabinet is a rack in its own frame, in the grey the plan gives one too small for its devices (RackTop.tsx), with its edge
// drawn: in the black of an empty bay it could not be told from the floor of the dark theme.
const Cabinet = ({ w, d, px }: { w: number; d: number; px: number }) => (
  <rect x={-w / 2} y={-d / 2} width={w} height={d} style={{ fill: "var(--face)", stroke: "var(--rim)", strokeWidth: px * 1.2 }} />
);

// Floor draws a room small, as its plan draws it: the walls round the floor, open where a door is,
// the corners of the tiles, what stands on it, and the racks as the cabinets they are everywhere
// else, filled from the front as far as their units are used, in the colour of what is wrong in
// them; a planned one is dashed. It is a picture, not a control.
export function Floor({
  room,
  racks,
  objects = [],
  height,
  tile = true,
  marks,
}: {
  room: { width_mm: number; depth_mm: number; tile_mm: number };
  racks: S["Rack"][];
  objects?: S["RoomObject"][];
  height: number | string;
  tile?: boolean;
  // marks are what a failure of power does to each rack (the power page): one that goes dark is
  // filled red and crossed, one left on one way is filled yellow over its front half, as one of
  // its two ways is left. With marks the racks say nothing else.
  marks?: ReadonlyMap<number, "dark" | "one_way">;
}) {
  const W = room.width_mm;
  const D = room.depth_mm;
  // A thin line on screen whatever the room's size: the viewBox is in millimetres.
  const px = Math.max(W, D) / 300;
  const wall = px * 4.5;
  const walled = { fill: "color-mix(in oklab, var(--hatch) 40%, var(--wall-in))", stroke: "var(--face-line)", strokeWidth: px * 0.8 };
  // Where tiles meet, every second or third one in a big hall: as many as can still be told apart.
  const step = room.tile_mm * Math.max(1, Math.ceil(Math.max(W, D) / room.tile_mm / 34));
  const joints = useMemo(() => {
    let d = "";
    const a = px * 1.6;
    for (let x = step; x < W - 1; x += step) for (let y = step; y < D - 1; y += step) d += `M${x - a} ${y}h${2 * a}M${x} ${y - a}v${2 * a}`;
    return d;
  }, [W, D, step, px]);
  return (
    <svg viewBox={`${-wall} ${-wall} ${W + 2 * wall} ${D + 2 * wall}`} className="mx-auto block w-full" style={{ height }} aria-hidden="true" preserveAspectRatio="xMidYMid meet">
      {/* The wall as the plan has it, between the lines of its two faces; its hatching would be a grey at this size. */}
      <rect x={-wall + px / 2} y={-wall + px / 2} width={W + 2 * wall - px} height={D + 2 * wall - px} style={walled} />
      <rect x={0} y={0} width={W} height={D} style={{ fill: "var(--floor)", stroke: walled.stroke, strokeWidth: walled.strokeWidth }} />
      {tile && <path d={joints} style={{ stroke: "color-mix(in oklab, var(--ink) 24%, var(--floor))", strokeWidth: px * 0.7, fill: "none" }} />}
      {objects
        .filter((o) => !["label", "arrow", "sensor"].includes(o.kind))
        .map((o) => {
          const b = footprint({ x: o.x_mm, y: o.y_mm, rotation: o.rotation ?? 0 }, { w: o.w_mm, d: o.d_mm });
          // A door is the gap in the wall it stands in.
          if (o.kind === "door") {
            const near = 60;
            const gap = b.y + b.d >= D - near ? { x: b.x, y: D, w: b.w, d: wall } : b.y <= near ? { x: b.x, y: -wall, w: b.w, d: wall } : b.x <= near ? { x: -wall, y: b.y, w: wall, d: b.d } : b.x + b.w >= W - near ? { x: W, y: b.y, w: wall, d: b.d } : null;
            if (gap) {
              // Open through both faces, with the ends of the wall at either side.
              const level = gap.d === wall;
              const [x, y, r, f] = [gap.x, gap.y, gap.x + gap.w, gap.y + gap.d];
              return (
                <g key={`o${o.id}`}>
                  <rect x={level ? x : x - px} y={level ? y - px : y} width={gap.w + (level ? 0 : 2 * px)} height={gap.d + (level ? 2 * px : 0)} style={{ fill: "var(--floor)" }} />
                  <path d={level ? `M${x} ${y}V${f}M${r} ${y}V${f}` : `M${x} ${y}H${r}M${x} ${f}H${r}`} style={{ stroke: walled.stroke, strokeWidth: walled.strokeWidth }} />
                </g>
              );
            }
          }
          const solid = o.kind === "wall" || o.kind === "column";
          const outline = ["door", "zone", "tile", "tray"].includes(o.kind);
          const fans = o.kind === "cooling" ? Math.max(1, Math.min(6, Math.round(Math.max(b.w, b.d) / (Math.min(b.w, b.d) * 0.95)))) : 0;
          return (
            <g key={`o${o.id}`}>
              <rect
                x={b.x}
                y={b.y}
                width={b.w}
                height={b.d}
                style={{
                  fill: o.kind === "wall" ? walled.fill : solid ? "var(--mass)" : outline ? "none" : "color-mix(in oklab, var(--ink-3) 18%, var(--floor))",
                  stroke: o.kind === "wall" ? walled.stroke : solid ? "none" : "var(--ink-3)",
                  strokeWidth: o.kind === "wall" ? walled.strokeWidth : px * 0.8,
                  strokeDasharray: o.kind === "zone" || o.kind === "tray" ? `${px * 3} ${px * 2}` : undefined,
                }}
              />
              {Array.from({ length: fans }, (_, n) => {
                const at = (n + 0.5) / fans;
                const r = Math.min(Math.min(b.w, b.d) * 0.34, (Math.max(b.w, b.d) / fans) * 0.4);
                return <circle key={n} cx={b.w >= b.d ? b.x + b.w * at : b.x + b.w / 2} cy={b.w >= b.d ? b.y + b.d / 2 : b.y + b.d * at} r={r} style={{ fill: "none", stroke: "var(--ink-3)", strokeWidth: px * 0.8 }} />;
              })}
            </g>
          );
        })}
      {racks.map((r) => {
        const turn = r.rotation ?? 0;
        const b = footprint({ x: r.x_mm, y: r.y_mm, rotation: turn }, { w: r.width_mm, d: r.depth_mm });
        if (rackState(r.status, r.worst_status) === "planned")
          return <rect key={r.id} x={b.x} y={b.y} width={b.w} height={b.d} style={{ fill: "none", stroke: "var(--ink-3)", strokeWidth: px, strokeDasharray: `${px * 3} ${px * 2}` }} />;
        const trouble = rackTrouble(r);
        const light = (trouble && conditionLight[trouble].mark) || "var(--fine)";
        // Turned as it stands: its front is at the foot of its own frame.
        const [w, d] = [r.width_mm - px, r.depth_mm - px];
        if (marks) {
          const m = marks.get(r.id);
          return (
            <g key={r.id} className="cabinet" transform={`translate(${b.x + b.w / 2} ${b.y + b.d / 2}) rotate(${turn})`}>
              <Cabinet w={w} d={d} px={px} />
              {m === "dark" && (
                <>
                  <rect x={-w / 2} y={-d / 2} width={w} height={d} style={{ fill: "var(--bad-dot)" }} />
                  <path d={`M${-w / 2} ${-d / 2}L${w / 2} ${d / 2}M${w / 2} ${-d / 2}L${-w / 2} ${d / 2}`} style={{ stroke: "#0e0e0e", strokeWidth: px }} />
                </>
              )}
              {m === "one_way" && <rect x={-w / 2} y={0} width={w} height={d / 2} style={{ fill: "var(--warn-dot)" }} />}
            </g>
          );
        }
        const full = r.height_u ? Math.min(1, r.used_u / r.height_u) * d : 0;
        return (
          <g key={r.id} className="cabinet" transform={`translate(${b.x + b.w / 2} ${b.y + b.d / 2}) rotate(${turn})`}>
            <Cabinet w={w} d={d} px={px} />
            {full > 0 && <rect x={-w / 2} y={d / 2 - full} width={w} height={full} style={{ fill: light }} />}
          </g>
        );
      })}
    </svg>
  );
}

// FirstRoom is the page before there is any room: the site and room in one form, and the floor
// drawn from the sizes as they are typed. also is what else one may begin with, under the form.
export function FirstRoom({ sites, also, onMade }: { sites: S["Site"][]; also?: ReactNode; onMade: (room: number) => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const [siteId, setSiteId] = useState<number>(sites[0]?.id ?? 0);
  const [siteName, setSiteName] = useState("");
  const [name, setName] = useState("");
  const [w, setW] = useState<number | null>(12);
  const [d, setD] = useState<number | null>(9);
  const [tile, setTile] = useState<number | null>(600);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const newSite = siteId === 0;
  const fits = (m: number | null) => m !== null && m >= 1 && m <= 1000;
  const wrong = { w: w !== null && !fits(w), d: d !== null && !fits(d), tile: tile !== null && !(tile >= 100 && tile <= 5000) };
  const ok = (!newSite || !!siteName.trim()) && !!name.trim() && fits(w) && fits(d) && tile !== null && !wrong.tile;
  const room = useMemo(
    // Twelve thousand metres typed for millimetres are not drawn: a floor of a hundred million tiles.
    () => {
      const side = (m: number | null) => Math.round(Math.min(1000, Math.max(1, m ?? 1)) * 1000);
      return { width_mm: side(w), depth_mm: side(d), tile_mm: Math.min(5000, Math.max(100, tile ?? 600)) };
    },
    [w, d, tile],
  );
  const make = async () => {
    setBusy(true);
    setErr(null);
    try {
      let site = siteId;
      if (newSite) {
        const made = await call(api.POST("/sites", { body: { name: siteName.trim() } }));
        // Kept when the room then fails: it is the one chosen in the form from now on.
        qc.setQueryData<{ items: S["Site"][] }>(["sites"], (l) => l && { ...l, items: [...l.items, made] });
        setSiteId((site = made.id));
      }
      const r = await call(
        api.POST("/rooms", { body: { site_id: site, name: name.trim(), width_mm: Math.round(w! * 1000), depth_mm: Math.round(d! * 1000), tile_mm: tile! } }),
      );
      qc.invalidateQueries({ queryKey: ["sites"] });
      qc.invalidateQueries({ queryKey: ["rooms"] });
      toast(t("plan.room.created", { name: r.name }));
      onMade(r.id);
    } catch (e) {
      qc.invalidateQueries({ queryKey: ["sites"] });
      setErr(e);
    } finally {
      setBusy(false);
    }
  };
  const cols = Math.ceil(room.width_mm / room.tile_mm);
  const rows = Math.ceil(room.depth_mm / room.tile_mm);
  return (
    <div className="panel grid overflow-hidden lg:grid-cols-[minmax(0,1.25fr)_minmax(340px,1fr)]">
      {/* The preview is small on a phone, so the form starts on the first screen. */}
      <div className="flex flex-col justify-center gap-3 border-b border-line bg-[var(--desk)] px-6 py-6 lg:border-r lg:border-b-0">
        <div className="h-[150px] sm:h-[300px]">
          <Floor room={room} racks={[]} height="100%" />
        </div>
        <p className="text-center text-ink-3">{t("plan.first.tiles", { cols, rows, tile: room.tile_mm })}</p>
      </div>
      <form
        className="flex flex-col gap-4 px-6 py-6"
        onSubmit={(e) => {
          e.preventDefault();
          if (ok && !busy) make();
        }}
      >
        <div>
          <h2>{t("plan.first.title")}</h2>
          <p className="mt-1 text-ink-2">{t("plan.first.body")}</p>
        </div>
        {err != null && <ErrorNote error={err} />}
        {sites.length > 0 && (
          <Field label={t("plan.room.site")}>
            {(id) => (
              <Combo
                id={id}
                value={siteId}
                onChange={setSiteId}
                options={[...sites.map((s) => ({ value: s.id, label: s.name })), { value: 0, label: t("plan.first.new_site") }]}
              />
            )}
          </Field>
        )}
        {newSite && (
          <Field label={t("plan.site.name")}>
            {(id) => <input id={id} className="field" autoFocus value={siteName} placeholder={t("plan.site.name.example")} onChange={(e) => setSiteName(e.target.value)} />}
          </Field>
        )}
        <Field label={t("plan.room.name")}>
          {(id) => <input id={id} className="field" autoFocus={!newSite} value={name} placeholder={t("plan.room.name.example")} onChange={(e) => setName(e.target.value)} />}
        </Field>
        <div className="grid grid-cols-3 gap-3">
          <Field label={t("plan.room.width")} error={wrong.w ? t("plan.error.room_size") : undefined}>
            {(id) => (
              <div className="with-unit">
                <input id={id} className="field" type="number" min={1} step={0.1} value={w ?? ""} onChange={(e) => setW(e.target.value === "" ? null : Number(e.target.value))} />
                <span className="unit">m</span>
              </div>
            )}
          </Field>
          <Field label={t("plan.room.depth")} error={wrong.d ? t("plan.error.room_size") : undefined}>
            {(id) => (
              <div className="with-unit">
                <input id={id} className="field" type="number" min={1} step={0.1} value={d ?? ""} onChange={(e) => setD(e.target.value === "" ? null : Number(e.target.value))} />
                <span className="unit">m</span>
              </div>
            )}
          </Field>
          <Field label={t("plan.room.tile")} error={wrong.tile ? t("field.range", { min: 100, max: 5000 }) : undefined}>
            {(id) => (
              <div className="with-unit">
                <input id={id} className="field" type="number" min={100} step={10} value={tile ?? ""} onChange={(e) => setTile(e.target.value === "" ? null : Number(e.target.value))} />
                <span className="unit">mm</span>
              </div>
            )}
          </Field>
        </div>
        <div className="mt-2">
          <button className="btn btn-primary" disabled={!ok || busy}>
            {busy ? t("action.saving") : t("plan.first.make")}
          </button>
        </div>
        {also && <div className="border-t border-line pt-4">{also}</div>}
      </form>
    </div>
  );
}
