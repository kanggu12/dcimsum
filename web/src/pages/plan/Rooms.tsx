// The floor plan's front: the server rooms of each site, each drawn small from its racks, with
// how full it is. With no room yet, the page is the form for the first one, beside a drawing of
// the floor as it is typed.
import { useQuery } from "@tanstack/react-query";
import { Plus } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router";
import { ask } from "../../api/ask";
import { api, call, ifMatch, type S } from "../../api/client";
import { Empty, ErrorNote, Level, PageHead } from "../../components/Bits";
import { Fact, OfWhole } from "../../components/Emphasis";
import { HealthDot } from "../../components/Health";
import { SkButton, SkText, SkeletonRooms, useArrive } from "../../components/Skeleton";
import { Prose } from "../../components/Prose";
import { useTicks } from "../../components/ticks";
import { useT } from "../../i18n";
import { RoomForm, SiteForm } from "./forms";
import { rackTrouble } from "./paint";
import { useNavigateHere } from "../../components/Leave";
import { FirstRoom, Floor } from "./FirstRoom";
import { metres } from "../../lib/floor";
import { everywhere, mayAt, noneFor } from "../../lib/where";
import { firstLine, plain } from "../../lib/markdown";

// What people wrote about a site, under its name.
function SiteNotes({ site, may }: { site: S["Site"]; may: boolean }) {
  type Sites = { items: S["Site"][] };
  const one = (was: Sites, change: Partial<S["Site"]>) => ({ ...was, items: was.items.map((x) => (x.id === site.id ? { ...x, ...change } : x)) });
  const tick = useTicks<Sites, { description: string }>(
    ask.sites().queryKey,
    async (now, { description }) => one(now, await call(api.PUT("/sites/{id}", { params: { path: { id: site.id } }, body: { name: site.name, description }, headers: ifMatch(now.items.find((x) => x.id === site.id)!.version) }))),
    ["rooms"],
    one,
    (was, now) => one(was, { version: now.items.find((x) => x.id === site.id)!.version }),
  );
  return <Prose className="mb-4 max-w-[900px]" text={site.description!} onChange={may ? (description) => tick({ description }) : undefined} />;
}

export function Rooms({ me }: { me: S["Me"] }) {
  const { t } = useT();
  const sites = useQuery(ask.sites());
  const rooms = useQuery(ask.rooms());
  const racks = useQuery(ask.racks());
  // What else stands on the floors (walls, columns, cooling, UPS, doors), of all rooms at once:
  // asked for by each card, a site of fifty rooms asked fifty times.
  const objects = useQuery(ask.objects());
  const [siteForm, setSiteForm] = useState<{ site?: S["Site"] } | null>(null);
  const [roomForm, setRoomForm] = useState<{ room?: S["Room"]; siteId?: number } | null>(null);
  // Where it goes once a save or delete is answered: nowhere if the person left meanwhile.
  const nav = useNavigateHere();
  // A site is of nobody's place, and a room of a site.
  const operator = everywhere(me, "operator");
  const adds = operator || me.where.sites.some((x) => x.role === "operator");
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
            adds && (
              <>
                {operator && <SkButton w={84} />}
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
            <Empty of="plan" title={t(noneFor(me, "plan.rooms.none_viewer"))} />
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
            <Fact of="plan.rooms.count" with={{ n: allRooms.length }} />
            <Fact of="plan.racks.count" with={{ n: racks.data.items.length }} />
            {total > 0 && <Fact of="plan.units.share" with={{ pct: Math.round((100 * used) / total) }} />}
          </>
        }
        actions={
          adds && (
            <>
              {operator && (
                <button className="btn" onClick={() => setSiteForm({})}>
                  {t("plan.site.add")}
                </button>
              )}
              <button className="btn btn-primary" onClick={() => setRoomForm({})}>
                <Plus size={14} /> {t("plan.room.add")}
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
                <h2 id={`site-${site.id}`} className="max-w-full [overflow-wrap:anywhere]">{site.name}</h2>
                <span className="text-ink-3">{t("plan.rooms.count", { n: list.length })}</span>
                <span className="flex-1" />
                {mayAt(me, "operator", { site_id: site.id }) && (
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
              {site.description?.trim() && <SiteNotes site={site} may={mayAt(me, "operator", { site_id: site.id })} />}
              {list.length === 0 ? (
                <p className="text-ink-3">{t("plan.site.no_rooms")}</p>
              ) : (
                <ul data-flow className={`grid gap-4 ${roomCols(list.length)}`}>
                  {list.map((room) => (
                    <li key={room.id} className="min-w-0">
                      <RoomCard
                        room={room}
                        racks={byRoom.get(room.id) ?? []}
                        objects={objectsOf.get(room.id) ?? []}
                        floor={floorHeight(list.length)}
                        told={list.some((r) => r.description?.trim())}
                        onEdit={mayAt(me, "operator", { room_id: room.id }) ? () => setRoomForm({ room }) : undefined}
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
const roomCols = (n: number) =>
  n >= 7 ? "sm:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-4 3xl:grid-cols-6" : n === 6 ? "sm:grid-cols-2 lg:grid-cols-3 3xl:grid-cols-6" : n === 5 ? "sm:grid-cols-2 lg:grid-cols-3 3xl:grid-cols-5" : n === 4 ? "sm:grid-cols-2 xl:grid-cols-4" : n === 3 ? "md:grid-cols-3" : n === 2 ? "sm:grid-cols-2" : "";

// floorHeight is how tall a card draws its floor: fewer rooms make wider cards, and a taller
// drawing keeps the floor from being a small shape in a wide strip of desk. Never more than half
// the window's width, for a phone, and with the window past a laptop's.
const floorHeight = (n: number) => (n === 1 ? "clamp(min(280px, 50vw), 14vw, 460px)" : n === 2 ? "clamp(min(220px, 50vw), 12vw, 400px)" : "clamp(150px, 8vw, 260px)");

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
        {/* Where nothing points the button to edit is always there, and the floor keeps clear of it. */}
        <div className={`border-b border-line bg-[var(--desk)] px-4 py-4 sm:px-5 sm:py-5 ${onEdit ? "[@media(hover:none)]:px-[68px]" : ""}`}>
          <Floor room={room} racks={racks} objects={objects} height={floor} />
        </div>
        <div className="flex flex-col gap-2.5 px-4 pt-3 pb-4 sm:px-5 sm:pb-5">
          <div className="flex items-baseline gap-3">
            <span className="min-w-0 flex-1 truncate font-medium" title={room.name}>{room.name}</span>
            <span className="whitespace-nowrap text-ink-3">{t("plan.room.size", { w: metres(room.width_mm), d: metres(room.depth_mm) })}</span>
          </div>
          {/* What the room is for, in one line; the rest of it is in its settings. Every card of a
              site keeps the line when one of them has it, so that their numbers stand level. */}
          {told && <div className="-mt-1.5 h-5 truncate text-ink-2" title={plain(room.description ?? "")}>{firstLine(room.description ?? "")}</div>}
          <div className="flex items-center gap-3 text-ink-2">
            <span>{t("plan.racks.count", { n: racks.length })}</span>
            {/* How many of them have something wrong in them, by how bad it is. */}
            <span className="flex flex-1 items-center gap-3 tabular-nums">
              {(["critical", "warning"] as const).map((level) => {
                const n = racks.filter((r) => rackTrouble(r) === level).length;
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
            <span className="text-ink tabular-nums">{total ? <OfWhole text={`${used} / ${total} U`} /> : ""}</span>
          </div>
          <div className="track flex h-1.5 w-full" role="img" aria-label={t("plan.units.share", { pct })}>
            <Level pct={pct} />
          </div>
        </div>
      </Link>
      {onEdit && (
        <button // Seen when the card is pointed at; always where nothing points (a phone): unseen there,
          // it still took the touches of the card's corner. As far in as the card's words below.
          className="btn btn-sm absolute top-4 right-4 opacity-0 sm:top-5 sm:right-5 transition-opacity duration-150 group-hover:opacity-100 focus-visible:opacity-100 [@media(hover:none)]:opacity-100" onClick={onEdit}>
          {t("action.edit")}
        </button>
      )}
    </div>
  );
}
