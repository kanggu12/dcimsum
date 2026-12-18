// The plan of one room, the page the app is built around. It fills the window under the header:
// the room on its paper, a floating toolbar at the top left, the legend of what the racks are
// painted by at the bottom left, a minimap at the top right, a strip of shortcuts along the
// bottom, and a side panel on the right for what is picked.
//
// Looking is the default. An operator turns editing on to move, turn, add and delete racks and
// floor objects. Moves and turns stay on the page, with undo and redo, until Save sends them all
// at once (POST /rooms/{id}/layout): all are saved or none, each checked against the version it
// was made from. Adding and deleting a rack or object is saved at once, as a form is.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ChevronLeft, Maximize, Minus, Plus, Redo2, RotateCw, Settings2, Trash2, Undo2 } from "lucide-react";
import { Fragment, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router";
import { ApiError, api, call, ifMatch, type S } from "../../api/client";
import { ErrorNote, lost, useProblemText } from "../../components/Bits";
import { Combo } from "../../components/Fields";
import { can } from "../../components/Header";
import { Confirm, Dialog, useToast } from "../../components/Layer";
import { formatTime, useT } from "../../i18n";
import {
  atCorner,
  clamp,
  fit,
  footprint,
  freeSpot,
  nextRack,
  overlaps,
  snapGroup,
  toFloor,
  turnGroup,
  zoomAt,
  type Box,
  type Pos,
  type View,
} from "../../lib/floor";
import { fetchAll } from "../../lib/pages";
import { keep, recall } from "../../lib/keep";
import { keyOf } from "../../lib/keys";
import { Plan3D, camHome, type Cam } from "./Plan3D";
import { Drawing, Minimap, nameOf, notesShown, type Item } from "./Drawing";
import { DeleteRack, ObjectForm, RackForm, RoomForm, nextName, objectSizes } from "./forms";
import { FULL, GAUGE, legend, look as lookOf, paints, rackStats, type Paint } from "./paint";
import { SidePanel } from "./Panel";
import { useLeaveGuard } from "../../components/Leave";
import { SkText, SkeletonLegend, SkeletonPaper, useArrive } from "../../components/Skeleton";
import { inOrder } from "../../lib/text";

// Entry is one item moved on the page: the version it was moved from, where the server had it
// then, and where it is now.
type Entry = { entity: "rack" | "room_object"; id: number; version: number; base: Pos; pos: Pos };
type Moves = Record<string, Entry>;
type History = { past: Moves[]; now: Moves; future: Moves[] };
const fresh: History = { past: [], now: {}, future: [] };

// A conflict of a save: something moved here was changed by someone else meanwhile.
export type Conflict = { entity: string; id: number; current: { version: number; x_mm: number; y_mm: number; rotation?: number; name?: string; label?: string; kind?: string; updated_at?: string } };

type Gesture =
  | { kind: "pan"; x0: number; y0: number; tx: number; ty: number; tap: string | null; moved: boolean }
  | { kind: "move"; x0: number; y0: number; keys: string[]; lead: string; start: Record<string, Pos>; moved: boolean; shift: boolean; tap: string }
  | { kind: "box"; x0: number; y0: number; x1: number; y1: number; add: boolean; base: Set<string>; moved: boolean }
  | { kind: "pinch"; d0: number; s0: View; mx: number; my: number };

const same = (a: Pos, b: Pos) => Math.abs(a.x - b.x) < 0.5 && Math.abs(a.y - b.y) < 0.5 && a.rotation === b.rotation;
const PANEL = 360;

export function Editor({ me, roomId }: { me: S["Me"]; roomId: number }) {
  const { t } = useT();
  const toast = useToast();
  const problem = useProblemText();
  const qc = useQueryClient();
  const operator = can(me, "operator");
  const [params, setParams] = useSearchParams();
  const nav = useNavigate();

  const roomQ = useQuery({ queryKey: ["room", roomId], queryFn: () => call(api.GET("/rooms/{id}", { params: { path: { id: roomId } } })) });
  const racksQ = useQuery({ queryKey: ["racks", { room: roomId }], queryFn: () => call(api.GET("/racks", { params: { query: { room_id: roomId } } })) });
  const objsQ = useQuery({ queryKey: ["room-objects", roomId], queryFn: () => call(api.GET("/room-objects", { params: { query: { room_id: roomId } } })) });
  // Every device in the room, for what the racks are painted by and the panel's elevation: all
  // its pages, as a hall can hold more devices than one page.
  const devsQ = useQuery({
    queryKey: ["devices", { room: roomId, all: true }],
    queryFn: () => fetchAll((offset, limit) => call(api.GET("/devices", { params: { query: { room: roomId, limit, offset } } })), 5000),
  });
  const rolesQ = useQuery({ queryKey: ["roles"], queryFn: () => call(api.GET("/roles")) });

  const room = roomQ.data;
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
  const racks = useMemo(() => racksQ.data?.items ?? [], [racksQ.data]);
  const objects = useMemo(() => objsQ.data?.items ?? [], [objsQ.data]);
  const devices = useMemo(() => devsQ.data?.items ?? [], [devsQ.data]);
  const roles = useMemo(() => rolesQ.data?.items ?? [], [rolesQ.data]);

  const items = useMemo<Item[]>(
    () => [
      ...objects.map((o) => ({
        key: `room_object:${o.id}`,
        entity: "room_object" as const,
        id: o.id,
        version: o.version,
        pos: { x: o.x_mm, y: o.y_mm, rotation: o.rotation ?? 0 },
        size: { w: o.w_mm, d: o.d_mm },
        obj: o,
      })),
      ...racks.map((r) => ({
        key: `rack:${r.id}`,
        entity: "rack" as const,
        id: r.id,
        version: r.version,
        pos: { x: r.x_mm, y: r.y_mm, rotation: r.rotation ?? 0 },
        size: { w: r.width_mm, d: r.depth_mm },
        rack: r,
      })),
    ],
    [racks, objects],
  );
  const byKey = useMemo(() => new Map(items.map((i) => [i.key, i])), [items]);

  // Editing, the picked items and the moves.
  const [editing, setEditing] = useState(() => operator && params.get("edit") === "1");
  const [selected, setSelected] = useState<Set<string>>(() => {
    const r = Number(params.get("rack"));
    return new Set(r ? [`rack:${r}`] : []);
  });
  const [hist, setHist] = useState<History>(fresh);
  const [preview, setPreview] = useState<Record<string, Pos> | null>(null);
  const [marquee, setMarquee] = useState<{ x: number; y: number; w: number; h: number } | null>(null);
  const [paint, setPaint] = useState<Paint>(() => {
    const p = recall("paint") as Paint | null;
    return p && (paints as readonly string[]).includes(p) ? p : "health";
  });
  // The plan drawn from above (2D) or standing up to look at (3D); kept for the next visit.
  // Editing is on the drawing: while editing the drawing is shown, and the choice comes back
  // when editing ends, whichever way editing was begun.
  const [mode, setModeState] = useState<"2d" | "3d">(() => (recall("planView") === "3d" ? "3d" : "2d"));
  const setMode = (m: "2d" | "3d") => {
    setModeState(m);
    keep("planView", m);
  };
  const [cam, setCam] = useState<Cam>(camHome);
  const in3d = mode === "3d" && !editing;
  const [saving, setSaving] = useState(false);
  const [conflicts, setConflicts] = useState<Conflict[] | null>(null);
  const [form, setForm] = useState<
    | { kind: "rack"; rack?: S["Rack"]; create?: S["RackInput"] }
    | { kind: "object"; object?: S["RoomObject"]; create?: S["RoomObjectInput"] }
    | { kind: "room" }
    | null
  >(null);
  const [deleting, setDeleting] = useState<Item[] | null>(null);
  const [leavingEdit, setLeavingEdit] = useState(false);
  // The sites, for the room's form only.
  const sitesQ = useQuery({ queryKey: ["sites"], queryFn: () => call(api.GET("/sites")), enabled: form?.kind === "room" });

  const posOf = useCallback((i: Item) => preview?.[i.key] ?? hist.now[i.key]?.pos ?? i.pos, [preview, hist.now]);
  const changes = Object.values(hist.now).filter((e) => byKey.has(`${e.entity}:${e.id}`) && !same(e.pos, e.base));
  const dirty = changes.length > 0;

  // The size of the drawing area, and the view: fitted to the room when it is first known.
  const area = useRef<HTMLDivElement>(null);
  const frame = useRef<HTMLDivElement>(null);
  const svg = useRef<SVGSVGElement>(null);
  const [size, setSize] = useState({ w: 0, h: 0 });
  // Where the floating toolbar ends, measured: the room is fitted under it, in 2D and 3D. It
  // wraps to two lines on a phone, and its buttons differ while editing.
  const tools = useRef<HTMLDivElement>(null);
  const [toolsBottom, setToolsBottom] = useState(64);
  // Whether the list of all the shortcuts is open.
  const [keysOpen, setKeysOpen] = useState(false);
  useLayoutEffect(() => {
    const el = tools.current;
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
  const panelOpen = picked.length > 0 || (editing && (dirty || !narrow));
  // middle is the middle of the drawing that can be seen once the panel is open, and viewAt the
  // view that puts a box there.
  const middle = () => ({
    x: (narrow ? frameW : frameW - PANEL) / 2,
    y: narrow ? (toolsBottom + size.h - window.innerHeight * 0.52) / 2 : size.h / 2,
  });
  const viewAt = (b: Box, s: number): View => {
    const m = middle();
    return { s, tx: m.x - (b.x + b.w / 2) * s, ty: m.y - (b.y + b.d / 2) * s };
  };
  const roomBox: Box | null = room ? { x: 0, y: 0, w: room.width_mm, d: room.depth_mm } : null;
  // The view that shows the whole room, leaving room for the toolbar above the paper and the
  // legend and shortcut strip below it. The zoom shown in the toolbar is relative to it.
  const fitted = useMemo(() => {
    if (!room || !size.w) return null;
    // Under the toolbar, as tall as it is: on a phone it takes two lines.
    const top = toolsBottom + 12;
    const bottom = narrow ? 120 : 104;
    const v = fit({ x: 0, y: 0, w: room.width_mm, d: room.depth_mm }, size.w, Math.max(120, size.h - top - bottom), narrow ? 28 : 56);
    // On a phone the paper sits just under the toolbar, since a picked rack's sheet rises
    // over the lower half; on a wider screen it is centred.
    return { ...v, ty: narrow ? top + 28 : v.ty + top };
  }, [room, size.w, size.h, narrow, toolsBottom]);
  // glideTo moves the view to another one smoothly, in 420 ms that ease out: the drawing is
  // drawn by its viewBox, which CSS cannot animate, so each frame sets the view on the way.
  const viewNow = useRef(view);
  viewNow.current = view;
  const glide = useRef(0);
  // Where a glide under way is going, or null.
  const goal = useRef<View | null>(null);
  // look sets the view at once, as the person moves it: a glide under way ends where it is, or
  // its next frame would take the wheel's step back.
  const look = useCallback((to: View | null | ((v: View | null) => View | null)) => {
    cancelAnimationFrame(glide.current);
    goal.current = null;
    setView(to);
  }, []);
  const fitView = useCallback(() => fitted && look(fitted), [fitted, look]);
  const glideTo = useCallback((to: View) => {
    cancelAnimationFrame(glide.current);
    const from = viewNow.current;
    if (!from || window.matchMedia("(prefers-reduced-motion: reduce)").matches) return look(to);
    goal.current = to;
    const t0 = performance.now();
    const step = (now: number) => {
      const p = Math.min(1, (now - t0) / 420);
      const e = 1 - (1 - p) ** 4;
      setView({ s: from.s + (to.s - from.s) * e, tx: from.tx + (to.tx - from.tx) * e, ty: from.ty + (to.ty - from.ty) * e });
      if (p < 1) glide.current = requestAnimationFrame(step);
      else goal.current = null;
    };
    glide.current = requestAnimationFrame(step);
  }, [look]);
  useEffect(() => () => cancelAnimationFrame(glide.current), []);
  // While the plan is as fitted, it stays fitted when the room it has changes: the toolbar
  // grows or shrinks (on a phone, entering editing adds a line), or the side panel opens or
  // closes beside it. It glides to the new fit, so the whole room stays in sight and nothing is
  // left under the panel. A plan someone has zoomed or moved stays where they put it.
  const lastFit = useRef<View | null>(null);
  useEffect(() => {
    const was = lastFit.current;
    lastFit.current = fitted;
    if (!fitted || !was || !view) return;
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
      setView(viewAt(footprint(it.pos, it.size), clamp(Math.min(size.w / 9000, size.h / 7000), 0.03, 0.2)));
    } else fitView();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [view, room, size.w, size.h, racksQ.data, byKey, selected, fitView]);

  // The address keeps the picked rack and editing, so a link or a reload opens the same.
  useEffect(() => {
    const keys = [...selected];
    const rack = keys.length === 1 && keys[0]!.startsWith("rack:") ? keys[0]!.slice(5) : "";
    const next = new URLSearchParams(params);
    if (rack) next.set("rack", rack);
    else next.delete("rack");
    if (editing) next.set("edit", "1");
    else next.delete("edit");
    if (next.toString() !== params.toString()) setParams(next, { replace: true });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [selected, editing]);

  // Items deleted elsewhere drop out of the selection. One just made here waits for the list that
  // has it: dropped meanwhile, the next rack did not know which one to stand beside.
  const coming = useRef(new Set<string>());
  useEffect(() => {
    for (const k of coming.current) if (byKey.has(k)) coming.current.delete(k);
    const gone = (k: string) => !byKey.has(k) && !coming.current.has(k);
    if ([...selected].some(gone) && racksQ.data && objsQ.data) setSelected(new Set([...selected].filter((k) => !gone(k))));
  }, [byKey, selected, racksQ.data, objsQ.data]);
  const pickNew = (key: string) => {
    coming.current.add(key);
    setSelected(new Set([key]));
  };
  // bring moves the view to something picked out of sight, at the zoom it is at.
  const bring = (i: Item) => {
    if (!view) return;
    const b = footprint(posOf(i), i.size);
    const x0 = view.tx + b.x * view.s;
    const y0 = view.ty + b.y * view.s;
    const right = narrow ? size.w : frameW - PANEL;
    const foot = narrow ? size.h - window.innerHeight * 0.52 : size.h - 48;
    if (x0 < 0 || x0 + b.w * view.s > right || y0 < toolsBottom || y0 + b.d * view.s > foot) glideTo(viewAt(b, view.s));
  };

  // Leaving with moves not saved asks first, inside the app and when the tab is closed. Inside
  // the app it is the shell's one blocker that holds the navigation (components/Leave.tsx): a
  // router keeps only one, and a second one in a form would have taken this one's place.
  const [held, setHeld] = useState<{ go: () => void; stay: () => void } | null>(null);
  useLeaveGuard(
    () => dirty,
    (go, stay) => setHeld({ go, stay }),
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

  // commit records a new set of positions as one step that undo takes back.
  const commit = useCallback(
    (moves: Record<string, Pos>) => {
      setHist((h) => {
        const now: Moves = { ...h.now };
        for (const [key, pos] of Object.entries(moves)) {
          const it = byKey.get(key);
          if (!it) continue;
          const e = now[key] ?? { entity: it.entity, id: it.id, version: it.version, base: it.pos, pos: it.pos };
          now[key] = { ...e, pos: { x: Math.round(pos.x), y: Math.round(pos.y), rotation: pos.rotation } };
        }
        return { past: [...h.past.slice(-99), h.now], now, future: [] };
      });
    },
    [byKey],
  );
  const undo = () => setHist((h) => (h.past.length ? { past: h.past.slice(0, -1), now: h.past[h.past.length - 1]!, future: [h.now, ...h.future] } : h));
  const redo = () => setHist((h) => (h.future.length ? { past: [...h.past, h.now], now: h.future[0]!, future: h.future.slice(1) } : h));

  // Snapping is to half a floor tile, the grid racks are set out on.
  const grid = (room?.tile_mm || 600) / 2;

  const turnSelection = () => {
    const list = [...selected].map((k) => byKey.get(k)).filter((i): i is Item => !!i);
    if (!list.length) return;
    const turnedPos = turnGroup(list.map((i) => ({ pos: posOf(i), size: i.size })));
    commit(Object.fromEntries(list.map((i, n) => [i.key, turnedPos[n]!])));
  };
  const nudge = (dx: number, dy: number) => {
    const list = [...selected].map((k) => byKey.get(k)).filter((i): i is Item => !!i);
    if (!list.length) return;
    commit(Object.fromEntries(list.map((i) => [i.key, { ...posOf(i), x: posOf(i).x + dx, y: posOf(i).y + dy }])));
  };

  // Racks that stand on another rack or on a solid floor object are outlined in red.
  const clashes = useMemo(() => {
    const solid = items.filter((i) => i.rack || (i.obj && ["cooling", "ups", "column", "wall", "other"].includes(i.obj.kind)));
    const boxes = solid.map((i) => ({ i, b: footprint(posOf(i), i.size) }));
    const out = new Set<string>();
    for (let a = 0; a < boxes.length; a++) {
      for (let b = a + 1; b < boxes.length; b++) {
        const A = boxes[a]!;
        const B = boxes[b]!;
        if (!A.i.rack && !B.i.rack) continue;
        if (overlaps(A.b, B.b)) {
          if (A.i.rack) out.add(A.i.key);
          if (B.i.rack) out.add(B.i.key);
        }
      }
    }
    return out;
  }, [items, posOf]);

  const stats = useMemo(() => rackStats(devices), [devices]);
  const looks = useMemo(() => new Map(racks.map((r) => [r.id, lookOf(paint, r, stats.get(r.id), roles)])), [racks, paint, stats, roles]);
  const legendRows = useMemo(() => legend(paint, racks, stats, roles, t), [paint, racks, stats, roles, t]);

  // Pointer gestures on the drawing.
  const gesture = useRef<Gesture | null>(null);
  const pointers = useRef(new Map<number, { x: number; y: number }>());
  const space = useRef(false);
  const local = (e: { clientX: number; clientY: number }) => {
    const r = svg.current!.getBoundingClientRect();
    return { x: e.clientX - r.left, y: e.clientY - r.top };
  };
  const keyAt = (target: EventTarget | null) => ((target as Element | null)?.closest?.("[data-key]") as Element | null)?.getAttribute("data-key") ?? null;

  const onPointerDown = (e: React.PointerEvent<SVGSVGElement>) => {
    if (!view) return;
    const p = local(e);
    pointers.current.set(e.pointerId, p);
    e.currentTarget.setPointerCapture(e.pointerId);
    if (pointers.current.size === 2) {
      // Two fingers: pinch to zoom, about the point between them.
      const [a, b] = [...pointers.current.values()] as [{ x: number; y: number }, { x: number; y: number }];
      gesture.current = { kind: "pinch", d0: Math.hypot(a.x - b.x, a.y - b.y), s0: view, mx: (a.x + b.x) / 2, my: (a.y + b.y) / 2 };
      setPreview(null);
      setMarquee(null);
      return;
    }
    const key = keyAt(e.target);
    const panning = e.button === 1 || space.current || !editing;
    if (panning) {
      gesture.current = { kind: "pan", x0: p.x, y0: p.y, tx: view.tx, ty: view.ty, tap: key, moved: false };
      return;
    }
    if (e.button !== 0) return;
    if (key) {
      let sel = selected;
      if (e.shiftKey) {
        sel = new Set(selected);
        if (sel.has(key)) sel.delete(key);
        else sel.add(key);
      } else if (!selected.has(key)) sel = new Set([key]);
      setSelected(sel);
      const keys = sel.has(key) ? [...sel] : [];
      const start = Object.fromEntries(keys.map((k) => [k, posOf(byKey.get(k)!)]));
      gesture.current = { kind: "move", x0: p.x, y0: p.y, keys, lead: key, start, moved: false, shift: e.shiftKey, tap: key };
      return;
    }
    gesture.current = { kind: "box", x0: p.x, y0: p.y, x1: p.x, y1: p.y, add: e.shiftKey, base: e.shiftKey ? new Set(selected) : new Set(), moved: false };
  };

  const onPointerMove = (e: React.PointerEvent<SVGSVGElement>) => {
    const g = gesture.current;
    if (!g || !view || !pointers.current.has(e.pointerId)) return;
    const p = local(e);
    pointers.current.set(e.pointerId, p);
    if (g.kind === "pinch") {
      const [a, b] = [...pointers.current.values()] as [{ x: number; y: number }, { x: number; y: number }];
      if (!a || !b) return;
      const d = Math.hypot(a.x - b.x, a.y - b.y);
      look(zoomAt(g.s0, d / Math.max(1, g.d0), g.mx, g.my));
      return;
    }
    const dx = p.x - g.x0;
    const dy = p.y - g.y0;
    const far = Math.hypot(dx, dy) > 3;
    if (g.kind === "pan") {
      if (!g.moved && !far) return;
      g.moved = true;
      look({ s: view.s, tx: g.tx + dx, ty: g.ty + dy });
    } else if (g.kind === "move") {
      if ((!g.moved && !far) || !g.keys.length) return;
      g.moved = true;
      let mx = dx / view.s;
      let my = dy / view.s;
      const lead = byKey.get(g.lead);
      if (lead && !e.altKey) {
        // Snap by the item taken hold of; the others keep their places relative to it.
        const s0 = g.start[g.lead]!;
        const off = snapGroup({ pos: { ...s0, x: s0.x + mx, y: s0.y + my }, size: lead.size }, grid);
        mx += off.dx;
        my += off.dy;
      }
      setPreview(Object.fromEntries(g.keys.map((k) => [k, { ...g.start[k]!, x: g.start[k]!.x + mx, y: g.start[k]!.y + my }])));
    } else if (g.kind === "box") {
      g.x1 = p.x;
      g.y1 = p.y;
      if (!g.moved && !far) return;
      g.moved = true;
      const r = { x: Math.min(g.x0, g.x1), y: Math.min(g.y0, g.y1), w: Math.abs(g.x1 - g.x0), h: Math.abs(g.y1 - g.y0) };
      setMarquee(r);
      const a = toFloor(view, r.x, r.y);
      const fb = { x: a.x, y: a.y, w: r.w / view.s, d: r.h / view.s };
      const hit = items.filter((i) => overlaps(footprint(posOf(i), i.size), fb)).map((i) => i.key);
      setSelected(new Set([...g.base, ...hit]));
    }
  };

  const onPointerUp = (e: React.PointerEvent<SVGSVGElement>) => {
    pointers.current.delete(e.pointerId);
    const g = gesture.current;
    if (!g) return;
    if (g.kind === "pinch") {
      // The remaining finger, if any, starts nothing new until it is lifted.
      if (pointers.current.size === 0) gesture.current = null;
      return;
    }
    gesture.current = null;
    if (g.kind === "pan" && !g.moved) {
      // A press without a drag picks what is under it, or clears the pick on bare paper.
      setSelected(g.tap ? new Set([g.tap]) : new Set());
    } else if (g.kind === "move") {
      if (g.moved && preview) commit(preview);
      else if (!g.shift && !g.moved) setSelected(new Set([g.tap]));
      setPreview(null);
    } else if (g.kind === "box") {
      if (!g.moved && !g.add) setSelected(new Set());
      setMarquee(null);
    }
  };

  // The wheel zooms about the pointer; it is a native listener, as React's is passive.
  useEffect(() => {
    const el = svg.current;
    if (!el) return;
    const onWheel = (e: WheelEvent) => {
      e.preventDefault();
      const r = el.getBoundingClientRect();
      // A pinch on a trackpad arrives as a wheel with ctrl; its steps are small, so they count more.
      const f = Math.exp(-e.deltaY * (e.ctrlKey ? 0.01 : 0.0015));
      look((v) => (v ? zoomAt(v, f, e.clientX - r.left, e.clientY - r.top) : v));
    };
    el.addEventListener("wheel", onWheel, { passive: false });
    return () => el.removeEventListener("wheel", onWheel);
    // The drawing appears once the view is known, and again after the 3D view, so the listener
    // waits for it and moves to the new one.
  }, [room, size.w, view === null, in3d, !failed]);

  const zoomBy = (f: number) => look((v) => (v ? zoomAt(v, f, size.w / 2, size.h / 2) : v));
  // The 3D view zooms from a third of the fitted room to as close as the drawing goes (0.6 px a
  // millimetre, a rack 360 px wide), however big the room: at six times the fit a big hall's
  // racks stayed too small to name.
  const zoom3dMax = room ? Math.max(6, 0.6 / ((Math.min(size.w, Math.max(120, size.h - toolsBottom - 116) * 1.5) * 0.8) / Math.hypot(room.width_mm, room.depth_mm))) : 6;
  const zoom3d = (f: number) => setCam((c) => ({ ...c, zoom: Math.min(zoom3dMax, Math.max(0.3, c.zoom * f)) }));

  // save sends every move in one request; list is given when the moves were just remade, as
  // after a conflict, before the state holding them is read again.
  // save says whether the moves were saved: a refusal or a conflict leaves them to be saved.
  const save = async (list: Entry[] = changes): Promise<boolean> => {
    if (!list.length || saving) return false;
    setSaving(true);
    try {
      const moves = list.map((e) => ({ entity: e.entity, id: e.id, version: e.version, x_mm: e.pos.x, y_mm: e.pos.y, rotation: e.pos.rotation as 0 | 90 | 180 | 270 }));
      const out = await call(api.POST("/rooms/{id}/layout", { params: { path: { id: roomId } }, body: { moves } }));
      // The answer is the room's racks and objects as saved: shown at once, before the event
      // that tells every page arrives.
      qc.setQueryData(["racks", { room: roomId }], { items: out.racks, total: out.racks.length });
      qc.setQueryData(["room-objects", roomId], { items: out.objects, total: out.objects.length });
      qc.invalidateQueries({ queryKey: ["racks"], exact: true });
      setHist(fresh);
      toast(t("plan.saved", { n: moves.length }));
      return true;
    } catch (e) {
      if (e instanceof ApiError && e.code === "version_conflict" && Array.isArray(e.problem.current)) setConflicts(e.problem.current as Conflict[]);
      else toast(problem(e), "bad");
      return false;
    } finally {
      setSaving(false);
    }
  };

  const discard = () => {
    setHist(fresh);
    setPreview(null);
  };

  const removeSelection = () => {
    const list = [...selected].map((k) => byKey.get(k)).filter((i): i is Item => !!i);
    if (list.length) setDeleting(list);
  };

  const addRack = () => {
    if (!room || !view) return;
    // A new rack is like the one picked, or the last one: same size, row and turn, the next
    // name. It goes beside that one along its row, so that racks added one after another make a
    // row, on the nearest free spot; the first of a room, or with the last one out of sight, goes
    // in the middle of what is on the screen.
    const picked = [...selected].map((k) => byKey.get(k)?.rack).find((r) => !!r);
    const like = picked ?? [...racks].sort((a, b) => inOrder(a.name, b.name)).at(-1);
    const rotation = like?.rotation ?? 0;
    const sz = { w: like?.width_mm ?? 600, d: like?.depth_mm ?? 1200 };
    const turnedSz = rotation === 90 || rotation === 270 ? { w: sz.d, d: sz.w } : sz;
    let cx: number;
    let cy: number;
    const beside = like && byKey.get(`rack:${like.id}`);
    const b = beside && footprint(posOf(beside), beside.size);
    const onScreen = (b: Box) => view.tx + (b.x + b.w) * view.s > 0 && view.tx + b.x * view.s < size.w && view.ty + (b.y + b.d) * view.s > 0 && view.ty + b.y * view.s < size.h;
    if (b && (picked || onScreen(b))) {
      const alongX = rotation === 0 || rotation === 180;
      cx = alongX ? b.x + b.w * 1.5 : b.x + b.w / 2;
      cy = alongX ? b.y + b.d / 2 : b.y + b.d * 1.5;
    } else {
      const m = middle();
      const c = toFloor(view, m.x, m.y);
      cx = c.x;
      cy = c.y;
    }
    const taken = items.filter((i) => i.rack || (i.obj && i.obj.kind !== "zone" && i.obj.kind !== "label")).map((i) => footprint(posOf(i), i.size));
    const spot = freeSpot(turnedSz, cx, cy, roomBox!, taken, grid) ?? { x: 0, y: 0, rotation: 0 };
    const stored = atCorner({ x: 0, y: 0, rotation }, sz, spot.x, spot.y);
    const names = new Set(racks.map((r) => r.name.toLowerCase()));
    setForm({
      kind: "rack",
      create: {
        room_id: roomId,
        name: like ? nextName(like.name, names) : "",
        row_label: like?.row_label ?? "",
        x_mm: Math.round(stored.x),
        y_mm: Math.round(stored.y),
        rotation: rotation as 0 | 90 | 180 | 270,
        width_mm: sz.w,
        depth_mm: sz.d,
        height_u: like?.height_u ?? 42,
        status: "active",
        power_budget_w: like?.power_budget_w ?? null,
        description: "",
        tags: [],
      },
    });
  };

  const addObject = () => {
    if (!room || !view) return;
    const m = middle();
    const c = toFloor(view, m.x, m.y);
    const sz = objectSizes.cooling;
    const taken = items.filter((i) => i.rack || (i.obj && i.obj.kind !== "zone" && i.obj.kind !== "label")).map((i) => footprint(posOf(i), i.size));
    const spot = freeSpot(sz, c.x, c.y, roomBox!, taken, grid) ?? { x: 0, y: 0, rotation: 0 };
    setForm({ kind: "object", create: { room_id: roomId, kind: "cooling", label: "", x_mm: spot.x, y_mm: spot.y, w_mm: sz.w, d_mm: sz.d, rotation: 0 } });
  };

  // Keys. Nothing here when typing in a field or when a dialog or sheet is open over the plan.
  useEffect(() => {
    const typing = (el: EventTarget | null) => !!(el as HTMLElement | null)?.closest?.("input, textarea, [contenteditable], [role=listbox]");
    // Where the arrows are the control's own: the side panel, a menu, a field of choices.
    const theirs = (el: EventTarget | null) => !!(el as HTMLElement | null)?.closest?.("aside, select, [role=combobox], [role=menu], [aria-haspopup], [aria-expanded=true]");
    const overlay = () => !!document.querySelector('[aria-modal="true"]');
    const down = (e: KeyboardEvent) => {
      if (typing(e.target) || overlay()) return;
      const mod = e.ctrlKey || e.metaKey;
      const k = keyOf(e);
      if (e.key === " " && !(e.target as HTMLElement)?.closest?.("button, a")) {
        space.current = true;
        e.preventDefault();
        return;
      }
      if (mod && k === "s") {
        e.preventDefault();
        if (editing) save();
        return;
      }
      if (!mod && k === "?") return setKeysOpen(true);
      if (!mod && (k === "f" || k === "0")) return in3d ? setCam(() => camHome) : fitView();
      if (!mod && (k === "+" || k === "=")) return in3d ? zoom3d(1.25) : zoomBy(1.25);
      if (!mod && (k === "-" || k === "_")) return in3d ? zoom3d(0.8) : zoomBy(0.8);
      if (!mod && k === "v" && !editing) return setMode(mode === "3d" ? "2d" : "3d");
      if (k === "escape") return setSelected(new Set());
      if (!mod && k === "e" && operator) {
        if (editing && dirty) setLeavingEdit(true);
        else setEditing(!editing);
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
          return setCam((c) => ({ ...c, yaw: c.yaw + d[0], pitch: Math.min(72, Math.max(0, c.pitch + d[1])) }));
        }
      }
      // On the drawing, when not editing (there they move things), the arrows go from rack to
      // rack, and Enter opens the picked one's page.
      if (!in3d && !editing && !mod && !theirs(e.target)) {
        const way = ({ arrowleft: [-1, 0], arrowright: [1, 0], arrowup: [0, -1], arrowdown: [0, 1] } as Record<string, [number, number]>)[k];
        const from = [...selected].map((x) => byKey.get(x)).find((i) => i?.rack);
        if (way) {
          e.preventDefault();
          const to = nextRack(items.filter((i) => i.rack).map((i) => ({ key: i.key, box: footprint(posOf(i), i.size) })), from?.key, way);
          const it = to && byKey.get(to);
          if (it) {
            setSelected(new Set([it.key]));
            bring(it);
          }
          return;
        }
        if (k === "enter" && from && !(e.target as HTMLElement)?.closest?.("button, a")) return nav(`/racks/${from.id}`);
      }
      if (!editing) return;
      if (mod && k === "z") {
        e.preventDefault();
        if (e.shiftKey) redo();
        else undo();
        return;
      }
      if (mod && k === "y") {
        e.preventDefault();
        redo();
        return;
      }
      if (mod && k === "a") {
        e.preventDefault();
        setSelected(new Set(items.map((i) => i.key)));
        return;
      }
      if (!mod && k === "r") return turnSelection();
      if (k === "delete" || k === "backspace") {
        e.preventDefault();
        return removeSelection();
      }
      const arrows: Record<string, [number, number]> = { arrowleft: [-1, 0], arrowright: [1, 0], arrowup: [0, -1], arrowdown: [0, 1] };
      const a = arrows[k];
      if (a && selected.size) {
        e.preventDefault();
        // Arrows step half a tile; with Alt, 10 mm, for what does not sit on the grid.
        const step = e.altKey ? 10 : grid;
        nudge(a[0] * step, a[1] * step);
      }
    };
    const up = (e: KeyboardEvent) => {
      if (e.key === " ") space.current = false;
    };
    window.addEventListener("keydown", down);
    window.addEventListener("keyup", up);
    return () => {
      window.removeEventListener("keydown", down);
      window.removeEventListener("keyup", up);
    };
  });

  // rebase moves an item's unsaved move onto the version its own form just saved, so that the
  // edit of its name does not make its move a conflict with itself.
  const rebase = (key: string, was: number, now: number) => {
    setHist((h) => {
      const e = h.now[key];
      if (!e || e.version !== was) return h;
      return { ...h, now: { ...h.now, [key]: { ...e, version: now } } };
    });
  };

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

  // Whether a rack's number is on the drawing at this zoom: the legend then says what it counts.
  const numbers = in3d ? racks.some((r) => looks.get(r.id)?.note) : !!view && notesShown(items, posOf, looks, view.s);
  const miniBoxes = items.map((i) => ({ key: i.key, box: footprint(posOf(i), i.size), rack: !!i.rack, selected: selected.has(i.key) }));
  // The minimap is for finding one's way in a room bigger than the screen: drawn bigger than the
  // room between the toolbar and the shortcuts, at the zoom it is at. A room that would fit but
  // is only moved part off the side (as when the side panel opens) does not need it: shown
  // then, it lay over the room's far corner.
  const showMini = !in3d && !!room && !!view && !narrow && (room.width_mm * view.s > size.w || room.depth_mm * view.s > size.h - 76 - 48);
  // The toolbar folds by its own width, not by where the side panel goes: a tablet has room for one
  // line. Editing has more tools: on a tablet two lines of them, and beside the panel of a laptop
  // one line with two of them as signs alone.
  const slim = editing ? narrow : size.w < 640;
  const tight = editing && (narrow || frameW - PANEL < 1060);
  // Beside the panel of a small laptop the edit tools are two lines, broken where one group ends:
  // left to wrap, the second line started with the mark between two groups.
  const twoLines = editing && !narrow && frameW - PANEL < 910;
  const sep = <span className="mx-1 h-5 w-px flex-none bg-[var(--glass-line)]" aria-hidden="true" />;
  // The edit tools, put in one line or two by the width.
  const adds = (
    <>
      {/* The first thing to do in an empty room is its filled button. */}
      <button className={`btn ${racksQ.data && racks.length === 0 ? "btn-primary" : ""}`} onClick={addRack}>
        <Plus size={14} /> {t(narrow ? "plan.rack.add_short" : "plan.rack.add")}
      </button>
      <button className="btn" onClick={addObject}>
        <Plus size={14} /> {t(narrow ? "plan.obj.add_short" : "plan.obj.add")}
      </button>
    </>
  );
  const history = (
    <>
      <button className="btn btn-quiet btn-icon" disabled={!hist.past.length} onClick={undo} title={t("plan.undo")} aria-label={t("plan.undo")}>
        <Undo2 size={15} />
      </button>
      <button className="btn btn-quiet btn-icon" disabled={!hist.future.length} onClick={redo} title={t("plan.redo")} aria-label={t("plan.redo")}>
        <Redo2 size={15} />
      </button>
    </>
  );
  const picks = (
    <>
      <button className="btn btn-quiet btn-icon" disabled={!selected.size} onClick={turnSelection} title={t("plan.turn")} aria-label={t("plan.turn")}>
        <RotateCw size={15} />
      </button>
      <button className="btn btn-quiet btn-icon" disabled={!selected.size} onClick={removeSelection} title={t("action.delete")} aria-label={t("action.delete")}>
        <Trash2 size={15} />
      </button>
    </>
  );
  // The room's settings are a sign alone where the tools would not keep their line.
  const roomButton = (
    <button className={`btn btn-quiet ${tight ? "btn-icon" : ""}`} onClick={() => setForm({ kind: "room" })} title={t("plan.room.settings")} aria-label={t("plan.room.settings")}>
      {tight ? <Settings2 size={15} /> : t("plan.room.settings")}
    </button>
  );
  // Done is framed, not filled: while editing, Save in the side panel is the one filled button.
  const done = (
    <button className="btn" onClick={() => (dirty ? setLeavingEdit(true) : setEditing(false))}>
      {t("action.done")}
    </button>
  );

  // The shortcuts' words for the mouse, and the mark between two ways of doing one thing.
  const OR = "\u0000or";
  const mouse = new Set([t("plan.keys.click"), t("plan.keys.drag"), t("plan.keys.wheel")]);
  const group = (keys: string[]) =>
    keys.reduce<string[]>((out, k) => {
      const last = out[out.length - 1];
      const key = (x: string | undefined) => x !== undefined && x !== OR && !mouse.has(x);
      if (key(k) && key(last)) out[out.length - 1] = `${last}+${k}`;
      else out.push(k);
      return out;
    }, []);

  // The shortcuts of the mode the plan is in, from the most used.
  const keyRows: [string[], string][] = editing
              ? ([
                  [[t("plan.keys.click")], t("plan.keys.pick")],
                  [[t("plan.keys.drag")], t("plan.keys.box_or_move")],
                  [["Shift"], t("plan.keys.more")],
                  [["Ctrl", "Z"], t("plan.undo")],
                  [["R"], t("plan.turn")],
                  [[t("plan.keys.arrows")], t("plan.keys.nudge")],
                  [["Del"], t("action.delete")],
                  [["Alt"], t("plan.keys.no_snap")],
                  [["Ctrl", "S"], t("action.save")],
                  [["Ctrl", "Shift", "Z"], t("plan.redo")],
                  [["Space"], t("plan.keys.pan")],
                ] as [string[], string][])
              : in3d
                ? ([
                    [[t("plan.keys.drag"), OR, t("plan.keys.arrows")], t("plan.keys.turn")],
                    [["Shift", t("plan.keys.drag")], t("plan.keys.pan")],
                    [[t("plan.keys.wheel")], t("plan.zoom")],
                    [[t("plan.keys.click")], t("plan.keys.pick")],
                    [["F"], t("plan.view.home")],
                    [["V"], t("plan.view.2d_title")],
                    ...(operator ? ([[["E"], t("plan.edit")]] as [string[], string][]) : []),
                  ] as [string[], string][])
                : ([
                    [[t("plan.keys.drag")], t("plan.keys.pan")],
                    [[t("plan.keys.wheel")], t("plan.zoom")],
                    [["F"], t("plan.fit")],
                    [[t("plan.keys.click"), OR, t("plan.keys.arrows")], t("plan.keys.pick_rack")],
                    [["Enter"], t("plan.rack.open")],
                    [["V"], t("plan.view.3d_title")],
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
  const keyEntry = ([keys, what]: [string[], string]) => (
    <span key={keys.join("+") + what} className="flex h-9 items-center gap-1">
      {keyCaps(keys)}
      <span className="ml-0.5">{what.charAt(0).toLowerCase() + what.slice(1)}</span>
    </span>
  );

  return (
    <div ref={frame} className="fixed inset-x-0 top-12 bottom-0 flex">
      <div ref={area} className="relative min-w-0 flex-1 overflow-hidden" tabIndex={-1}>
        {/* Waiting: the paper's place, where the drawing will fit the room under the toolbar
            (the same room left as fitted below), and the legend's bar at its foot. */}
        {(!loaded || (!in3d && !view)) && size.w > 0 && (
          <SkeletonPaper top={toolsBottom + 12 + (narrow ? 28 : 56)} bottom={(narrow ? 120 : 104) + (narrow ? 28 : 56)} side={narrow ? 28 : 56} />
        )}
        {!room && <SkeletonLegend narrow={narrow} />}
        {room && loaded && size.w > 0 && in3d && (
          // In a box of its own, to fade in where the block stood.
          <div className={arrive}>
            <Plan3D
              room={room}
              items={items}
              posOf={posOf}
              looks={looks}
              selected={selected}
              clashes={clashes}
              // The side panel narrows the area, and the view glides to the middle of what is
              // left (Plan3D), so nothing of the room is under the panel.
              width={size.w}
              height={size.h}
              top={toolsBottom + 12}
              bottom={narrow ? (panelOpen ? Math.round(window.innerHeight * 0.52) : 72) : 104}
              maxZoom={zoom3dMax}
              cam={cam}
              setCam={setCam}
              onPick={(key) => setSelected(key ? new Set([key]) : new Set())}
            />
          </div>
        )}
        {room && loaded && view && size.w > 0 && !in3d && (
          // In a box of its own, to fade in where the block stood.
          <div className={arrive}>
            <Drawing
              room={room}
              view={view}
              width={size.w}
              height={size.h}
              items={items}
              posOf={posOf}
              looks={looks}
              selected={selected}
              clashes={clashes}
              editing={editing}
              marquee={marquee}
              svgRef={svg}
              handlers={{ onPointerDown, onPointerMove, onPointerUp, onPointerCancel: onPointerUp }}
            />
          </div>
        )}

        {/* The toolbar: where this is, zoom, and the edit tools. Framed buttons stand 10 px in
            from its edges and 6 px from each other: closer, two edges read as a double line. */}
        <div ref={tools} className="glass absolute top-3 left-3 flex max-w-[calc(100%-24px)] flex-wrap items-center gap-1.5 rounded-[var(--r-lg)] p-2.5">
          <Link to="/plan" className="btn btn-quiet btn-icon" title={t("plan.rooms.back")} aria-label={t("plan.rooms.back")}>
            <ChevronLeft size={16} />
          </Link>
          {/* On a phone the name takes what its line leaves, and editing there the size line goes
              (the room's settings have it), so Done stays on the name's line: a long name took
              lines of its own, and the tools up to four over the plan. */}
          <div className={`mr-2 min-w-0 leading-tight ${slim ? "flex-1 basis-0" : "max-w-[260px]"}`} title={room?.name}>
            {/* Waiting, blocks in the name's and the size's lines, which keep their heights. */}
            <h1 className="truncate text-[15px] leading-5">{room ? room.name : <SkText w={96} h={11} />}</h1>
            {/* In the second ink, as the legend's counts: the toolbar is glass, and the third ink
                was faint with black racks under it. */}
            <div className={`truncate text-xs text-ink-2 ${slim && editing ? "hidden" : ""}`}>{room ? t("plan.room.size_tiles", { w: metresOf(room.width_mm), d: metresOf(room.depth_mm), tile: room.tile_mm || 600 }) : <SkText w={140} h={8} />}</div>
          </div>
          {sep}
          {/* Zooming by buttons is for a mouse; on a phone two fingers do it. */}
          {/* From above to edit, or standing up to look at: two words, the chosen one on a
              lighter face. */}
          {!editing && (
            <div className="flex items-center" role="group" aria-label={t("plan.view")}>
              {(["2d", "3d"] as const).map((m) => (
                <button
                  key={m}
                  className={`btn btn-quiet ${mode === m ? "!bg-[var(--press)] text-ink" : "text-ink-2"}`}
                  aria-pressed={mode === m}
                  onClick={() => setMode(m)}
                  title={t(`plan.view.${m}_title`)}
                >
                  {t(`plan.view.${m}`)}
                </button>
              ))}
            </div>
          )}
          {/* On a phone the rest goes to a second line, so the first does not end in a separator. */}
          {!editing && (slim ? <div className="h-0 basis-full" /> : sep)}
          {!slim && (
            <>
              <button
                className="btn btn-quiet btn-icon"
                onClick={() => (in3d ? zoom3d(0.8) : zoomBy(0.8))}
                title={t("plan.zoom_out")}
                aria-label={t("plan.zoom_out")}
              >
                <Minus size={15} />
              </button>
              <span className="w-11 text-center text-ink-2" title={t("plan.zoom")}>
                {in3d ? `${Math.round(100 * cam.zoom)}%` : view && fitted ? `${Math.round((100 * view.s) / fitted.s)}%` : ""}
              </span>
              <button
                className="btn btn-quiet btn-icon"
                onClick={() => (in3d ? zoom3d(1.25) : zoomBy(1.25))}
                title={t("plan.zoom_in")}
                aria-label={t("plan.zoom_in")}
              >
                <Plus size={15} />
              </button>
            </>
          )}
          <button className={`btn btn-quiet ${slim || tight ? "btn-icon" : ""}`} onClick={() => (in3d ? setCam(() => camHome) : fitView())} title={t("plan.fit")} aria-label={t("plan.fit")}>
            <Maximize size={14} /> {!slim && !tight && t("plan.fit")}
          </button>
          {operator && !editing && (
            <>
              {sep}
              <button
                className="btn"
                onClick={() => setEditing(true)}
              >
                {t("plan.edit")}
              </button>
            </>
          )}
          {editing &&
            (slim ? (
              // On a phone the tools take two lines: the history and Done beside the name,
              // the rest below, so no line ends in a separator.
              <>
                {history}
                {sep}
                {done}
                <div className="h-0 basis-full" />
                {adds}
                {picks}
                {sep}
                {roomButton}
              </>
            ) : (
              <>
                {sep}
                {adds}
                {twoLines ? <div className="h-0 basis-full" /> : sep}
                {history}
                {picks}
                {sep}
                {roomButton}
                {done}
              </>
            ))}
        </div>

        {/* What the racks are painted by, in words: one bar along the bottom left. A room without a
            rack has nothing to paint. */}
        {room && racksQ.data && racks.length > 0 && (
          <div
            // 14 px between entries and a 150 px chooser, so that the whole legend keeps one line
            // beside the open side panel at 1280.
            className={`glass absolute left-3 flex flex-wrap items-center gap-x-3.5 select-none gap-y-1.5 rounded-[var(--r-lg)] px-3 py-2.5 ${narrow ? "bottom-3" : "bottom-12"}`}
            // The strong glass: the racks' colours under it read as stains through the light one.
            style={{ maxWidth: "calc(100% - 24px)", background: "var(--glass-strong)" }}
          >
            <div className="flex items-center gap-2">
              {/* One inset for the whole legend, so a line it wraps onto starts under this word. */}
              <span className="text-ink-2">{t("plan.paint")}</span>
              <div className="w-[150px]">
                <Combo
                  value={paint}
                  onChange={(v) => {
                    setPaint(v);
                    keep("paint", v);
                  }}
                  options={paints.map((p) => ({ value: p, label: t(`plan.paint.by.${p}`) }))}
                />
              </div>
            </div>
            {/* Until the devices have come there is nothing to count: counted then, every rack
                was one without devices. */}
            {!devsQ.data && (devsQ.error ? <span className="text-ink-3">{t("plan.legend.no_devices")}</span> : <SkText w={180} />)}
            {devsQ.data && legendRows.map((r) => (
              <span key={r.key} className="flex items-center gap-1.5 whitespace-nowrap">
                {/* A plan is hatched here as well as dashed: at this size a dashed edge alone looks
                    like the solid one of an empty rack. */}
                <svg width={18} height={12} aria-hidden="true" className="cabinet flex-none">
                  <rect x={0.5} y={0.5} width={17} height={11} style={{ fill: "var(--panel)", stroke: "var(--ink-3)", strokeDasharray: r.dashed ? "3 2" : undefined }} />
                  {r.dashed && <path d="M2 11 8 1M8 11 14 1M14 11 17.5 5.2" style={{ stroke: "var(--ink-3)", strokeWidth: 1.2 }} />}
                  {/* The gauge's level, golden yellow past 90 % as on the racks. */}
                  {r.gauge != null && <rect x={1} y={11 - 10 * Math.min(r.gauge, FULL)} width={16} height={10 * Math.min(r.gauge, FULL)} style={{ fill: GAUGE }} />}
                  {/* At least 2 px of it: a tenth of a 10 px swatch is too thin to see. */}
                  {r.gauge != null && r.gauge > FULL && <rect x={1} y={1} width={16} height={Math.max(2, 10 * (r.gauge - FULL))} style={{ fill: "var(--warn-dot)" }} />}
                  {/* The light: the outline for trouble, and the strip along the front. */}
                  {r.mark && r.ring && <rect x={1.25} y={1.25} width={15.5} height={9.5} style={{ fill: "none", stroke: r.mark, strokeWidth: 1.5 }} />}
                  {r.mark && <rect x={0.5} y={8.5} width={17} height={3} style={{ fill: r.mark }} />}
                </svg>
                <span className="text-ink-2">{r.label}</span>
                <span className="text-ink-2">{r.count}</span>
              </span>
            ))}
            {/* What the bare number under a rack's name counts; the other notes carry a unit. */}
            {(paint === "health" || paint === "drift") && numbers && <span className="whitespace-nowrap text-ink-2">{t(`plan.legend.note.${paint}`)}</span>}
          </div>
        )}

        {/* The whole room, small, with the part on screen: on the right just under the
            toolbar's line (which can run the whole width while editing), so the legend along the
            bottom keeps its one line. */}
        {room && view && showMini && (
          <div className="glass absolute right-3 rounded-[var(--r-lg)] p-2" style={{ top: toolsBottom + 12 }}>
            <Minimap
              room={room}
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
          <div className="glass absolute inset-x-0 bottom-0 flex h-9 items-start border-x-0 border-b-0 px-4 text-xs whitespace-nowrap text-ink-2">
            {/* The strip's full height inside its top edge: 36 px stood 1 px out of it. */}
            <div className="flex h-full min-w-0 flex-1 flex-wrap content-start items-center gap-x-5 overflow-hidden">
              {/* Each entry is the keys pressed together, then what they do. */}
              {keyRows.map(keyEntry)}
            </div>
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
          onClose={() => setKeysOpen(false)}
          actions={
            <button className="btn" onClick={() => setKeysOpen(false)}>
              {t("action.close")}
            </button>
          }
        >
          <div className="mt-3 grid grid-cols-[auto_minmax(0,1fr)] items-center gap-x-5 gap-y-2.5">
            {keyRows.map(([keys, what]) => (
              <Fragment key={keys.join("+") + what}>
                <span className="flex items-center gap-1">{keyCaps(keys)}</span>
                <span>{what.charAt(0).toUpperCase() + what.slice(1)}</span>
              </Fragment>
            ))}
          </div>
        </Dialog>
      )}

      {panelOpen && room && (
        <SidePanel
          me={me}
          narrow={narrow}
          width={PANEL}
          editing={editing}
          picked={picked}
          stats={stats}
          devices={devices}
          changes={changes.map((c) => byKey.get(`${c.entity}:${c.id}`)!).filter(Boolean)}
          saving={saving}
          onSave={() => void save()}
          onDiscard={discard}
          onClose={() => setSelected(new Set())}
          onTurn={turnSelection}
          onDelete={removeSelection}
          onEditRack={(rack) => setForm({ kind: "rack", rack })}
          onEditObject={(object) => setForm({ kind: "object", object })}
          onPick={(key) => setSelected(new Set([key]))}
        />
      )}

      {form?.kind === "rack" && (
        <RackForm
          me={me}
          rack={form.rack}
          create={form.create}
          onClose={() => setForm(null)}
          onSaved={(r) => {
            if (!form.rack) pickNew(`rack:${r.id}`);
            else rebase(`rack:${r.id}`, form.rack.version, r.version);
          }}
          onDeleted={() => setSelected(new Set())}
        />
      )}
      {form?.kind === "object" && (
        <ObjectForm
          object={form.object}
          create={form.create}
          onClose={() => setForm(null)}
          onSaved={(o) => {
            if (!form.object) pickNew(`room_object:${o.id}`);
            else rebase(`room_object:${o.id}`, form.object.version, o.version);
          }}
          onDelete={form.object ? () => (setDeleting([byKey.get(`room_object:${form.object!.id}`)!]), setForm(null)) : undefined}
        />
      )}
      {form?.kind === "room" && room && sitesQ.data && <RoomForm me={me} room={room} sites={sitesQ.data.items} onClose={() => setForm(null)} />}

      {deleting && deleting.length === 1 && deleting[0]!.rack ? (
        <DeleteRack rack={deleting[0]!.rack} onClose={() => setDeleting(null)} onDeleted={() => setSelected(new Set())} />
      ) : deleting ? (
        <Confirm
          title={deleting.length === 1 ? t("plan.delete.one", { name: nameOf(deleting[0]!, t) }) : t("plan.delete.many", { n: deleting.length })}
          body={deleting.length > 1 ? deleting.map((i) => nameOf(i, t)).join(", ") : undefined}
          action={t("action.delete")}
          onClose={() => setDeleting(null)}
          onConfirm={async () => {
            // One at a time; the first refusal stops the rest and is shown in the dialog.
            for (const i of deleting) {
              if (i.rack) await call(api.DELETE("/racks/{id}", { params: { path: { id: i.id } }, headers: ifMatch(i.version) }));
              else await call(api.DELETE("/room-objects/{id}", { params: { path: { id: i.id } }, headers: ifMatch(i.version) }));
              setSelected((s) => new Set([...s].filter((k) => k !== i.key)));
              qc.invalidateQueries({ queryKey: [i.rack ? "racks" : "room-objects"] });
            }
            toast(t("toast.deleted"));
          }}
        />
      ) : null}

      {conflicts && room && (
        <ConflictDialog
          roomId={roomId}
          conflicts={conflicts}
          byKey={byKey}
          onTheirs={() => {
            // Their version wins for what clashed; the other moves stay to be saved.
            setHist((h) => {
              const now = { ...h.now };
              for (const c of conflicts) delete now[`${c.entity}:${c.id}`];
              return { past: [], now, future: [] };
            });
            setConflicts(null);
            qc.invalidateQueries({ queryKey: ["racks", { room: roomId }] });
            qc.invalidateQueries({ queryKey: ["room-objects", roomId] });
          }}
          onLater={() => setConflicts(null)}
          onMine={() => {
            // Keep the moves, now made over the newest versions, and save them at once.
            const now = { ...hist.now };
            for (const c of conflicts) {
              const k = `${c.entity}:${c.id}`;
              const e = now[k];
              if (e) now[k] = { ...e, version: c.current.version, base: { x: c.current.x_mm, y: c.current.y_mm, rotation: c.current.rotation ?? 0 } };
            }
            setHist({ past: [], now, future: [] });
            setConflicts(null);
            void save(Object.values(now).filter((e) => byKey.has(`${e.entity}:${e.id}`) && !same(e.pos, e.base)));
          }}
        />
      )}

      {held && (
        <Dialog
          title={t("plan.unsaved.title", { n: changes.length })}
          onClose={() => (held.stay(), setHeld(null))}
          actions={
            <>
              <button className="btn" onClick={() => (held.stay(), setHeld(null))} autoFocus>
                {t("unsaved.stay")}
              </button>
              <button className="btn btn-primary btn-danger" onClick={() => (setHeld(null), held.go())}>
                {t("plan.unsaved.drop")}
              </button>
            </>
          }
        >
          {t("plan.unsaved.body")}
        </Dialog>
      )}
      {leavingEdit && (
        <Dialog
          title={t("plan.finish.title", { n: changes.length })}
          onClose={() => setLeavingEdit(false)}
          actions={
            <>
              <button
                className="btn btn-danger"
                onClick={() => {
                  discard();
                  setEditing(false);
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
                  // Editing ends only when the moves are saved: a refused save left the plan
                  // out of editing with its moves still waiting, and no way to see them.
                  if (await save()) setEditing(false);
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
          const name = it ? nameOf(it, t) : (c.current.name ?? c.current.label ?? String(c.id));
          const w = who.data?.[`${c.entity}:${c.id}`];
          return (
            <li key={`${c.entity}:${c.id}`} className="flex items-baseline gap-3">
              <span className="mono font-medium text-ink">{name}</span>
              <span className="min-w-0 flex-1 truncate text-ink-3">{w ? t("plan.conflict.by", { who: w.actor, when: formatTime(ctx, w.at) }) : ""}</span>
            </li>
          );
        })}
      </ul>
    </Dialog>
  );
}


