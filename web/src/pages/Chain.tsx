// The chain of power: the sources (UPSes, feeds from the utility), the panels they feed, the
// circuits of each panel and the PDUs plugged into them, as a tree with what each part carries
// against its rating and the most it would carry if another part failed. Picking a part shows
// what its failure does: the devices that go dark, those left on one way, the load that moves,
// and the racks on the plan. What each rack has left of its power budget is a tab of its own: under the
// tree it was a screen or ten further down, where nobody saw it. The room, the failing part and the part pointed at live in the address bar, so they can be sent.
import { useQuery } from "@tanstack/react-query";
import { Cable, ChevronRight, Pencil, Plus, Zap, ZapOff } from "lucide-react";
import { useEffect, useMemo, useRef, useState, type CSSProperties, type MouseEvent, type ReactNode } from "react";
import { Link, useSearchParams } from "react-router";
import { ask } from "../api/ask";
import type { S } from "../api/client";
import { Empty, ErrorNote, PageHead } from "../components/Bits";
import { DeviceForm } from "../components/DeviceForm";
import { MoreRows, STEP } from "../components/Few";
import { Combo, Toggle } from "../components/Fields";
import { can } from "../components/Header";
import { ListBox } from "../components/ListBox";
import { MoreMenu, type Action } from "../components/MoreMenu";
import { SkButton, SkText, SkeletonRows, useArrive } from "../components/Skeleton";
import { useT } from "../i18n";
import { kwTenths } from "../lib/facts";
import { BuildSheet } from "./chain/Build";
import { Failure } from "./chain/Failure";
import { CircuitForm, MoveDialog, PanelForm, PlugDialog, SourceForm } from "./chain/forms";
import { LoadCells, LoadWords, Reach, reachOf, UPSWords, WorstWords, loadOf, useChain } from "./chain/parts";
import { below, isOf, keyOf, treeRows, troubleOf, type Hidden, type Level, type Node, type Row, wiresOf, type Wires } from "./chain/tree";
import { everywhere, mayNear, narrow, noneFor } from "../lib/where";
import { Tabs } from "../components/Tabs";
import { PageFoot, useTurned } from "../components/Paged";

// What is open over the page: a sheet that records a part, or a dialog that plugs a PDU.
type Open =
  | { form: "source"; id?: number }
  | { form: "panel"; id?: number; source?: number }
  | { form: "circuit"; id?: number; panel?: number }
  | { plug: { id: number; name: string } }
  | { pdu: { id: number; name: string } }
  | { move: { id: number; name: string; circuit: number | null } }
  | "build";

const levels = ["source", "panel", "circuit", "pdu"] as const;

// partOf reads a part from the address: "source:3".
function partOf(v: string | null): { level: Level; id: number } | null {
  const m = /^(source|panel|circuit|pdu):(\d+)$/.exec(v ?? "");
  return m ? { level: m[1] as Level, id: Number(m[2]) } : null;
}

export default function Chain({ me, racks: onRacks }: { me: S["Me"]; racks?: boolean }) {
  const { t } = useT();
  const operator = can(me, "operator");
  const [params, setParams] = useSearchParams();
  const room = Number(params.get("room")) || 0;
  const failing = partOf(params.get("fail"));
  const at = params.get("at") ?? "";
  // only is the parts alone that carry more than they may, or would when another part fails.
  const only = params.get("over") === "1";
  // The whole chain says which rooms have one; a room's own is asked when one is picked.
  const whole = useChain(0);
  const mine = useChain(room, 0, room > 0);
  const q = room ? mine : whole;
  const data = q.data;
  const rooms = useQuery(ask.rooms());
  // The guide on the dashboard leads right to setting a room up.
  const [open, setOpen] = useState<Open | null>(() => (params.get("build") === "1" && operator ? "build" : null));
  // What the person opened and folded of a large tree, by the parts' keys. Another part pointed at, or
  // asked what its failure does, is brought into sight: what was folded over it by hand opens again.
  const [folds, setFolds] = useState<ReadonlyMap<string, boolean>>(new Map());
  const reached = `${at} ${params.get("fail") ?? ""}`;
  useEffect(() => setFolds((f) => new Map([...f].filter(([, up]) => up))), [reached]);
  const arrive = useArrive(!!data);
  const update = (changes: Record<string, string | null>) => {
    const next = new URLSearchParams(params);
    for (const [k, v] of Object.entries(changes)) {
      if (v) next.set(k, v);
      else next.delete(k);
    }
    setParams(next, { replace: true });
  };

  const nodes = data?.nodes ?? [];
  const count = (l: Level) => nodes.filter((n) => n.level === l).length;
  // The rooms there is a chain in: those of its panels and of the racks of its PDUs.
  const roomIds = useMemo(() => new Set((whole.data?.nodes ?? []).map((n) => n.room_id).filter((x): x is number => x != null)), [whole.data]);
  const roomName = (id: number | null | undefined) => rooms.data?.items.find((r) => r.id === id)?.name ?? "";
  const failed = failing ? nodes.find((n) => n.level === failing.level && n.id === failing.id) : undefined;
  // PDUs alone are no chain: they are what is plugged into one, and the page says how to begin it.
  const nothing = !!whole.data && !whole.data.nodes.some((n) => n.level !== "pdu");
  // Closing what a failure does gives the keyboard back to the button of the part's row that asked
  // for it: with the panel gone, it fell to the page and the place in the tree was lost.
  const closeFailure = (key: string) => {
    update({ fail: null });
    requestAnimationFrame(() => document.querySelector<HTMLButtonElement>(`[data-fail="${key}"]`)?.focus());
  };

  // What the chain lacks next leads: a panel under the first source, and then its circuits, of which
  // there are many.
  const lacking = (whole.data?.nodes ?? []).some((n) => n.level === "panel") ? "circuit" : nothing ? "source" : "panel";
  const add = (form: "source" | "panel" | "circuit") => (
    <button className={`btn ${form === lacking ? "btn-primary" : ""}`} onClick={() => setOpen({ form })}>
      <Plus size={14} /> {t(`chain.add.${form}`)}
    </button>
  );
  const trouble = useMemo(() => {
    const of = (data?.nodes ?? []).map(troubleOf);
    return { over: of.filter((x) => x === "over").length, would: of.filter((x) => x === "would").length };
  }, [data]);
  // The racks over their budget, which the tab says from the tree as well.
  const overBudget = (data?.racks ?? []).filter((r) => r.left_w != null && r.left_w < 0).length;
  const withBudget = (data?.racks ?? []).filter(shownRack).length;
  const search = room ? `?room=${room}` : "";
  const facts = data ? (
    <>
      {levels.map((l) => count(l) > 0 && <span key={l}>{t(`chain.${l}s`, { n: count(l) })}</span>)}
      {data.one_source > 0 && (
        <Link to="/issues?code=power.single_source" className="text-warn hover:underline">
          {t("chain.one_source", { n: data.one_source })}
        </Link>
      )}
      {/* Where they are, however many parts there are to look through. */}
      {(["over", "would"] as const).map(
        (k) =>
          trouble[k] > 0 && (
            <button key={k} className={`${k === "over" ? "text-bad" : "text-warn"} hover:underline`} onClick={() => update({ over: "1", at: null })}>
              {t(`chain.trouble.${k}`, { n: trouble[k] })}
            </button>
          ),
      )}
      {overBudget > 0 && !onRacks && (
        <Link to={`/power/racks${search}`} className="text-bad hover:underline">
          {t("chain.racks.over_budget", { n: overBudget })}
        </Link>
      )}
      {data.unplugged > 0 && <span>{t("chain.unplugged", { n: data.unplugged })}</span>}
    </>
  ) : (
    !q.error && <SkText w={260} />
  );
  return (
    <>
      <PageHead
        title={t("chain.title")}
        facts={!nothing && facts}
        // With nothing yet the empty page has the button itself.
        actions={
          operator &&
          (!whole.data ? (
            !whole.error && (
              <>
                <SkButton w={112} />
                <SkButton w={112} />
              </>
            )
          ) : (
            !nothing && (
              <>
                <button className="btn" onClick={() => setOpen("build")}>
                  <Zap size={14} /> {t("chain.build")}
                </button>
                {everywhere(me, "operator") && add("source")}
                {add("panel")}
                {lacking === "circuit" && add("circuit")}
              </>
            )
          ))
        }
      />
      {q.error && !data ? (
        <ErrorNote error={q.error} retry={() => q.refetch()} />
      ) : nothing ? (
        <div className="flex flex-col gap-4">
          <div className="panel">
            <Empty
              of="power"
              title={
                <span className="flex flex-col items-center gap-1.5">
                  <span className="text-ink">{t(noneFor(me, "chain.none"))}</span>
                  <span className="max-w-[560px] text-balance">{t(everywhere(me, "operator") ? "chain.none.body" : narrow(me) ? "where.none.rooms" : "chain.none.viewer")}</span>
                </span>
              }
              action={
                everywhere(me, "operator") ? (
                  <div className="flex flex-wrap justify-center gap-3">
                    <button className="btn btn-primary" onClick={() => setOpen("build")}>
                      <Zap size={14} /> {t("chain.build")}
                    </button>
                    <button className="btn" onClick={() => setOpen({ form: "source" })}>
                      <Plus size={14} /> {t("chain.add.source")}
                    </button>
                  </div>
                ) : undefined
              }
            />
          </div>
          {/* What the racks draw against their budgets needs no chain: who has only that on record, or sees no more of it, has
              it here as in the overview, which leads to it. */}
          <Racks data={data} many={new Set(data?.racks.map((r) => r.room_id)).size > 1} />
        </div>
      ) : (
        <>
          <Tabs
            label={t("chain.title")}
            items={[
              { to: `/power${search}`, end: true, label: t("chain.tab.tree") },
              { to: `/power/racks${search}`, label: t("chain.racks"), badge: overBudget > 0 ? <span className="tag tag-bad">{overBudget}</span> : withBudget > 0 && <span className="text-xs text-ink-3">{withBudget}</span> },
            ]}
          />
          {/* A room picked keeps its choice also when the last of its chain goes: with it gone, there was
              no way back to the others. */}
          {(roomIds.size > 1 || room > 0 || (only && !onRacks)) && (
            <div className="mb-3 flex flex-wrap items-center gap-x-4 gap-y-2">
              {(roomIds.size > 1 || room > 0) && (
                <div className="min-w-0 flex-1 sm:w-[240px] sm:flex-none">
                  <Combo<number>
                    label={t("chain.room")}
                    value={room}
                    onChange={(v) => update({ room: v ? String(v) : null, fail: null })}
                    options={[{ value: 0, label: t("chain.room.all") }, ...[...new Set([...roomIds, ...(room ? [room] : [])])].map((id) => ({ value: id, label: roomName(id) || String(id), text: roomName(id) }))]}
                  />
                </div>
              )}
              {!onRacks && (only || trouble.over + trouble.would > 0) && <Toggle checked={only} onChange={(v) => update({ over: v ? "1" : null, at: null })} label={t("chain.trouble.only")} />}
            </div>
          )}
          {onRacks ? (
            <Racks bare data={data} many={!room && roomIds.size > 1} />
          ) : (
            <>
          {failing && (failed || !data) && <Failure level={failing.level} id={failing.id} name={failed?.name ?? ""} onClose={() => closeFailure(keyOf(failing.level, failing.id))} />}
          <Tree
            data={data}
            arrive={arrive}
            operator={operator}
            mayPart={(n) => (n.level === "source" ? everywhere(me, "operator") : mayNear(me, "operator", n.room_id))}
            failing={failing}
            at={at}
            only={only}
            folds={folds}
            onFold={(key, up) => setFolds((f) => new Map(f).set(key, up))}
            roomName={roomName}
            onFail={(n) => update({ fail: failing?.level === n.level && failing.id === n.id ? null : keyOf(n.level, n.id), at: null })}
            onOpen={setOpen}
            empty={room > 0 && data?.nodes.length === 0}
          />
            </>
          )}
        </>
      )}
      {open === "build" && <BuildSheet room={room || undefined} onDone={(at) => (setOpen(null), setFolds(new Map()), update({ build: null, room: roomIds.size > 1 ? String(at) : null }))} onClose={() => (setOpen(null), params.has("build") && update({ build: null }))} />}
      {open && open !== "build" && "form" in open && open.form === "source" && <SourceForm id={open.id} onClose={() => setOpen(null)} />}
      {open && open !== "build" && "form" in open && open.form === "panel" && <PanelForm id={open.id} source={open.source} room={room || undefined} onClose={() => setOpen(null)} />}
      {open && open !== "build" && "form" in open && open.form === "circuit" && <CircuitForm id={open.id} panel={open.panel} onAdded={(panel) => setFolds((f) => new Map(f).set(keyOf("panel", panel), true))} onPlug={(plug) => setOpen({ plug })} onClose={() => setOpen(null)} />}
      {open && open !== "build" && "plug" in open && <PlugDialog circuit={open.plug} onAdd={() => setOpen({ pdu: open.plug })} onClose={() => setOpen(null)} />}
      {open && open !== "build" && "pdu" in open && <DeviceForm initial={{ kind: "pdu" }} circuit={open.pdu.id} onClose={() => setOpen(null)} />}
      {open && open !== "build" && "move" in open && <MoveDialog pdu={open.move} onClose={() => setOpen(null)} />}
    </>
  );
}

// The columns of the tree, from the narrowest window up: the name and the buttons always, the
// load from a tablet, the side, place and devices from a laptop, what another failure would do
// from a wide one.
const cols = { side: "hidden md:table-cell", where: "hidden lg:table-cell", load: "hidden sm:table-cell", worst: "hidden xl:table-cell", devices: "hidden lg:table-cell num" };

// DRAWN is how many rows are drawn at first.
const DRAWN = 300;

function Tree({
  data,
  arrive,
  operator,
  mayPart,
  failing,
  at,
  only,
  folds,
  onFold,
  roomName,
  onFail,
  onOpen,
  empty,
}: {
  data?: S["PowerChain"];
  arrive: string;
  operator: boolean;
  // mayPart is whether a part may be changed by who is signed in: a source is no place's, and the rest are of a room.
  mayPart: (n: Node) => boolean;
  failing: { level: Level; id: number } | null;
  at: string;
  only: boolean;
  folds: ReadonlyMap<string, boolean>;
  onFold: (key: string, open: boolean) => void;
  roomName: (id: number | null | undefined) => string;
  onFail: (n: Node) => void;
  onOpen: (o: Open) => void;
  empty: boolean;
}) {
  const { t } = useT();
  const failKey = failing ? keyOf(failing.level, failing.id) : "";
  // A part pointed at, or asked what its failure does, is in sight whatever stands over it.
  const tree = useMemo(() => treeRows(data?.nodes ?? [], { folds, reach: [at, failKey].filter(Boolean), only }), [data, folds, at, failKey, only]);
  // What goes with the failing part: it and every part under it.
  const gone = useMemo(() => (failing && data ? below(data.nodes, failing.level, failing.id) : new Set<string>()), [failing, data]);
  const all = tree.rows.length + tree.loosePanels.length + tree.loosePDUs.length;
  const [asked, setMost] = useState(DRAWN);
  const pointed = [...tree.rows, ...tree.loosePanels, ...tree.loosePDUs].findIndex((r) => isOf(r, at));
  const most = Math.max(asked, pointed + 1);
  let left = most;
  const lines = (rows: Row[]) => {
    const drawn = rows.slice(0, Math.max(0, left));
    left -= rows.length;
    const wires = wiresOf(rows);
    return drawn.map((r, i) => (
      <Line key={r.key} row={r} wires={wires[i]!} folds={tree.folds} onFold={() => onFold(r.key, !!r.hidden)} operator={operator} may={mayPart(r.node)} gone={gone.has(r.key)} chosen={isOf(r, failKey)} pointed={isOf(r, at)} roomName={roomName} onFail={onFail} onOpen={onOpen} />
    ));
  };
  const group = (title: string, rows: Row[]) =>
    rows.length > 0 &&
    left > 0 && (
      <>
        <tr className="pointer-events-none">
          <td colSpan={10} className="text-ink-3">
            {title}
          </td>
        </tr>
        {lines(rows)}
      </>
    );
  return (
    <section className="panel overflow-clip">
      <ListBox>
        <Reach value={reachOf((data?.nodes ?? []).map((n) => ({ load: loadOf(n), rated: n.rated_w, worst: n.worst_w })))}>
          {/* Its columns stand closer in a small tablet, where the last button was past the edge of the pane beside a scroll bar. */}
          <table className="table sm:max-[800px]:[&_:is(th,td):not(:first-child,:last-child)]:px-1.5">
            <thead>
              <tr>
                {/* Over the words of the first level, which stand past the places of the sign for folding and
                    of the dot. */}
                <th>
                  <span className={`flex gap-2 ${tree.folds ? "max-sm:gap-1" : ""}`}>
                    {tree.folds && <span className="w-4 flex-none" />}
                    <span className="w-2 flex-none" />
                    {t("chain.col.name")}
                  </span>
                </th>
                <th className={cols.side}>{t("chain.col.side")}</th>
                <th className={cols.where}>{t("chain.col.where")}</th>
                {/* The load is three cells: its bar, its words and its share, each lined up down the tree. */}
                <th className={cols.load} colSpan={3}>
                  {t("chain.col.load")}
                </th>
                <th className={cols.worst}>{t("chain.col.worst")}</th>
                <th className={`${cols.devices} text-right`}>{t("chain.col.devices")}</th>
                {/* The word over the buttons that say what a failure does: the sign alone said nothing, least
                    on a phone, which has no words on hover. */}
                <th className="w-0 text-right whitespace-nowrap">{t("chain.fail")}</th>
                {operator && <th className="w-0" />}
              </tr>
            </thead>
            <tbody className={arrive}>
              {!data && <SkeletonRows rows={8} cols={["", cols.side, cols.where, cols.load, cols.load, cols.load, cols.worst, cols.devices, { w: 0 }, ...(operator ? [{ w: 0 }] : [])]} />}
              {lines(tree.rows)}
              {group(t("chain.no_source"), tree.loosePanels)}
              {group(t("chain.unplugged.group"), tree.loosePDUs)}
            </tbody>
          </table>
        </Reach>
      </ListBox>
      {all > most && <MoreRows all={all} left={all - most} onMore={() => setMost(all - most <= STEP ? all : most + STEP)} />}
      {only && data && all === 0 ? <p className="px-4 py-8 text-center text-ink-2 sm:px-5">{t("chain.trouble.none")}</p> : empty && <p className="px-4 py-8 text-center text-ink-2 sm:px-5">{t("chain.none.room")}</p>}
    </section>
  );
}

// Folded is what a folded part has under it: how much, and how much of that needs a look.
function Folded({ of: h }: { of: Hidden }) {
  const { t } = useT();
  const held = (["panel", "circuit", "pdu"] as const).filter((l) => h[l] > 0).map((l) => t(`chain.${l}s`, { n: h[l] }));
  return (
    // On a phone the words wrap: on one line they pushed the row's last button off the side.
    <span className="flex flex-wrap items-center gap-x-3 gap-y-0.5 max-sm:whitespace-normal">
      <span className="text-ink-3">{held.join(", ")}</span>
      {h.over > 0 && (
        <span className="inline-flex items-baseline gap-2 text-bad">
          <span className="dot dot-bad flex-none translate-y-[-1px]" />
          {t("chain.trouble.over", { n: h.over })}
        </span>
      )}
      {h.would > 0 && (
        <span className="inline-flex items-baseline gap-2 text-warn">
          <span className="dot dot-warn flex-none translate-y-[-1px]" />
          {t("chain.trouble.would", { n: h.would })}
        </span>
      )}
    </span>
  );
}

// Wired is what a part hangs from, as a one-line diagram has it: the wire of each part over it that goes on past the row, and
// its own, which turns off to it. Without power where a failure takes the part with it. A phone has no room for them.
function Wired({ wires, depth, past, dark }: { wires: NonNullable<Wires>; depth: number; past: number; dark: boolean }) {
  // Under the first letter of the level's word of the part above.
  const at = (level: number): CSSProperties => ({ left: `calc(var(--edge, 10px) + ${level * 20 + past + 1}px)` });
  return (
    <span data-drawing aria-hidden="true" className="max-sm:hidden">
      {wires.through.map((l) => (
        <span key={l} className="wire" style={at(l)} />
      ))}
      <span className={`wire wire-to ${dark ? "wire-dark" : ""}`} style={at(depth)} />
      {wires.on && <span className="wire" style={at(depth)} />}
    </span>
  );
}

// Line is one part of the tree, set in by how deep it stands.
function Line({
  row: { node: n, depth, key, foldable, hidden, pdu },
  wires,
  folds,
  onFold,
  operator,
  may,
  gone,
  chosen,
  pointed,
  roomName,
  onFail,
  onOpen,
}: {
  row: Row;
  wires: Wires;
  // folds is a tree some of whose parts fold: every row keeps the place of the sign for it.
  folds: boolean;
  onFold: () => void;
  operator: boolean;
  may: boolean;
  gone: boolean;
  chosen: boolean;
  pointed: boolean;
  roomName: (id: number | null | undefined) => string;
  onFail: (n: Node) => void;
  onOpen: (o: Open) => void;
}) {
  const { t } = useT();
  const self = useRef<HTMLTableRowElement>(null);
  // A part pointed at from a rack or a PDU is brought into sight once.
  useEffect(() => {
    if (pointed) self.current?.scrollIntoView({ block: "center" });
  }, [pointed]);
  const actions: Action[] = [];
  if (may) {
    if (n.level === "source") actions.push({ label: t("chain.edit_of", { name: n.name }), icon: Pencil, run: () => onOpen({ form: "source", id: n.id }) }, { label: t("chain.add.panel_of", { name: n.name }), icon: Plus, run: () => onOpen({ form: "panel", source: n.id }) });
    if (n.level === "panel") actions.push({ label: t("chain.edit_of", { name: n.name }), icon: Pencil, run: () => onOpen({ form: "panel", id: n.id }) }, { label: t("chain.add.circuit_of", { name: n.name }), icon: Plus, run: () => onOpen({ form: "circuit", panel: n.id }) });
    if (n.level === "circuit") actions.push({ label: t("chain.edit_of", { name: n.name }), icon: Pencil, run: () => onOpen({ form: "circuit", id: n.id }) }, { label: t("chain.plug_of", { name: n.name }), icon: Plus, run: () => onOpen({ plug: { id: n.id, name: n.name } }) });
    const own = pdu ?? (n.level === "pdu" ? n : undefined);
    if (own) actions.push({ label: t("chain.move_of", { name: own.name }), icon: Cable, run: () => onOpen({ move: { id: own.id, name: own.name, circuit: own.parent_id ?? null } }) });
  }
  const name: ReactNode =
    n.level === "pdu" ? (
      <Link to={`/devices/${n.id}`} className="hover:underline">
        {n.name}
      </Link>
    ) : (
      n.name
    );
  // How far in a line of the row stands, by its level, past extra px of its own and extraSm on a phone.
  const indent = (extra: number, extraSm = extra) => ({ "--in": `${depth * 20 + extra}px`, "--in-sm": `${depth * 9 + extraSm}px` }) as CSSProperties;
  // A load summed from only some of its devices says so in words, which a phone cannot hover for.
  const partly = n.partial ? t("teams.partial") : !n.measured && n.read < n.devices ? t("chain.read.part", { read: n.read, n: n.devices }) : n.known || !n.devices ? "" : t("chain.racks.unread");
  // Past the sign for folding (24 px), the dot's slot (16 px) and the level's word (64 px): where the
  // name is. On a phone the word is narrower, and in a tree that folds the three stand closer, or its
  // last button went past the side.
  const toName = indent(folds ? 104 : 80, folds ? 76 : 64);
  // The row folds as its sign does, but for the links and buttons in it.
  const press = foldable ? (e: MouseEvent) => !(e.target as Element).closest("a, button") && onFold() : undefined;
  const where = n.level === "panel" ? roomName(n.room_id) : (pdu ?? n).level === "pdu" && (pdu ?? n).rack_id ? <Link to={`/racks/${(pdu ?? n).rack_id}`} className="mono hover:underline">{(pdu ?? n).rack_name}</Link> : null;
  return (
    <tr ref={self} onClick={press} className={`${foldable ? "cursor-pointer" : ""} ${chosen || pointed ? "bg-[var(--hover)]" : ""} ${gone && !chosen ? "text-ink-2" : ""}`} aria-current={chosen || pointed || undefined}>
      {/* A source with a UPS has its state on a second line, which needs room above and below. */}
      <td className={`relative ${n.ups || hidden ? "py-1.5 max-md:py-2" : pdu ? "max-[900px]:py-1.5 max-md:py-2" : "max-md:py-2"}`}>
        {wires && <Wired wires={wires} depth={depth} past={folds ? 24 : 0} dark={gone && !chosen} />}
        {/* 20 px a level: as far as a level's word is wide in the narrowest language; 9 on a phone,
            where the deepest level left the table wider than the window. */}
        <span className={`flex min-w-0 items-baseline gap-2 pl-[var(--in)] max-sm:pl-[var(--in-sm)] ${folds ? "max-sm:gap-1" : ""}`} style={indent(0)}>
          {folds &&
            (foldable ? (
              <button className="-my-1 grid h-6 w-4 flex-none place-items-center self-center rounded-xs text-ink-3 hover:text-ink" onClick={onFold} aria-expanded={!hidden} aria-label={t("chain.fold_of", { name: n.name })}>
                <ChevronRight size={14} className={`transition-transform ${hidden ? "" : "rotate-90"}`} />
              </button>
            ) : (
              <span className="w-4 flex-none" aria-hidden="true" />
            ))}
          {/* The slot of the dot of a part a failure takes with it is kept on every row, empty on the
              others: added on only those, it pushed their words out of line with the rest. */}
          {gone ? <span className="dot dot-bad flex-none self-center" title={t("chain.fail.legend.dark")} /> : <span className="w-2 flex-none" aria-hidden="true" />}
          <span className="w-14 flex-none text-xs text-ink-3 max-sm:w-10">{t(`chain.level.${n.level}`)}</span>
          <span className={`min-w-0 [overflow-wrap:anywhere] ${n.level === "source" ? "font-semibold" : "font-medium"}`}>{name}</span>
          {/* What is plugged into it, where that is all there is of it: under its name in a small window. */}
          {pdu && (
            <span className="hidden min-w-0 min-[900px]:flex items-baseline gap-2 [overflow-wrap:anywhere]">
              <ChevronRight size={14} className="flex-none self-center text-ink-3" aria-hidden="true" />
              <Link to={`/devices/${pdu.id}`} className="text-ink-2 hover:text-ink hover:underline">
                {pdu.name}
              </Link>
            </span>
          )}
          {n.level === "source" && n.side && <span className="tag md:hidden">{n.side}</span>}
        </span>
        {pdu && (
          <span className="mt-0.5 flex pl-[var(--in)] text-xs max-sm:pl-[var(--in-sm)] min-[900px]:hidden" style={toName}>
            <Link to={`/devices/${pdu.id}`} className="text-ink-2 [overflow-wrap:anywhere] hover:text-ink hover:underline">
              {pdu.name}
            </Link>
          </span>
        )}
        {n.ups && (
          <span className="mt-0.5 flex pl-[var(--in)] text-xs max-md:whitespace-normal max-sm:pl-[var(--in-sm)]" style={toName}>
            <UPSWords ups={n.ups} />
          </span>
        )}
        {hidden && (
          <span className="mt-0.5 flex pl-[var(--in)] text-xs max-sm:pl-[var(--in-sm)]" style={toName}>
            <Folded of={hidden} />
          </span>
        )}
        {/* Under the name where the window has no column for the load. */}
        <span className="mt-0.5 flex flex-col pl-[var(--in-sm)] text-xs text-ink-2 sm:hidden" style={toName}>
          <LoadWords load={loadOf(n)} rated={n.rated_w} />
          {partly && <span className="text-ink-3">{partly}</span>}
        </span>
      </td>
      <td className={cols.side}>{n.side}</td>
      <td className={`${cols.where} text-ink-2`}>{where}</td>
      <LoadCells load={loadOf(n)} rated={n.rated_w} worst={n.worst_w} className={cols.load} title={n.partial ? t("teams.partial.why") : n.measured ? t("chain.measured") : t("chain.read", { read: n.read, n: n.devices })} note={partly} none={n.partial ? "-" : undefined} />
      <td className={cols.worst}>
        <WorstWords node={n} />
      </td>
      <td className={`${cols.devices} text-right tabular-nums`}>{n.devices}</td>
      <td className="w-0 text-right">
        <button className={`btn btn-sm btn-icon ${chosen ? "!bg-[var(--press)]" : ""}`} onClick={() => onFail(n)} data-fail={key} aria-pressed={chosen} aria-label={t("chain.fail_of", { name: n.name })} title={t("chain.fail_of", { name: n.name })}>
          <ZapOff size={14} />
        </button>
      </td>
      {operator && <td className="w-0">{actions.length > 0 && <MoreMenu bare label={t("chain.more_of", { name: n.name })} actions={actions} className="btn-sm btn-icon" />}</td>}
    </tr>
  );
}

// An empty rack without a budget says nothing: it was here with 0 kW, and one whose devices are not read was not.
const shownRack = (r: S["PowerChain"]["racks"][number]) => r.budget_w != null || r.read > 0;

// Racks is what each rack draws against its power budget and what is left, the least left first. bare is under a tab, which has
// its name.
function Racks({ data, many, bare }: { data?: S["PowerChain"]; many: boolean; bare?: boolean }) {
  const { t, locale } = useT();
  const racks = useMemo(
    () =>
      [...(data?.racks ?? [])]
        .filter(shownRack)
        .sort((a, b) => (a.left_w ?? Infinity) - (b.left_w ?? Infinity) || a.rack_name.localeCompare(b.rack_name, undefined, { numeric: true })),
    [data],
  );
  // Those with the least left come first, which are the ones to look at.
  const [from, setFrom] = useState(0);
  const { items: shown, page } = useTurned(racks, from);
  if (data && racks.length === 0) return bare ? <div className="panel"><Empty of="racks" title={t("chain.racks.none")} /></div> : null;
  return (
    <section className="panel overflow-clip" aria-label={t("chain.racks")}>
      {!bare && (
        <div className="pane-head">
          <h2>
            {t("chain.racks")}
            {racks.length > 0 && <span className="ml-2 font-normal text-ink-3 tabular-nums">{racks.length}</span>}
          </h2>
        </div>
      )}
      <ListBox>
        <Reach value={reachOf(racks.map((r) => ({ load: r.load_w, rated: r.budget_w })))}>
          <table className={`table ${bare ? "" : "table-in"}`}>
            <thead>
              <tr>
                {/* As wide as they are: the room to spare is the bar's. On a phone there is none, and the name has it. */}
                <th className="sm:w-[1%]">{t("chain.racks.col.rack")}</th>
                {many && <th className="hidden md:table-cell md:w-[1%]">{t("chain.room")}</th>}
                <th className="hidden sm:table-cell" colSpan={3}>
                  {t("chain.racks.col.use")}
                </th>
                <th className="text-right">{t("chain.racks.col.left")}</th>
              </tr>
            </thead>
            <tbody ref={page.body}>
              {!data && <SkeletonRows rows={bare ? page.size : 4} cols={["", ...(many ? ["hidden md:table-cell"] : []), "hidden sm:table-cell", "hidden sm:table-cell", "hidden sm:table-cell", "num"]} />}
              {shown.map((r) => (
                <tr key={r.rack_id}>
                  <td>
                    <Link to={`/racks/${r.rack_id}`} className="mono hover:underline">
                      {r.rack_name}
                    </Link>
                  </td>
                  {many && <td className="hidden whitespace-nowrap text-ink-2 md:table-cell">{r.room_name}</td>}
                  <LoadCells wide load={r.load_w ?? null} rated={r.budget_w} className="hidden sm:table-cell" title={t("chain.racks.read", { n: r.read })} none={t("chain.racks.no_budget")} note={r.load_w == null ? t("chain.racks.unread") : undefined} />
                  {/* As wide as it is, as the load's figures are: they stand together at the right. */}
                  <td className={`w-[1%] text-right tabular-nums ${r.left_w != null && r.left_w < 0 ? "text-bad" : ""}`}>
                    {r.left_w == null ? (
                      <span className="text-ink-3">{r.budget_w == null ? t("chain.racks.no_budget") : "-"}</span>
                    ) : r.left_w < 0 ? (
                      t("chain.racks.over", { kw: kwTenths(locale, -r.left_w) })
                    ) : (
                      t("chain.racks.left", { kw: kwTenths(locale, r.left_w) })
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </Reach>
      </ListBox>
      <PageFoot page={page} onChange={setFrom} />
    </section>
  );
}
