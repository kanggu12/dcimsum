// A rack's page: its front and rear side by side (one above the other on a narrow screen), the
// devices in it listed beside them, where its network goes under them, and in the head what it
// holds: units, power, weight, the warmest inlet and what needs a look. A press on a device shows it
// beside the rack, without leaving. An operator adds devices by pressing or sweeping free units,
// moves them by dragging or with the arrow keys, and picks several to do one thing with them all.
// The same page shows the racks of its row beside each other, between which devices are carried.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowRightLeft, BellOff, ChevronLeft, ChevronRight, ClipboardList, Columns3, Copy, FileImage, Image as ImageIcon, ImagePlus, ListChecks, Map as MapIcon, Pencil, Plus, Printer, QrCode, Redo2, RefreshCw, Search, Tag, Undo2, Weight } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Link, useParams, useSearchParams } from "react-router";
import { ask } from "../api/ask";
import { ApiError, api, call, collectsNothing, type S } from "../api/client";
import { ErrorNote, Level, PageHead, PowerMark, lost, useProblemText } from "../components/Bits";
import { DeviceForm } from "../components/DeviceForm";
import { Elevation, HATCH, KEPT_LINE, Light, type Spot } from "../components/Elevation";
import { Fact, Flag, Flags } from "../components/Emphasis";
import { Segmented } from "../components/Fields";
import { FootBar } from "../components/FootBar";
import { RackDot } from "../components/Health";
import { can } from "../components/Header";
import { useToast } from "../components/Layer";
import { useNavigateHere } from "../components/Leave";
import { useReservations } from "../components/kept";
import { MoreMenu } from "../components/MoreMenu";
import { PhotoFact, PhotoPane, useAlbum } from "../components/photos/album";
import { QuietMark, QuietSheet } from "../components/Quiet";
import { TrendPanel } from "../components/PlaceTrend";
import { QuickLook } from "../components/QuickLook";
import { SkText, SkeletonElevation, SkeletonRack, SkeletonRackList, useArrive } from "../components/Skeleton";
import { useWatchJob } from "../components/Watch";
import { useT } from "../i18n";
import { useMatch } from "../lib/match";
import { kwText, numberText } from "../lib/facts";
import { inkOf, toneOf, useHeat } from "../lib/heat";
import { keyOf } from "../lib/keys";
import { reveal } from "../lib/parts";
import { fitRack, inWay, othersIn } from "../lib/rackfit";
import { finds, said, sumUp, views, type View } from "../lib/rackview";
import { keptBlocks, ofRack, spanOf, type Kept } from "../lib/reserve";
import { inOrder } from "../lib/text";
import { idOf, notThere } from "../lib/route";
import { useGone, useSeen } from "../lib/recent";
import { useUnit } from "../lib/unit";
import { kgText, tooHeavy, weightText } from "../lib/weight";
import { CustomPane } from "../components/Custom";
import { RackForm } from "./plan/forms";
import { roleColour } from "./plan/paint";
import { BesideDialog, besideOf } from "./rack/Beside";
import { CheckFact, useStartCheck } from "./rack/Checked";
import { RackFeeds } from "./chain/parts";
import { CopyRack } from "./rack/CopyRack";
import { Listed } from "./rack/Listed";
import { RackNotes } from "./rack/Notes";
import { AddModes, ManySheet, MountSheet, SendSheet, useRackDevices, type AddMode } from "./rack/Place";
import { ReservationSheet, useKeptSheets } from "./rack/Reservation";
import { overIn, RackRow, standsOf, useRoomRacks, useRow } from "./rack/Row";
import { SelectBar } from "./rack/SelectBar";
import { PrintRack, QrDialog, useRackImage } from "./rack/Share";
import { Uplinks } from "./rack/Uplinks";
import { RackVitals } from "./rack/Vitals";
import { WeightDialog } from "./rack/WeightDialog";
import { useMover, useMoves, type Over } from "./rack/move";
import { mayAt, useMeAt } from "../lib/where";
import { OfTeam } from "../components/Teams";
import { Jump } from "../components/Jump";

const none: S["Device"][] = [];

// lookOn is how the page is looked at, for the next rack of the room: all of its address but the racks
// that stand beside this one.
function lookOn(params: URLSearchParams): string {
  const next = new URLSearchParams(params);
  if (next.has("with")) {
    next.delete("with");
    next.delete("row");
  }
  return next.size ? `?${next}` : "";
}

// unitOf is where a device is mounted, as the list writes it: its unit, and the node's place in it.
const unitOf = (d: S["Device"]) => (d.position_u == null ? "" : `U${d.position_u}${d.bays > 1 ? ` ${d.bay}/${d.bays}` : ""}`);

// Along steps to the racks before and after this one in its room, keeping what the plates say and
// whether the row is shown (look, of the address): to walk down a row without going back to a list
// for each rack.
function Along({ rack, look }: { rack: S["Rack"]; look: string }) {
  const { t } = useT();
  const all = useRoomRacks(rack.room_id) ?? [];
  const row = [...all].sort((a, b) => inOrder(a.name, b.name));
  const i = row.findIndex((r) => r.id === rack.id);
  if (row.length < 2 || i < 0) return null;
  const step = (to: S["Rack"] | undefined, way: "prev" | "next") => {
    const Icon = way === "prev" ? ChevronLeft : ChevronRight;
    const words = to ? t(`rack.${way}`, { name: to.name }) : t(`rack.${way}.none`);
    return to ? (
      <Link to={`/racks/${to.id}${look}`} className="btn btn-sm btn-icon" aria-label={words} title={words}>
        <Icon size={14} />
      </Link>
    ) : (
      <button className="btn btn-sm btn-icon" disabled aria-label={words} title={words}>
        <Icon size={14} />
      </button>
    );
  };
  return (
    <span className="ml-1 flex flex-none gap-2.5 text-[13px]">
      {step(row[i - 1], "prev")}
      {step(row[i + 1], "next")}
    </span>
  );
}

export default function Rack({ me }: { me: S["Me"] }) {
  // Another rack (a copy opened from its note) is another page: what was picked or typed in this
  // one is not carried over to it.
  const { id } = useParams();
  const n = idOf(id);
  const at = useQuery({ ...ask.rack(n), enabled: n > 0 }).data;
  return <RackView key={id} me={useMeAt(me, at)} />;
}

function RackView({ me }: { me: S["Me"] }) {
  const { t, locale } = useT();
  const toast = useToast();
  const problem = useProblemText();
  const qc = useQueryClient();
  const watch = useWatchJob();
  // Where it goes once a save or delete is answered: nowhere if the person left meanwhile.
  const nav = useNavigateHere();
  // An address whose id is not one (/racks/abc, /racks/0) is a rack that is not there.
  const id = idOf(useParams().id);
  const operator = can(me, "operator");
  const rackQ = useQuery({ ...ask.rack(id), enabled: id > 0 });
  const devsQ = useRackDevices(id);
  const rack = rackQ.data;
  const roomQ = useQuery({
    queryKey: ["room", rack?.room_id],
    queryFn: () => call(api.GET("/rooms/{id}", { params: { path: { id: rack!.room_id } } })),
    enabled: !!rack,
  });
  const rolesQ = useQuery(ask.roles());
  // What the plates say is in the address, so that a rack can be sent as it is looked at.
  const [params, setParams] = useSearchParams();
  const view = views.find((v) => v === params.get("view")) ?? "model";
  // row is the face the rack's row is drawn from, and null while the page shows the one rack.
  const row = params.get("row") === "rear" ? "rear" : params.has("row") ? "front" : null;
  // with is the racks of other rows beside this one, and slim whether they are drawn narrow.
  const with_ = params.get("with");
  const others = useMemo(() => besideOf(with_, id), [with_, id]);
  const slim = params.get("slim") === "1";
  const setAll = (to: Record<string, string | null>) => {
    const next = new URLSearchParams(params);
    for (const [name, v] of Object.entries(to)) {
      if (v === null) next.delete(name);
      else next.set(name, v);
    }
    setParams(next, { replace: true });
  };
  const set = (name: string, v: string | null) => setAll({ [name]: v });
  const setView = (v: View) => set("view", v === "model" ? null : v);
  // The drawing says it, also where another part of the page is looked at: pressed in the head, or asked for by an address.
  const drawing = useRef<HTMLDivElement>(null);
  const [showing, setShowing] = useState(0);
  const show = (v: View) => {
    setView(v);
    setShowing((n) => n + 1);
  };
  const led = view !== "model" && !params.has("part");
  useEffect(() => {
    if (rack && (showing > 0 || led)) reveal(drawing.current, "nearest");
    // eslint-disable-next-line react-hooks/exhaustive-deps -- once for each press, and for the address that the page came with
  }, [showing, !!rack]);
  const [text, setText] = useState("");
  const [picked, setPicked] = useState<Set<number>>(new Set());
  const [hot, setHot] = useState<number | null>(null);
  const [peek, setPeek] = useState<S["Device"] | null>(null);
  // All of a list that is longer than the drawings beside it.
  const [whole, setWhole] = useState(false);
  const [adding, setAdding] = useState<{ spot: Spot | null; mode: AddMode; rack: number } | null>(null);
  const [sending, setSending] = useState<S["Device"][] | null>(null);
  const [editing, setEditing] = useState(false);
  const [open, setOpen] = useState<"copy" | "qr" | "print" | "quiet" | "weigh" | "beside" | null>(null);
  // Below the width where front and rear stand side by side each face folds its long runs of
  // free units.
  const narrow = useMatch("(max-width: 1023.98px)");
  // What else there is of the rack stands beside its drawings there, and all of it is in sight.
  const aside = useMatch("(min-width: 2200px)");
  const phone = useMatch("(max-width: 639.98px)");
  // A check of this rack at the rack, begun or joined from here.
  const check = useStartCheck(id);
  const image = useRackImage(rack);
  const { album, layers } = useAlbum({ rack_id: id }, rack?.name ?? "", operator);

  const devices = devsQ.data?.items ?? none;
  const height = rack?.height_u ?? 42;
  // What is reserved in it, and what a press on that opens.
  const allKept = useReservations().data?.items;
  const kept = useMemo(() => ofRack(allKept, id), [allKept, id]);
  const keptSheets = useKeptSheets(operator);
  // What is reserved is not free, though nothing is in it yet.
  const freeOn = (face: "front" | "rear") => fit.free[face].size - kept.reduce((n, r) => n + keptBlocks(r, devices, face).reduce((k, b) => k + b.top - b.bottom + 1, 0), 0);
  const q = text.trim();
  const beside = useRow(rack, !!row, !!q, others);
  // Every device that is drawn: those of this rack, or of its row.
  const shownAll = useMemo(() => (row ? beside.beside.flatMap((b) => b.devices ?? none) : devices), [row, beside.beside, devices]);
  const uh = useUnit(row ? Math.max(height, ...beside.beside.map((b) => b.rack.height_u)) : height);
  // Remembered for the search to offer; one that was deleted is no longer offered.
  useSeen(rack ? { kind: "rack", id: rack.id, name: rack.name, where: rack.room_name } : null);
  useGone("rack", id, lost(rackQ));
  const fit = useMemo(() => fitRack(height, [...devices, ...othersIn(rack?.taken)]), [height, devices, rack?.taken]);
  const byId = useMemo(() => new Map(shownAll.map((d) => [d.id, d])), [shownAll]);
  // Its power is what its PDUs measure, when all of them do: that has the switches in it.
  const metered = rack?.pdu_power_w;
  const sum = useMemo(() => {
    const s = sumUp(devices);
    return metered == null ? s : { ...s, watts: metered };
  }, [devices, metered]);
  const heat = useHeat();
  const moves = useMoves();
  // The racks a device can be carried between: this one, or all of its row.
  const stands = useMemo(() => (row ? standsOf(beside.beside) : [{ id, name: "", height, devices }]), [row, beside.beside, id, height, devices]);
  const strip = useRef<HTMLDivElement>(null);
  const rackUnder = useCallback<Over>((x, d) => (row ? overIn(strip.current, row)(x, d) : null), [row]);
  const mover = useMover(stands, picked, moves.move, rackUnder);
  // The last move taken back and done again by the keys, as on the plan. Not while a form is open
  // or something is typed, whose own undo the keys are.
  const keys = useRef(moves);
  keys.current = moves;
  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      const k = keyOf(e);
      if (!(e.ctrlKey || e.metaKey) || e.altKey || (k !== "z" && k !== "y")) return;
      if ((e.target as HTMLElement)?.closest?.("input:not([type=checkbox]), textarea, [contenteditable=true]") || document.querySelector("[role=dialog]")) return;
      e.preventDefault();
      if (k === "y" || e.shiftKey) keys.current.again();
      else keys.current.back();
    };
    window.addEventListener("keydown", on);
    return () => window.removeEventListener("keydown", on);
  }, []);
  // A device that left the rack leaves the selection with it.
  useEffect(() => setPicked((s) => ([...s].every((x) => byId.has(x)) ? s : new Set([...s].filter((x) => byId.has(x))))), [byId]);
  const toggle = useCallback(
    (d: S["Device"]) =>
      setPicked((s) => {
        const n = new Set(s);
        if (!n.delete(d.id)) n.add(d.id);
        return n;
      }),
    [],
  );
  const addAt = useCallback((rack: number, spot: Spot | null) => setAdding({ spot, mode: "new", rack }), []);
  const hits = useMemo(() => (q ? new Set(shownAll.filter((d) => finds(d, q)).map((d) => d.id)) : null), [shownAll, q]);
  const roles = rolesQ.data?.items;
  const say = useCallback((d: S["Device"]) => said(view, d, sum, t, heat), [view, sum, t, heat]);
  const edge = useCallback((d: S["Device"]) => (d.role_id && roles ? roleColour(roles, d.role_id) : undefined), [roles]);
  const blank = shownAll.length > 0 && shownAll.every((d) => !said(view, d, sum, t).text);
  const dim = useMemo(() => (hits ? (d: S["Device"]) => !hits.has(d.id) : undefined), [hits]);

  const collect = useMutation({
    mutationFn: (ids: number[]) => call(api.POST("/collect", { body: { device_ids: ids } })),
    onSuccess: (r, ids) => {
      toast(t("devices.collect.started", { n: ids.length }));
      qc.invalidateQueries({ queryKey: ["jobs"] });
      // Its end is told wherever the person is by then, with the way to the job.
      watch({ job: r.job_id, to: `/jobs/${r.job_id}`, n: ids.length });
    },
    onError: (e) => (collectsNothing(e) ? toast(t("devices.collect.off"), "info") : toast(problem(e), "bad")),
  });
  // The whole rack: what the schedule collects from. A planned device is not there yet, and one
  // that collection was turned off for is left alone.
  const collectRack = () => {
    const ids = devices.filter((d) => d.collect_enabled && d.status !== "planned").map((d) => d.id);
    if (ids.length) collect.mutate(ids);
    else toast(t("rack.collect.none"), "info");
  };

  // The devices are on their way: the faces and the list wait for them, as blocks, since drawn
  // without them a rack is all free units (on a phone one folded row) until they come.
  const devicesWaiting = !devsQ.data && !devsQ.error;
  // What stood as blocks fades in when the devices come.
  const arrive = useArrive(!devicesWaiting);
  const parts = useRef<HTMLDivElement>(null);

  // The device form a person is typing in stays when the rack goes away meanwhile: the error
  // takes the page's place, the form keeps its place by its key, and the rack field says the
  // rack is not there when it is saved.
  const spot = adding?.spot;
  // The rack it is added to: this one, or one of the row whose free unit was pressed.
  const into = beside.beside.find((b) => b.rack.id === adding?.rack);
  const inInto = into?.devices ?? devices;
  const onMode = (mode: AddMode) => setAdding((a) => a && { ...a, mode });
  const addForm = adding?.mode === "new" && (
    <DeviceForm
      key="add"
      initial={
        spot
          ? // As deep as the rack where the other face is free there too, else as deep as its half.
            { rack_id: adding.rack, ...spot, full_depth: inWay(inInto, { id: 0, ...spot, full_depth: true }).length === 0 }
          : { rack_id: adding.rack }
      }
      head={(leave) => <AddModes mode="new" onMode={(m) => leave(() => onMode(m))} />}
      onClose={() => setAdding((a) => (a?.mode === "new" ? null : a))}
    />
  );
  if (!(id > 0) || lost(rackQ)) {
    return (
      <>
        <PageHead
          title={t("rack.title")}
          actions={
            <Link to="/racks" className="btn">
              {t("rack.back")}
            </Link>
          }
        />
        <ErrorNote key="error" error={id > 0 ? rackQ.error : notThere} retry={id > 0 ? () => rackQ.refetch() : undefined} />
        {addForm}
      </>
    );
  }
  // Waiting for the rack: its page's shape, with the buttons an operator will have.
  if (!rack) return <SkeletonRack operator={operator} />;

  const unitless = fit.unitless.map((x) => byId.get(x)).filter((d): d is S["Device"] => !!d);
  // The list beside the drawing: highest unit first, as the rack reads from the top, and the
  // nodes of a chassis from the left.
  const listed = devices.filter((d) => d.position_u != null && d.height_u > 0).sort((a, b) => (b.position_u ?? 0) + b.height_u - ((a.position_u ?? 0) + a.height_u) || a.bay - b.bay);
  const overlapping = new Set([...fit.front, ...fit.rear].filter((p) => p.overlap || p.above).map((p) => p.id));
  const pct = rack.height_u ? Math.round((100 * rack.used_u) / rack.height_u) : 0;
  const over = sum.watts != null && !!rack.power_budget_w && sum.watts > rack.power_budget_w;
  const shown = (list: S["Device"][]) => (hits ? list.filter((d) => hits.has(d.id)) : list);
  // With nodes of a chassis in the list the units are written "U3 1/4", and all stand in one column.
  const split = Math.max(3, ...devices.map((d) => unitOf(d).length));
  // In the order of the list, or of the row, which is how they come beside each other.
  const chosen = (row ? shownAll : [...listed, ...unitless]).filter((d) => picked.has(d.id));
  const line = (d: S["Device"]) => (
    <DeviceRow
      key={d.id}
      d={d}
      warn={overlapping.has(d.id)}
      picked={picked.has(d.id)}
      split={split}
      onToggle={() => toggle(d)}
      onHot={(on) => setHot(on ? d.id : null)}
      onPeek={() => setPeek(d)}
    />
  );
  const going = mover.held && !mover.held.sent ? mover.held : null;
  const held = going?.at[0];
  const refused = mover.refused;
  const { moving, ghosts } = mover.drawn(id);
  // Its row is known once the racks of the room are; a rack that stands alone has none to show.
  const alone = beside.alone && (!row || others.length > 0);
  const scope = !row ? "one" : others.length ? "beside" : "row";
  const trouble = rack.status === "failed" ? null : sum.critical > 0 ? "critical" : sum.warning > 0 ? "warning" : null;
  const taken = refused?.error instanceof ApiError && !!refused.error.problem.fields?.some((f) => f.code === "overlap" || f.code === "reserved");
  // Units that others reserved: whose they are is what is to be known before a device goes there.
  const reservedBy = refused?.error instanceof ApiError && refused.error.code === "reserved" ? (refused.error.problem.blockers ?? []).flatMap((b) => allKept?.find((r) => r.id === b.id) ?? []) : [];

  return (
    <>
      <PageHead
        title={
          <span className="flex items-center gap-3">
            <RackDot trouble={trouble} rack={rack} />
            <span className="min-w-0 [overflow-wrap:anywhere]">{rack.name}</span>
            {/* What stands beside this one is no matter of the next one. */}
            <Along rack={rack} look={lookOn(params)} />
          </span>
        }
        facts={
          <>
            {/* Where the rack is, under its name, where a device's page has its place too. */}
            <nav className="flex min-w-0 max-w-full flex-wrap items-center gap-x-1.5" aria-label={t("rack.where")}>
              {roomQ.data && (
                <>
                  <span className="max-w-full truncate" title={roomQ.data.site_name}>{roomQ.data.site_name}</span>
                  <ChevronRight size={14} className="flex-none text-ink-3" />
                </>
              )}
              <Link to={`/plan/${rack.room_id}?rack=${rack.id}`} className="max-w-[calc(100%-20px)] truncate hover:text-ink hover:underline" title={rack.room_name}>
                {rack.room_name}
              </Link>
            </nav>
            {rack.row_label && <span>{t("rack.row", { row: rack.row_label })}</span>}
            {rack.name_only ? <span title={t("teams.name_only.why")}>{t("teams.name_only")}</span> : <OfTeam team={rack.team} />}
            <span className="flex items-center gap-2">
              <span data-drawing className="track inline-block h-1.5 w-16" aria-hidden="true">
                <Level pct={pct} />
              </span>
              <Fact of="rack.units" with={{ used: rack.used_u, total: rack.height_u }} />
            </span>
            {rack.reserved_u > 0 && <Fact of="rack.reserved_u" with={{ n: rack.reserved_u }} />}
            <Fact of="plan.racks.devices" with={{ n: rack.devices }} />
            {(sum.watts != null || rack.power_budget_w) && (
              <span className={over ? "text-bad" : ""}>
                {sum.watts != null && rack.power_budget_w
                  ? t("rack.power_of", { now: kwText(locale, sum.watts), budget: kwText(locale, rack.power_budget_w) })
                  : sum.watts != null
                    ? t("rack.power.now", { now: kwText(locale, sum.watts) })
                    : t("plan.rack.budget_only", { kw: kwText(locale, rack.power_budget_w!) })}
              </span>
            )}
            {/* The circuits its PDUs are on and their sources, where a chain of power is on record. */}
            <RackFeeds rack={rack.id} />
            {/* The + of a weight that leaves out devices of no weight says so where it is pointed at. */}
            {(sum.kg != null || rack.max_weight_kg) && <span className={tooHeavy(sum.kg, rack.max_weight_kg) ? "text-bad" : ""} title={sum.unweighed > 0 ? t("rack.unweighed", { n: sum.unweighed }) : undefined}>{sum.kg != null ? weightText(locale, sum, rack.max_weight_kg) : t("rack.weight_limit", { kg: kgText(locale, rack.max_weight_kg!) })}</span>}
            {sum.inlet != null && <span className={inkOf(toneOf(sum.inlet, heat))}>{t("rack.inlet", { c: numberText(locale, sum.inlet, 1) })}</span>}
            {/* What needs a look, and only when something does. */}
            <Flags>
              {sum.critical > 0 && (
                <Flag level="bad" of="rack.critical" with={{ n: sum.critical }} onClick={() => show("issues")} />
              )}
              {sum.warning > 0 && (
                <Flag level="warn" of="rack.warning" with={{ n: sum.warning }} onClick={() => show("issues")} />
              )}
              {sum.drift > 0 && (
                <Flag level="warn" of="rack.drift" with={{ n: sum.drift }} onClick={() => show("drift")} />
              )}
            </Flags>
            <PhotoFact album={album} />
            <CheckFact rack={rack.id} />
            <QuietMark place={{ rack: rack.id, room: rack.room_id }} onOpen={() => setOpen("quiet")} />
          </>
        }
        actions={
          <>
            <MoreMenu
              label={t("rack.more")}
              actions={[
                { label: t("rack.on_plan"), icon: MapIcon, run: () => nav(`/plan/${rack.room_id}?rack=${rack.id}`) },
                { label: t("rack.beside"), icon: Columns3, run: () => setOpen("beside") },
                { label: t("work.racks_here"), icon: ClipboardList, run: () => nav(`/work?rack=${rack.id}&show=all`) },
                // A phone's row has room for two buttons beside this one: at the rack, checking it
                // stands there in place of collecting, which comes in here.
                ...(operator && !phone ? [{ label: t("check.start"), icon: ListChecks, run: () => void check.start() }] : []),
                ...(operator && phone ? [{ label: t("rack.collect"), icon: RefreshCw, run: collectRack }] : []),
                ...(operator && phone ? [{ label: t("rack.edit"), icon: Pencil, run: () => setEditing(true) }] : []),
                ...(operator && mayAt(me, "operator", { room_id: rack.room_id }) ? [{ label: t("rack.copy"), icon: Copy, run: () => setOpen("copy") }] : []),
                ...(operator ? [{ label: t("photos.add"), icon: ImagePlus, run: album.pick }] : []),
                ...(operator && sum.unweighed > 0 ? [{ label: t("rack.weigh.title"), icon: Weight, run: () => setOpen("weigh") }] : []),
                ...(operator ? [{ label: t("quiet.title"), icon: BellOff, run: () => setOpen("quiet") }] : []),
                { label: t("rack.image.svg"), icon: FileImage, rule: true, run: () => void image("svg") },
                { label: t("rack.image.png"), icon: ImageIcon, run: () => void image("png") },
                { label: t("rack.print"), icon: Printer, run: () => setOpen("print") },
                { label: t("rack.qr"), icon: QrCode, run: () => setOpen("qr") },
                { label: t("labels.make"), icon: Tag, run: () => nav(`/labels?tab=rack&rack=${rack.id}`) },
              ]}
            />
            {operator && !phone && (
              <button className="btn" onClick={collectRack} disabled={collect.isPending || devicesWaiting}>
                <RefreshCw size={14} /> {t("rack.collect")}
              </button>
            )}
            {operator && phone && (
              <button className="btn" onClick={() => void check.start()} disabled={check.busy}>
                <ListChecks size={14} /> {t("check.start")}
              </button>
            )}
            {operator && !phone && (
              <button className="btn" onClick={() => setEditing(true)}>
                {t("rack.edit")}
              </button>
            )}
            {operator && (
              <button className="btn btn-primary" onClick={() => addAt(id, null)}>
                <Plus size={14} /> {t("devices.add")}
              </button>
            )}
          </>
        }
      />

      {/* What the plates say, and looking for one of them. */}
      <div className="mb-4 flex flex-wrap items-center gap-x-6 gap-y-3">
        <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 max-sm:w-full">
          <Segmented many label={t("rack.view")} value={view} onChange={setView} options={views.map((v) => ({ value: v, label: t(`rack.view.${v}`) }))} />
          {/* Plates that say nothing look as if the view did not work, so why is said; not of the
              models, which is how the page opens. */}
          {blank && view !== "model" && <span className="text-ink-3">{t(`rack.view.none.${view}`)}</span>}
        </div>
        {/* This rack alone from both sides, or its row from one: two words, the chosen one on a
            lighter face, as 2D and 3D on the plan. */}
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1 max-sm:w-full">
          <div className="flex items-center" role="group" aria-label={t("rack.scope")}>
            {(["one", "row", ...(others.length ? (["beside"] as const) : [])] as const).map((s) => (
              <button
                key={s}
                className={`btn btn-quiet ${s === scope ? "!bg-[var(--press)] text-ink" : "text-ink-2"}`}
                aria-pressed={s === scope}
                disabled={s === "row" && alone}
                title={s === "row" && alone ? t("rack.scope.alone") : undefined}
                onClick={() => setAll({ row: s === "one" ? null : (row ?? "front"), ...(s === "row" ? { with: null } : {}) })}
              >
                {t(`rack.scope.${s}`)}
              </button>
            ))}
          </div>
          {row && <Segmented label={t("rack.faces")} value={row} onChange={(f) => set("row", f)} options={(["front", "rear"] as const).map((f) => ({ value: f, label: t(`rack.${f}`) }))} />}
          {row && (
            <button className={`btn btn-quiet ${slim ? "!bg-[var(--press)] text-ink" : "text-ink-2"}`} aria-pressed={slim} onClick={() => set("slim", slim ? null : "1")}>
              {t("rack.slim")}
            </button>
          )}
          {scope === "beside" && (
            <button className="btn btn-quiet" onClick={() => setOpen("beside")}>
              {t("rack.beside.more")}
            </button>
          )}
        </div>
        <div className="flex w-full items-center gap-1 sm:ml-auto sm:w-auto">
          {/* Beside one rack its list says it. */}
          {row && hits && <span className="mr-2 whitespace-nowrap text-ink-3">{t("rack.found", { n: hits.size })}</span>}
          {operator && (
            <>
              <button className="btn btn-quiet btn-icon" disabled={!moves.undo || moves.busy} onClick={moves.undo} title={t("rack.undo")} aria-label={t("rack.undo")}>
                <Undo2 size={16} />
              </button>
              <button className="btn btn-quiet btn-icon" disabled={!moves.redo || moves.busy} onClick={moves.redo} title={t("rack.redo")} aria-label={t("rack.redo")}>
                <Redo2 size={16} />
              </button>
            </>
          )}
          <div className="relative min-w-0 flex-1 sm:w-[300px] sm:flex-none">
            <Search size={14} className="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-ink-3" />
            <input className="field pl-8" value={text} placeholder={t("rack.find.fields")} aria-label={t(scope === "row" ? "rack.find.row" : scope === "beside" ? "rack.find.beside" : "rack.find")} onChange={(e) => setText(e.target.value)} />
          </div>
        </div>
      </div>

      {/* A move by the keys, said as it goes. */}
      <div className="sr-only" aria-live="polite">
        {held &&
          [
            (held.bays ?? 1) > 1
              ? t("rack.moving.bay", { name: byId.get(held.id)?.name ?? "", u: held.position_u ?? "", n: held.bay ?? 1, of: held.bays ?? 1 })
              : t("rack.moving", { name: byId.get(held.id)?.name ?? "", u: held.position_u ?? "" }),
            going!.to !== going!.from && t("rack.moving.to", { rack: going!.to.name }),
            going!.bad.length > 0 && t("rack.moving.bad", { names: going!.bad.map((d) => d.name).join(", ") }),
          ]
            .filter(Boolean)
            .join(", ")}
      </div>
      {devsQ.error && !devsQ.data && (
        <div className="mb-4">
          <ErrorNote error={devsQ.error} retry={() => devsQ.refetch()} />
        </div>
      )}

      {row ? (
        <RackRow
          beside={beside.beside}
          label={t(others.length ? "rack.scope.beside" : "rack.row.label")}
          slim={slim}
          current={id}
          face={row}
          view={view}
          uh={uh}
          strip={strip}
          strips={edge}
          picked={picked}
          hits={hits}
          drawn={mover.drawn}
          carried={going?.keys && held ? { id: held.id, rack: going.to.id } : undefined}
          see={beside.see}
          again={beside.again}
          kept={allKept}
          onKept={keptSheets.open}
          onPick={setPeek}
          onToggle={operator ? toggle : undefined}
          onAdd={operator ? addAt : undefined}
          grip={operator ? mover.grip : undefined}
        />
      ) : (
        // In a wide window what else there is of the rack stands beside its drawings: across all of it they were slabs.
        <>
        <Jump of={parts} least={2} alone={aside ? undefined : "rack"} />
        <div ref={parts} className="flex flex-col gap-4 3xl:grid 3xl:grid-cols-2 3xl:items-start 3xl:gap-6">
          <div ref={drawing} data-flow data-view={t("rack.drawing")} data-called="drawing" className="grid items-start gap-6 lg:grid-cols-[minmax(260px,1fr)_minmax(260px,1fr)_300px]">
            {(["front", "rear"] as const).map((face) => (
              <section key={face} className="min-w-0" aria-label={t(`rack.${face}`)}>
                <div className="mb-2 flex items-baseline gap-3 pl-7">
                  <h2 data-part={face === "front" ? t("rack.drawing") : ""}>{t(`rack.${face}`)}</h2>
                  {/* How much is free is known once the devices are. */}
                  {devicesWaiting ? <SkText w={56} /> : <span className={`text-ink-3 ${arrive}`}>{t("rack.free", { n: freeOn(face) })}</span>}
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
                      uh={uh}
                      fold={narrow}
                      say={say}
                      strip={edge}
                      picked={picked}
                      dim={dim}
                      hot={hot}
                      moving={moving}
                      ghosts={ghosts}
                      kept={kept}
                      onKept={keptSheets.open}
                      onPick={setPeek}
                      onToggle={operator ? toggle : undefined}
                      onAdd={operator ? (s) => addAt(id, s) : undefined}
                      grip={operator ? mover.grip : undefined}
                      alive
                    />
                  </div>
                )}
              </section>
            ))}

            {/* Beside the drawings the list ends where they end: of no height of its own there
                (contain: size), it stretches to theirs, until all of a longer list is asked for.
                Never under 260 px: beside a wall rack of six units it showed one row. Stacked on a
                narrower window it is as tall as it is. */}
            <aside className={`panel flex min-w-0 flex-col self-stretch lg:mt-[30px] lg:min-h-[260px] ${whole ? "" : "lg:[contain:size]"}`} aria-label={t("rack.list")}>
              {!devicesWaiting && (devices.length > 0 || kept.length > 0) && <RackVitals rack={rack} sum={sum} onWeigh={operator ? () => setOpen("weigh") : undefined} />}
              <div className="flex items-center gap-2.5 px-4 pt-3 pb-2 sm:px-5">
                {devices.length > 0 && (
                  <input
                    type="checkbox"
                    className="check"
                    ref={(el) => {
                      if (el) el.indeterminate = picked.size > 0 && picked.size < devices.length;
                    }}
                    checked={picked.size > 0 && picked.size === devices.length}
                    onChange={() => setPicked(picked.size ? new Set() : new Set(shown(devices).map((d) => d.id)))}
                    aria-label={t("rack.select_all")}
                  />
                )}
                <h2 className="flex-1">
                  {t("rack.list")}
                  {!devicesWaiting && devices.length > 0 && <span className="ml-2 font-normal text-ink-3 tabular-nums">{devices.length}</span>}
                </h2>
                {hits && <span className="text-ink-3">{t("rack.found", { n: hits.size })}</span>}
              </div>
              {devicesWaiting ? (
                <SkeletonRackList rows={Math.min(8, Math.max(1, rack.devices))} />
              ) : devices.length === 0 && kept.length === 0 ? (
                <p className={`px-4 pb-4 text-ink-3 sm:px-5 ${arrive}`}>{t("rack.empty")}</p>
              ) : (
                <Listed of={`${id} ${[...listed, ...unitless].map((d) => d.id).join()} ${hits ? [...hits].join() : ""} ${kept.map((r) => r.id).join()}`} n={devices.length + kept.length} open={whole} onOpen={setWhole} className={arrive}>
                  {shown(listed).map(line)}
                  {shown(unitless).length > 0 && (
                    <>
                      <li data-heads className="px-4 pt-3 pb-1 text-ink-3 sm:px-5">{t("rack.unitless")}</li>
                      {shown(unitless).map(line)}
                    </>
                  )}
                  {!hits && kept.length > 0 && (
                    <>
                      <li data-heads className="px-4 pt-3 pb-1 text-ink-3 sm:px-5">{t("rack.reserved")}</li>
                      {kept.map((r) => (
                        <KeptRow key={r.id} r={r} onOpen={() => keptSheets.open(r)} />
                      ))}
                    </>
                  )}
                </Listed>
              )}
              {/* At the foot of the pane, however short the list is. */}
              <div className="mt-auto flex flex-wrap gap-x-4 gap-y-1.5 border-t border-line px-4 pt-3 pb-4 text-xs text-ink-3 sm:px-5">
                <span className="flex items-center gap-1.5">
                  <span className="cabinet inline-block h-3 w-4 rounded-[1px] border border-dashed border-[var(--behind)] bg-[var(--bay)]" />
                  {t("rack.legend.behind")}
                </span>
                <span className="flex items-center gap-1.5">
                  <span className="cabinet inline-block h-3 w-4 rounded-[1px] border-[1.5px] border-[var(--bad-dot)] bg-[var(--bay)]" />
                  {t("rack.legend.overlap")}
                </span>
                <span className="flex items-center gap-1.5">
                  <span
                    className="cabinet inline-block h-3 w-4 rounded-[1px] border border-black/50 bg-[var(--bay)]"
                    style={{ backgroundImage: "linear-gradient(rgb(255 255 255 / 0.3), rgb(255 255 255 / 0.3))", backgroundSize: "100% 1px", backgroundPosition: "0 50%", backgroundRepeat: "no-repeat" }}
                  />
                  {t("rack.legend.free")}
                </span>
                {kept.length > 0 && (
                  <span className="flex items-center gap-1.5">
                    <span className="cabinet inline-block h-3 w-4 rounded-[1px] border bg-[var(--bay)]" style={{ borderColor: KEPT_LINE, backgroundImage: HATCH }} />
                    {t("rack.legend.reserved")}
                  </span>
                )}
              </div>
            </aside>
          </div>
          <div data-views="" className="flex min-w-0 flex-col gap-4 3xl:pt-[30px]">
            {([["place.title", <TrendPanel key="t" rack={id} budget={rack.power_budget_w} />], ["rack.links", <Uplinks key="l" rack={id} />], ["plan.notes", <RackNotes key="n" rack={rack} may={operator} />], ["custom.section", <CustomPane key="c" target="rack" values={rack.fields} />], ["photos.title", <PhotoPane key="p" album={album} />]] as const).map(([name, pane]) => (
              <div key={name} data-view={t(name)} data-called={name.split(".")[0] === "place" ? "power" : name.split(".")[1] === "links" ? "links" : name.split(".")[0]} className="empty:hidden">
                {pane}
              </div>
            ))}
          </div>
        </div>
        </>
      )}

      {chosen.length > 0 && (
        <SelectBar devices={chosen} operator={operator} power={me.can_power} onMove={() => setSending(chosen)} onCollect={() => collect.mutate(chosen.map((d) => d.id))} collecting={collect.isPending} onClear={() => setPicked(new Set())} />
      )}
      {refused && (
        // What was asked and why it was not done; where only devices are in the way, the same
        // again over them. At the foot of the window, over the bar of what is picked: over the
        // drawings it was out of sight for a device put down low in a tall rack.
        <FootBar role="alert" className="z-[31]">
          <div className="frame flex flex-wrap items-center gap-x-3 gap-y-2.5 py-3 sm:min-h-14 sm:pointer-coarse:min-h-16">
            {/* The light on the first line of the words, where they take two on a phone. */}
            <span className="flex min-w-0 flex-[1_1_240px] items-start gap-3">
              <span className="dot dot-bad mt-1.5" />
              <span className="min-w-0 [overflow-wrap:anywhere]">
                {reservedBy.length > 0
                  ? reservedBy.map((r) => t(r.kept_by ? "rack.taken.reserved.by" : "rack.taken.reserved", { rack: r.rack_name, units: spanOf(r), names: r.name, by: r.kept_by ?? "" })).join(" ")
                  : !taken || !refused.names.length
                  ? problem(refused.error)
                  : refused.to.length === 1
                    ? t(refused.rack.id === refused.devices[0]!.rack_id ? "rack.taken" : "rack.taken.in", { name: refused.devices[0]!.name, rack: refused.rack.name, u: refused.to[0]!.position_u ?? "", names: refused.names.join(", ") })
                    : t("rack.taken.n", { n: refused.to.length, names: refused.names.join(", ") })}
              </span>
            </span>
            <span className="flex gap-3">
              <button className="btn" onClick={mover.drop}>
                {t("action.close")}
              </button>
              {taken && (
                <button className="btn" onClick={mover.force}>
                  {t(reservedBy.length ? "rack.force.reserved" : "rack.taken.force")}
                </button>
              )}
            </span>
          </div>
        </FootBar>
      )}
      {layers}
      {addForm}
      {adding?.mode === "outside" && <MountSheet rack={into?.rack ?? rack} inRack={inInto} spot={adding.spot} mode="outside" move={moves.move} onMode={onMode} onClose={() => setAdding(null)} />}
      {adding?.mode === "keep" && (
        <ReservationSheet rack={adding.rack} spot={adding.spot} head={(leave) => <AddModes mode="keep" onMode={(m) => m !== "keep" && leave(() => onMode(m))} />} onClose={() => setAdding(null)} />
      )}
      {keptSheets.sheets}
      {adding?.mode === "many" && <ManySheet rack={into?.rack ?? rack} inRack={inInto} spot={adding.spot} mode="many" onMode={onMode} onClose={() => setAdding(null)} />}
      {sending && <SendSheet devices={sending} from={sending.every((d) => d.rack_id === sending[0]!.rack_id) ? { id: sending[0]!.rack_id! } : undefined} move={moves.move} onClose={() => setSending(null)} onDone={() => setPicked(new Set())} />}
      {peek && (
        <QuickLook
          device={peek}
          me={me}
          onClose={() => setPeek(null)}
          onOpen={() => nav(`/devices/${peek.id}`)}
          more={
            operator && (
              <button
                className="btn mr-auto"
                onClick={() => {
                  setPeek(null);
                  setSending([byId.get(peek.id) ?? peek]);
                }}
              >
                <ArrowRightLeft size={14} className="max-sm:hidden" /> {t("rack.act.move")}
              </button>
            )
          }
        />
      )}
      {editing && <RackForm me={me} rack={rack} onClose={() => setEditing(false)} onDeleted={() => nav(`/plan/${rack.room_id}`)} />}
      {open === "copy" && <CopyRack rack={rack} devices={devices} onClose={() => setOpen(null)} />}
      {open === "beside" && (
        <BesideDialog
          rack={rack}
          beside={others}
          onClose={() => setOpen(null)}
          onPick={(ids) => {
            setOpen(null);
            setAll({ row: row ?? "front", with: ids.join(",") });
          }}
        />
      )}
      {open === "weigh" && <WeightDialog devices={devices} onClose={() => setOpen(null)} />}
      {open === "quiet" && <QuietSheet about={{ scope: "rack", id: rack.id, name: rack.name, place: { rack: rack.id, room: rack.room_id } }} operator={operator} onClose={() => setOpen(null)} />}
      {open === "qr" && <QrDialog rack={rack} onClose={() => setOpen(null)} />}
      {open === "print" && <PrintRack rack={rack} devices={devices} onClose={() => setOpen(null)} />}
    </>
  );
}

// KeptRow is a reservation in that list, at its lowest unit as the devices are. A press opens it.
function KeptRow({ r, onOpen }: { r: Kept; onOpen: () => void }) {
  const { t } = useT();
  return (
    <li>
      <button type="button" className="flex h-8 w-full items-center gap-2.5 px-4 text-left hover:bg-[var(--hover)] sm:px-5" onClick={onOpen}>
        {/* Under the boxes and the lights of the devices: its hatching, and the light of one past its day. */}
        <span className="cabinet inline-block h-3 w-4 flex-none rounded-[1px] border bg-[var(--bay)]" style={{ borderColor: KEPT_LINE, backgroundImage: HATCH }} aria-hidden="true" />
        <span className="min-w-0 flex-1 truncate">{r.name}</span>
        {r.over && <span className="dot dot-warn" title={t("issue.space.reservation_over")} role="img" aria-label={t("issue.space.reservation_over")} />}
        <span className="mono whitespace-nowrap text-ink-3">{spanOf(r)}</span>
      </button>
    </li>
  );
}

// DeviceRow is a device in the list beside the drawing, at the unit the drawing shows on its
// plate (its lowest), so that the two say the same. A press on the row shows the device beside the
// rack, its name opens its page, and the pointer over it marks its plate.
function DeviceRow({
  d,
  warn,
  picked,
  split,
  onToggle,
  onHot,
  onPeek,
}: {
  d: S["Device"];
  warn: boolean;
  picked: boolean;
  split: number;
  onToggle: () => void;
  onHot: (on: boolean) => void;
  onPeek: () => void;
}) {
  const { t } = useT();
  return (
    <li className="flex h-8 cursor-default items-center gap-2.5 px-4 sm:px-5 hover:bg-[var(--hover)]" onPointerEnter={() => onHot(true)} onPointerLeave={() => onHot(false)} onClick={onPeek}>
      <input type="checkbox" className="check" checked={picked} onChange={onToggle} onClick={(e) => e.stopPropagation()} aria-label={t("rack.select", { name: d.name })} />
      <Light d={d} />
      <span className="min-w-0 flex-1 truncate">
        <Link to={`/devices/${d.id}`} className={`hover:underline ${warn ? "text-bad" : ""}`} onClick={(e) => e.stopPropagation()}>
          {d.name}
        </Link>
      </span>
      {warn && <span className="flex-none text-xs text-bad">{t("rack.legend.overlap")}</span>}
      <PowerMark state={d.observed.power_state} stale={d.observed.power_stale} />
      {/* One width for all, so that the power lights stand in a column. */}
      <span className="mono text-right whitespace-nowrap text-ink-3" style={{ width: `${split}ch` }}>
        {unitOf(d)}
      </span>
    </li>
  );
}
