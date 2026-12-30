// The plan of one room, the page the app is built around. It fills the window under the header:
// the room on its paper, a floating toolbar at the top left, the legend of what the racks are
// painted by at the bottom left, a minimap at the top right, a strip of shortcuts along the
// bottom, and a side panel on the right for what is picked.
//
// Looking is the default. An operator turns editing on to draw: rows of racks, walls, areas and
// the rest with the tools of the rail (Rail.tsx, tools.ts), and to move, size, turn, copy, name
// and delete what is there. All of it stays on the page as one draft (lib/draft.ts), with undo
// and redo, until Save sends it in one request (POST /rooms/{id}/layout): all is saved or none,
// each change checked against the version it was made from.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  ChevronLeft,
  ClipboardPaste,
  Copy,
  CopyPlus,
  Lock,
  LockOpen,
  Maximize,
  Minus,
  PencilRuler,
  Plus,
  Redo2,
  RotateCw,
  RotateCwSquare,
  Scissors,
  Server as ServerIcon,
  Settings2,
  SlidersHorizontal,
  SquareDashedMousePointer,
  Trash2,
  Undo2,
} from "lucide-react";
import { Fragment, startTransition, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { flushSync } from "react-dom";
import { Link, useLocation, useNavigate, useSearchParams } from "react-router";
import { useBy } from "../../components/By";
import { ask } from "../../api/ask";
import { ApiError, api, call, type S } from "../../api/client";
import { ErrorNote, lost, useProblemText } from "../../components/Bits";
import { can } from "../../components/Header";
import { Dialog, useToast } from "../../components/Layer";
import { formatTime, useT } from "../../i18n";
import { kwText } from "../../lib/facts";
import {
  add,
  again,
  asAdded,
  blank,
  bySide,
  carry,
  change,
  countOf,
  drawn,
  drop,
  fill,
  isLocked,
  isNew,
  keptOf,
  keyFor,
  most,
  rebase,
  redo,
  remove,
  request,
  settle,
  started,
  step,
  through,
  undo,
  untied,
  type Added,
  type Draft,
  type Item,
  type Look,
  type Steps,
} from "../../lib/draft";
import { answerFor, bornOf, dropCopy, hasCopy, keepCopy, lowest, nameCopy, openElsewhere, readKept, sameThings, type Kept } from "../../lib/draftkeep";
import {
  acrossRun,
  alignBoxes,
  copyNames,
  coverOf,
  gapsOf,
  gapTo,
  guidesOf,
  keptIn,
  holdIn,
  inWall,
  scaleText,
  nameRun,
  posOfBox,
  readingOrder,
  resizeBox,
  rowLabel,
  scaleBar,
  sizeOf,
  snapAt,
  snapBox,
  spread,
  wallSpot,
  type Align,
  type Gap,
  type Guide,
  type Handle,
  type Point,
  type Rotation,
} from "../../lib/draw";
import { bounds, byPad, clamp, fit, footprint, freeSpot, nextRack, overlaps, rowSpot, sticksOut, tileName, toFloor, turnGroup, wheelZoom, within, zoomAt, aimed, nearer, MAX_SCALE, MIN_SCALE, PINCH, SOFT, type Box, type Pos, type Size, type View } from "../../lib/floor";
import { frameOf, type Quarter } from "../../lib/frame";
import { useHeat } from "../../lib/heat";
import { keep, recall } from "../../lib/keep";
import { keyOf } from "../../lib/keys";
import { calm } from "../../lib/motion";
import { useGone, useSeen } from "../../lib/recent";
import { Plan3D, camHome, type Cam, type Hand } from "./Plan3D";
import { Drawing, Minimap, levelOf, nameOf, notesShown } from "./Drawing";
import { DeviceForm } from "../../components/DeviceForm";
import { RackForm, RoomForm } from "./forms";
import { ExportMenu, usePlanPicture } from "./Export";
import { About, HoverCard } from "./HoverCard";
import { CableLines, GapField, Marks } from "./Marks";
import { Here } from "./Here";
import { PlanMenu, type MenuItem } from "./Menu";
import { PicturePanel, usePicture } from "./Picture";
import { densest, legend, look as lookOf, paints, rackStats, scaleOf, slatsOf, teamKinds, type Kind, type Paint } from "./paint";
import { HIDDEN, hiddenNow, layerOf, layerOfTool, type Layer } from "./layers";
import { KEY, Legend, STRIP, UNDER } from "./Legend";
import { linksOf } from "./links";
import { SidePanel, type Acts } from "./Panel";
import { unitsByObject, usePlant } from "./plant";
import { Rail, ToolPanel, toolWord } from "./Rail";
import { choicesFor, drawRacks, drawThing, firstName, kept as keptFree, objectKinds, racksRun, machine, runs, solid, thingLabel, things, tools, turnChoices, type Choices, type Floor, type ObjectKind, type ToolId } from "./tools";
import { askLeave, useLeaveGuard } from "../../components/Leave";
import { SkText, SkeletonLegend, SkeletonPaper, useArrive } from "../../components/Skeleton";
import { useReservations } from "../../components/kept";
import type { Band } from "./RackTop";
import { useMeAt } from "../../lib/where";
import { useTitled } from "../../lib/title";
import { useTeams } from "../../components/Teams";

// A conflict of a save: something drawn over here was changed by someone else meanwhile.
type Conflict = { entity: "rack" | "room_object"; id: number; current: S["Rack"] | S["RoomObject"] };

type Gesture =
  | { kind: "pan"; x0: number; y0: number; tx: number; ty: number; tap: string | null; moved: boolean }
  // was is what was picked before the press, which a press with Alt goes on from.
  | { kind: "move"; was: Set<string>; x0: number; y0: number; keys: string[]; start: Record<string, Pos>; around: Box | null; others: Box[]; moved: boolean; shift: boolean; tap: string }
  // A tool drawing from a point on the floor; under is the thing that was pressed, if one was.
  | { kind: "draw"; x0: number; y0: number; from: Point; under: string | null; moved: boolean }
  | { kind: "tape"; a: Point }
  // The picture under the plan, carried from where it lay.
  | { kind: "picture"; x0: number; y0: number; x: number; y: number; moved: boolean }
  | { kind: "size"; x0: number; y0: number; key: string; handle: Handle; box: Box; others: Box[]; moved: boolean }
  // tap is the locked thing that was pressed, if one was: a press picks it, a drag goes on over it.
  | { kind: "box"; x0: number; y0: number; x1: number; y1: number; add: boolean; base: Set<string>; moved: boolean; tap: string | null }
  | { kind: "pinch"; d0: number; s0: View; mx: number; my: number };

const PANEL = 360;
// The width the rail of tools takes at the left of the drawing, with the 12 px beside it.
const RAIL = 192;

// Pen is where a tool is: over a point of the floor, or drawn from one to another. What it would
// put down is worked out from it, so that a turn or another size shows under a resting pointer.
type Pen = { from: Point; to: Point; dragged: boolean; free: boolean };
// Step is what a move of the pointer says, also of one that is taken again at its release.
type Step = Pick<React.PointerEvent, "clientX" | "clientY" | "pointerId" | "pointerType" | "buttons" | "altKey" | "shiftKey">;
const stepOf = ({ clientX, clientY, pointerId, pointerType, buttons, altKey, shiftKey }: Step): Step => ({ clientX, clientY, pointerId, pointerType, buttons, altKey, shiftKey });

// What was copied last, kept over the rooms: a row of one hall can be put down in another.
let clip: Added[] = [];

export function Editor({ me: anywhere, roomId }: { me: S["Me"]; roomId: number }) {
  const me = useMeAt(anywhere, { room_id: roomId });
  const ctx = useT();
  const { t } = ctx;
  const toast = useToast();
  const problem = useProblemText();
  const qc = useQueryClient();
  const operator = can(me, "operator");
  const [params, setParams] = useSearchParams();
  const nav = useNavigate();
  const here = useLocation();

  const roomQ = useQuery(ask.room(roomId));
  const racksQ = useQuery(ask.racksIn(roomId));
  const objsQ = useQuery(ask.objectsIn(roomId));
  // Every device in the room, for what the racks are painted by and the panel's elevation.
  const devsQ = useQuery(ask.devicesIn(roomId));
  const rolesQ = useQuery(ask.roles());
  // What the UPSes, cooling units and sensors of the room say, by the room objects that stand for them.
  const plantQ = usePlant(roomId);
  const units = useMemo(() => unitsByObject(plantQ.data?.items, objsQ.data?.items), [plantQ.data, objsQ.data]);

  const room = roomQ.data;
  useSeen(room ? { kind: "room", id: room.id, name: room.name, where: room.site_name } : null);
  useGone("room", roomId, lost(roomQ));
  // The room is drawn once it and all that stands in it have come: drawn as the room came, its
  // racks and then its walls appeared on it one after the other. Until then a soft block holds
  // the paper's place.
  const loaded = !!room && !!racksQ.data && !!objsQ.data;
  // The drawing fades in where the block stood, when the plan had to wait for it.
  const arrive = useArrive(loaded);
  // An answer that fails while the plan is on the page (the server restarting, a network away for
  // a minute) leaves the plan, with the moves made on it: only with nothing to show does the
  // error take its place.
  const failed = loaded && !lost(roomQ) ? null : roomQ.error || racksQ.error || objsQ.error;
  // While the plan is being saved the page goes on showing what was stored before: the event that
  // tells of the save can come ahead of its answer, and each new rack stood there twice until it
  // did, drawn and stored, with a warning of names given twice.
  const [before, setBefore] = useState<{ racks: S["Rack"][]; objects: S["RoomObject"][] } | null>(null);
  const saving = !!before;
  const racks = useMemo(() => before?.racks ?? racksQ.data?.items ?? [], [before, racksQ.data]);
  const objects = useMemo(() => before?.objects ?? objsQ.data?.items ?? [], [before, objsQ.data]);
  const devices = useMemo(() => devsQ.data?.items ?? [], [devsQ.data]);

  // The drawing: what is stored, with the draft laid over it.
  const [steps, setSteps] = useState<Steps>(started);
  const draft = steps.now;
  const laid = useMemo<Item[]>(() => drawn(racks, objects, draft, room?.name), [racks, objects, draft, room?.name]);
  // The plan as it is looked at, turned by quarters or not, kept for the next visit of the room
  // (lib/frame.ts). From here on a place is one that is seen: what is changed is turned back as it goes
  // into the draft (commit), and what is stored stays as it is in a thing's rack or obj.
  const turnKey = `planTurn.${roomId}`;
  const [quarter, setQuarter] = useState<Quarter>(() => (Number(recall(turnKey)) % 4 || 0) as Quarter);
  const [floorW, floorD, tile] = [room?.width_mm ?? 1, room?.depth_mm ?? 1, room?.tile_mm || 600];
  const floor = useMemo(() => frameOf(floorW, floorD, tile, quarter), [floorW, floorD, tile, quarter]);
  // The one thing being resized has the size it is pulled to until the pointer lets it go.
  const [sized, setSized] = useState<{ key: string; size: Size; box: Box } | null>(null);
  const seen = useMemo(() => (floor.turn ? laid.map((i) => ({ ...i, pos: floor.see(i.pos, i.size) })) : laid), [laid, floor]);
  const items = useMemo(() => (sized ? seen.map((i) => (i.key === sized.key ? { ...i, size: sized.size } : i)) : seen), [seen, sized]);
  const byKey = useMemo(() => new Map(items.map((i) => [i.key, i])), [items]);

  // Editing and the picked items.
  const [editing, setEditing] = useState(() => operator && params.get("edit") === "1");
  const [selected, setSelected] = useState<Set<string>>(() => {
    const r = Number(params.get("rack"));
    return new Set(r ? [`rack:${r}`] : []);
  });
  // The tool in hand, what the tools are set to, and the names of the racks drawn last.
  const [tool, setTool] = useState<ToolId>("select");
  const [set, setChoices] = useState<Choices | null>(null);
  const choices = useMemo(() => set ?? choicesFor(racks, recall("planPair") !== "off", (90 * floor.turn) as Rotation), [set, racks, floor]);
  const [drew, setDrew] = useState<string[]>([]);
  const [pen, setPen] = useState<Pen | null>(null);
  const [tape, setTape] = useState<{ a: Point; b: Point } | null>(null);
  const [guides, setGuides] = useState<Guide[]>([]);
  // Whether a phone shows what the tool is set to, over the lower half of the drawing.
  const [toolOpen, setToolOpen] = useState(false);
  // Counts up when the words of the thing just put down are to be typed.
  const [naming, setNaming] = useState<string | null>(null);
  const [touch, setTouch] = useState(false);
  const [preview, setPreview] = useState<Record<string, Pos> | null>(null);
  // typing is the side of what is picked whose distance is being typed.
  const [typing, setTyping] = useState<Gap["side"] | null>(null);
  const [marquee, setMarquee] = useState<{ x: number; y: number; w: number; h: number } | null>(null);
  const [paint, setPaint] = useState<Paint>(() => {
    const p = recall("paint") as Paint | null;
    return p && (paints as readonly string[]).includes(p) ? p : "health";
  });
  const teams = useTeams().data?.items;
  // What has a colour of its own in the legend: the roles, or the teams when the racks are painted by whose they are.
  const roles = useMemo<Kind[]>(() => (paint === "team" ? teams && teamKinds(teams) : rolesQ.data?.items) ?? [], [paint, teams, rolesQ.data]);
  // The plan drawn from above (2D) or standing up to look at (3D); kept for the next visit.
  // Editing begins on the drawing, where the tools are; 3D shows there what is drawn so far. The
  // choice for looking comes back when editing ends, whichever way editing was begun.
  const [mode, setModeState] = useState<"2d" | "3d">(() => (recall("planView") === "3d" ? "3d" : "2d"));
  const setMode = (m: "2d" | "3d") => {
    setModeState(m);
    keep("planView", m);
  };
  const [cam, setCam] = useState<Cam>(camHome);
  const [editView, setEditView] = useState<"2d" | "3d">("2d");
  const shownView = editing ? editView : mode;
  const changeView = (m: "2d" | "3d") => (editing ? setEditView(m) : setMode(m));
  const in3d = shownView === "3d";
  // Whether the block has room for the racks' numbers, which it has only from near.
  const [noted3d, setNoted3d] = useState(false);
  const [conflicts, setConflicts] = useState<Conflict[] | null>(null);
  // The open form: a stored rack's, one drawn and not saved yet, a new device's for a rack, or
  // the room's.
  const [form, setForm] = useState<{ kind: "rack"; rack: S["Rack"]; look?: S["Rack"] } | { kind: "draft"; key: string; rack: S["RackInput"] } | { kind: "device"; rack: S["Rack"] } | { kind: "room" } | null>(null);
  const [leavingEdit, setLeavingEdit] = useState(false);
  // The sites, for the room's form only.
  const sitesQ = useQuery({ queryKey: ["sites"], queryFn: () => call(api.GET("/sites")), enabled: form?.kind === "room" });

  const posOf = useCallback((i: Item) => preview?.[i.key] ?? i.pos, [preview]);
  const count = countOf(draft);
  const dirty = count > 0;

  // The size of the drawing area, and the view: fitted to the room when it is first known.
  const area = useRef<HTMLDivElement>(null);
  const frame = useRef<HTMLDivElement>(null);
  // surface is what of the drawing takes the presses: as large as the area.
  const surface = useRef<HTMLDivElement>(null);
  // The same for what has to be done as it comes and goes: it is there once everything of the room has come,
  // and another one after the 3D view.
  const [laidOut, setLaidOut] = useState<HTMLDivElement | null>(null);
  const onSurface = useCallback((el: HTMLDivElement | null) => {
    surface.current = el;
    setLaidOut(el);
  }, []);
  const [size, setSize] = useState({ w: 0, h: 0 });
  // Where the floating toolbar ends, measured: the room is fitted under it, in 2D and 3D. It
  // wraps to two lines on a phone, and its buttons differ while editing.
  const head = useTitled<HTMLHeadingElement>();
  const toolbar = useRef<HTMLDivElement>(null);
  const [toolsBottom, setToolsBottom] = useState(64);
  // In how narrow an area its words went to a second line, by what they were: with signs in place of some they go on one.
  const [crowded, setCrowded] = useState({ of: "", w: 0 });
  // How tall the legend is, at the foot of the drawing: the rail of tools ends over it. It has two
  // lines beside the panel of a small laptop, and lay over the last tools there.
  const [legendHigh, setLegendHigh] = useState(52);
  const legendBar = useCallback((el: HTMLDivElement | null) => {
    if (!el) return;
    const read = () => setLegendHigh(el.offsetHeight);
    read();
    const ro = new ResizeObserver(read);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  // Whether the list of all the shortcuts is open.
  const [keysOpen, setKeysOpen] = useState(false);
  useLayoutEffect(() => {
    const el = toolbar.current;
    if (!el) return;
    const read = () => setToolsBottom(el.offsetTop + el.offsetHeight);
    read();
    const ro = new ResizeObserver(read);
    ro.observe(el);
    return () => ro.disconnect();
    // The toolbar is another element after an error took the plan's place.
  }, [!failed]);
  const [frameW, setFrameW] = useState(0);
  const [view, setView] = useState<View | null>(null);
  useLayoutEffect(() => {
    const el = area.current;
    const all = frame.current;
    if (!el || !all) return;
    const measure = () => {
      setSize({ w: el.clientWidth, h: el.clientHeight });
      setFrameW(all.clientWidth);
    };
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    ro.observe(all);
    measure();
    return () => ro.disconnect();
  }, [room, !failed]);
  // The phone's layout (the panel rising from the foot) wherever the side panel would leave the
  // drawing under 640 px. Judged by the whole editor, not the drawing: the drawing narrows when
  // the side panel opens, and judging by it flipped the layout back and forth on a tablet.
  const narrow = frameW > 0 && frameW < 640 + PANEL;
  // What is picked has the side panel: beside the drawing, or on a phone over its lower half.
  // While editing the panel stays beside it, picked or not: opening under the hand that had just
  // taken hold of a rack, it moved the plan and the rack slid away from the pointer.
  const picked = [...selected].map((k) => byKey.get(k)).filter((i): i is Item => !!i);
  // loose is what of it is not locked: what is moved, turned, lined up and deleted.
  const loose = picked.filter((i) => !isLocked(i));
  // shown is what is in sight, and can be picked (layers.ts).
  const [hidden, setHidden] = useState(hiddenNow);
  const shown = useMemo(() => (hidden.size ? items.filter((i) => !hidden.has(layerOf(i))) : items), [items, hidden]);
  // standing is what is in sight for 3D, where it is stored.
  const standing = useMemo(() => (hidden.size ? laid.filter((i) => !hidden.has(layerOf(i))) : laid), [laid, hidden]);
  const hide = (l: Layer, on: boolean) => {
    const next = new Set(hidden);
    if (on) next.add(l);
    else next.delete(l);
    setHidden(next);
    keep(HIDDEN, [...next].join(","));
    if (!on) return;
    setSelected((s) => new Set([...s].filter((k) => byKey.has(k) && layerOf(byKey.get(k)!) !== l)));
    // What is put out of sight is not drawn on either: its tool is put away.
    if (layerOfTool(tool) === l) take("select");
  };
  // What the one rack picked is cabled to, for the lines of it and the list in the panel.
  const cabled = picked.length === 1 && picked[0]!.rack && !isNew(picked[0]!) ? picked[0]! : null;
  const cablesQ = useQuery({
    queryKey: ["cables", { rack_id: cabled?.id }],
    queryFn: () => call(api.GET("/cables", { params: { query: { rack_id: cabled!.id, limit: 10000 } } })),
    enabled: !!cabled,
  });
  const links = useMemo(() => (cabled && cablesQ.data ? linksOf(cabled.id, cablesQ.data.items) : null), [cabled?.id, cablesQ.data]);
  // What is picked by other ways than a press on it (a search, a name in the panel, a step back)
  // comes in sight, and so does what a tool in hand puts down.
  const wanted = [...new Set([...picked.map(layerOf), layerOfTool(tool)])].find((l) => l && hidden.has(l));
  useEffect(() => {
    if (wanted) hide(wanted, false);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- by what is wanted alone
  }, [wanted]);
  // A tool in hand has the panel; on a phone, where it lies over the drawing, only when asked for.
  const drawing = editing && !in3d && tool !== "select";
  // Whether the tool puts something down where it is pressed, and whether it is the one of the
  // picture under the plan.
  const draws = drawing && tool !== "measure" && tool !== "picture";
  const laying = drawing && tool === "picture";
  const pic = usePicture(room);
  const picture = usePlanPicture(roomId, paint, hidden);
  // Whether a length is being measured on the picture, to make it its real size.
  const [scaling, setScaling] = useState(false);
  const paneled = drawing ? !narrow || toolOpen : picked.length > 0 || (editing && (dirty || !narrow));
  // On a phone the panel lies over the lower half of the drawing. While editing it comes up only for
  // what is pressed, once the finger has let go: up at the first touch, it lay over the rack that was
  // being dragged. Until then it is one line at the foot, with the save.
  const [raised, setRaised] = useState(() => !!params.get("rack"));
  const low = paneled && narrow && editing && !drawing && !raised;
  const panelOpen = paneled && !low;
  // The rail's room is kept while 3D is looked at, so that the drawing is where it was after it.
  const rail = editing && !narrow ? RAIL : 0;
  // middle is the middle of the drawing that can be seen once the panel is open, and viewAt the
  // view that puts a box there.
  const middle = () => ({
    x: (narrow ? frameW : frameW - PANEL + rail + beside) / 2,
    y: narrow ? (toolsBottom + size.h - window.innerHeight * 0.52) / 2 : size.h / 2,
  });
  const viewAt = (b: Box, s: number): View => {
    const m = middle();
    return { s, tx: m.x - (b.x + b.w / 2) * s, ty: m.y - (b.y + b.d / 2) * s };
  };
  const roomBox = room ? floor.room : null;
  // The view that shows the whole room, leaving room for the toolbar above the paper and the
  // legend and shortcut strip below it. The zoom shown in the toolbar is relative to it.
  // The margin has the room's walls and the names of its tiles in it, and at the foot and the right
  // the lengths, which take more.
  const margin = narrow ? 34 : 40;
  const lengths = narrow ? 0 : 28;
  // Whether the legend stands at the left of the drawing and not under it: where the room is then
  // drawn bigger. The side panel does not count, or the legend would change places as it opens.
  const aside = useMemo(() => {
    if (narrow || editing || size.h < 560) return false;
    if (!room) return true;
    const at = (w: number, h: number) => Math.min((w - 2 * margin - lengths) / floor.room.w, (h - 2 * margin - lengths) / floor.room.d);
    const high = size.h - toolsBottom - 12;
    return at(frameW - KEY, high - STRIP) > at(frameW, high - UNDER);
  }, [room, floor, narrow, editing, size.h, frameW, toolsBottom, margin, lengths]);
  // On a phone that lies on its side the tools and the legend stand at the left, one over the other, and the room has all
  // of the height beside them: over and under it they left it a third of that.
  const lying = !editing && size.h > 0 && size.h < 480 && size.w >= 560;
  const beside = lying ? Math.round(size.w * 0.46) : aside ? KEY : 0;
  const fitted = useMemo(() => {
    if (!room || !size.w) return null;
    // Under the toolbar, as tall as it is: on a phone it takes two lines.
    const top = lying ? 0 : toolsBottom + 12;
    const bottom = lying ? 0 : narrow ? 120 : aside ? STRIP : UNDER;
    const v = fit(floor.room, size.w - rail - beside - lengths, Math.max(120, size.h - top - bottom - lengths), margin);
    // On a phone the paper sits just under the toolbar, since a picked rack's sheet rises
    // over the lower half; on a wider screen it is centred, beside the rail while editing.
    return { ...v, tx: v.tx + rail + beside, ty: narrow && !lying ? top + margin : v.ty + top };
  }, [room, floor, size.w, size.h, narrow, lying, toolsBottom, rail, aside, beside, margin, lengths]);
  // glideTo moves the view to another one smoothly, in 420 ms that ease out: the drawing is
  // drawn by its viewBox, which CSS cannot animate, so each frame sets the view on the way.
  const viewNow = useRef(view);
  viewNow.current = view;
  const glide = useRef(0);
  // Where a glide under way is going, or null.
  const goal = useRef<View | null>(null);
  // The zoom under way: to which size, about which point, and how softly.
  const zoom = useRef<{ s: number; x: number; y: number; soft: number } | null>(null);
  // base is the view the plan is drawn for while the view moves (Drawing's base): it is drawn anew
  // once nothing has moved the view for a moment, and what is asked of it by then comes first.
  const [base, setBase] = useState<View | null>(null);
  const rest = useRef(0);
  const moving = useCallback(() => {
    const from = viewNow.current;
    if (!from) return;
    setBase((b) => b ?? from);
    window.clearTimeout(rest.current);
    rest.current = window.setTimeout(() => startTransition(() => setBase(null)), 140);
  }, []);
  useEffect(() => () => window.clearTimeout(rest.current), []);
  // look sets the view at once, as the person moves it: a glide under way ends where it is, or
  // its next frame would take the wheel's step back. on is a step of a movement that goes on.
  const look = useCallback((to: View | null | ((v: View | null) => View | null), on = false) => {
    cancelAnimationFrame(glide.current);
    goal.current = zoom.current = null;
    if (on) moving();
    setView(to);
  }, [moving]);
  const fitView = useCallback(() => fitted && look(fitted), [fitted, look]);
  // zoomTo makes the plan so much bigger about a point of the area, softly: a notch of the wheel at a time it leapt from
  // size to size.
  const zoomTo = useCallback((by: number, x: number, y: number, soft = SOFT) => {
    const from = viewNow.current;
    if (!from) return;
    const s = aimed(from.s, zoom.current?.s, by, MIN_SCALE, MAX_SCALE);
    if (calm()) return look(zoomAt(from, s / from.s, x, y), true);
    const going = zoom.current !== null;
    zoom.current = { s, x, y, soft };
    if (going) return;
    cancelAnimationFrame(glide.current);
    goal.current = null;
    let last = performance.now();
    const step = (now: number) => {
      const [at, to] = [viewNow.current, zoom.current];
      if (!at || !to) return;
      const next = nearer(at.s, to.s, Math.max(1, now - last), to.soft);
      last = now;
      moving();
      setView((viewNow.current = zoomAt(at, next / at.s, to.x, to.y)));
      if (next !== to.s) glide.current = requestAnimationFrame(step);
      else zoom.current = null;
    };
    glide.current = requestAnimationFrame(step);
  }, [look, moving]);
  const glideTo = useCallback((to: View) => {
    cancelAnimationFrame(glide.current);
    zoom.current = null;
    const from = viewNow.current;
    if (!from || calm()) return look(to);
    goal.current = to;
    const t0 = performance.now();
    const step = (now: number) => {
      // The time of a frame is when it began, which may be before this was asked: the plan went the other way for one.
      const p = Math.min(1, Math.max(0, now - t0) / 420);
      const e = 1 - (1 - p) ** 4;
      moving();
      setView({ s: from.s + (to.s - from.s) * e, tx: from.tx + (to.tx - from.tx) * e, ty: from.ty + (to.ty - from.ty) * e });
      if (p < 1) glide.current = requestAnimationFrame(step);
      else goal.current = null;
    };
    glide.current = requestAnimationFrame(step);
  }, [look, moving]);
  useEffect(() => () => cancelAnimationFrame(glide.current), []);
  // While the plan is as fitted, it stays fitted when the room it has changes: the toolbar
  // grows or shrinks (on a phone, entering editing adds a line), or the side panel opens or
  // closes beside it. It glides to the new fit, so the whole room stays in sight and nothing is
  // left under the panel. A plan someone has zoomed or moved stays where they put it.
  const lastFit = useRef<View | null>(null);
  useEffect(() => {
    const was = lastFit.current;
    lastFit.current = fitted;
    if (!fitted || !was || !view || zoom.current) return;
    // On the way to a fit that has changed meanwhile (the toolbar's lines come after the panel)
    // it is the fit it was going to that counts, not where it is: it stopped short of both.
    const at = goal.current ?? view;
    const atFit = Math.abs(at.s - was.s) < 1e-9 && Math.abs(at.tx - was.tx) < 0.5 && Math.abs(at.ty - was.ty) < 0.5;
    if (atFit && (was.s !== fitted.s || was.tx !== fitted.tx || was.ty !== fitted.ty)) glideTo(fitted);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [fitted]);
  useEffect(() => {
    if (view || !room || !size.w || !racksQ.data) return;
    // Opened with its panel: first the panel takes its place, or the plan would slide over.
    if (panelOpen && !narrow && size.w > frameW - PANEL) return;
    const first = [...selected][0];
    const it = first ? byKey.get(first) : undefined;
    // A room whose rack names can be read with all of it in sight is shown whole: closer, the
    // plan of a small room stood half out of the window for nothing.
    if (it && !(fitted && fitted.s * 600 >= 36)) {
      // Opened at a rack: centre on it, close enough to read the names around it.
      setView(viewAt(footprint(it.pos, it.size), nearScale(size)));
    } else fitView();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [view, room, size.w, size.h, racksQ.data, byKey, selected, fitView]);

  // The address keeps the picked rack and editing, so a link or a reload opens the same.
  useEffect(() => {
    const keys = [...selected];
    // One not saved yet has no address.
    const rack = keys.length === 1 && /^rack:\d/.test(keys[0]!) ? keys[0]!.slice(5) : "";
    const next = new URLSearchParams(params);
    // The device it was opened for goes with its rack.
    if (next.get("rack") !== rack) next.delete("device");
    if (rack) next.set("rack", rack);
    else next.delete("rack");
    if (editing) next.set("edit", "1");
    else next.delete("edit");
    if (next.toString() !== params.toString()) setParams(next, { replace: true });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [selected, editing]);

  // Items deleted elsewhere, or taken back by an undo, drop out of the selection.
  useEffect(() => {
    if (racksQ.data && objsQ.data && [...selected].some((k) => !byKey.has(k))) setSelected(new Set([...selected].filter((k) => byKey.has(k))));
  }, [byKey, selected, racksQ.data, objsQ.data]);
  // unsure is whether what is drawn may be on the plan already: a save had no answer, and may have
  // been made all the same, or be made yet. Until one has an answer, the plan is read before
  // anything is sent again, as a wall sent twice stood there twice.
  const unsure = useRef(false);
  // So it is when the copy kept of it (below) is gone and this editor did not let go of it: a tab
  // too busy or put to sleep to say that it is open had its drawing offered in another one.
  const [copy] = useState(() => nameCopy(me.user.id, roomId));
  const kept = useRef(false);
  const checkCopy = () => {
    if (kept.current && (!hasCopy(copy) || slept())) unsure.current = true;
  };
  // A tab that wakes up may still see the copy that is gone: what the others did to the storage
  // reaches it after the key that is pressed first, and saved then the drawing was there twice. It
  // knows that it slept by a clock that had stopped.
  const awake = useRef(0);
  const slept = () => {
    const was = awake.current;
    awake.current = Date.now();
    return was > 0 && awake.current - was > 2500;
  };
  useEffect(() => {
    if (!dirty) return;
    awake.current = Date.now();
    const clock = setInterval(checkCopy, 1000);
    return () => {
      clearInterval(clock);
      awake.current = 0;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- it runs while there is a drawing to lose
  }, [dirty]);
  // So do changes to what someone else deleted meanwhile.
  useEffect(() => {
    if (!racksQ.data || !objsQ.data) return;
    checkCopy();
    // Said of what is lost with it: a rack moved here went from the plan without a word.
    const there = bornOf(racks, objects);
    const lost = Object.entries(draft.edits).filter(([k]) => !there.has(k));
    if (lost.length) toast(t("plan.gone_named", { names: lost.slice(0, 5).map(([, e]) => e.base.name || t("plan.gone_thing")).join(", ") }), "bad");
    setSteps((h) => {
      const now = settle(h.now, racks, objects, unsure.current);
      return now === h.now ? h : { ...h, now };
    });
  }, [racks, objects, racksQ.data, objsQ.data]);
  // bring moves the view to something picked out of sight, at the zoom it is at.
  const bring = (i: Item) => {
    if (!view) return;
    const b = footprint(posOf(i), i.size);
    const x0 = view.tx + b.x * view.s;
    const y0 = view.ty + b.y * view.s;
    const right = narrow ? size.w : frameW - PANEL;
    const foot = narrow ? size.h - window.innerHeight * 0.52 : size.h - STRIP;
    if (x0 < rail || x0 + b.w * view.s > right || y0 < toolsBottom || y0 + b.d * view.s > foot) glideTo(viewAt(b, view.s));
  };

  // reach goes to a rack that was asked for by name: nearer, where the names round it cannot be read
  // yet, and to it if it is out of sight.
  const reach = (i: Item) => {
    if (!view) return;
    if (view.s * 600 >= 36) bring(i);
    else glideTo(viewAt(footprint(posOf(i), i.size), Math.max(view.s, nearScale(size))));
  };
  // A rack found by the search while the plan is open is shown on it (Search.tsx): the address
  // changes under the page, which stays. In 3D the view goes there itself.
  const [sought, setSought] = useState<{ key: string; n: number } | null>(null);
  useEffect(() => {
    if (!loaded || !view || !(here.state as { show?: boolean } | null)?.show) return;
    const i = byKey.get(keyFor("rack", Number(params.get("rack"))));
    if (!i) return;
    if (drawing) take("select");
    setSelected(new Set([i.key]));
    setRaised(true);
    setSought((s) => ({ key: i.key, n: (s?.n ?? 0) + 1 }));
    if (!in3d) reach(i);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- once for each time it is asked
  }, [here.key, loaded]);

  // Leaving with a drawing not saved asks first, inside the app and when the tab is closed. Inside
  // the app it is the shell's one blocker that holds the navigation (components/Leave.tsx): a
  // router keeps only one, and a second one in a form would have taken this one's place.
  const [held, setHeld] = useState<{ go: () => void; stay: () => void } | null>(null);
  useLeaveGuard(
    () => dirty,
    (go, stay) => setHeld({ go, stay }),
    // A copy of the drawing is kept in this browser, and offered after a new sign-in.
    { kept: true },
  );
  useEffect(() => {
    if (!dirty) return;
    const stop = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = "";
    };
    window.addEventListener("beforeunload", stop);
    return () => window.removeEventListener("beforeunload", stop);
  }, [dirty]);

  // edit is every change a person makes to the drawing. None is taken while the plan is being
  // saved: the answer clears what was sent, and what was drawn meanwhile went with it.
  const edit = (f: (h: Steps) => Steps) => {
    if (!saving) setSteps(f);
  };
  // commit gives things a new look as one step that undo takes back.
  // With on it is one step with the one before.
  const commit = (to: Record<string, Partial<Look>>, on = false) => edit((h) => (on ? again : step)(h, change(h.now, byKey, Object.fromEntries(Object.entries(to).map(([k, l]) => [k, stored(k, l)])))));
  // stored is a new look of a thing as the draft holds it: its place turned back to where it is with
  // the plan as it is stored.
  const stored = (key: string, l: Partial<Look>): Partial<Look> => {
    const i = byKey.get(key);
    if (!floor.turn || !i || ["x", "y", "rotation", "w", "d"].every((f) => l[f as keyof Look] === undefined)) return l;
    return { ...l, ...floor.store({ x: l.x ?? i.pos.x, y: l.y ?? i.pos.y, rotation: l.rotation ?? i.pos.rotation }, { w: l.w ?? i.size.w, d: l.d ?? i.size.d }) };
  };
  // What is drawn and not saved is kept in this browser as it grows (lib/draftkeep.ts), under a
  // name of this editor's own, and what was left behind is offered when the room is opened again.
  const born = useMemo(() => bornOf(racks, objects), [racks, objects]);
  useEffect(() => {
    if (!room) return;
    checkCopy();
    keepCopy(copy, room, born, draft, new Date());
    kept.current = hasCopy(copy);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- written as the drawing grows
  }, [draft, copy, room?.created_at]);
  useEffect(() => answerFor(copy), [copy]);
  // Asked once, when the plan has come: a drawing open in another tab is that tab's to save.
  const drawnYet = useRef(false);
  drawnYet.current = dirty;
  const [left, setLeft] = useState<Kept | null>(null);
  useEffect(() => {
    if (!operator || !loaded || !room) return;
    const copies = readKept(me.user.id, room, new Date()).filter((k) => k.name !== copy);
    if (!copies.length) return;
    let gone = false;
    void openElsewhere().then((open) => {
      // Someone quick has begun to draw: theirs goes on, and the copy waits for the next visit.
      if (!gone && !drawnYet.current && !gesture.current) setLeft(copies.find((k) => !open.has(k.name)) ?? null);
    });
    return () => {
      gone = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- once for the room
  }, [loaded]);
  // Less what is on the plan by now; with nothing left of it there is nothing to ask.
  const offer = useMemo(() => (left ? settle(sameThings(left, born), racks, objects, true) : null), [left, born, racks, objects]);
  const offered = offer ? countOf(offer) : 0;
  const letBe = () => {
    if (left) dropCopy(left.name);
    setLeft(null);
  };
  useEffect(() => {
    if (offer && !offered) letBe();
    // eslint-disable-next-line react-hooks/exhaustive-deps -- by what is offered alone
  }, [offer, offered]);
  const takeUp = (d: Draft) => {
    lastNew.current = Math.min(lastNew.current, lowest(d));
    // Its tab may have sent it before it went.
    unsure.current = true;
    // Under this editor's name before the old copy goes.
    if (room) keepCopy(copy, room, born, d, new Date());
    setSteps((h) => step(h, d));
    startEditing();
    letBe();
  };
  // A step back or forth may lead to a change of what someone else deleted since, or to what has
  // been saved.
  const clean = (h: Steps): Steps => ({ ...h, now: settle(h.now, racks, objects, unsure.current) });
  const back = () => edit((h) => clean(undo(h)));
  const forth = () => edit((h) => clean(redo(h)));
  // put adds new things to the drawing and picks them. Until they are saved they are known by
  // numbers below 0, which no stored thing has. It gives their keys: none when they are not
  // taken, as more than a save can hold are not.
  const lastNew = useRef(0);
  const put = (list: Added[]): string[] => {
    if (saving || list.length === 0) return [];
    const of = (e: Added["entity"]) => [...Object.values(draft.added), ...list].filter((a) => a.entity === e).length;
    if (of("rack") > most || of("room_object") > most) {
      toast(t("plan.too_many", { n: most.toLocaleString("en") }), "bad");
      return [];
    }
    const made = Object.fromEntries(list.map((a) => [keyFor(a.entity, --lastNew.current), a]));
    setSteps((h) => step(h, add(h.now, made)));
    setSelected(new Set(Object.keys(made)));
    return Object.keys(made);
  };

  // Snapping is to half a floor tile, the grid racks are set out on.
  const grid = (room?.tile_mm || 600) / 2;

  // boxes is the floor every thing covers now.
  const boxes = useMemo(() => items.map((i) => ({ i, b: footprint(posOf(i), i.size) })), [items, posOf]);
  const boxOf = (i: Item) => footprint(posOf(i), i.size);
  // inside keeps things in the room: where some of them would stand past a wall, all of them go
  // back by as much, and keep their places to each other. Nothing said so when a rack was carried
  // out of the room, and it was saved where neither the fitted plan nor the minimap showed it.
  const inside = <T extends { x: number; y: number }>(list: { to: T; box: Box }[]): T[] => {
    const all = bounds(list.map((l) => l.box));
    const by = all && roomBox ? holdIn(all, roomBox) : { x: 0, y: 0 };
    return list.map(({ to }) => ({ ...to, x: to.x + by.x, y: to.y + by.y }));
  };
  const turnSelection = () => {
    if (!loose.length) return;
    const to = turnGroup(loose.map((i) => ({ pos: posOf(i), size: i.size })));
    const there = inside(loose.map((i, n) => ({ to: to[n]!, box: footprint(to[n]!, i.size) })));
    commit(Object.fromEntries(loose.map((i, n) => [i.key, there[n]!])));
  };
  // shift moves each of the things picked by its own way.
  const shift = (by: Point[], on = false) => {
    const there = inside(
      loose.map((i, n) => {
        const to = { ...i.pos, x: i.pos.x + by[n]!.x, y: i.pos.y + by[n]!.y };
        return { to, box: footprint(to, i.size) };
      }),
    );
    commit(Object.fromEntries(loose.map((i, n) => [i.key, there[n]!])), on);
  };
  const nudge = (dx: number, dy: number, on = false) => shift(loose.map(() => ({ x: dx, y: dy })), on);
  // lock holds what is picked where it is, or lets it go.
  const lock = (on: boolean) => commit(Object.fromEntries(picked.map((i) => [i.key, { locked: on }])));

  // layDown puts copies of some things on the plan: beside where they came from, or about a
  // point. One thing goes beside itself along its row; a row goes across, an aisle away, and
  // becomes the next row. Where something stands there, they go to the nearest floor that is free.
  const layDown = (list: Added[], about: Point | null) => {
    if (!room || !list.length) return;
    const was = list.map((a) => {
      const l = a.entity === "rack" ? { w: a.rack.width_mm!, d: a.rack.depth_mm!, ...a.rack } : { w: a.object.w_mm, d: a.object.d_mm, ...a.object };
      const s = { w: l.w, d: l.d };
      const p = floor.see({ x: l.x_mm, y: l.y_mm, rotation: l.rotation ?? 0 }, s);
      return { a, p, s, b: footprint(p, s) };
    });
    const all = bounds(was.map((w) => w.b))!;
    const run = list.length > 1 ? acrossRun(was.map((w) => w.b)) : was[0]!.p.rotation % 180 === 0;
    // Across the run for several, along it for one.
    const below = list.length > 1 ? run : !run;
    const aisle = list.length > 1 ? choices.rack.aisle : 0;
    const want = about ? { x: about.x - all.w / 2, y: about.y - all.d / 2 } : below ? { x: all.x, y: all.y + all.d + aisle } : { x: all.x + all.w + aisle, y: all.y };
    const solids = boxes.filter((x) => keptFree(x.i)).map((x) => x.b);
    const firm = list.some((a) => a.entity === "rack" || solid({ obj: a.object }));
    const free = (b: Box) => within(b, roomBox!) && !solids.some((o) => overlaps(b, o));
    let there = { ...all, ...want };
    // Past what stands there already: one rack goes to the end of its row, a row to behind the
    // next one, instead of into the aisle between them.
    for (let i = 0; firm && !about && i < 200 && within(there, roomBox!) && !free(there); i++) {
      there = below ? { ...there, y: there.y + all.d + aisle } : { ...there, x: there.x + all.w + aisle };
    }
    const spot = keptIn(!firm || free(there) ? there : { ...all, ...(freeSpot({ w: all.w, d: all.d }, there.x + all.w / 2, there.y + all.d / 2, roomBox!, solids, grid) ?? { x: all.x + grid, y: all.y + grid }) }, roomBox!);
    const dx = Math.round(spot.x - all.x);
    const dy = Math.round(spot.y - all.y);
    // Racks are named in the order they stand in; numbered things count on.
    const taken = new Set(racksNow.map((r) => r.name.toLowerCase()));
    const order = readingOrder(
      was.map((w) => w.b),
      run,
    ).filter((n) => list[n]!.entity === "rack");
    const names = copyNames(
      order.map((n) => (list[n] as { rack: S["RackInput"] }).rack.name),
      taken,
    );
    const words = new Set(items.flatMap((i) => (i.obj?.label ? [i.obj.label.toLowerCase()] : [])));
    // One row of racks that becomes the next row is turned to face the one it was made from. Turned
    // half round each rack covers the same floor.
    const way = was[0]!.p.rotation;
    const oneRow = list.length > 1 && !about && list.every((a) => a.entity === "rack") && was.every((w) => w.p.rotation === way) && (way % 180 === 0) === run && (run ? all.d : all.w) < 1.5 * (run ? was[0]!.b.d : was[0]!.b.w);
    const turn = choices.rack.pair && oneRow ? 180 : 0;
    put(
      list.map((a, n): Added => {
        const { p, s } = was[n]!;
        const to = floor.store({ x: p.x + dx, y: p.y + dy, rotation: (p.rotation + turn) % 360 }, s);
        const at = { x_mm: Math.round(to.x), y_mm: Math.round(to.y), rotation: to.rotation as Rotation };
        if (a.entity === "rack") {
          const name = names[order.indexOf(n)]!;
          const row = a.rack.row_label === rowLabel(a.rack.name) ? rowLabel(name) : a.rack.row_label;
          return { entity: "rack", rack: { ...a.rack, room_id: roomId, name, row_label: row, ...at } };
        }
        const label = a.object.label && /\d$/.test(a.object.label) ? nameRun(a.object.label, 1, words)[0]! : a.object.label;
        if (label) words.add(label.toLowerCase());
        return { entity: "room_object", object: { ...a.object, room_id: roomId, label, ...at } };
      }),
    );
  };
  const copySelection = () => layDown(picked.map(asAdded), null);

  // What stands where something else does, with the keys of what is in its way: a rack on another
  // one or on a solid floor object, or a machine of the floor on another. The drawing hatches the floor they share, the panel names them.
  const clashes = useMemo(() => {
    // From left to right, each against those that begin before it ends: in a hall of thousands
    // every one against every other took a second at each move.
    // The floor a door swings over is in the way of a rack too: a row copied over the entrance stood
    // there without a word.
    const firm = boxes.filter((x) => keptFree(x.i)).sort((a, b) => a.b.x - b.b.x);
    const out = new Map<string, string[]>();
    // Fifty of them are enough to tell, however many are stacked in one place.
    const meets = (key: string, other: string) => {
      const others = out.get(key);
      if (!others) out.set(key, [other]);
      else if (others.length < 50) others.push(other);
    };
    for (let a = 0; a < firm.length; a++) {
      const A = firm[a]!;
      for (let b = a + 1; b < firm.length; b++) {
        const B = firm[b]!;
        if (B.b.x >= A.b.x + A.b.w) break;
        if (!A.i.rack && !B.i.rack && !(machine(A.i) && machine(B.i))) continue;
        if (overlaps(A.b, B.b)) {
          meets(A.i.key, B.i.key);
          meets(B.i.key, A.i.key);
        }
      }
    }
    return out;
  }, [boxes]);
  // What the panel says of it: for the one thing picked what is in its way, and otherwise which of
  // those picked, or of all with none picked, stand on something.
  const over = useMemo(() => {
    if (picked.length === 1) return (clashes.get(picked[0]!.key) ?? []).flatMap((k) => byKey.get(k) ?? []);
    return clashes.size ? (picked.length ? picked : items).filter((i) => clashes.has(i.key)) : [];
  }, [clashes, picked, items, byKey]);
  // What stands past the room's walls: a plan brought in from elsewhere, or a room made smaller,
  // can have some, and neither the fitted plan nor the minimap shows them.
  const outside = useMemo(() => {
    if (!room) return [];
    const all = boxes.filter((x) => sticksOut(x.b, floor.room)).map((x) => x.i);
    return picked.length ? all.filter((i) => selected.has(i.key)) : all;
    // eslint-disable-next-line react-hooks/exhaustive-deps -- picked is made of selected and items
  }, [boxes, room, floor, selected]);
  // The names of what the drawing takes off the plan.
  const goneNames = useMemo(() => {
    const names = new Map([...racks.map((r) => [keyFor("rack", r.id), r.name] as const), ...objects.map((o) => [keyFor("room_object", o.id), o.label || t(`plan.obj.${o.kind}`)] as const)]);
    return Object.keys(draft.gone).map((k) => names.get(k) ?? k);
  }, [draft.gone, racks, objects, t]);
  // The racks as drawn, and those of them that share a name.
  const racksNow = useMemo(() => items.flatMap((i) => (i.rack ? [i.rack] : [])), [items]);
  const sameName = useMemo(() => {
    const n = new Map<string, number>();
    for (const r of racksNow) n.set(r.name.toLowerCase(), (n.get(r.name.toLowerCase()) ?? 0) + 1);
    return items.filter((i) => i.rack && n.get(i.rack.name.toLowerCase())! > 1);
  }, [items, racksNow]);

  const stats = useMemo(() => rackStats(devices, racks), [devices, racks]);
  const scale = useMemo(() => scaleOf(paint, racksNow, stats), [paint, racksNow, stats]);
  const heat = useHeat();
  // A rack that is as it was keeps the look it had, and is not drawn again: every change of the
  // drawing makes the list of them anew.
  const highest = scale?.by === "most" ? scale.most : 0;
  const lookFor = useMemo(() => {
    const had = new WeakMap<S["Rack"], ReturnType<typeof lookOf>>();
    return (r: S["Rack"]) => {
      const look = had.get(r) ?? lookOf(paint, r, stats.get(r.id), roles, scale, heat);
      had.set(r, look);
      return look;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- a scale made anew that says the same is the same
  }, [paint, stats, roles, scale?.by, highest, heat]);
  const looks = useMemo(() => new Map(racksNow.map((r) => [r.id, lookFor(r)])), [racksNow, lookFor]);
  // The devices in the racks, where they stand and in their colours.
  const dense = useMemo(() => densest(paint, devices), [paint, devices]);
  const slatsFor = useMemo(() => {
    const had = new WeakMap<S["Rack"], ReturnType<typeof slatsOf>>();
    return (r: S["Rack"]) => {
      const all = had.get(r) ?? slatsOf(paint, r.height_u, stats.get(r.id)?.devices ?? [], roles, dense, heat, r.taken);
      had.set(r, all);
      return all;
    };
  }, [paint, stats, dense, roles, heat]);
  const slats = useMemo(() => new Map(racksNow.map((r) => [r.id, slatsFor(r)])), [racksNow, slatsFor]);
  // Those of them that are critical and that nobody has said they know of.
  const urgent = useMemo(() => devices.filter((d) => d.rack_id !== null && d.health === "critical" && d.status !== "failed").map((d) => d.id), [devices]);
  // The units of the racks that are reserved, a list for each rack that stays the same one while they do.
  const reservedQ = useReservations();
  const keptUnits = useMemo(() => {
    const of = new Map<number, Band[]>();
    const tall = new Map((racksQ.data?.items ?? []).map((r) => [r.id, r.height_u]));
    for (const r of reservedQ.data?.items ?? []) {
      const h = tall.get(r.rack_id);
      if (!h) continue;
      of.set(r.rack_id, [...(of.get(r.rack_id) ?? []), { lo: (r.position_u - 1) / h, hi: Math.min(1, (r.position_u - 1 + (r.height_u ?? 1)) / h), behind: !r.full_depth && r.face === "rear" }]);
    }
    return of;
  }, [reservedQ.data, racksQ.data]);
  // What the height of a rack's level says, for the legend.
  const levelSays =
    !scale || (paint !== "power" && paint !== "weight")
      ? null
      : scale.by === "limit"
        ? t(paint === "power" ? "plan.legend.level.budget" : "plan.legend.level.limit")
        : paint === "power"
          ? t("plan.legend.level.most", { kw: kwText(ctx.locale, scale.most) })
          : t("plan.legend.level.heaviest", { kg: Math.round(scale.most) });
  const legendRows = useMemo(() => legend(paint, racksNow, stats, roles, t, heat), [paint, racksNow, stats, roles, t, heat]);
  // The line of the legend the racks are looked at by: the one the pointer is on, or else the one
  // pressed, for as long as there are such racks.
  const [pointed, setPointed] = useState<string | null>(null);
  const [pinned, setPinned] = useState<string | null>(null);
  const spotted = [pointed, pinned].find((k) => k && legendRows.some((x) => x.key === k)) ?? null;

  // Drawing with a tool. names are those the racks have, first the one the next rack gets, and
  // label the words of the next floor object.
  const names = useMemo(() => racksNow.map((r) => r.name), [racksNow]);
  const first = useMemo(() => firstName(choices.rack.name, names, drew), [choices.rack.name, names, drew]);
  const kind = (objectKinds as readonly string[]).includes(tool) ? (tool as ObjectKind) : null;
  const label = useMemo(() => {
    if (!kind) return "";
    const own = items.flatMap((i) => (i.obj?.kind === kind && i.obj.label ? [i.obj.label] : []));
    return thingLabel(choices.things[kind].label, own, ["cooling", "ups", "panel", "sensor"].includes(kind) ? t(`plan.obj.${kind}.example`) : "");
  }, [kind, items, choices, t]);
  // floorOf is the floor a tool or a hand works on: what can be snapped to and what is in the way,
  // without the things being moved. An edge pulls from 10 px away, and never from farther than
  // half a step of the grid, or on a whole hall everything would stick to everything.
  const floorOf = (free: boolean, but?: ReadonlySet<string>): Floor => {
    const rest = boxes.filter((x) => !but?.has(x.i.key) && x.i.obj?.kind !== "label");
    return {
      room: roomBox!,
      grid,
      edges: rest.map((x) => x.b),
      walls: rest.filter((x) => x.i.obj?.kind === "wall").map((x) => x.b),
      // A row of racks leaves the floor under a door's swing free as well.
      solids: rest.filter((x) => (tool === "rack" ? keptFree : solid)(x.i)).map((x) => x.b),
      reach: view ? Math.min(10 / view.s, grid / 2) : 0,
      free,
    };
  };
  const sketch = (p: Pen, rotation = choices.rack.rotation) =>
    tool === "rack" ? drawRacks({ ...choices.rack, rotation }, p.from, p.dragged ? p.to : p.from, floorOf(p.free), first, names) : kind ? drawThing(kind, choices.things[kind], p.from, p.to, p.dragged, floorOf(p.free), label) : null;
  const ghost = pen && drawing && room ? sketch(pen) : null;
  // take picks up a tool, or puts it down for the hand.
  const take = (to: ToolId) => {
    setTool(to);
    // On a phone a picture is chosen in the panel, so it opens with the tool.
    setToolOpen(to === "picture" && !room?.picture);
    setScaling(false);
    letGo();
  };
  // The rail is not drawn again for each step of a drag: what it calls stays the same.
  const taken = useRef(take);
  taken.current = take;
  const onTool = useCallback((to: ToolId) => taken.current(to), []);
  // letGo ends what the pointer is doing with nothing changed: what it held is where it was.
  const letGo = () => {
    const g = gesture.current;
    if (g?.kind === "box") setSelected(new Set(g.base));
    if (g?.kind === "picture") pic.drop();
    gesture.current = null;
    setPen(null);
    setTape(null);
    setPreview(null);
    setSized(null);
    setMarquee(null);
    setGuides([]);
  };
  // asStored is a new thing as the draft holds it, of one drawn where it is seen.
  const asStored = (a: Added): Added => {
    if (!floor.turn) return a;
    const l = a.entity === "rack" ? a.rack : a.object;
    const s = a.entity === "rack" ? { w: a.rack.width_mm ?? 600, d: a.rack.depth_mm ?? 1200 } : { w: a.object.w_mm, d: a.object.d_mm };
    const p = floor.store({ x: l.x_mm, y: l.y_mm, rotation: l.rotation ?? 0 }, s);
    const at = { x_mm: Math.round(p.x), y_mm: Math.round(p.y), rotation: p.rotation as Rotation };
    return a.entity === "rack" ? { entity: "rack", rack: { ...a.rack, ...at } } : { entity: "room_object", object: { ...a.object, ...at } };
  };
  // lay puts on the plan what a tool has drawn. The tool stays in hand: rows, walls and units
  // come several at a time. Words are typed in the panel, so a label without any ends it.
  const lay = (p: Pen, rotation?: Rotation) => {
    const g = sketch(p, rotation);
    if (!g) return;
    // A row that has no room is said so, and is no step to undo.
    if (tool === "rack" && g.over) return void toast(t("plan.no_room"), "bad");
    const list = things(g, roomId, choices.rack).map(asStored);
    const [key] = put(list);
    if (!key) return;
    if (tool === "rack") {
      setDrew(g.racks.map((r) => r.name));
      setChoices({ ...choices, rack: { ...choices.rack, name: "" } });
    } else if (kind) {
      const typed = choices.things[kind].label;
      // "CRAC-7" typed for one is "CRAC-8" for the next; words without a number stay.
      if (typed && /\d$/.test(typed)) setChoices({ ...choices, things: { ...choices.things, [kind]: { ...choices.things[kind], label: nameRun(typed, 1, new Set([typed.toLowerCase()]))[0]! } } });
      if (kind === "label" && !label) {
        take("select");
        setNaming(key);
      }
    }
  };
  // place puts down without a drag what the tool is set to, for the panel's button and Enter: a
  // row of racks or one thing, on free floor near what was drawn last, or in the middle of what
  // is seen.
  const place = () => {
    if (!room || !view || (!kind && tool !== "rack")) return;
    const c = kind ? choices.things[kind] : choices.rack;
    const one = coverOf(c.size, c.rotation);
    const run = c.rotation % 180 === 0;
    const n = kind ? 1 : choices.rack.count;
    const next = kind ? 0 : (run ? one.w : one.d) + choices.rack.gap;
    const all = { w: run ? one.w + next * (n - 1) : one.w, d: run ? one.d : one.d + next * (n - 1) };
    const before = kind ? [] : racksNow.filter((r) => drew.includes(r.name)).map((r) => byKey.get(keyFor("rack", r.id))!);
    const last = bounds(before.map(boxOf));
    const m = middle();
    const seen = toFloor(view, m.x, m.y);
    // The first row of an empty room that is in sight whole stands an aisle from its wall, so that
    // the rows after it follow on in the order of their names; or else in the middle of what is seen.
    const bare = !kind && racksNow.length === 0 && !!fitted && view.s < fitted.s * 1.01;
    const c0 = !bare ? seen : run ? { x: roomBox!.w / 2, y: Math.min(seen.y, choices.rack.aisle + all.d / 2) } : { x: Math.min(seen.x, choices.rack.aisle + all.w / 2), y: roomBox!.d / 2 };
    const firm = !kind || solid({ obj: { kind } });
    if (kind === "door") {
      // A door goes into the wall nearest to that, turned as the wall asks.
      const b = wallSpot(c.size, c0, roomBox!, boxes.filter((x) => keptFree(x.i)).map((x) => x.b), grid);
      if (!b) return toast(t("plan.no_room"), "bad");
      const at = { x: b.x + b.w / 2, y: b.y + b.d / 2 };
      return lay({ from: at, to: at, dragged: false, free: false });
    }
    // A row of racks keeps the aisle free in front of and behind the racks there: the floor
    // between two rows was taken for free, and a row went into the aisle.
    const aisled = (x: (typeof boxes)[number]) => {
      if (kind || x.i.entity !== "rack") return x.b;
      const a = choices.rack.aisle;
      return posOf(x.i).rotation % 180 === 0 ? { ...x.b, y: x.b.y - a, d: x.b.d + 2 * a } : { ...x.b, x: x.b.x - a, w: x.b.w + 2 * a };
    };
    // An area or words may lie under racks, but go beside them while there is floor.
    const taken = boxes.filter((x) => keptFree(x.i)).map(aisled);
    const spot = (last ? rowSpot(all, run ? last.x : last.x + last.w + choices.rack.aisle, run ? last.y + last.d + choices.rack.aisle : last.y, run, roomBox!, taken, grid) : freeSpot(all, c0.x, c0.y, roomBox!, taken, grid)) ?? (firm ? null : freeSpot(all, c0.x, c0.y, roomBox!, [], grid));
    if (!spot) return toast(t("plan.no_room"), "bad");
    const from = { x: spot.x + one.w / 2, y: spot.y + one.d / 2 };
    const along = next * (n - 1);
    // A row that comes after one that faces the same way is turned to face it.
    const facing = choices.rack.pair && n > 1 && before.length > 1 && before.every((i) => posOf(i).rotation === choices.rack.rotation);
    lay({ from, to: run ? { x: from.x + along, y: from.y } : { x: from.x, y: from.y + along }, dragged: !kind, free: true }, facing ? (((choices.rack.rotation + 180) % 360) as Rotation) : undefined);
  };

  // Pointer gestures on the drawing.
  const gesture = useRef<Gesture | null>(null);
  const pointers = useRef(new Map<number, { x: number; y: number }>());
  const space = useRef(false);
  const local = (e: { clientX: number; clientY: number }) => {
    const r = surface.current!.getBoundingClientRect();
    return { x: e.clientX - r.left, y: e.clientY - r.top };
  };
  // over3d is what the pointer is on in the 3D view, which draws one picture of it all.
  const over3d = useRef<string | null>(null);
  const keyAt = (target: EventTarget | null) => ((target as Element | null)?.closest?.("[data-key]") as Element | null)?.getAttribute("data-key") ?? null;

  // zoneAt is the smallest area or tray over a point. They take no press inside them by themselves,
  // so that a drag there picks the racks in an area or under a tray; a press that goes nowhere is
  // meant for them.
  const zoneAt = (p: Point) =>
    boxes
      .filter((x) => (x.i.obj?.kind === "zone" || x.i.obj?.kind === "tray") && !hidden.has(layerOf(x.i)) && p.x >= x.b.x && p.x <= x.b.x + x.b.w && p.y >= x.b.y && p.y <= x.b.y + x.b.d)
      .sort((a, b) => a.b.w * a.b.d - b.b.w * b.b.d)[0]?.i;
  // pickOne picks what was pressed. On a phone its panel covers the lower half of the drawing, so
  // what lies there comes up into sight.
  const pickOne = (key: string | null | undefined) => {
    setSelected(new Set(key ? [key] : []));
    setRaised(!!key);
    const i = key ? byKey.get(key) : undefined;
    // On a wide window the panel comes up beside the drawing, which leaves less of it. The whole
    // room in sight stays so by itself, and while editing the panel is there already.
    if (i && (narrow || (!editing && !fits()))) bring(i);
  };
  // pickMore adds a rack to those picked while looking, or takes it out: racks to show side by side.
  const pickMore = (key: string | null) => {
    const i = key ? byKey.get(key) : undefined;
    if (!i?.rack) return;
    setSelected((s) => new Set(s.has(i.key) ? [...s].filter((k) => k !== i.key) : [...[...s].filter((k) => byKey.get(k)?.rack), i.key]));
    setRaised(true);
  };
  // fits is whether the view is the whole room, as it is when it opens.
  const fits = () => !!fitted && !!view && Math.abs(view.s - fitted.s) < 1e-9 && Math.abs(view.tx - fitted.tx) < 0.5 && Math.abs(view.ty - fitted.ty) < 0.5;

  // pickBelow picks what lies under what was picked at a point, and from the lowest the highest
  // again: a wall under a rack, or one of two racks on one spot, was not to be reached at all.
  const pickBelow = (p: Point, was: ReadonlySet<string>) => {
    const here = boxes
      .filter((x) => !hidden.has(layerOf(x.i)) && p.x >= x.b.x && p.x <= x.b.x + x.b.w && p.y >= x.b.y && p.y <= x.b.y + x.b.d)
      .reverse()
      .sort((a, b) => levelOf(b.i) - levelOf(a.i))
      .map((x) => x.i.key);
    const at = here.findIndex((k) => was.has(k));
    // With none of them picked yet the highest counts as it: a plain press would have picked that.
    pickOne(here[(Math.max(0, at) + 1) % here.length] ?? null);
  };

  // pinch starts zooming about the point between the first two fingers, from where they are now.
  const pinch = (from: View) => {
    const [a, b] = [...pointers.current.values()] as [{ x: number; y: number }, { x: number; y: number }];
    letGo();
    gesture.current = { kind: "pinch", d0: Math.hypot(a.x - b.x, a.y - b.y), s0: from, mx: (a.x + b.x) / 2, my: (a.y + b.y) / 2 };
  };

  // The first of two quick presses, for what the second one is of: the first opens the panel and
  // the plan glides aside, and another rack lies under the pointer by then.
  const pressed = useRef<{ key: string | null; t: number }>({ key: null, t: 0 });
  const onPointerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    // Only the left and the middle button do something to the plan: the right one picked a rack
    // under the browser's menu.
    if (!view || e.button > 1) return;
    const p = local(e);
    stepped.current = null;
    pointers.current.set(e.pointerId, p);
    e.currentTarget.setPointerCapture(e.pointerId);
    // Two fingers: pinch to zoom. A third one changes nothing: it drew a rack of its own.
    if (pointers.current.size > 2) return;
    if (pointers.current.size === 2) return pinch(view);
    setTouch(e.pointerType !== "mouse");
    const key = keyAt(e.target);
    if (e.timeStamp - pressed.current.t > 500) pressed.current = { key, t: e.timeStamp };
    // The plan can be looked about while it is being saved, and changed when it is.
    const panning = e.button === 1 || space.current || !editing || saving;
    if (panning) {
      gesture.current = { kind: "pan", x0: p.x, y0: p.y, tx: view.tx, ty: view.ty, tap: key, moved: false };
      return;
    }
    if (e.button !== 0) return;
    const at = toFloor(view, p.x, p.y);
    if (laying && !scaling) {
      if (pic.place) gesture.current = { kind: "picture", x0: p.x, y0: p.y, x: pic.place.x, y: pic.place.y, moved: false };
      return;
    }
    if (tool === "measure" || laying) {
      // On the picture the two points are where they are seen, not on the edge of a rack nearby.
      const a = onEdge(at, e.altKey || laying);
      gesture.current = { kind: "tape", a };
      setTape({ a, b: a });
      return;
    }
    if (drawing) {
      gesture.current = { kind: "draw", x0: p.x, y0: p.y, from: at, under: key, moved: false };
      setPen({ from: at, to: at, dragged: false, free: e.altKey });
      return;
    }
    const handle = (e.target as Element).closest("[data-handle]")?.getAttribute("data-handle") as Handle | null | undefined;
    if (handle && loose.length === 1) {
      const it = picked[0]!;
      gesture.current = { kind: "size", x0: p.x, y0: p.y, key: it.key, handle, box: boxOf(it), others: floorOf(false, new Set([it.key])).edges, moved: false };
      return;
    }
    // A locked thing is as the paper to a drag: the racks before a locked wall are picked by a box
    // begun on it.
    const held = key && byKey.get(key);
    if (key && held && !isLocked(held)) {
      let sel = selected;
      if (e.shiftKey) {
        sel = new Set(selected);
        if (sel.has(key)) sel.delete(key);
        else sel.add(key);
      } else if (!selected.has(key)) sel = new Set([key]);
      setSelected(sel);
      const keys = sel.has(key) ? [...sel].filter((k) => !isLocked(byKey.get(k)!)) : [];
      const start = Object.fromEntries(keys.map((k) => [k, posOf(byKey.get(k)!)]));
      gesture.current = {
        kind: "move",
        was: selected,
        x0: p.x,
        y0: p.y,
        keys,
        start,
        around: bounds(keys.map((k) => boxOf(byKey.get(k)!))),
        others: floorOf(false, new Set(keys)).edges,
        moved: false,
        shift: e.shiftKey,
        tap: key,
      };
      return;
    }
    gesture.current = { kind: "box", x0: p.x, y0: p.y, x1: p.x, y1: p.y, add: e.shiftKey, base: e.shiftKey ? new Set(selected) : new Set(), moved: false, tap: key };
  };

  // onEdge is a point of the tape measure: on the nearest edge within reach, or where it is.
  const onEdge = (p: Point, free: boolean): Point => {
    const f = floorOf(free);
    const near = (v: number, axis: "x" | "y") => {
      const to = snapAt(v, axis, f.edges, f.room, 1, f.reach);
      return Math.abs(to - v) <= f.reach ? to : v;
    };
    return free ? p : { x: near(p.x, "x"), y: near(p.y, "y") };
  };

  // tell writes where on the floor the pointer is, by itself: a render for every step of the
  // pointer would draw the page again for a few digits.
  const spot = useRef<HTMLSpanElement>(null);
  // In millimetres, as the fields of the panel; a pixel is some ten of them.
  const tens = (mm: number) => Math.round(mm / 10) * 10;
  const tell = (p: Point | null) => {
    if (!spot.current || !room) return;
    // As it is stored, which is how its tiles are named.
    const at = p && view ? floor.storePoint(toFloor(view, p.x, p.y)) : null;
    const on = at && at.x >= 0 && at.y >= 0 && at.x < room.width_mm && at.y < room.depth_mm;
    spot.current.textContent = on ? `${tens(at.x)}, ${tens(at.y)} mm  ${tileName(Math.floor(at.x / tile))}${Math.floor(at.y / tile) + 1}` : "";
  };
  // stepped is the last step of the pointer since the press.
  const stepped = useRef<Step | null>(null);
  const onPointerMove = (e: Step) => {
    stepped.current = stepOf(e);
    const p = local(e);
    tell(p);
    // A button let go where the page could not hear it: nothing is held any more.
    if (gesture.current && e.pointerType === "mouse" && e.buttons === 0) {
      pointers.current.clear();
      letGo();
    }
    const g = gesture.current;
    if (!g && draws && view && e.pointerType === "mouse") {
      // A tool shows under the resting pointer what a press would put down.
      const at = toFloor(view, p.x, p.y);
      return setPen({ from: at, to: at, dragged: false, free: e.altKey });
    }
    if (!g || !view || !pointers.current.has(e.pointerId)) return;
    pointers.current.set(e.pointerId, p);
    if (g.kind === "pinch") {
      const [a, b] = [...pointers.current.values()] as [{ x: number; y: number }, { x: number; y: number }];
      if (!a || !b) return;
      const d = Math.hypot(a.x - b.x, a.y - b.y);
      const v = zoomAt(g.s0, d / Math.max(1, g.d0), g.mx, g.my);
      // The plan goes with the two fingers as well: with a tool in hand one finger draws, so this
      // is how it is moved.
      look({ ...v, tx: v.tx + (a.x + b.x) / 2 - g.mx, ty: v.ty + (a.y + b.y) / 2 - g.my }, true);
      return;
    }
    const dx = g.kind === "tape" ? 0 : p.x - g.x0;
    const dy = g.kind === "tape" ? 0 : p.y - g.y0;
    const far = Math.hypot(dx, dy) > 3;
    const at = toFloor(view, p.x, p.y);
    if (g.kind === "draw") {
      // A little more than elsewhere: a press that slips is still a press.
      if (!g.moved && Math.hypot(dx, dy) < 6) return;
      g.moved = true;
      setPen({ from: g.from, to: at, dragged: true, free: e.altKey });
    } else if (g.kind === "tape") {
      let b = onEdge(at, e.altKey || laying);
      // With Shift the tape stays level or upright.
      if (e.shiftKey) b = Math.abs(b.x - g.a.x) >= Math.abs(b.y - g.a.y) ? { x: b.x, y: g.a.y } : { x: g.a.x, y: b.y };
      setTape({ a: g.a, b });
    } else if (g.kind === "picture") {
      if (!g.moved && !far) return;
      g.moved = true;
      const by = floor.away({ x: dx / view.s, y: dy / view.s });
      pic.hold({ x: g.x + by.x, y: g.y + by.y });
    } else if (g.kind === "size") {
      if (!g.moved && !far) return;
      g.moved = true;
      const it = byKey.get(g.key);
      if (!it) return;
      const f = floorOf(e.altKey);
      // The sides the handle holds go with the pointer from where they were, not jump to it.
      const side = { x: g.handle.includes("w") ? g.box.x : g.box.x + g.box.w, y: g.handle.includes("n") ? g.box.y : g.box.y + g.box.d };
      const to = { x: side.x + dx / view.s, y: side.y + dy / view.s };
      const near = e.altKey ? to : { x: snapAt(to.x, "x", g.others, f.room, grid, f.reach), y: snapAt(to.y, "y", g.others, f.room, grid, f.reach) };
      // A side goes as far as the wall.
      const hold = { x: clamp(near.x, 0, f.room.w), y: clamp(near.y, 0, f.room.d) };
      let box = resizeBox(g.box, g.handle, hold, 100);
      if (it.obj?.kind === "door") {
        // A leaf stays square: its longer side leads, from the corner that stays.
        const s = Math.max(300, box.w, box.d);
        box = keptIn({ x: g.handle.includes("w") ? g.box.x + g.box.w - s : g.box.x, y: g.handle.includes("n") ? g.box.y + g.box.d - s : g.box.y, w: s, d: s }, f.room);
      }
      const size = sizeOf({ w: box.w, d: box.d }, it.pos.rotation);
      setSized({ key: g.key, size, box });
      setPreview({ [g.key]: posOfBox(box, size, it.pos.rotation) });
    } else if (g.kind === "pan") {
      if (!g.moved && !far) return;
      g.moved = true;
      look({ s: view.s, tx: g.tx + dx, ty: g.ty + dy }, true);
    } else if (g.kind === "move") {
      if ((!g.moved && !far) || !g.keys.length) return;
      if (!g.moved) setRaised(false);
      g.moved = true;
      let mx = dx / view.s;
      let my = dy / view.s;
      if (g.around) {
        // What is held snaps as one thing, by the box around it: to the edge of what is near, or
        // else to the grid. The things in it keep their places to each other.
        const to = { ...g.around, x: g.around.x + mx, y: g.around.y + my };
        const s = e.altKey ? { dx: 0, dy: 0 } : snapBox(to, g.others, roomBox!, grid, Math.min(10 / view.s, grid / 2));
        // The walls hold it, also with nothing to snap to.
        const there = keptIn({ ...to, x: to.x + s.dx, y: to.y + s.dy }, roomBox!);
        mx = there.x - g.around.x;
        my = there.y - g.around.y;
        // A door carried to another wall turns into it.
        const door = g.keys.length === 1 && !e.altKey ? byKey.get(g.keys[0]!) : undefined;
        const wall = door?.obj?.kind === "door" ? inWall(there, door.size, g.start[door.key]!.rotation, roomBox!, floorOf(false, new Set(g.keys)).walls) : null;
        if (door && wall) {
          setGuides([]);
          return setPreview({ [door.key]: posOfBox(wall.box, door.size, wall.rotation) });
        }
        setGuides(e.altKey ? [] : guidesOf(there, g.others));
      }
      setPreview(Object.fromEntries(g.keys.map((k) => [k, { ...g.start[k]!, x: g.start[k]!.x + mx, y: g.start[k]!.y + my }])));
    } else if (g.kind === "box") {
      g.x1 = p.x;
      g.y1 = p.y;
      if (!g.moved && !far) return;
      if (!g.moved) setRaised(false);
      g.moved = true;
      const r = { x: Math.min(g.x0, g.x1), y: Math.min(g.y0, g.y1), w: Math.abs(g.x1 - g.x0), h: Math.abs(g.y1 - g.y0) };
      setMarquee(r);
      const a = toFloor(view, r.x, r.y);
      const fb = { x: a.x, y: a.y, w: r.w / view.s, d: r.h / view.s };
      // A wall, an area or a tray runs past the racks one is after: it is taken only when all of
      // it is in the box. What is locked is not taken at all.
      const long = ["wall", "zone", "tray"];
      const hit = boxes.filter(({ i, b }) => !isLocked(i) && !hidden.has(layerOf(i)) && (i.obj && long.includes(i.obj.kind) ? within(b, fb) : overlaps(b, fb))).map(({ i }) => i.key);
      setSelected(new Set([...g.base, ...hit]));
    }
  };

  const onPointerUp = (e: React.PointerEvent<HTMLDivElement>) => {
    if (gesture.current && gesture.current.kind !== "pinch" && pointers.current.has(e.pointerId)) {
      // What is held is put down where the button is let go. The last steps of a quick or a busy hand are not drawn
      // by then, and a rack stood short of where it had been dragged. A step to the same place is taken as it was, as
      // a key held for it may be up again.
      const was = stepped.current;
      const there = was && Math.abs(was.clientX - e.clientX) < 1 && Math.abs(was.clientY - e.clientY) < 1;
      flushSync(() => onPointerMove({ ...stepOf(there ? was : e), buttons: 1 }));
    }
    putDown.current(e);
  };
  const release = (e: React.PointerEvent<HTMLDivElement>) => {
    pointers.current.delete(e.pointerId);
    const g = gesture.current;
    if (!g) return;
    if (g.kind === "pinch") {
      // The remaining finger, if any, starts nothing new until it is lifted; two of three go on
      // from where they are.
      if (pointers.current.size === 0) gesture.current = null;
      else if (pointers.current.size > 1 && view) pinch(view);
      return;
    }
    gesture.current = null;
    if (g.kind === "pan" && !g.moved) {
      // A press without a drag picks what is under it, or clears the pick on bare paper.
      if (e.altKey && view) pickBelow(toFloor(view, g.x0, g.y0), selected);
      else if (!editing && (e.shiftKey || e.ctrlKey || e.metaKey)) pickMore(g.tap);
      else pickOne(g.tap);
    } else if (g.kind === "draw") {
      const p = pen;
      setPen(null);
      const on = g.under ? byKey.get(g.under) : undefined;
      // A door is put into a wall by pressing the wall.
      if (!g.moved && g.under && !["zone", "label", "tray", "tile", "sensor", "arrow"].includes(tool) && !(tool === "door" && on?.obj?.kind === "wall")) {
        // Pressed on something that stands there: that is what is meant, and nothing goes over it.
        take("select");
        pickOne(g.under);
      } else if (p) lay(p);
    } else if (g.kind === "picture") {
      pic.settle();
    } else if (g.kind === "size") {
      const to = preview?.[g.key];
      if (g.moved && sized && to) commit({ [g.key]: { x: to.x, y: to.y, w: sized.size.w, d: sized.size.d } });
      setSized(null);
      setPreview(null);
    } else if (g.kind === "move") {
      if (g.moved && preview) commit(preview);
      else if (e.altKey && !g.moved && view) pickBelow(toFloor(view, g.x0, g.y0), g.was);
      else if (!g.shift && !g.moved) pickOne(g.tap);
      setPreview(null);
      setGuides([]);
    } else if (g.kind === "box") {
      if (!g.moved && view) {
        const z = g.tap ?? zoneAt(toFloor(view, g.x0, g.y0))?.key;
        if (e.altKey) pickBelow(toFloor(view, g.x0, g.y0), selected);
        else if (!g.add) pickOne(z);
        else if (z) setSelected((s) => new Set(s.has(z) ? [...s].filter((k) => k !== z) : [...s, z]));
      }
      setMarquee(null);
    }
  };

  const putDown = useRef(release);
  putDown.current = release;

  // A touch the system takes back (a swipe from the edge, a call) was not a press: what it held
  // goes back to where it was.
  const onPointerCancel = (e: React.PointerEvent<HTMLDivElement>) => {
    pointers.current.delete(e.pointerId);
    if (gesture.current?.kind !== "pinch") letGo();
    else if (pointers.current.size === 0) gesture.current = null;
  };
  // Going to 3D or ending the editing takes the drawing from under the pointer, and no release of
  // it is heard then: a rack held stuck to the pointer afterwards.
  useEffect(() => {
    pointers.current.clear();
    letGo();
    // eslint-disable-next-line react-hooks/exhaustive-deps -- only when the drawing comes or goes
  }, [in3d, editing]);

  // A second press on a rack opens it while looking, and while editing picks its whole row; on a
  // floor object it goes to its words.
  const openRack = (key: string | null) => {
    const i = key ? byKey.get(key) : undefined;
    if (i?.rack && !isNew(i)) nav(`/racks/${i.id}`);
  };
  const onDoubleClick = (e: React.MouseEvent<HTMLDivElement>) => {
    if (!editing) return e.shiftKey || e.ctrlKey || e.metaKey ? undefined : openRack(pressed.current.key);
    // The drawing holds the pointer from the press on, so the event itself names only the drawing.
    if (drawing || !view) return;
    const p = local(e);
    const it = byKey.get(keyAt(document.elementFromPoint(e.clientX, e.clientY)) ?? "") ?? zoneAt(toFloor(view, p.x, p.y));
    if (!it) return;
    if (!it.rack) return setNaming(it.key);
    const rowOf = (r: S["Rack"]) => r.row_label || rowLabel(r.name);
    const row = rowOf(it.rack);
    if (row) setSelected(new Set(items.filter((i) => i.rack && rowOf(i.rack) === row).map((i) => i.key)));
  };

  // The menu of a press with the right button, or of the menu key: where it was asked for in the
  // window, and on the floor for what is put down there. What was pressed is picked, unless it is
  // one of those picked already, which the menu is then of.
  const [menu, setMenu] = useState<{ x: number; y: number; floor: Point | null } | null>(null);
  const openMenu = (x: number, y: number, key: string | null) => {
    if (drawing) take("select");
    else letGo();
    pointers.current.clear();
    if (!key) setSelected(new Set());
    else if (!selected.has(key)) setSelected(new Set([key]));
    const r = area.current!.getBoundingClientRect();
    setMenu({ x, y, floor: in3d || !view ? null : toFloor(view, x - r.left, y - r.top) });
  };
  const onContextMenu = (e: React.MouseEvent<HTMLDivElement>) => {
    e.preventDefault();
    if (!view || saving) return;
    const p = local(e);
    openMenu(e.clientX, e.clientY, keyAt(e.target) ?? zoneAt(toFloor(view, p.x, p.y))?.key ?? null);
  };
  // By the keyboard it is of what is picked, at the middle of it.
  const menuByKey = () => {
    const r = area.current!.getBoundingClientRect();
    const b = bounds(picked.map(boxOf));
    const at = b && view && !in3d ? { x: view.tx + (b.x + b.w / 2) * view.s, y: view.ty + (b.y + b.d / 2) * view.s } : { x: size.w / 2, y: size.h / 2 };
    openMenu(r.left + clamp(at.x, 12, size.w - 12), r.top + clamp(at.y, 12, size.h - 12), picked[0]?.key ?? null);
  };
  // pasteAt puts down what was copied, about a point of the floor.
  const pasteAt = (at: Point | null) => {
    take("select");
    layDown(clip, at);
  };
  const copyPicked = () => {
    clip = picked.map(asAdded);
  };

  // The wheel zooms about the pointer, and two fingers on a trackpad move the plan; it is a native
  // listener, as React's is passive.
  const pad = useRef(false);
  useEffect(() => {
    const el = laidOut;
    if (!el) return;
    const onWheel = (e: WheelEvent) => {
      e.preventDefault();
      const r = el.getBoundingClientRect();
      pad.current = byPad(e as WheelEvent & { wheelDeltaY?: number }, pad.current);
      // Two fingers that pinch come with Ctrl.
      if (pad.current && !e.ctrlKey) return look((v) => (v ? { ...v, tx: v.tx - e.deltaX, ty: v.ty - e.deltaY } : v), true);
      zoomTo(wheelZoom(e), e.clientX - r.left, e.clientY - r.top, e.ctrlKey ? PINCH : SOFT);
    };
    el.addEventListener("wheel", onWheel, { passive: false });
    return () => el.removeEventListener("wheel", onWheel);
  }, [laidOut, look, zoomTo]);

  const zoomBy = (f: number) => zoomTo(f, size.w / 2, size.h / 2);
  // The 3D view zooms from a third of the fitted room to as close as the drawing goes (0.6 px a
  // millimetre, a rack 360 px wide), however big the room: at six times the fit a big hall's
  // racks stayed too small to name.
  const zoom3dMax = room ? Math.max(6, 0.6 / ((Math.min(size.w, Math.max(120, size.h - toolsBottom - 116) * 1.5) * 0.8) / Math.hypot(room.width_mm, room.depth_mm))) : 6;
  // What the keys and the buttons do to the 3D view, which it does itself as it does what the wheel asks for.
  const hand3d = useRef<Hand>(null);
  const zoom3d = (f: number) => hand3d.current?.zoom(f);
  // All of the room again, wherever one is.
  const fitAgain = () => (in3d ? hand3d.current?.home() : fitted && glideTo(fitted));

  // save sends the whole drawing in one request, and says whether it was saved: a refusal or a
  // conflict leaves it to be saved. It is given the draft when that was just remade, as after a
  // conflict, before the state holding it is read again.
  // reread asks for the plan as it is stored, and what of a drawing that may be on it is still to
  // be saved. lost is whether it changes something that is there no more.
  const reread = async (d: Draft): Promise<{ rest: Draft; lost: boolean }> => {
    const [r, o] = await Promise.all([call(api.GET("/racks", { params: { query: { room_id: roomId } } })), call(api.GET("/room-objects", { params: { query: { room_id: roomId } } }))]);
    qc.setQueryData(["racks", { room: roomId }], r);
    qc.setQueryData(["room-objects", roomId], o);
    const there = bornOf(r.items, o.items);
    return { rest: settle(d, r.items, o.items, true), lost: Object.keys(d.edits).some((k) => !there.has(k)) };
  };
  // ended is the end of a save that turns out to need no more sending: told as saved when all of it
  // is on the plan, and as it is when a thing it changed was deleted.
  const ended = (n: number, lost: boolean) => {
    if (!lost) return saved(n);
    toast(t("plan.gone"), "bad");
    return false;
  };
  // anew are the keys under which things that a save took away are drawn again by a step back.
  const anew = useRef(new Map<string, string>());
  const againAs = (key: string) => {
    let to = anew.current.get(key);
    if (!to) anew.current.set(key, (to = keyFor(key.startsWith("rack:") ? "rack" : "room_object", --lastNew.current)));
    return to;
  };
  // on is what each step back shows over the plan as it was just saved; without it the steps end
  // here, as when the answer to the save never came.
  const saved = (n: number, on?: (d: Draft) => Draft) => {
    unsure.current = false;
    setSteps((h) => (on ? { ...through(h, on), now: blank } : started));
    toast(t("plan.saved", { n }));
    return true;
  };
  const save = async (d: Draft = draft): Promise<boolean> => {
    checkCopy();
    d = settle(d, racks, objects, unsure.current);
    let n = countOf(d);
    if (!n || saving) return false;
    if (sameName.length) {
      toast(`${t("plan.same_name")} ${[...new Set(sameName.map((i) => i.rack!.name))].slice(0, 5).join(", ")}`, "bad");
      return false;
    }
    let r = request(d);
    if (Math.max(r.moved.length, r.racks.length, r.objects.length, r.body.remove.length) > most) {
      toast(t("plan.too_many", { n: most.toLocaleString("en") }), "bad");
      return false;
    }
    letGo();
    setBefore({ racks, objects });
    try {
      if (unsure.current) {
        const { rest, lost } = await reread(d);
        if (!countOf(rest)) return ended(n, lost);
        r = request(rest);
        n = countOf(rest);
      }
      const send = (body: typeof r.body) => call(api.POST("/rooms/{id}/layout", { params: { path: { id: roomId } }, body }));
      // The device that an object brought back stood for was deleted since, or is of another kind: that object comes alone, and
      // the others with theirs.
      const sent = async (body: typeof r.body, alone = 0): Promise<Awaited<ReturnType<typeof send>>> => {
        try {
          const out = await send(body);
          if (alone > 0) toast(t("plan.untied", { n: alone }), "info");
          return out;
        } catch (e) {
          const less = e instanceof ApiError ? untied(body, e.problem.fields?.[0]?.field) : undefined;
          if (!less) throw e;
          return sent(less, alone + 1);
        }
      };
      const out = await sent(r.body);
      // The answer is the room's racks and objects as saved: shown at once, before the event
      // that tells every page arrives.
      qc.setQueryData(["racks", { room: roomId }], { items: out.racks, total: out.racks.length });
      qc.setQueryData(["room-objects", roomId], { items: out.objects, total: out.objects.length });
      qc.invalidateQueries({ queryKey: ["racks"], exact: true });
      // What was drawn now has an id of its own, and stays picked under it.
      const ids = new Map([...r.racks.map((k, i) => [k, keyFor("rack", out.added_racks[i]!)] as const), ...r.objects.map((k, i) => [k, keyFor("room_object", out.added_objects[i]!)] as const)]);
      setSelected((s) => new Set([...s].map((k) => ids.get(k) ?? k)));
      // The steps go on over the save: Ctrl+Z after it draws what was there before.
      const [was, is] = [keptOf(racks, objects), keptOf(out.racks, out.objects)];
      const touched = [...r.moved, ...r.body.remove.map((g) => keyFor(g.entity, g.id))];
      return saved(n, (step) => carry(step, touched, was, is, ids, againAs));
    } catch (e) {
      const p = e instanceof ApiError ? e.problem : null;
      if (e instanceof ApiError && e.status === 401) {
        toast(t("plan.signed_out"), "bad", { action: { label: t("login.submit"), run: () => void askLeave({ back: true }).then((go) => go && qc.setQueryData(["me"], null)) } });
        return false;
      }
      // No answer, or one from something in between: whether it was saved is on the plan.
      if (e instanceof ApiError && (e.status === 0 || e.status > 500)) {
        unsure.current = true;
        const now = await reread(d).catch(() => null);
        if (now && !countOf(now.rest)) return ended(n, now.lost);
        // The page may have heard of the save already, before it was known to be in doubt.
        const heard = { r: qc.getQueryData<{ items: S["Rack"][] }>(["racks", { room: roomId }])?.items, o: qc.getQueryData<{ items: S["RoomObject"][] }>(["room-objects", roomId])?.items };
        if (heard.r && heard.o) setSteps((h) => ({ ...h, now: settle(h.now, heard.r!, heard.o!, true) }));
      }
      if (p?.code === "version_conflict" && Array.isArray(p.current)) setConflicts(p.current as Conflict[]);
      // Someone else took the name meanwhile: which one it is, of all those in the drawing.
      else if (p?.code === "taken" && p.blockers?.[0]) toast(t("plan.name_taken", { name: p.blockers[0].name }), "bad");
      // Someone else mounted a device higher up in a rack made lower here.
      else if (p?.code === "too_short" && p.blockers?.[0]) toast(t("plan.too_low", { names: p.blockers[0].name }), "bad");
      else if (p?.code === "not_found") {
        // Someone else deleted a thing changed here, and the page has not heard of it yet: read
        // again, the change of it goes with it (settle).
        qc.invalidateQueries({ queryKey: ["racks", { room: roomId }] });
        qc.invalidateQueries({ queryKey: ["room-objects", roomId] });
        toast(t("plan.gone"), "bad");
      } else {
        // A value the server does not take: which thing it is of, out of all those drawn.
        const at = /\b(moves|add_racks|add_objects)\[(\d+)\]/.exec(p?.fields?.[0]?.field ?? "");
        const it = at && byKey.get({ moves: r.moved, add_racks: r.racks, add_objects: r.objects }[at[1] as "moves"][Number(at[2])] ?? "");
        if (it) {
          setSelected(new Set([it.key]));
          bring(it);
        }
        toast(it ? t("plan.refused", { name: it.rack?.name || it.obj?.label || t(`plan.obj.${it.obj!.kind}`) }) : problem(e), "bad");
      }
      return false;
    } finally {
      setBefore(null);
    }
  };

  // discard drops the drawing as one step, which undo brings back; forget drops it for good, on
  // the way out of editing.
  const discard = () => edit((h) => step(h, blank));
  const forget = () => {
    dropCopy(copy);
    kept.current = false;
    setSteps(started);
    setPreview(null);
  };

  // removeSelection takes what is picked off the plan, to be saved with the rest. A rack with
  // devices in it stays: the server keeps it too, and would refuse the whole drawing for it.
  const removeSelection = () => {
    const held = picked.filter(isLocked);
    const full = loose.filter((i) => i.rack && i.rack.devices > 0);
    const go = loose.filter((i) => !full.includes(i));
    if (held.length) toast(t("plan.locked.stay", { names: held.slice(0, 5).map((i) => nameOf(i, t)).join(", ") + (held.length > 5 ? ` ${t("plan.picked.more", { n: held.length - 5 })}` : "") }), "bad");
    if (full.length) toast(full.length === 1 ? t("plan.full.one", { name: full[0]!.rack!.name, n: full[0]!.rack!.devices }) : t("plan.full.many", { n: full.length }), "bad");
    if (!go.length) return;
    edit((h) => step(h, remove(h.now, go)));
    setSelected(new Set([...held, ...full].map((i) => i.key)));
  };

  // turnView turns the plan a quarter clockwise. Seen whole it is so again, and near what was in the
  // middle of what is seen stays there.
  const refit = useRef(false);
  const turnView = () => {
    if (!view) return;
    letGo();
    setBase(null);
    const to = ((quarter + 1) % 4) as Quarter;
    setQuarter(to);
    setChoices((c) => c && turnChoices(c));
    keep(turnKey, String(to));
    if (fits()) return void (refit.current = true);
    const m = middle();
    const p = frameOf(floorW, floorD, tile, to).seePoint(floor.storePoint(toFloor(view, m.x, m.y)));
    look({ s: view.s, tx: m.x - p.x * view.s, ty: m.y - p.y * view.s });
  };
  useLayoutEffect(() => {
    if (!refit.current || !fitted) return;
    refit.current = false;
    lastFit.current = fitted;
    look(fitted);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- once the turned room has its own fit
  }, [fitted]);

  // startEditing begins on the drawing; a room without a rack begins with the tool for them.
  const startEditing = () => {
    setEditView("2d");
    take(racksQ.data && racks.length === 0 ? "rack" : "select");
    setEditing(true);
  };
  const endEditing = () => {
    take("select");
    setDrew([]);
    setEditing(false);
    // Many picked to be changed are nothing to look at: the panel was a list of their names.
    if (selected.size > 1) setSelected(new Set());
  };
  // A room opened for editing by its address, as one just made is, begins the same way.
  const begun = useRef(false);
  useEffect(() => {
    if (begun.current || !loaded) return;
    begun.current = true;
    if (editing && racks.length === 0) setTool("rack");
  }, [loaded, editing, racks.length]);

  // What the side panel can do to what is picked.
  const renamed = (i: Item, name: string): Partial<Look> => ({ name, ...(i.rack && (i.rack.row_label ?? "") === rowLabel(i.rack.name) ? { row: rowLabel(name) } : {}) });
  // asked is the look a thing takes when it is given part of one in the panel.
  const asked = (i: Item, to: Partial<Look>): Partial<Look> => {
    // The corner of the floor it covers stays where it is when a size is typed, as the places
    // in the panel say. A turned thing is stored by its middle, so its place is found again.
    if (roomBox && (to.w !== undefined || to.d !== undefined)) {
      // No longer than the room, and back inside it where it would grow past a wall.
      const cover = coverOf({ w: to.w ?? i.size.w, d: to.d ?? i.size.d }, i.pos.rotation);
      const fits = { w: Math.min(cover.w, roomBox.w), d: Math.min(cover.d, roomBox.d) };
      const size = sizeOf(fits, i.pos.rotation);
      return { ...posOfBox(keptIn({ ...boxOf(i), ...fits }, roomBox), size, i.pos.rotation), ...to, w: size.w, d: size.d };
    }
    return { ...to, ...(to.name !== undefined ? renamed(i, to.name) : {}) };
  };
  const pickAll = () => {
    take("select");
    setSelected(new Set(shown.filter((i) => !isLocked(i)).map((i) => i.key)));
  };
  const acts: Acts = {
    set: (key, to) => {
      const i = byKey.get(key);
      if (i) commit({ [key]: asked(i, to) });
    },
    all: (to) => {
      const these = picked.filter((i) => i.rack);
      // A rack no lower than what is mounted in it: the server refuses the whole save for one.
      const full = to.height === undefined ? [] : these.filter((i) => devices.some((d) => d.rack_id === i.id && d.position_u != null && d.position_u + d.height_u - 1 > to.height!));
      if (full.length) toast(t("plan.too_low", { names: full.slice(0, 5).map((i) => i.rack!.name).join(", ") + (full.length > 5 ? ` ${t("plan.picked.more", { n: full.length - 5 })}` : "") }), "bad");
      // A locked one keeps its size.
      const sizes = to.w !== undefined || to.d !== undefined;
      commit(Object.fromEntries(these.filter((i) => !full.includes(i) && !(sizes && isLocked(i))).map((i) => [i.key, asked(i, to)])));
    },
    tag: (on, off) =>
      commit(
        Object.fromEntries(
          picked
            .filter((i) => i.rack)
            .map((i) => {
              const had = (i.rack!.tags ?? []).filter((x) => !off.includes(x));
              return [i.key, { tags: [...had, ...on.filter((x) => !had.includes(x))] }];
            }),
        ),
      ),
    corner: (key, to) => {
      const i = byKey.get(key);
      if (i && roomBox) commit({ [key]: posOfBox(keptIn({ ...boxOf(i), ...to }, roomBox), i.size, i.pos.rotation) });
    },
    // Each turns where it stands, and one that stood at a wall stays in front of it.
    face: (rotation: Rotation) =>
      commit(
        Object.fromEntries(
          loose
            .filter((i) => i.rack)
            .map((i) => {
              const to = { ...i.pos, rotation };
              return [i.key, inside([{ to, box: footprint(to, i.size) }])[0]!];
            }),
        ),
      ),
    inside: () => commit(Object.fromEntries(outside.map((i) => [i.key, inside([{ to: i.pos, box: boxOf(i) }])[0]!]))),
    align: (how: Align) => shift(alignBoxes(loose.map(boxOf), how)),
    spread: (gap) => shift(spread(loose.map(boxOf), gap)),
    number: (from, backwards) => {
      const these = picked.filter((i) => i.rack);
      const order = readingOrder(these.map(boxOf), racksRun(these));
      if (backwards) order.reverse();
      const mine = new Set(these.map((i) => i.rack!.name));
      const run = nameRun(from, these.length, new Set(names.filter((n) => !mine.has(n)).map((n) => n.toLowerCase())));
      commit(Object.fromEntries(order.map((n, i) => [these[n]!.key, renamed(these[n]!, run[i]!)])));
    },
    lock,
    turn: turnSelection,
    copy: copySelection,
    remove: removeSelection,
  };

  // The side panel as it was made last (below).
  const sideNow = useRef<{ lies: string | null; made: ReactNode } | null>(null);
  // The rack picked last, for the arrows to go on from.
  const lastRack = useRef<string | undefined>(undefined);
  if (picked.length === 1 && picked[0]!.rack) lastRack.current = picked[0]!.key;
  // What is picked and on which tile it stands, for whoever does not see the drawing.
  const said = (() => {
    if (picked.length !== 1 || !room) return picked.length ? t("plan.picked", { n: picked.length }) : "";
    const b = footprint(picked[0]!.pos, picked[0]!.size);
    const { x, y } = floor.storePoint({ x: b.x + b.w / 2, y: b.y + b.d / 2 });
    const on = x >= 0 && y >= 0 && x < room.width_mm && y < room.depth_mm;
    return nameOf(picked[0]!, t) + (on ? `, ${tileName(Math.floor(x / tile))}${Math.floor(y / tile) + 1}` : "");
  })();

  const latest = useRef(save);
  latest.current = save;
  // Which arrow is held down, whose first press has made a step: its repeats go on with that one.
  // Each was a step of its own, and an arrow held for a few seconds pushed out all the steps
  // before it.
  const holding = useRef("");
  // Keys. Nothing here when typing in a field, but for the save, or when a dialog or sheet is open over the plan.
  useEffect(() => {
    // A slider takes the arrows alone, which theirs says.
    const typing = (el: EventTarget | null) => !!(el as HTMLElement | null)?.closest?.("input:not([type=range]), textarea, [contenteditable], [role=listbox]");
    // Where the arrows are the control's own: the side panel, a menu, a field of choices, and what
    // any of them has opened, which hangs at the end of the page and not under its button.
    const theirs = (el: EventTarget | null) => !!(el as HTMLElement | null)?.closest?.(".drop, aside, select, [role=combobox], [role=menu], [aria-haspopup], [aria-expanded=true]");
    const overlay = () => !!document.querySelector('[aria-modal="true"]');
    const down = (e: KeyboardEvent) => {
      if (overlay()) return;
      const mod = e.ctrlKey || e.metaKey;
      const k = keyOf(e);
      // Saving works from a field as well: leaving it takes what was typed into the drawing, and
      // the save is the one of the page drawn again with that.
      if (mod && k === "s" && editing && typing(e.target)) {
        e.preventDefault();
        flushSync(() => (e.target as HTMLElement).blur());
        return void latest.current();
      }
      if (typing(e.target)) return;
      if (e.key === " " && !(e.target as HTMLElement)?.closest?.("button, a")) {
        space.current = true;
        e.preventDefault();
        return;
      }
      // While the pointer holds something, the only key is the one that lets go of it: a tool
      // taken or a view changed in the middle of a drag left what was dragged where it was not.
      if (gesture.current && k !== "escape") {
        if (mod && "sazyd".includes(k)) e.preventDefault();
        return;
      }
      if (mod && k === "s") {
        e.preventDefault();
        if (editing) save();
        return;
      }
      // The plan on paper, not the page round it; while it has changes not saved, the picture of
      // what is stored would be another one.
      if (mod && k === "p" && !dirty) {
        e.preventDefault();
        return void picture.print();
      }
      if (!mod && k === "?") return setKeysOpen(true);
      if (k === "contextmenu" || (e.shiftKey && k === "f10")) {
        e.preventDefault();
        return menuByKey();
      }
      if (!mod && (k === "f" || k === "0")) return void fitAgain();
      if (!mod && (k === "+" || k === "=")) return in3d ? zoom3d(1.25) : zoomBy(1.25);
      if (!mod && (k === "-" || k === "_")) return in3d ? zoom3d(0.8) : zoomBy(0.8);
      if (!mod && k === "v") return changeView(in3d ? "2d" : "3d");
      if (!mod && e.shiftKey && k === "r" && !in3d) return turnView();
      if (k === "escape") {
        // One step back at a time: what is being drawn, the tool, then the pick.
        if (gesture.current) return letGo();
        // The measuring on the picture before its tool.
        if (scaling) return (setScaling(false), letGo());
        if (drawing) return take("select");
        return setSelected(new Set());
      }
      if (!mod && k === "e" && operator) {
        if (!editing) startEditing();
        else if (dirty) setLeavingEdit(true);
        else endEditing();
        return;
      }
      // In 3D the arrows turn the view (left and right about the room, up and down to tip it), as a
      // drag does, for whoever moves with the keyboard; not in a menu, a field of choices or the
      // side panel, where the arrows are theirs.
      if (in3d && !mod && !theirs(e.target)) {
        const turn: Record<string, [number, number]> = { arrowleft: [-15, 0], arrowright: [15, 0], arrowup: [0, 6], arrowdown: [0, -6] };
        const d = turn[k];
        if (d) {
          e.preventDefault();
          return hand3d.current?.turn(d[0], d[1]);
        }
      }
      // On the drawing the arrows go from rack to rack, and Enter opens the picked one's page. While
      // editing they move what is picked: with nothing picked, or with Ctrl, they pick there too. With
      // nothing picked they go on from the rack that was picked last.
      if (!in3d && !theirs(e.target)) {
        const way = ({ arrowleft: [-1, 0], arrowright: [1, 0], arrowup: [0, -1], arrowdown: [0, 1] } as Record<string, [number, number]>)[k];
        const from = [...selected].map((x) => byKey.get(x)).find((i) => i?.rack);
        if (way && !e.altKey && !drawing && (mod || !editing || !selected.size)) {
          e.preventDefault();
          const all = shown.filter((i) => i.rack).map((i) => ({ key: i.key, box: footprint(posOf(i), i.size) }));
          const last = from?.key ?? (all.some((r) => r.key === lastRack.current) ? lastRack.current : undefined);
          const to = nextRack(all, last, way) ?? (selected.size ? null : last);
          const it = to && byKey.get(to);
          if (it) {
            setSelected(new Set([it.key]));
            bring(it);
          }
          return;
        }
        if (k === "enter" && !mod && !editing && from && !(e.target as HTMLElement)?.closest?.("button, a")) return nav(`/racks/${from.id}`);
      }
      if (!editing) return;
      // With the picture in hand a step back is one of it, and the arrows move it.
      if (laying && mod && k === "z") {
        e.preventDefault();
        return pic.back?.();
      }
      const push = ({ arrowleft: [-1, 0], arrowright: [1, 0], arrowup: [0, -1], arrowdown: [0, 1] } as Record<string, [number, number]>)[k];
      if (laying && push && pic.place && !theirs(e.target)) {
        e.preventDefault();
        const far = e.altKey ? 1 : e.shiftKey ? 100 : 10;
        const by = floor.away({ x: push[0] * far, y: push[1] * far });
        pic.hold({ x: pic.place.x + by.x, y: pic.place.y + by.y });
        return pic.settleSoon();
      }
      if (mod && k === "z") {
        e.preventDefault();
        if (e.shiftKey) forth();
        else back();
        return;
      }
      if (mod && k === "y") {
        e.preventDefault();
        forth();
        return;
      }
      if (mod && k === "a") {
        e.preventDefault();
        return pickAll();
      }
      if (mod && k === "d") {
        e.preventDefault();
        copySelection();
        return;
      }
      // Words marked on the page are what copy means then.
      if (mod && (k === "c" || k === "x") && picked.length && !String(window.getSelection())) {
        e.preventDefault();
        copyPicked();
        if (k === "x") removeSelection();
        return;
      }
      if (mod && k === "v" && clip.length) {
        e.preventDefault();
        // Beside where they came from in their own room; in another, in the middle of what is seen.
        const m = middle();
        const here = clip.every((a) => (a.entity === "rack" ? a.rack : a.object).room_id === roomId);
        return pasteAt(here || !view ? null : toFloor(view, m.x, m.y));
      }
      if (!mod && !in3d) {
        const to = tools.find((x) => x.key && x.key.toLowerCase() === k);
        // The key of the tool already in hand changes nothing: pressed because the list shows it,
        // it put the tool away. Escape is for that.
        if (to) return to.id === tool ? undefined : take(to.id);
      }
      // All of it unlocked when all of it is locked, and locked otherwise.
      if (!mod && k === "l" && picked.length && !drawing) return lock(!picked.every(isLocked));
      if (!mod && k === "r") {
        if (!drawing) return turnSelection();
        // With a tool in hand it is the next thing that turns.
        if (tool === "rack") setChoices({ ...choices, rack: { ...choices.rack, rotation: ((choices.rack.rotation + 90) % 360) as Rotation } });
        else if (kind) setChoices({ ...choices, things: { ...choices.things, [kind]: { ...choices.things[kind], rotation: ((choices.things[kind].rotation + 90) % 360) as Rotation } } });
        return;
      }
      if (k === "enter" && draws && !(e.target as HTMLElement)?.closest?.("button, a")) return place();
      // What was picked before the picture was taken in hand is not what is meant.
      if (laying) return;
      if (k === "delete" || k === "backspace") {
        e.preventDefault();
        return removeSelection();
      }
      const arrows: Record<string, [number, number]> = { arrowleft: [-1, 0], arrowright: [1, 0], arrowup: [0, -1], arrowdown: [0, 1] };
      const a = arrows[k];
      // Not from a field of choices, which they open, nor in what it has opened.
      if (a && selected.size && !(e.target as HTMLElement)?.closest?.(".drop, [aria-haspopup], [role=menu]")) {
        e.preventDefault();
        // Arrows step half a tile; with Shift two tiles, and with Alt 10 mm, for what does not sit
        // on the grid.
        const far = e.altKey ? 10 : e.shiftKey ? grid * 4 : grid;
        nudge(a[0] * far, a[1] * far, e.repeat && holding.current === k);
        holding.current = k;
      }
    };
    const up = (e: KeyboardEvent) => {
      if (e.key === " ") space.current = false;
      holding.current = "";
    };
    // Let go of outside the window, a key is never heard to come up: the plan stayed in the hand.
    const away = () => {
      space.current = false;
      holding.current = "";
    };
    window.addEventListener("keydown", down);
    window.addEventListener("keyup", up);
    window.addEventListener("blur", away);
    return () => {
      window.removeEventListener("keydown", down);
      window.removeEventListener("keyup", up);
      window.removeEventListener("blur", away);
    };
  });

  // Whether a rack's number is on the drawing at this zoom: the legend then says what it counts.
  // Read at the scale the plan is drawn at, not at each step of a zoom.
  const drawnAt = (base ?? view)?.s ?? 0;
  const noted = useMemo(() => drawnAt > 0 && notesShown(items, looks, drawnAt), [items, looks, drawnAt]);
  const numbers = in3d ? noted3d : noted;
  // What the minimap shows, kept through the steps of a zoom and of a pan.
  const miniBoxes = useMemo(
    () => shown.map((i) => ({ key: i.key, box: footprint(posOf(i), i.size), rack: !!i.rack, selected: selected.has(i.key), trouble: looks.get(i.rack ? i.id : -1)?.ring ? looks.get(i.id)!.mark : undefined })),
    [shown, posOf, selected, looks],
  );

  // The toolbar folds by its own width, not by where the side panel goes: a tablet has room for one
  // line. Editing has more tools: on a tablet two lines of them, and beside the panel of a laptop
  // one line with two of them as signs alone.
  const slim = editing ? narrow : size.w < 640 || (lying && size.w < 1000);
  // Looking, the same where a small laptop's panel stands open: as words, Edit plan went to a line
  // of its own under the rest.
  // And wherever the words have been seen not to fit: how long they are is up to the language and the names.
  const words = `${ctx.locale} ${editing} ${in3d} ${room?.name} ${room?.width_mm} ${room?.depth_mm}`;
  const roomy = editing ? frameW - PANEL : size.w;
  const tight = (editing ? narrow || frameW - PANEL < 980 : size.w < 900 || lying) || (crowded.of === words && roomy <= crowded.w);
  useLayoutEffect(() => {
    const all = [...(toolbar.current?.children ?? [])] as HTMLElement[];
    if (tight || slim || !room || all.length < 2) return;
    // One line, as long as nothing begins under the foot of the first.
    if (all.some((e) => e.offsetTop > all[0]!.offsetTop + all[0]!.offsetHeight)) setCrowded({ of: words, w: roomy });
  }, [tight, slim, room, words, roomy, toolsBottom]);

  if (failed) {
    return (
      <div className="pt-6">
        <ErrorNote error={failed} retry={() => (roomQ.refetch(), racksQ.refetch(), objsQ.refetch())} />
        <Link to="/plan" className="btn mt-4">
          <ChevronLeft size={14} /> {t("plan.rooms.back")}
        </Link>
      </div>
    );
  }

  // The minimap is for finding one's way in a room bigger than the screen: drawn bigger than the
  // room between the toolbar and the shortcuts, at the zoom it is at. A room that would fit but
  // is only moved part off the side (as when the side panel opens) does not need it: shown
  // then, it lay over the room's far corner.
  const showMini = !in3d && !!room && !!view && !narrow && (floor.room.w * view.s > size.w || floor.room.d * view.s > size.h - (lying ? 0 : 76 + STRIP));
  // Narrower still, as beside the panel of a small tablet: without the zoom in numbers, and with less of the name.
  const snug = !editing && !slim && size.w < 740;
  // Beside the panel of a small laptop the edit tools are two lines, broken where one group ends:
  // left to wrap, the second line started with the mark between two groups.
  const twoLines = editing && !narrow && frameW - PANEL < 790;
  // Under the toolbar, and 12 px over the legend, which stands on the strip.
  const railHigh = size.h - toolsBottom - 12 - legendHigh - STRIP - 12;
  const sep = <span className="mx-1 h-5 w-px flex-none bg-[var(--glass-line)]" aria-hidden="true" />;
  // The edit tools, put in one line or two by the width.
  const history = (
    <>
      <button className="btn btn-quiet btn-icon" disabled={!steps.past.length || saving} onClick={back} title={t("plan.undo")} aria-label={t("plan.undo")}>
        <Undo2 size={16} />
      </button>
      <button className="btn btn-quiet btn-icon" disabled={!steps.future.length || saving} onClick={forth} title={t("plan.redo")} aria-label={t("plan.redo")}>
        <Redo2 size={16} />
      </button>
    </>
  );
  const picks = (
    <>
      <button className="btn btn-quiet btn-icon" disabled={!selected.size} onClick={turnSelection} title={t("plan.turn")} aria-label={t("plan.turn")}>
        <RotateCw size={16} />
      </button>
      <button className="btn btn-quiet btn-icon" disabled={!selected.size} onClick={copySelection} title={t("plan.copy")} aria-label={t("plan.copy")}>
        <Copy size={16} />
      </button>
      <button className="btn btn-quiet btn-icon" disabled={!selected.size} onClick={removeSelection} title={t("action.delete")} aria-label={t("action.delete")}>
        <Trash2 size={16} />
      </button>
    </>
  );
  // The room's settings are a sign alone where the tools would not keep their line.
  const roomButton = (
    <button className={`btn btn-quiet ${tight ? "btn-icon" : ""}`} onClick={() => setForm({ kind: "room" })} title={t("plan.room.settings")} aria-label={t("plan.room.settings")}>
      {tight ? <Settings2 size={16} /> : t("plan.room.settings")}
    </button>
  );
  // Done is framed, not filled: while editing, Save in the side panel is the one filled button.
  const done = (
    <button className="btn" onClick={() => (dirty ? setLeavingEdit(true) : endEditing())}>
      {t("action.done")}
    </button>
  );

  // What the menu offers: of a rack its page and a device for it, of anything what the toolbar and
  // the panel do to it while editing, and of the bare floor what is done to the whole plan.
  const menuItems = (): MenuItem[] => {
    const one = picked.length === 1 && picked[0]!.rack && !isNew(picked[0]!) ? picked[0]!.rack : null;
    const locked = picked.length > 0 && picked.every(isLocked);
    const hand = editing && !in3d;
    const paste: MenuItem = { label: t("plan.menu.paste"), icon: <ClipboardPaste size={14} />, keys: "Ctrl+V", off: !clip.length, onPick: () => pasteAt(menu?.floor ?? null) };
    return [
      one && { label: t("plan.rack.open"), icon: <ServerIcon size={14} />, keys: editing ? undefined : "Enter", onPick: () => nav(`/racks/${one.id}`) },
      one && operator && { label: t("devices.add"), icon: <Plus size={14} />, onPick: () => setForm({ kind: "device", rack: one }) },
      null,
      ...(hand && picked.length
        ? [
            { label: t("plan.copy"), icon: <CopyPlus size={14} />, keys: "Ctrl+D", onPick: copySelection },
            { label: t("plan.menu.copy"), icon: <Copy size={14} />, keys: "Ctrl+C", onPick: copyPicked },
            { label: t("plan.menu.cut"), icon: <Scissors size={14} />, keys: "Ctrl+X", off: locked, onPick: () => (copyPicked(), removeSelection()) },
            paste,
            null,
            { label: t("plan.turn"), icon: <RotateCw size={14} />, keys: "R", off: locked, onPick: turnSelection },
            { label: t(locked ? "plan.unlock" : "plan.lock"), icon: locked ? <LockOpen size={14} /> : <Lock size={14} />, keys: "L", onPick: () => lock(!locked) },
            null,
            { label: t("action.delete"), icon: <Trash2 size={14} />, keys: "Del", danger: true, off: locked, onPick: removeSelection },
          ]
        : [
            ...(hand ? [paste, { label: t("plan.menu.all"), icon: <SquareDashedMousePointer size={14} />, keys: "Ctrl+A", onPick: pickAll }, null] : []),
            operator && !editing && { label: t("plan.edit"), icon: <PencilRuler size={14} />, keys: "E", onPick: startEditing },
            { label: t("plan.fit"), icon: <Maximize size={14} />, keys: "F", onPick: () => void fitAgain() },
          ]),
    ].filter((i) => i !== false);
  };

  // The shortcuts' words for the mouse, and the mark between two ways of doing one thing.
  const OR = "\u0000or";
  const mouse = new Set([t("plan.keys.right"), t("plan.keys.click"), t("plan.keys.double"), t("plan.keys.drag"), t("plan.keys.wheel")]);
  const group = (keys: string[]) =>
    keys.reduce<string[]>((out, k) => {
      const last = out[out.length - 1];
      const key = (x: string | undefined) => x !== undefined && x !== OR && !mouse.has(x);
      if (key(k) && key(last)) out[out.length - 1] = `${last}+${k}`;
      else out.push(k);
      return out;
    }, []);

  // The shortcuts of the mode the plan is in, from the most used.
  const toolName = t(toolWord(tool));
  const toolKeys: [string[], string][] = laying
    ? [
        [[t("plan.keys.drag")], t(scaling ? "plan.keys.measure" : "plan.keys.pic_move")],
        [[t("plan.keys.arrows")], "10 mm"],
        [["Shift", t("plan.keys.arrows")], "100 mm"],
        [["Alt", t("plan.keys.arrows")], "1 mm"],
        [["Ctrl", "Z"], t("plan.undo")],
        [["Esc"], t("plan.keys.stop")],
      ]
    : tool === "measure"
      ? [
          [[t("plan.keys.drag")], t("plan.keys.measure")],
          [["Shift"], t("plan.keys.straight")],
          [["Alt"], t("plan.keys.no_snap")],
          [["Esc"], t("plan.keys.stop")],
        ]
      : [
          [[t("plan.keys.drag")], t(tool === "rack" ? "plan.keys.draw_row" : tool === "wall" ? "plan.keys.draw_wall" : runs(tool) ? "plan.keys.draw_along" : "plan.keys.draw_size")],
          [[t("plan.keys.click")], t("plan.keys.put")],
          [["R"], t("plan.turn")],
          [["Enter"], t("plan.keys.place")],
          [["Alt"], t("plan.keys.no_snap")],
          [["Ctrl", "Z"], t("plan.undo")],
          [["Esc"], t("plan.keys.stop")],
        ];
  const editKeys: [string[], string, "pick" | "change" | "view"][] = [
    [[t("plan.keys.click")], t("plan.keys.pick"), "pick"],
    [[t("plan.keys.drag")], t("plan.keys.box_or_move"), "pick"],
    [["Shift"], t("plan.keys.more"), "pick"],
    [[t("plan.keys.double")], t("plan.keys.row"), "pick"],
    [[t("plan.keys.right")], t("plan.keys.menu"), "pick"],
    [["R"], t("plan.turn"), "change"],
    [["L"], t("plan.keys.lock"), "change"],
    [["Ctrl", "D"], t("plan.copy"), "change"],
    [["Ctrl", "C"], t("plan.menu.copy"), "change"],
    [["Ctrl", "V"], t("plan.menu.paste"), "change"],
    [["Ctrl", "A"], t("plan.menu.all"), "pick"],
    [["Del"], t("action.delete"), "change"],
    [["Ctrl", "Z"], t("plan.undo"), "change"],
    [["Ctrl", "Shift", "Z"], t("plan.redo"), "change"],
    [["Ctrl", t("plan.keys.arrows")], t("plan.keys.next"), "pick"],
    [[t("plan.keys.arrows")], t("plan.keys.nudge"), "change"],
    [["Shift", t("plan.keys.arrows")], t("plan.keys.nudge_far"), "change"],
    [["Alt", t("plan.keys.arrows")], t("plan.keys.nudge_fine"), "change"],
    [[t("plan.keys.click")], t("plan.keys.gap"), "change"],
    [["Alt", t("plan.keys.click")], t("plan.keys.below"), "pick"],
    [["Alt"], t("plan.keys.no_snap"), "change"],
    [["Ctrl", "S"], t("action.save"), "change"],
    [["Space"], t("plan.keys.pan"), "view"],
    [["F"], t("plan.fit"), "view"],
    [["+", OR, "-"], t("plan.zoom"), "view"],
    [["Shift", t("plan.keys.wheel")], t("plan.keys.zoom_fast"), "view"],
    [["Alt", t("plan.keys.wheel")], t("plan.keys.zoom_slow"), "view"],
    [["Shift", "R"], t("plan.view.turn"), "view"],
    [["V"], t(in3d ? "plan.view.2d_title" : "plan.view.3d_title"), "view"],
  ];
  const keyRows: [string[], string, string?][] = editing && !in3d
              ? drawing
                ? toolKeys
                : editKeys
              : in3d
                ? ([
                    [[t("plan.keys.drag"), OR, t("plan.keys.arrows")], t("plan.keys.turn")],
                    [["Shift", t("plan.keys.drag")], t("plan.keys.pan")],
                    [[t("plan.keys.wheel")], t("plan.zoom")],
                    [[t("plan.keys.click")], t("plan.keys.pick")],
                    [[t("plan.keys.double")], t("plan.rack.open")],
                    [["F"], t("plan.view.home")],
                    [["V"], t("plan.view.2d_title")],
                    [["Ctrl", "P"], t("plan.export.print")],
                    ...(operator && !editing ? ([[["E"], t("plan.edit")]] as [string[], string][]) : []),
                  ] as [string[], string][])
                : ([
                    [[t("plan.keys.drag")], t("plan.keys.pan")],
                    [[t("plan.keys.wheel")], t("plan.zoom")],
                    [["F"], t("plan.fit")],
                    [[t("plan.keys.click"), OR, t("plan.keys.arrows")], t("plan.keys.pick_rack")],
                    [["Shift", t("plan.keys.click")], t("plan.keys.more")],
                    [[t("plan.keys.double"), OR, "Enter"], t("plan.rack.open")],
                    [["V"], t("plan.view.3d_title")],
                    [["Shift", "R"], t("plan.view.turn")],
                    [["Ctrl", "P"], t("plan.export.print")],
                    ...(operator ? ([[["E"], t("plan.edit")]] as [string[], string][]) : []),
                  ] as [string[], string][]);
  // keyCaps sets the keys of one shortcut: a key in its keycap, what the mouse does (click, drag,
  // wheel) in words, as it is not a key, and "or" between two ways to do the same. Keys pressed
  // together share one keycap ("Ctrl+Z"): keycaps side by side 4 px apart read as a pair of
  // boxes crowding each other.
  const keyCaps = (keys: string[]) =>
    group(keys).map((k) =>
                  k === OR ? (
                    <span key={k} className="text-ink-3">
                      {t("plan.keys.or")}
                    </span>
                  ) : mouse.has(k) ? (
                    <span key={k} className="font-semibold text-ink">
                      {k}
                    </span>
                  ) : (
                    <kbd key={k}>{k}</kbd>
                  ),
                );
  // keyEntry is one shortcut along the bottom strip. What a key does reads on from the key, in
  // lower case: some of these words are also buttons' names, which start with a capital.
  const keyEntry = ([keys, what]: [string[], string, string?]) => (
    <span key={keys.join("+") + what} className="flex h-9 items-center gap-1">
      {keyCaps(keys)}
      <span className="ml-0.5">{what.charAt(0).toLowerCase() + what.slice(1)}</span>
    </span>
  );

  // The box about what is picked, and the free floor round it: what one looks for when setting
  // out racks is the width of the aisle. An area lies under things and has no such distances.
  const around = editing ? bounds(picked.map(boxOf)) : null;
  const gaps = (() => {
    if (!around || drawing || marquee || sized || !roomBox || picked.every((i) => i.obj && !solid(i) && i.obj.kind !== "door")) return [];
    const all = gapsOf(
      around,
      boxes.filter((x) => solid(x.i) && !selected.has(x.i.key)).map((x) => x.b),
      roomBox,
    );
    // How far the walls are is said beside them already.
    return hidden.has("dims") ? all : all.filter((g) => !g.wall);
  })();
  // The distance that is being typed, at its place on the plan. What is held where it is cannot go there.
  const typed = typing && !preview && loose.length === picked.length ? gaps.find((g) => g.side === typing) : undefined;
  // What is being drawn, as one box, for its size beside the pointer.
  const ghostBox = ghost ? bounds([...ghost.racks.map((x) => x.box), ...(ghost.thing ? [ghost.thing.box] : [])]) : null;

  // The side panel says the same through a drag but for what the thing held lies on, so it is kept as it
  // is then: made anew for each step, its fields were half of what a step took.
  const lies = preview ? [...over, ...outside].map((i) => i.key).join() : null;
  if (lies === null || lies !== sideNow.current?.lies)
    sideNow.current = {
      lies,
      made: room && (
        <SidePanel
          me={me}
          narrow={narrow}
          low={low}
          onRaise={() => setRaised(true)}
          width={PANEL}
          editing={editing}
          picked={picked}
          stats={stats}
          devices={devices}
          sought={Number(params.get("device")) || null}
          links={links}
          units={units}
          items={items}
          posOf={posOf}
          onPickAll={(keys) => {
            setSelected(new Set(keys));
            setRaised(true);
            const all = keys.map((k) => byKey.get(k)).filter((i) => i !== undefined);
            if (all[0] && !in3d) bring(all[0]);
          }}
          count={count}
          changes={items.filter((i) => isNew(i) || draft.edits[i.key])}
          edits={draft.edits}
          gone={goneNames}
          same={sameName}
          over={over}
          outside={outside}
          saving={saving}
          acts={acts}
          tool={
            drawing
              ? {
                  title: toolName,
                  body: laying ? (
                    <PicturePanel
                      room={room}
                      pic={pic}
                      tape={tape && { a: floor.storePoint(tape.a), b: floor.storePoint(tape.b) }}
                      scaling={scaling}
                      onScaling={(on) => {
                        setTape(null);
                        setScaling(on);
                      }}
                    />
                  ) : (
                    <ToolPanel
                      tool={tool}
                      choices={choices}
                      first={first}
                      label={label}
                      onRack={(c) => {
                        if (c.pair !== undefined) keep("planPair", c.pair ? "on" : "off");
                        setChoices({ ...choices, rack: { ...choices.rack, ...c } });
                      }}
                      onThing={(k, c) => setChoices({ ...choices, things: { ...choices.things, [k]: { ...choices.things[k], ...c } } })}
                      onPlace={place}
                    />
                  ),
                }
              : null
          }
          naming={naming}
          onNamed={() => setNaming(null)}
          onSave={() => void save()}
          onDiscard={discard}
          onClose={() => {
            if (drawing) return take("select");
            setSelected(new Set());
            setRaised(false);
          }}
          onAddDevice={(r) => setForm({ kind: "device", rack: r })}
          onEditRack={(r) => {
            // The form of a stored rack saves it there and then; one drawn just now goes back into
            // the drawing. Either starts from what is drawn.
            const was = racks.find((x) => x.id === r.id);
            const a = draft.added[keyFor("rack", r.id)];
            if (was) setForm({ kind: "rack", rack: was, look: r });
            else if (a?.entity === "rack") setForm({ kind: "draft", key: keyFor("rack", r.id), rack: a.rack });
          }}
          onPick={(key) => {
            take("select");
            setSelected(new Set([key]));
            setRaised(true);
            const i = byKey.get(key);
            if (i && !in3d) bring(i);
          }}
        />
      ),
    };
  const side = sideNow.current?.made;

  return (
    <div ref={frame} className="fixed top-12 right-[env(safe-area-inset-right,0px)] bottom-[var(--dock)] left-[env(safe-area-inset-left,0px)] flex">
      <div
        ref={area}
        className={`relative min-w-0 flex-1 overflow-hidden ${saving ? "cursor-progress" : ""}`}
        tabIndex={-1}
        // What is typed in a field of the panel is taken before the press does anything: by the
        // time the field lost the caret another rack was picked, and that one got the number.
        onPointerDownCapture={() => {
          const el = document.activeElement;
          if (el instanceof HTMLElement && el.matches("input, textarea")) flushSync(() => el.blur());
        }}
      >
        {/* Waiting: the paper's place, where the drawing will fit the room under the toolbar
            (the same room left as fitted below), and the legend's bar at its foot. */}
        {(!loaded || (!in3d && !view)) && size.w > 0 && (
          <SkeletonPaper top={(lying ? 0 : toolsBottom + 12) + margin} bottom={(lying ? 0 : narrow ? 120 : aside ? STRIP : UNDER) + margin + lengths} left={beside + margin} right={margin + lengths} />
        )}
        {!room && <SkeletonLegend narrow={narrow} aside={aside} top={toolsBottom + 12} />}
        {room && loaded && size.w > 0 && in3d && (
          // In a box of its own, to fade in where the block stood.
          <div className={arrive}>
            <Plan3D
              room={room}
              // As it is stored: 3D is turned by itself.
              items={standing}
              posOf={asLaid}
              looks={looks}
              slats={slats}
              spot={spotted}
              selected={selected}
              clashes={clashes}
              // The side panel narrows the area, and the view glides to the middle of what is
              // left (Plan3D), so nothing of the room is under the panel.
              width={size.w}
              height={size.h}
              left={beside}
              top={lying ? 12 : toolsBottom + 12}
              bottom={lying && !panelOpen ? 12 : narrow ? (panelOpen ? Math.round(window.innerHeight * 0.52) : 72) : aside ? STRIP : UNDER}
              maxZoom={zoom3dMax}
              cam={cam}
              setCam={setCam}
              hand={hand3d}
              onPick={(key, more) => (more ? pickMore(key) : setSelected(key ? new Set([key]) : new Set()))}
              onHover={(key) => (over3d.current = key)}
              onOpen={openRack}
              onMenu={openMenu}
              onNotes={setNoted3d}
              sought={sought}
              plant={units}
              dims={!hidden.has("dims")}
            />
          </div>
        )}
        {room && loaded && view && size.w > 0 && !in3d && (
          // In a box of its own, to fade in where the block stood.
          <div className={arrive}>
            <Drawing
              name={room.name}
              frame={floor}
              view={view}
              base={base}
              width={size.w}
              height={size.h}
              items={shown}
              moved={preview}
              looks={looks}
              slats={slats}
              urgent={editing ? undefined : urgent}
              kept={keptUnits}
              spot={spotted}
              selected={selected}
              clashes={clashes}
              picture={hidden.has("picture") ? null : pic.under}
              laying={laying && !scaling}
              editing={editing}
              drawing={drawing}
              marquee={marquee}
              units={units}
              dims={!hidden.has("dims")}
              alone={narrow}
              under={
                cabled &&
                links &&
                !hidden.has("cables") &&
                !marquee && (
                  <CableLines
                    view={base ?? view}
                    from={{ box: boxOf(cabled), rotation: posOf(cabled).rotation }}
                    to={links.racks.flatMap((l) => {
                      const i = byKey.get(keyFor("rack", l.rack));
                      return i ? [{ key: i.key, box: boxOf(i), rotation: posOf(i).rotation, count: l.count, planned: l.planned }] : [];
                    })}
                  />
                )
              }
              marks={
                editing && (
                  <Marks
                    view={base ?? view}
                    ghost={ghost}
                    guides={ghost ? ghost.guides : guides}
                    gaps={gaps}
                    wide={floor.room.w}
                    typing={typed?.side}
                    onType={!preview && loose.length > 0 && loose.length === picked.length ? setTyping : undefined}
                    around={!drawing && picked.length > 1 && !marquee ? around : null}
                    pull={!drawing && loose.length === 1 && picked.length === 1 && picked[0]!.obj ? { box: sized?.box ?? boxOf(picked[0]!), kind: picked[0]!.obj.kind } : null}
                    sized={sized?.box ?? (pen?.dragged ? ghostBox : null)}
                    tape={tape}
                    touch={touch}
                  />
                )
              }
              over={
                typed && (
                  <GapField
                    key={typed.side}
                    gap={typed}
                    view={view}
                    wide={floor.room.w}
                    onSet={(mm) => {
                      const by = gapTo(typed, mm);
                      if (by.x || by.y) nudge(by.x, by.y);
                    }}
                    onDone={() => setTyping(null)}
                  />
                )
              }
              edge={{ right: 0, foot: narrow ? 0 : STRIP - 12 }}
              surface={onSurface}
              handlers={{ onPointerDown, onPointerMove, onPointerUp, onPointerCancel, onPointerLeave: () => (tell(null), !gesture.current && setPen(null)), onDoubleClick, onContextMenu }}
            />
          </div>
        )}

        {/* The toolbar: where this is, zoom, and the edit tools. Framed buttons stand 10 px in
            from its edges and 6 px from each other: closer, two edges read as a double line. */}
        <div ref={toolbar} className="glass absolute top-3 left-3 flex max-w-[calc(100%-24px)] flex-wrap items-center gap-1.5 rounded-[var(--r-lg)] p-2.5" style={lying ? { maxWidth: beside - 12 } : undefined}>
          <Link to="/plan" className="btn btn-quiet btn-icon" title={t("plan.rooms.back")} aria-label={t("plan.rooms.back")}>
            <ChevronLeft size={16} />
          </Link>
          {/* On a phone the name takes what its line leaves, and editing there the size line goes
              (the room's settings have it), so Done stays on the name's line: a long name took
              lines of its own, and the tools up to four over the plan. */}
          <div className={`mr-2 min-w-0 leading-tight ${slim ? "flex-1 basis-0" : snug ? "max-w-[128px]" : tight && !editing ? "max-w-[170px]" : "max-w-[260px]"}`} title={room?.name}>
            {/* Waiting, blocks in the name's and the size's lines, which keep their heights. */}
            <h1 ref={head} className="truncate text-[15px] leading-5">{room ? room.name : <SkText w={96} h={11} />}</h1>
            {/* In the second ink, as the legend's counts: the toolbar is glass, and the third ink
                was faint with black racks under it. */}
            <div className={`truncate text-xs text-ink-2 ${slim && editing ? "hidden" : ""}`}>{room ? t("plan.room.size_tiles", { w: metresOf(room.width_mm), d: metresOf(room.depth_mm), tile: room.tile_mm || 600 }) : <SkText w={140} h={8} />}</div>
          </div>
          <Here me={me} roomId={roomId} editing={editing} small={slim || tight} />
          {sep}
          {/* Zooming by buttons is for a mouse; on a phone two fingers do it. */}
          {/* From above to edit, or standing up to look at: two words, the chosen one on a
              lighter face. */}
          {!(editing && slim) && (
            <div className="flex items-center" role="group" aria-label={t("plan.view")}>
              {(["2d", "3d"] as const).map((m) => (
                <button
                  key={m}
                  className={`btn btn-quiet ${shownView === m ? "!bg-[var(--press)] text-ink" : "text-ink-2"}`}
                  aria-pressed={shownView === m}
                  onClick={() => changeView(m)}
                  title={t(`plan.view.${m}_title`)}
                >
                  {t(`plan.view.${m}`)}
                </button>
              ))}
            </div>
          )}
          {/* On a phone the rest goes to a second line, so the first does not end in a separator. */}
          {!(editing && slim) && (slim ? <div className="h-0 basis-full" /> : sep)}
          {!slim && (
            <>
              <button
                className="btn btn-quiet btn-icon"
                onClick={() => (in3d ? zoom3d(0.8) : zoomBy(0.8))}
                title={t("plan.zoom_out")}
                aria-label={t("plan.zoom_out")}
              >
                <Minus size={16} />
              </button>
              {!snug && (
                <span className="w-11 text-center text-ink-2" title={t("plan.zoom")}>
                  {in3d ? `${Math.round(100 * cam.zoom)}%` : view && fitted ? `${Math.round((100 * view.s) / fitted.s)}%` : ""}
                </span>
              )}
              <button
                className="btn btn-quiet btn-icon"
                onClick={() => (in3d ? zoom3d(1.25) : zoomBy(1.25))}
                title={t("plan.zoom_in")}
                aria-label={t("plan.zoom_in")}
              >
                <Plus size={16} />
              </button>
            </>
          )}
          {!(editing && slim) && <button className={`btn btn-quiet ${slim || tight ? "btn-icon" : ""}`} onClick={() => void fitAgain()} title={t("plan.fit")} aria-label={t("plan.fit")}>
            <Maximize size={16} /> {!slim && !tight && t("plan.fit")}
          </button>}
          {/* 3D is turned by the hand. */}
          {!(editing && slim) && !in3d && (
            <button className={`btn btn-quiet ${slim || tight ? "btn-icon" : ""}`} onClick={turnView} title={t("plan.view.turn")} aria-label={t("plan.view.turn")}>
              <RotateCwSquare size={16} /> {!slim && !tight && t("plan.view.turn_short")}
            </button>
          )}
          {!editing && room && <ExportMenu roomId={roomId} picture={picture} file={operator} small={slim || tight} />}
          {operator && !editing && (
            <>
              {sep}
              <button
                className="btn"
                onClick={startEditing}
              >
                {t("plan.edit")}
              </button>
            </>
          )}
          {editing &&
            (slim ? (
              // On a phone the history and Done stand beside the name, and the tools are a strip
              // under them. What is done to a thing picked is in its panel.
              <>
                {history}
                {done}
                <Rail tool={tool} onTool={onTool} strip />
                <div className="flex basis-full items-center gap-2.5">
                  {drawing && tool !== "measure" ? (
                    <button className="btn" aria-expanded={toolOpen} onClick={() => setToolOpen(!toolOpen)}>
                      <SlidersHorizontal size={14} /> {t("plan.tool.options", { tool: toolName })}
                    </button>
                  ) : (
                    <button className="btn" onClick={fitView}>
                      <Maximize size={14} /> {t("plan.fit")}
                    </button>
                  )}
                  <span className="flex-1" />
                  {roomButton}
                  {/* The panel with the save is closed while a tool draws. */}
                  {drawing && !toolOpen && dirty && (
                    <button className="btn btn-primary" disabled={saving} onClick={() => void save()}>
                      {saving ? t("action.saving") : t("action.save")}
                    </button>
                  )}
                </div>
              </>
            ) : (
              <>
                {twoLines ? <div className="h-0 basis-full" /> : sep}
                {history}
                {picks}
                {sep}
                {roomButton}
                {done}
              </>
            ))}
        </div>

        {/* The tools, at the left under the toolbar. */}
        {editing && !in3d && !narrow && (
          <div className="glass absolute left-3 overflow-y-auto rounded-[var(--r-lg)] p-2.5" style={{ top: toolsBottom + 12, width: RAIL - 24, maxHeight: railHigh }}>
            <Rail tool={tool} onTool={onTool} strip={false} high={railHigh - 20} />
          </div>
        )}

        <div className="sr-only" aria-live="polite" data-said="">
          {said}
        </div>

        {/* What the pointer rests on, but for what is picked, whose panel says more. */}
        {loaded && !drawing && (
          <HoverCard
            area={area}
            keyAt={(x, y) => {
              if (in3d) return over3d.current;
              const on = keyAt(document.elementFromPoint(x, y));
              if (on || !view) return on;
              // A tray takes no press of its own, so it is looked for; an area has no more to tell
              // than is written in its corner.
              const r = area.current!.getBoundingClientRect();
              const z = zoneAt(toFloor(view, x - r.left, y - r.top));
              return z?.obj?.kind === "tray" ? z.key : null;
            }}
            about={(key) => {
              const i = selected.has(key) ? undefined : byKey.get(key);
              return i ? <About item={i} stats={stats.get(i.id)} /> : null;
            }}
          />
        )}

        {/* An empty floor says what to do with it, until something is being drawn. */}
        {room && loaded && view && !in3d && items.length === 0 && !pen && !laying && (tool === "rack" || tool === "select") && (
          <div className="pointer-events-none absolute flex -translate-x-1/2 -translate-y-1/2 flex-col items-center gap-3 text-center" style={{ left: view.tx + (floor.room.w * view.s) / 2, top: view.ty + (floor.room.d * view.s) / 2, width: Math.min(340, Math.max(200, floor.room.w * view.s - 32)) }}>
            <p className="bg-panel px-2 text-[15px] font-semibold">{t(editing && tool === "rack" ? "plan.empty.draw" : "plan.empty")}</p>
            {editing && tool === "rack" ? (
              <p className="bg-panel px-2 text-ink-2">{t("plan.empty.how")}</p>
            ) : (
              operator && (
                <button className="btn btn-primary pointer-events-auto" onClick={editing ? () => take("rack") : startEditing}>
                  {t(editing ? "plan.empty.racks" : "plan.empty.start")}
                </button>
              )
            )}
          </div>
        )}

        {/* What the racks are painted by, in words, and what of the plan is in sight. */}
        {/* On a phone the panel comes up over its place, and it waits until that has gone. */}
        {room && loaded && (items.length > 0 || pic.under) && !(narrow && paneled) && (
          <Legend
            aside={aside}
            top={toolsBottom + 12}
            narrow={narrow}
            within={lying ? beside - 12 : undefined}
            box={legendBar}
            racks={racksNow.length > 0}
            paint={paint}
            onPaint={(v) => {
              setPaint(v);
              keep("paint", v);
              setPinned(null);
            }}
            rows={legendRows}
            waiting={!devsQ.data}
            failed={!devsQ.data && !!devsQ.error}
            notes={[
              // Seen from above only: in 3D a rack has no bar at its side.
              ...(levelSays && !in3d ? [levelSays] : []),
              // What the bare number under a rack's name counts; the kW of a narrow rack stand
              // there without their unit.
              ...((paint === "health" || paint === "status" || paint === "drift" || paint === "cluster" || paint === "power" || paint === "weight") && numbers ? [t(`plan.legend.note.${paint}`)] : []),
            ]}
            reserved={in3d ? 0 : racksNow.reduce((n, r) => n + (r.reserved_u ?? 0), 0)}
            heat={heat}
            densest={dense}
            pinned={pinned}
            onPoint={setPointed}
            onPin={(k) => setPinned((was) => (was === k ? null : k))}
            there={new Set<Layer>([...items.map(layerOf), ...(room ? (["dims"] as const) : []), ...(racksNow.length && !in3d ? (["cables"] as const) : []), ...(pic.under && !in3d ? (["picture"] as const) : [])])}
            hidden={hidden}
            onHide={hide}
          />
        )}

        {/* The whole room, small, with the part on screen: on the right just under the
            toolbar's line (which can run the whole width while editing), so the legend along the
            bottom keeps its one line. */}
        {room && view && showMini && (
          <div className="glass absolute right-3 rounded-[var(--r-lg)] p-2" style={{ top: toolsBottom + 12 }}>
            <Minimap
              room={floor.room}
              boxes={miniBoxes}
              view={view}
              width={size.w}
              height={size.h}
              onJump={(x, y) => look((v) => (v ? { ...v, tx: size.w / 2 - x * v.s, ty: size.h / 2 - y * v.s } : v))}
            />
          </div>
        )}

        {/* Shortcuts, along the bottom: as many as the width holds, the most used first, and
            at the end "?" for all of them. Entries wrap onto a second line that is cut off, so
            the last ones drop out whole rather than being cut through a word; in English, while
            editing, four of them dropped out, so the whole list is one press away. */}
        {!narrow && (
          <div data-hints="" className="glass absolute inset-x-3 bottom-3 flex h-9 items-start rounded-[var(--r-lg)] px-3.5 text-xs whitespace-nowrap text-ink-2">
            {/* The strip's full height inside its edges: 36 px stood 1 px out of them. */}
            <div className="flex h-full min-w-0 flex-1 flex-wrap content-start items-center gap-x-5 overflow-hidden">
              {/* Each entry is the keys pressed together, then what they do. */}
              {keyRows.map(keyEntry)}
            </div>
            {/* Where the pointer is on the floor, with the name of its tile, and how long a metre
                is: the place is kept for the first, so that nothing moves as it comes and goes. */}
            {!in3d && view && (
              <>
                <span ref={spot} data-spot="" className="mono ml-4 flex h-full w-[148px] flex-none items-center justify-end whitespace-pre" />
                <span data-scale="" className="ml-4 flex h-full flex-none items-center gap-2">
                  <svg width={Math.round(scaleBar(view.s).px) + 1} height={7} aria-hidden="true">
                    <path d={`M0.5 0V6.5H${Math.round(scaleBar(view.s).px) + 0.5}V0`} fill="none" style={{ stroke: "var(--ink-2)" }} />
                  </svg>
                  {scaleText(scaleBar(view.s).mm)}
                </span>
              </>
            )}
            <button
              className="ml-4 flex h-full flex-none items-center gap-1 text-ink-2 hover:text-ink"
              onClick={() => setKeysOpen(true)}
              aria-haspopup="dialog"
            >
              <kbd>?</kbd>
              <span className="ml-0.5">{t("plan.keys.all")}</span>
            </button>
          </div>
        )}
      </div>

      {/* All the shortcuts, in two columns: the keys, then what they do. In a dialog, since over
          the plan the list lay across the legend. */}
      {keysOpen && (
        <Dialog
          title={t("plan.keys.title")}
          width={editKeys === keyRows ? 680 : 440}
          onClose={() => setKeysOpen(false)}
          actions={
            <button className="btn" onClick={() => setKeysOpen(false)}>
              {t("action.close")}
            </button>
          }
        >
          {/* Of one mode those for picking and looking stand beside those that change something: in
              one column they ran out of the window. */}
          <div className={editKeys === keyRows ? "mt-3 grid gap-x-10 gap-y-5 sm:grid-cols-2" : "mt-3"}>
            {(editKeys === keyRows ? [["pick", "view"], ["change"]] : [[undefined]]).map((column) => (
              <div key={column.join()} className="flex flex-col gap-5">
                {column.map((part) => (
                  <section key={part ?? ""}>
                    {part && <h3 className="mb-2.5 text-[13px] font-semibold text-ink">{t(`plan.keys.part.${part}`)}</h3>}
                    <div className="grid grid-cols-[minmax(96px,auto)_minmax(0,1fr)] items-center gap-x-5 gap-y-2.5">
                      {keyRows
                        .filter((r) => r[2] === part)
                        .map(([keys, what]) => (
                          <Fragment key={keys.join("+") + what}>
                            <span className="flex items-center gap-1">{keyCaps(keys)}</span>
                            <span>{what.charAt(0).toUpperCase() + what.slice(1)}</span>
                          </Fragment>
                        ))}
                    </div>
                  </section>
                ))}
              </div>
            ))}
          </div>
        </Dialog>
      )}

      {paneled && room && side}

      {form?.kind === "rack" && (
        <RackForm
          me={me}
          rack={form.rack}
          look={form.look}
          onClose={() => setForm(null)}
          // What is drawn of it goes on over the version its form just saved, so that the change
          // of its tags does not make its move a conflict with itself.
          // One taken to another room is off this plan, and what was drawn of it here with it.
          // The steps back go on over it, and what the form changed is the last of them.
          onSaved={(r, found) => {
            const key = keyFor("rack", r.id);
            const [was, is] = [keptOf([form.rack], []), keptOf([r], [])];
            const on = (d: Draft) => carry(d, [key], was, is, new Map(), againAs);
            setSteps((h) =>
              r.room_id === roomId
                ? bySide(h, key, { rack: r }, found, on)
                : { ...through(h, (d) => drop(d, [key])), future: [] },
            );
            if (r.room_id !== roomId) setSelected(new Set());
          }}
          onDeleted={() => setSelected(new Set())}
        />
      )}
      {form?.kind === "draft" && <RackForm me={me} draft={form.rack} onDraft={(r) => edit((h) => step(h, fill(h.now, form.key, r)))} onClose={() => setForm(null)} />}
      {/* On the lowest unit that is free: the form says where it goes, and asks for another. */}
      {form?.kind === "device" && (
        <DeviceForm
          // Where it fits is looked for by the form, on both faces.
          initial={{ rack_id: form.rack.id }}
          onClose={() => setForm(null)}
          onSaved={() => setForm(null)}
        />
      )}
      {form?.kind === "room" && room && sitesQ.data && (
        <RoomForm
          me={me}
          room={room}
          sites={sitesQ.data.items}
          things={[...laid].sort((a, b) => Number(!!b.rack) - Number(!!a.rack)).map((i) => ({ name: nameOf(i, t), box: footprint(i.pos, i.size) }))}
          onClose={() => setForm(null)}
          // The room is gone, and the drawing of it with it: on to the rooms that are left. It
          // stayed on a page that could only say that there is no such room.
          onDeleted={() => {
            flushSync(() => {
              forget();
              setForm(null);
            });
            nav("/plan");
          }}
        />
      )}

      {menu && (
        <PlanMenu
          at={menu}
          title={picked.length === 1 ? nameOf(picked[0]!, t) : picked.length ? t("plan.picked", { n: picked.length }) : (room?.name ?? "")}
          items={menuItems()}
          onClose={() => setMenu(null)}
        />
      )}

      {conflicts && room && (
        <ConflictDialog
          roomId={roomId}
          conflicts={conflicts}
          byKey={byKey}
          onTheirs={() => {
            // Their version wins for what clashed; the rest of the drawing stays to be saved.
            const keys = conflicts.map((c) => keyFor(c.entity, c.id));
            setSteps((h) => through(h, (d) => drop(d, keys)));
            setConflicts(null);
            qc.invalidateQueries({ queryKey: ["racks", { room: roomId }] });
            qc.invalidateQueries({ queryKey: ["room-objects", roomId] });
          }}
          onLater={() => setConflicts(null)}
          onMine={() => {
            // The drawing goes on over the newest versions, and is saved at once.
            const over = (d: Draft) => conflicts.reduce((x, c) => rebase(x, keyFor(c.entity, c.id), c.entity === "rack" ? { rack: c.current as S["Rack"] } : { obj: c.current as S["RoomObject"] }), d);
            const now = over(draft);
            setSteps((h) => ({ ...through(h, over), now }));
            setConflicts(null);
            void save(now);
          }}
        />
      )}

      {left && offer && offered > 0 && (
        <Dialog
          title={t("plan.left.title")}
          // Not now: it stays kept, and is offered the next time, unless something else is drawn.
          onClose={() => setLeft(null)}
          actions={
            <>
              <button className="btn btn-danger" onClick={letBe}>
                {t("plan.unsaved.drop")}
              </button>
              <button className="btn btn-primary" onClick={() => takeUp(offer)} autoFocus>
                {t("plan.left.go")}
              </button>
            </>
          }
        >
          {t("plan.left.body", { n: offered, when: formatTime(ctx, left.at) })}
        </Dialog>
      )}
      {held && (
        <Dialog
          title={t("plan.unsaved.title", { n: count })}
          onClose={() => (held.stay(), setHeld(null))}
          actions={
            <>
              <button className="btn" onClick={() => (held.stay(), setHeld(null))}>
                {t("unsaved.stay")}
              </button>
              <button className="btn btn-danger" onClick={() => (setHeld(null), forget(), held.go())}>
                {t("plan.unsaved.drop")}
              </button>
              {/* Saved and gone on to where the link led; a save that is refused stays here. */}
              <button
                className="btn btn-primary"
                autoFocus
                onClick={async () => {
                  setHeld(null);
                  if (await save()) held.go();
                  else held.stay();
                }}
              >
                {t("plan.unsaved.save")}
              </button>
            </>
          }
        >
          {t("plan.unsaved.body")}
        </Dialog>
      )}
      {leavingEdit && (
        <Dialog
          title={t("plan.finish.title", { n: count })}
          onClose={() => setLeavingEdit(false)}
          actions={
            <>
              <button
                className="btn btn-danger"
                onClick={() => {
                  forget();
                  endEditing();
                  setLeavingEdit(false);
                }}
              >
                {t("plan.discard")}
              </button>
              <button className="btn" onClick={() => setLeavingEdit(false)}>
                {t("plan.finish.stay")}
              </button>
              <button
                className="btn btn-primary"
                autoFocus
                onClick={async () => {
                  setLeavingEdit(false);
                  // Editing ends only when the drawing is saved: a refused save left the plan
                  // out of editing with its changes still waiting, and no way to see them.
                  if (await save()) endEditing();
                }}
              >
                {t("action.save")}
              </button>
            </>
          }
        >
          {t("plan.finish.body")}
        </Dialog>
      )}
    </div>
  );


}

// nearScale is how near the plan is seen when it is opened at a rack: some nine metres of it across.
const nearScale = (size: { w: number; h: number }) => clamp(Math.min(size.w / 9000, size.h / 7000), 0.03, 0.2);

// asLaid is where a thing is as the draft has it.
const asLaid = (i: Item) => i.pos;

const metresOf = (mm: number) => Math.round(mm / 10) / 100;


// ConflictDialog names what someone else changed among the things moved, and who did it, from
// the audit log; then the person takes theirs or keeps their own moves.
function ConflictDialog({
  roomId,
  conflicts,
  byKey,
  onTheirs,
  onMine,
  onLater,
}: {
  roomId: number;
  conflicts: Conflict[];
  byKey: Map<string, Item>;
  onTheirs: () => void;
  onMine: () => void;
  // onLater closes the question and keeps every move to be saved, as Escape does.
  onLater: () => void;
}) {
  const { t } = useT();
  const ctx = useT();
  const by = useBy();
  // Who changed each: the newest audit entry of the thing itself, or of a plan save of the
  // room, which records its moves under the room.
  const who = useQuery({
    queryKey: ["audit", "layout-conflict", roomId, conflicts.map((c) => `${c.entity}:${c.id}:${c.current.version}`).join(",")],
    queryFn: async () => {
      const roomLog = await call(api.GET("/audit", { params: { query: { entity: "room", entity_id: roomId, limit: 1 } } }));
      const out: Record<string, { actor: string; at: string } | undefined> = {};
      for (const c of conflicts.slice(0, 10)) {
        const own = await call(api.GET("/audit", { params: { query: { entity: c.entity, entity_id: c.id, limit: 1 } } }));
        const a = own.items[0];
        const b = roomLog.items[0];
        const newest = a && b ? (a.at > b.at ? a : b) : (a ?? b);
        out[`${c.entity}:${c.id}`] = newest ? { actor: newest.actor, at: newest.at } : undefined;
      }
      return out;
    },
    retry: false,
  });
  return (
    <Dialog
      title={t("plan.conflict.title", { n: conflicts.length })}
      // Escape or a click beside it only closes the question: taking their version dropped the
      // moves that clashed, on a key that means "not now".
      onClose={onLater}
      actions={
        <>
          <button className="btn" onClick={onTheirs}>
            {t("plan.conflict.theirs")}
          </button>
          <button className="btn btn-primary" onClick={onMine}>
            {t("plan.conflict.mine")}
          </button>
        </>
      }
    >
      <p>{t("plan.conflict.body")}</p>
      <ul className="mt-3 flex max-h-[220px] flex-col gap-1.5 overflow-y-auto">
        {conflicts.map((c) => {
          const it = byKey.get(`${c.entity}:${c.id}`);
          const name = it ? nameOf(it, t) : "name" in c.current ? c.current.name : c.current.label || String(c.id);
          const w = who.data?.[`${c.entity}:${c.id}`];
          return (
            <li key={`${c.entity}:${c.id}`} className="flex items-baseline gap-3">
              <span className="mono font-medium text-ink">{name}</span>
              <span className="min-w-0 flex-1 truncate text-ink-3">{w ? t("plan.conflict.by", { who: by(w.actor), when: formatTime(ctx, w.at) }) : ""}</span>
            </li>
          );
        })}
      </ul>
    </Dialog>
  );
}


