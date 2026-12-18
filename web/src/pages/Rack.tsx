// A rack's page: its front and rear side by side (one above the other on a narrow screen), the
// devices in it listed beside them, and in the head what it holds: units, devices and power.
// An operator adds a device by pressing a free unit, moves one by dragging it to another unit,
// and edits or deletes the rack from its sheet.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ChevronRight, Map as MapIcon, Plus } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { Link, useParams } from "react-router";
import { ApiError, api, call, ifMatch, type S } from "../api/client";
import { ErrorNote, Level, PageHead, PowerDot, StatusDot, lost } from "../components/Bits";
import { DeviceForm, inputOf } from "../components/DeviceForm";
import { Elevation } from "../components/Elevation";
import { can } from "../components/Header";
import { useToast } from "../components/Layer";
import { useT } from "../i18n";
import { idOf, notThere } from "../lib/route";
import { fitRack, type Face } from "../lib/rackfit";
import { RackForm } from "./plan/forms";
import { useNavigateHere } from "../components/Leave";
import { SkText, SkeletonElevation, SkeletonRack, SkeletonRackList, useArrive } from "../components/Skeleton";

// One unit drawn 22 pixels high: a 1U device holds a line of text and its lights.
const UH = 22;

export default function Rack({ me }: { me: S["Me"] }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  // Where it goes once a save or delete is answered: nowhere if the person left meanwhile.
  const nav = useNavigateHere();
  // An address whose id is not one (/racks/abc, /racks/0) is a rack that is not there.
  const id = idOf(useParams().id);
  const operator = can(me, "operator");
  const rackQ = useQuery({ queryKey: ["rack", id], queryFn: () => call(api.GET("/racks/{id}", { params: { path: { id } } })), enabled: id > 0 });
  const devsQ = useQuery({
    queryKey: ["devices", { rack: id, limit: 5000 }],
    queryFn: () => call(api.GET("/devices", { params: { query: { rack: id, limit: 5000, sort: "name" } } })),
    enabled: id > 0,
  });
  const rack = rackQ.data;
  const roomQ = useQuery({
    queryKey: ["room", rack?.room_id],
    queryFn: () => call(api.GET("/rooms/{id}", { params: { path: { id: rack!.room_id } } })),
    enabled: !!rack,
  });
  const [adding, setAdding] = useState<{ u: number; face: Face } | null>(null);
  const [editing, setEditing] = useState(false);
  const [pending, setPending] = useState<{ id: number; position: number } | null>(null);
  const [moveError, setMoveError] = useState<unknown>(null);
  const narrow = useNarrow();

  const devices = useMemo(() => devsQ.data?.items ?? [], [devsQ.data]);
  const fit = useMemo(() => fitRack(rack?.height_u ?? 42, devices), [rack?.height_u, devices]);
  const byId = useMemo(() => new Map(devices.map((d) => [d.id, d])), [devices]);
  // The devices are on their way: the faces and the list wait for them, as blocks, since drawn
  // without them a rack is all free units (on a phone one folded row) until they come.
  const devicesWaiting = !devsQ.data && !devsQ.error;
  // What stood as blocks fades in when the devices come.
  const arrive = useArrive(!devicesWaiting);

  // The device form a person is typing in stays when the rack goes away meanwhile: the error
  // takes the page's place, the form keeps its place by its key, and the rack field says the
  // rack is not there when it is saved.
  const addForm = adding && (
    <DeviceForm
      key="add"
      initial={{ rack_id: id, position_u: adding.u, face: adding.face, height_u: 1 }}
      onClose={() => setAdding(null)}
      onSaved={() => qc.invalidateQueries({ queryKey: ["rack", id] })}
    />
  );
  if (!(id > 0) || lost(rackQ)) {
    return (
      <>
        <PageHead title={t("rack.title")} actions={<Link to="/plan" className="btn">{t("plan.rooms.back")}</Link>} />
        <ErrorNote key="error" error={id > 0 ? rackQ.error : notThere} retry={id > 0 ? () => rackQ.refetch() : undefined} />
        {addForm}
      </>
    );
  }
  // Waiting for the rack: its page's shape, with the buttons an operator will have.
  if (!rack) return <SkeletonRack operator={operator} />;

  // Moving a device is a change of the device: the whole device is sent, at the version shown.
  // When the units are taken the server refuses with what is in them, and the device stays.
  const move = async (d: S["Device"], position: number) => {
    setMoveError(null);
    setPending({ id: d.id, position });
    try {
      await call(api.PUT("/devices/{id}", { params: { path: { id: d.id } }, body: { ...inputOf(d), position_u: position }, headers: ifMatch(d.version) }));
      await Promise.all([qc.invalidateQueries({ queryKey: ["devices"] }), qc.invalidateQueries({ queryKey: ["rack", id] })]);
      toast(t("rack.moved", { name: d.name, u: position }));
    } catch (e) {
      setMoveError(e);
      if (e instanceof ApiError && e.code === "version_conflict") qc.invalidateQueries({ queryKey: ["devices"] });
    } finally {
      setPending(null);
    }
  };

  const watts = devices.reduce<number | null>((n, d) => (d.observed.power_watts != null ? (n ?? 0) + d.observed.power_watts : n), null);
  const unitless = fit.unitless.map((x) => byId.get(x)).filter((d): d is S["Device"] => !!d);
  // The list beside the drawing: highest unit first, as the rack reads from the top.
  const listed = devices.filter((d) => d.position_u != null && d.height_u > 0).sort((a, b) => (b.position_u ?? 0) + b.height_u - ((a.position_u ?? 0) + a.height_u));
  const overlapping = new Set([...fit.front, ...fit.rear].filter((p) => p.overlap || p.above).map((p) => p.id));
  const pct = rack.height_u ? Math.round((100 * rack.used_u) / rack.height_u) : 0;

  return (
    <>
      <PageHead
        title={
          <span className="flex items-center gap-3">
            <StatusDot status={rack.status} />
            <span className="mono min-w-0 text-[20px] [overflow-wrap:anywhere]">{rack.name}</span>
          </span>
        }
        facts={
          <>
            {/* Where the rack is, under its name, where a device's page has its place too. */}
            <nav className="flex min-w-0 flex-wrap items-center gap-x-1.5" aria-label={t("rack.where")}>
              {roomQ.data && (
                <>
                  <span>{roomQ.data.site_name}</span>
                  <ChevronRight size={13} className="text-ink-3" />
                </>
              )}
              <Link to={`/plan/${rack.room_id}?rack=${rack.id}`} className="hover:text-ink hover:underline">
                {rack.room_name}
              </Link>
            </nav>
            {rack.row_label && <span>{t("rack.row", { row: rack.row_label })}</span>}
            <span className="flex items-center gap-2">
              <span data-drawing className="track inline-block h-1.5 w-16" aria-hidden="true">
                <Level pct={pct} grow={false} />
              </span>
              <span>{t("rack.units", { used: rack.used_u, total: rack.height_u })}</span>
            </span>
            <span>{t("plan.racks.devices", { n: rack.devices })}</span>
            {(watts != null || rack.power_budget_w) && (
              <span className={watts != null && rack.power_budget_w && watts > rack.power_budget_w ? "text-bad" : ""}>
                {watts != null && rack.power_budget_w
                  ? t("rack.power_of", { now: (watts / 1000).toFixed(1), budget: (rack.power_budget_w / 1000).toFixed(1) })
                  : watts != null
                    ? t("rack.power", { now: (watts / 1000).toFixed(1) })
                    : t("plan.rack.budget_only", { kw: (rack.power_budget_w! / 1000).toFixed(1) })}
              </span>
            )}
          </>
        }
        actions={
          <>
            <Link to={`/plan/${rack.room_id}?rack=${rack.id}`} className="btn">
              <MapIcon size={14} /> {t("rack.on_plan")}
            </Link>
            {operator && (
              <button className="btn" onClick={() => setEditing(true)}>
                {t("rack.edit")}
              </button>
            )}
            {operator && (
              <button className="btn btn-primary" onClick={() => setAdding({ u: firstFree(fit.free.front, rack.height_u), face: "front" })}>
                <Plus size={15} /> {t("devices.add")}
              </button>
            )}
          </>
        }
      />

      {moveError != null && (
        <div className="mb-4">
          <ErrorNote error={moveError} retry={() => setMoveError(null)} />
        </div>
      )}
      {devsQ.error && !devsQ.data && (
        <div className="mb-4">
          <ErrorNote error={devsQ.error} retry={() => devsQ.refetch()} />
        </div>
      )}

      <div className="grid items-start gap-x-6 gap-y-8 lg:grid-cols-[minmax(260px,1fr)_minmax(260px,1fr)_300px]">
        {(["front", "rear"] as const).map((face) => (
          <section key={face} className="min-w-0" aria-label={t(`rack.${face}`)}>
            <div className="mb-2 flex items-baseline gap-3 pl-7">
              <h2>{t(`rack.${face}`)}</h2>
              {/* How much is free is known once the devices are. */}
              {devicesWaiting ? <SkText w={56} /> : <span className={`text-ink-3 ${arrive}`}>{t("rack.free", { n: fit.free[face].size })}</span>}
            </div>
            {devicesWaiting ? (
              // As tall as this rack's drawing will be. On a phone, where empty runs fold, a
              // guess from what the rack says it holds: its units taken, a row of free units
              // beside each device, and the folded row over them.
              <SkeletonElevation height={rack.height_u} folded={rack.used_u + rack.devices + 1} />
            ) : (
              // In a box of its own, to fade in where the block stood.
              <div className={arrive}>
                <Elevation
                  height={rack.height_u}
                  fit={fit}
                  devices={byId}
                  face={face}
                  uh={UH}
                  fold={narrow}
                  pending={pending}
                  onPick={(d) => nav(`/devices/${d.id}`)}
                  onAdd={operator ? (u, f) => setAdding({ u, face: f }) : undefined}
                  onMove={operator ? move : undefined}
                />
              </div>
            )}
          </section>
        ))}

        {/* Beside the drawings the list ends where they end: of no height of its own there
            (contain: size), it stretches to theirs and scrolls inside, where a long list ran
            25 px below the drawings' foot. Never under 260 px: beside a wall rack of six units
            it showed one row. Stacked on a narrower window it is as tall as it is. */}
        <aside className="panel flex min-w-0 flex-col self-stretch lg:mt-[30px] lg:min-h-[260px] lg:[contain:size]" aria-label={t("rack.list")}>
          <h2 className="px-4 pt-3 pb-2">{t("rack.list")}</h2>
          {devicesWaiting ? (
            <SkeletonRackList rows={Math.min(8, Math.max(1, rack.devices))} />
          ) : devices.length === 0 ? (
            <p className={`px-4 pb-4 text-ink-3 ${arrive}`}>{t("rack.empty")}</p>
          ) : (
            <ul className={`min-h-0 flex-1 overflow-y-auto pb-2 ${arrive}`}>
              {listed.map((d) => (
                <DeviceRow key={d.id} d={d} warn={overlapping.has(d.id)} />
              ))}
              {unitless.length > 0 && (
                <>
                  <li className="px-4 pt-3 pb-1 text-ink-3">{t("rack.unitless")}</li>
                  {unitless.map((d) => (
                    <DeviceRow key={d.id} d={d} />
                  ))}
                </>
              )}
            </ul>
          )}
          <div className="flex flex-wrap gap-x-4 gap-y-1.5 border-t border-line px-4 py-3 text-xs text-ink-3">
            <span className="flex items-center gap-1.5">
              <span className="cabinet inline-block h-3 w-4 rounded-[1px] border border-dashed border-line-2 bg-[var(--bay)]" />
              {t("rack.legend.behind")}
            </span>
            <span className="flex items-center gap-1.5">
              <span className="cabinet inline-block h-3 w-4 rounded-[1px] border-[1.5px] border-[var(--bad-dot)] bg-[var(--bay)]" />
              {t("rack.legend.overlap")}
            </span>
            <span className="flex items-center gap-1.5">
              <span
                className="cabinet inline-block h-3 w-4 rounded-[1px] border border-black/50 bg-[var(--bay)]"
                style={{ backgroundImage: "repeating-linear-gradient(135deg, rgb(255 255 255 / 0.14) 0 1px, transparent 1px 4px)" }}
              />
              {t("rack.legend.free")}
            </span>
          </div>
        </aside>
      </div>

      {addForm}
      {editing && <RackForm me={me} rack={rack} onClose={() => setEditing(false)} onDeleted={() => nav(`/plan/${rack.room_id}`)} />}
    </>
  );
}

// firstFree is the lowest free unit, where "add device" in the head starts; the top unit when
// the rack is full, for the person to change.
function firstFree(free: Set<number>, height: number): number {
  for (let u = 1; u <= height; u++) if (free.has(u)) return u;
  return height;
}

// useNarrow is whether the window is below the width where front and rear stand side by side:
// stacked, each face folds its long runs of free units.
function useNarrow() {
  const query = "(max-width: 1023.98px)";
  const [narrow, setNarrow] = useState(() => window.matchMedia(query).matches);
  useEffect(() => {
    const m = window.matchMedia(query);
    const on = () => setNarrow(m.matches);
    m.addEventListener("change", on);
    return () => m.removeEventListener("change", on);
  }, []);
  return narrow;
}

// DeviceRow is a device in the list beside the drawing, at the unit the drawing shows on its
// plate (its lowest), so that the two say the same.
function DeviceRow({ d, warn }: { d: S["Device"]; warn?: boolean }) {
  return (
    <li>
      <Link to={`/devices/${d.id}`} className="flex h-8 items-center gap-2.5 px-4 hover:bg-[var(--hover)]">
        <StatusDot status={d.status} />
        <span className={`min-w-0 flex-1 truncate ${warn ? "text-bad" : ""}`}>{d.name}</span>
        <PowerDot state={d.observed.power_state} />
        <span className="mono w-10 text-right text-ink-3">{d.position_u == null ? "" : `U${d.position_u}`}</span>
      </Link>
    </li>
  );
}
