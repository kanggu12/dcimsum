// The floor plan's front: the server rooms of each site, each drawn small from its racks, with
// how full it is. With no room yet, the page is the form for the first one, beside a drawing of
// the floor as it is typed.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Plus } from "lucide-react";
import { useMemo, useState } from "react";
import { Link } from "react-router";
import { api, call, type S } from "../../api/client";
import { Empty, ErrorNote, Level, PageHead } from "../../components/Bits";
import { HealthDot } from "../../components/Health";
import { SkButton, SkText, SkeletonRooms, useArrive } from "../../components/Skeleton";
import { Combo, Field } from "../../components/Fields";
import { can } from "../../components/Header";
import { useToast } from "../../components/Layer";
import { useT } from "../../i18n";
import { footprint, gridLines } from "../../lib/floor";
import { RoomForm, SiteForm, metres } from "./forms";
import { conditionLight, rackState, statusLight } from "./paint";
import { useNavigateHere } from "../../components/Leave";

export function Rooms({ me }: { me: S["Me"] }) {
  const { t } = useT();
  const sites = useQuery({ queryKey: ["sites"], queryFn: () => call(api.GET("/sites")) });
  const rooms = useQuery({ queryKey: ["rooms"], queryFn: () => call(api.GET("/rooms")) });
  const racks = useQuery({ queryKey: ["racks"], queryFn: () => call(api.GET("/racks")) });
  // What else stands on the floors (walls, columns, cooling, UPS, doors), of all rooms at once:
  // asked for by each card, a site of fifty rooms asked fifty times.
  const objects = useQuery({ queryKey: ["room-objects"], queryFn: () => call(api.GET("/room-objects")) });
  const [siteForm, setSiteForm] = useState<{ site?: S["Site"] } | null>(null);
  const [roomForm, setRoomForm] = useState<{ room?: S["Room"]; siteId?: number } | null>(null);
  // Where it goes once a save or delete is answered: nowhere if the person left meanwhile.
  const nav = useNavigateHere();
  const operator = can(me, "operator");
  // The rooms fade in where their skeleton stood, when the page had to wait for them.
  const arrive = useArrive(!!(sites.data && rooms.data && racks.data));

  const error = sites.data && rooms.data && racks.data ? null : sites.error || rooms.error || racks.error;
  if (error)
    return (
      <>
        <PageHead title={t("nav.plan")} />
        <ErrorNote error={error} retry={() => (sites.refetch(), rooms.refetch(), racks.refetch())} />
      </>
    );
  // Waiting: the title, a block for the counts, the buttons an operator will have, and a site
  // of room cards, so the page stands as it will.
  if (!sites.data || !rooms.data || !racks.data) {
    return (
      <>
        <PageHead
          title={t("nav.plan")}
          facts={<SkText w={240} />}
          actions={
            operator && (
              <>
                <SkButton w={84} />
                <SkButton w={112} />
              </>
            )
          }
        />
        <SkeletonRooms />
      </>
    );
  }

  const byRoom = inRooms(racks.data.items);
  const objectsOf = inRooms(objects.data?.items ?? []);
  const used = racks.data.items.reduce((n, r) => n + r.used_u, 0);
  const total = racks.data.items.reduce((n, r) => n + r.height_u, 0);
  const allRooms = rooms.data.items;

  if (allRooms.length === 0) {
    return (
      <>
        <PageHead title={t("nav.plan")} />
        {operator ? (
          <FirstRoom sites={sites.data.items} onMade={(id) => nav(`/plan/${id}?edit=1`)} />
        ) : (
          <div className="panel">
            <Empty title={t("plan.rooms.none_viewer")} />
          </div>
        )}
      </>
    );
  }

  return (
    <>
      <PageHead
        title={t("nav.plan")}
        facts={
          <>
            <span>{t("plan.rooms.count", { n: allRooms.length })}</span>
            <span>{t("plan.racks.count", { n: racks.data.items.length })}</span>
            {total > 0 && <span>{t("plan.units.share", { pct: Math.round((100 * used) / total) })}</span>}
          </>
        }
        actions={
          operator && (
            <>
              <button className="btn" onClick={() => setSiteForm({})}>
                {t("plan.site.add")}
              </button>
              <button className="btn btn-primary" onClick={() => setRoomForm({})}>
                <Plus size={15} /> {t("plan.room.add")}
              </button>
            </>
          )
        }
      />

      <div className={`flex flex-col gap-8 ${arrive}`}>
        {sites.data.items.map((site) => {
          const list = allRooms.filter((r) => r.site_id === site.id);
          return (
            <section key={site.id} aria-labelledby={`site-${site.id}`}>
              <div className="mb-3 flex flex-wrap items-baseline gap-x-3 gap-y-1">
                <h2 id={`site-${site.id}`}>{site.name}</h2>
                <span className="text-ink-3">{t("plan.rooms.count", { n: list.length })}</span>
                <span className="flex-1" />
                {operator && (
                  // Out by the padding of a button without edges, so that its words end where the
                  // cards and the buttons over them do.
                  <div className="-mr-[9px] flex gap-1">
                    <button className="btn btn-quiet btn-sm" onClick={() => setSiteForm({ site })}>
                      {t("plan.site.edit")}
                    </button>
                    {/* With one site the head's button adds to it; a second one here was the same
                        button twice. With more sites this one adds to its own. */}
                    {sites.data.items.length > 1 && (
                      <button className="btn btn-quiet btn-sm" onClick={() => setRoomForm({ siteId: site.id })}>
                        <Plus size={14} /> {t("plan.room.add")}
                      </button>
                    )}
                  </div>
                )}
              </div>
              {list.length === 0 ? (
                <p className="text-ink-3">{t("plan.site.no_rooms")}</p>
              ) : (
                <ul className={`grid gap-4 ${roomCols(list.length)}`}>
                  {list.map((room) => (
                    <li key={room.id} className="min-w-0">
                      <RoomCard
                        room={room}
                        racks={byRoom.get(room.id) ?? []}
                        objects={objectsOf.get(room.id) ?? []}
                        floor={floorHeight(list.length)}
                        told={list.some((r) => r.description?.trim())}
                        onEdit={operator ? () => setRoomForm({ room }) : undefined}
                      />
                    </li>
                  ))}
                </ul>
              )}
            </section>
          );
        })}
      </div>

      {siteForm && <SiteForm me={me} site={siteForm.site} onClose={() => setSiteForm(null)} />}
      {roomForm && (
        <RoomForm
          me={me}
          room={roomForm.room}
          siteId={roomForm.siteId}
          sites={sites.data.items}
          onClose={() => setRoomForm(null)}
          onSaved={(r) => !roomForm.room && nav(`/plan/${r.id}?edit=1`)}
        />
      )}
    </>
  );
}

// inRooms sorts things into the rooms they stand in.
function inRooms<T extends { room_id: number }>(things: T[]): Map<number, T[]> {
  const out = new Map<number, T[]>();
  for (const x of things) {
    const list = out.get(x.room_id);
    if (list) list.push(x);
    else out.set(x.room_id, [x]);
  }
  return out;
}

// roomCols is the grid of a site's n rooms: no more columns than rooms, so that two rooms are
// not two cards and an empty half on a wide screen.
const roomCols = (n: number) => (n >= 4 ? "sm:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-4" : n === 3 ? "sm:grid-cols-2 xl:grid-cols-3" : n === 2 ? "sm:grid-cols-2" : "");

// floorHeight is how tall a card draws its floor: fewer rooms make wider cards, and a taller
// drawing keeps the floor from being a small shape in a wide strip of desk. Never more than half
// the window's width, for a phone.
const floorHeight = (n: number) => (n === 1 ? "min(280px, 50vw)" : n === 2 ? "min(220px, 50vw)" : 150);

// RoomCard is a room at a glance: its floor drawn small with the racks on it, its name and
// size, and how many of its units are used.
function RoomCard({ room, racks, objects, floor, told, onEdit }: { room: S["Room"]; racks: S["Rack"][]; objects: S["RoomObject"][]; floor: number | string; told: boolean; onEdit?: () => void }) {
  const { t } = useT();
  const used = racks.reduce((n, r) => n + r.used_u, 0);
  const total = racks.reduce((n, r) => n + r.height_u, 0);
  const pct = total ? Math.round((100 * used) / total) : 0;
  return (
    <div className="panel group relative flex h-full flex-col transition-colors duration-150 hover:border-line-2">
      <Link to={`/plan/${room.id}`} className="flex flex-1 flex-col focus-visible:outline-offset-[-2px]" aria-label={room.name}>
        <div className="border-b border-line bg-[var(--desk)] px-4 py-4">
          <Floor room={room} racks={racks} objects={objects} height={floor} />
        </div>
        <div className="flex flex-col gap-2.5 px-4 pt-3 pb-4">
          <div className="flex items-baseline gap-3">
            <span className="min-w-0 flex-1 truncate font-medium" title={room.name}>{room.name}</span>
            <span className="whitespace-nowrap text-ink-3">{t("plan.room.size", { w: metres(room.width_mm), d: metres(room.depth_mm) })}</span>
          </div>
          {/* What the room is for, in one line; the rest of it is in its settings. Every card of a
              site keeps the line when one of them has it, so that their numbers stand level. */}
          {told && <div className="-mt-1.5 h-5 truncate text-ink-2" title={room.description}>{(room.description ?? "").split("\n", 1)[0]}</div>}
          <div className="flex items-center gap-3 text-ink-2">
            <span>{t("plan.racks.count", { n: racks.length })}</span>
            {/* How many of them have something wrong in them, by how bad it is. */}
            <span className="flex flex-1 items-center gap-3 tabular-nums">
              {(["critical", "warning"] as const).map((level) => {
                const n = racks.filter((r) => r.worst_health === level).length;
                return (
                  n > 0 && (
                    <span key={level} className="flex items-center gap-1.5" title={t(`plan.rooms.${level}`, { n })}>
                      <HealthDot state={level} />
                      {n}
                    </span>
                  )
                );
              })}
            </span>
            <span>{total ? `${used} / ${total} U` : ""}</span>
          </div>
          <div className="track flex h-1.5 w-full" role="img" aria-label={t("plan.units.share", { pct })}>
            <Level pct={pct} />
          </div>
        </div>
      </Link>
      {onEdit && (
        <button // Seen when the card is pointed at; always where nothing points (a phone): unseen there,
          // it still took the touches of the card's corner.
          className="btn btn-sm absolute top-2 right-2 opacity-0 transition-opacity duration-150 group-hover:opacity-100 focus-visible:opacity-100 [@media(hover:none)]:opacity-100" onClick={onEdit}>
          {t("action.edit")}
        </button>
      )}
    </div>
  );
}

// Floor draws a room small: the paper with its tiles, what stands on it (walls and columns solid,
// units such as cooling and UPS as light boxes, doors and zones as outlines) and the racks as the
// graphite cabinets they are everywhere else, a planned one dashed, one in trouble (itself or a
// device in it, as on the plan) in its colour.
// It is a picture, not a control.
export function Floor({
  room,
  racks,
  objects = [],
  height,
  tile = true,
}: {
  room: { width_mm: number; depth_mm: number; tile_mm: number };
  racks: S["Rack"][];
  objects?: S["RoomObject"][];
  height: number | string;
  tile?: boolean;
}) {
  const W = room.width_mm;
  const D = room.depth_mm;
  // A thin line on screen whatever the room's size: the viewBox is in millimetres.
  const px = Math.max(W, D) / 300;
  const tiles = tile && W / room.tile_mm < 120 && D / room.tile_mm < 120;
  return (
    <svg viewBox={`${-px} ${-px} ${W + 2 * px} ${D + 2 * px}`} className="mx-auto block w-full" style={{ height }} aria-hidden="true" preserveAspectRatio="xMidYMid meet">
      <rect x={0} y={0} width={W} height={D} style={{ fill: "var(--panel)", stroke: "var(--line-2)", strokeWidth: px }} />
      {tiles && (
        <g style={{ stroke: "var(--line)", strokeWidth: px * 0.7 }}>
          {gridLines(W, room.tile_mm).slice(1, -1).map((x) => (
            <line key={`x${x}`} x1={x} y1={0} x2={x} y2={D} />
          ))}
          {gridLines(D, room.tile_mm).slice(1, -1).map((y) => (
            <line key={`y${y}`} x1={0} y1={y} x2={W} y2={y} />
          ))}
        </g>
      )}
      {objects
        .filter((o) => !["label", "arrow", "sensor"].includes(o.kind))
        .map((o) => {
          const b = footprint({ x: o.x_mm, y: o.y_mm, rotation: o.rotation ?? 0 }, { w: o.w_mm, d: o.d_mm });
          const solid = o.kind === "wall" || o.kind === "column";
          const outline = ["door", "zone", "tile", "tray"].includes(o.kind);
          return (
            <rect
              key={`o${o.id}`}
              x={b.x}
              y={b.y}
              width={b.w}
              height={b.d}
              style={{
                fill: solid ? "var(--ink-3)" : outline ? "none" : "color-mix(in oklab, var(--ink-3) 18%, var(--panel))",
                stroke: solid ? "none" : "var(--ink-3)",
                strokeWidth: px,
                strokeDasharray: o.kind === "zone" || o.kind === "tray" ? `${px * 3} ${px * 2}` : undefined,
              }}
            />
          );
        })}
      {racks.map((r) => {
        const b = footprint({ x: r.x_mm, y: r.y_mm, rotation: r.rotation ?? 0 }, { w: r.width_mm, d: r.depth_mm });
        const state = rackState(r.status, r.worst_status);
        const planned = state === "planned";
        // What is wrong with a device in it first, and then what is not as usual with the rack.
        const how = r.worst_health ? conditionLight[r.worst_health as "critical" | "warning"] : statusLight[state];
        const light = how?.ring ? how.mark : null;
        return (
          <rect
            key={r.id}
            x={b.x}
            y={b.y}
            width={b.w}
            height={b.d}
            style={{
              // Outlined as on the plan: without it the graphite was lost on the dark floor, and
              // the card was an empty black box.
              fill: planned ? "none" : "#262626",
              stroke: light ?? "var(--ink-3)",
              strokeWidth: light ? px * 1.6 : px,
              strokeDasharray: planned ? `${px * 3} ${px * 2}` : undefined,
            }}
          />
        );
      })}
    </svg>
  );
}

// FirstRoom is the page before there is any room: the site and room in one form, and the floor
// drawn from the sizes as they are typed.
function FirstRoom({ sites, onMade }: { sites: S["Site"][]; onMade: (room: number) => void }) {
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
  const ok = (!newSite || !!siteName.trim()) && !!name.trim() && (w ?? 0) >= 1 && (d ?? 0) >= 1 && (tile ?? 0) >= 100;
  const room = useMemo(
    () => ({ width_mm: Math.max(1000, Math.round((w ?? 1) * 1000)), depth_mm: Math.max(1000, Math.round((d ?? 1) * 1000)), tile_mm: Math.max(100, tile ?? 600) }),
    [w, d, tile],
  );
  const make = async () => {
    setBusy(true);
    setErr(null);
    try {
      let site = siteId;
      if (newSite) site = (await call(api.POST("/sites", { body: { name: siteName.trim() } }))).id;
      const r = await call(
        api.POST("/rooms", { body: { site_id: site, name: name.trim(), width_mm: Math.round(w! * 1000), depth_mm: Math.round(d! * 1000), tile_mm: tile! } }),
      );
      qc.invalidateQueries({ queryKey: ["sites"] });
      qc.invalidateQueries({ queryKey: ["rooms"] });
      toast(t("plan.room.created", { name: r.name }));
      onMade(r.id);
    } catch (e) {
      // A site made before the room failed is kept: it is chosen in the form from now on.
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
          <Field label={t("plan.room.width")}>
            {(id) => (
              <div className="with-unit">
                <input id={id} className="field" type="number" min={1} step={0.1} value={w ?? ""} onChange={(e) => setW(e.target.value === "" ? null : Number(e.target.value))} />
                <span className="unit">m</span>
              </div>
            )}
          </Field>
          <Field label={t("plan.room.depth")}>
            {(id) => (
              <div className="with-unit">
                <input id={id} className="field" type="number" min={1} step={0.1} value={d ?? ""} onChange={(e) => setD(e.target.value === "" ? null : Number(e.target.value))} />
                <span className="unit">m</span>
              </div>
            )}
          </Field>
          <Field label={t("plan.room.tile")}>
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
      </form>
    </div>
  );
}
