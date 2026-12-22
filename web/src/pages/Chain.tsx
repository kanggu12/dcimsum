// The chain of power: the sources (UPSes, feeds from the utility), the panels they feed, the
// circuits of each panel and the PDUs plugged into them, as a tree with what each part carries
// against its rating and the most it would carry if another part failed. Picking a part shows
// what its failure does: the devices that go dark, those left on one way, the load that moves,
// and the racks on the plan. Under the tree, what each rack has left of its power budget. The
// room, the failing part and the part pointed at live in the address bar, so they can be sent.
import { useQuery } from "@tanstack/react-query";
import { Cable, Pencil, Plus, ZapOff } from "lucide-react";
import { useEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from "react";
import { Link, useSearchParams } from "react-router";
import { api, call, type S } from "../api/client";
import { Empty, ErrorNote, PageHead } from "../components/Bits";
import { DeviceForm } from "../components/DeviceForm";
import { Combo } from "../components/Fields";
import { can } from "../components/Header";
import { MoreMenu, type Action } from "../components/MoreMenu";
import { SkButton, SkText, SkeletonRows, useArrive } from "../components/Skeleton";
import { useT } from "../i18n";
import { kwTenths } from "../lib/facts";
import { Failure } from "./chain/Failure";
import { CircuitForm, MoveDialog, PanelForm, PlugDialog, SourceForm } from "./chain/forms";
import { LoadCells, LoadWords, UPSWords, WorstWords, below, keyOf, treeRows, useChain, type Level, type Node, type Row } from "./chain/parts";

// What is open over the page: a sheet that records a part, or a dialog that plugs a PDU.
type Open =
  | { form: "source"; id?: number }
  | { form: "panel"; id?: number; source?: number }
  | { form: "circuit"; id?: number; panel?: number }
  | { plug: { id: number; name: string } }
  | { pdu: { id: number; name: string } }
  | { move: { id: number; name: string; circuit: number | null } };

const levels = ["source", "panel", "circuit", "pdu"] as const;

// partOf reads a part from the address: "source:3".
function partOf(v: string | null): { level: Level; id: number } | null {
  const m = /^(source|panel|circuit|pdu):(\d+)$/.exec(v ?? "");
  return m ? { level: m[1] as Level, id: Number(m[2]) } : null;
}

export default function Chain({ me }: { me: S["Me"] }) {
  const { t } = useT();
  const operator = can(me, "operator");
  const [params, setParams] = useSearchParams();
  const room = Number(params.get("room")) || 0;
  const failing = partOf(params.get("fail"));
  const at = params.get("at") ?? "";
  // The whole chain says which rooms have one; a room's own is asked when one is picked.
  const whole = useChain(0);
  const mine = useChain(room, 0, room > 0);
  const q = room ? mine : whole;
  const data = q.data;
  const rooms = useQuery({ queryKey: ["rooms"], queryFn: () => call(api.GET("/rooms")) });
  const [open, setOpen] = useState<Open | null>(null);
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
  const facts = data ? (
    <>
      {levels.map((l) => count(l) > 0 && <span key={l}>{t(`chain.${l}s`, { n: count(l) })}</span>)}
      {data.one_source > 0 && (
        <Link to="/issues?code=power.single_source" className="text-warn hover:underline">
          {t("chain.one_source", { n: data.one_source })}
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
                {add("source")}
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
        <div className="panel">
          <Empty
            title={
              <span className="flex flex-col items-center gap-1.5">
                <span className="text-ink">{t("chain.none")}</span>
                <span className="max-w-[560px] text-balance">{t(operator ? "chain.none.body" : "chain.none.viewer")}</span>
              </span>
            }
            action={operator ? add("source") : undefined}
          />
        </div>
      ) : (
        <>
          {/* A room picked keeps its choice also when the last of its chain goes: with it gone, there was
              no way back to the others. */}
          {(roomIds.size > 1 || room > 0) && (
            <div className="mb-3 flex flex-wrap items-center gap-2">
              <div className="min-w-0 flex-1 sm:w-[240px] sm:flex-none">
                <Combo<number>
                  label={t("chain.room")}
                  value={room}
                  onChange={(v) => update({ room: v ? String(v) : null, fail: null })}
                  options={[{ value: 0, label: t("chain.room.all") }, ...[...new Set([...roomIds, ...(room ? [room] : [])])].map((id) => ({ value: id, label: roomName(id) || String(id), text: roomName(id) }))]}
                />
              </div>
            </div>
          )}
          {failing && (failed || !data) && <Failure level={failing.level} id={failing.id} name={failed?.name ?? ""} onClose={() => closeFailure(keyOf(failing.level, failing.id))} />}
          <Tree
            data={data}
            arrive={arrive}
            operator={operator}
            failing={failing}
            at={at}
            roomName={roomName}
            onFail={(n) => update({ fail: failing?.level === n.level && failing.id === n.id ? null : keyOf(n.level, n.id), at: null })}
            onOpen={setOpen}
            empty={room > 0 && data?.nodes.length === 0}
          />
          <Racks data={data} many={!room && roomIds.size > 1} />
        </>
      )}
      {open && "form" in open && open.form === "source" && <SourceForm id={open.id} onClose={() => setOpen(null)} />}
      {open && "form" in open && open.form === "panel" && <PanelForm id={open.id} source={open.source} room={room || undefined} onClose={() => setOpen(null)} />}
      {open && "form" in open && open.form === "circuit" && <CircuitForm id={open.id} panel={open.panel} onPlug={(plug) => setOpen({ plug })} onClose={() => setOpen(null)} />}
      {open && "plug" in open && <PlugDialog circuit={open.plug} onAdd={() => setOpen({ pdu: open.plug })} onClose={() => setOpen(null)} />}
      {open && "pdu" in open && <DeviceForm initial={{ kind: "pdu" }} circuit={open.pdu.id} onClose={() => setOpen(null)} />}
      {open && "move" in open && <MoveDialog pdu={open.move} onClose={() => setOpen(null)} />}
    </>
  );
}

// The columns of the tree, from the narrowest window up: the name and the buttons always, the
// load from a tablet, the side, place and devices from a laptop, what another failure would do
// from a wide one.
const cols = { side: "hidden md:table-cell", where: "hidden lg:table-cell", load: "hidden sm:table-cell", worst: "hidden xl:table-cell", devices: "hidden lg:table-cell num" };

function Tree({
  data,
  arrive,
  operator,
  failing,
  at,
  roomName,
  onFail,
  onOpen,
  empty,
}: {
  data?: S["PowerChain"];
  arrive: string;
  operator: boolean;
  failing: { level: Level; id: number } | null;
  at: string;
  roomName: (id: number | null | undefined) => string;
  onFail: (n: Node) => void;
  onOpen: (o: Open) => void;
  empty: boolean;
}) {
  const { t } = useT();
  const tree = useMemo(() => treeRows(data?.nodes ?? []), [data]);
  // What goes with the failing part: it and every part under it.
  const gone = useMemo(() => (failing && data ? below(data.nodes, failing.level, failing.id) : new Set<string>()), [failing, data]);
  const group = (title: string, rows: Row[]) =>
    rows.length > 0 && (
      <>
        <tr className="pointer-events-none">
          <td colSpan={9} className="text-ink-3">
            {title}
          </td>
        </tr>
        {rows.map((r) => line(r))}
      </>
    );
  const line = (r: Row) => (
    <Line key={keyOf(r.node.level, r.node.id)} row={r} operator={operator} gone={gone.has(keyOf(r.node.level, r.node.id))} chosen={!!failing && failing.level === r.node.level && failing.id === r.node.id} pointed={at === keyOf(r.node.level, r.node.id)} roomName={roomName} onFail={onFail} onOpen={onOpen} />
  );
  return (
    <section className="panel mb-4 overflow-hidden">
      <div className="overflow-x-auto">
        <table className="table">
          <thead>
            <tr>
              <th>{t("chain.col.name")}</th>
              <th className={cols.side}>{t("chain.col.side")}</th>
              <th className={cols.where}>{t("chain.col.where")}</th>
              {/* The load is three cells: its bar, its words and its share, each lined up down the tree. */}
              <th className={cols.load} colSpan={3}>
                {t("chain.col.load")}
              </th>
              <th className={cols.worst}>{t("chain.col.worst")}</th>
              <th className={`${cols.devices} text-right`}>{t("chain.col.devices")}</th>
              <th className="w-0" />
            </tr>
          </thead>
          <tbody className={arrive}>
            {!data && <SkeletonRows rows={8} cols={["", cols.side, cols.where, cols.load, cols.load, cols.load, cols.worst, cols.devices, { w: 0 }]} />}
            {tree.rows.map((r) => line(r))}
            {group(t("chain.no_source"), tree.loosePanels)}
            {group(t("chain.unplugged.group"), tree.loosePDUs)}
          </tbody>
        </table>
      </div>
      {empty && <p className="px-5 py-8 text-center text-ink-2">{t("chain.none.room")}</p>}
    </section>
  );
}

// Line is one part of the tree, set in by how deep it stands.
function Line({
  row: { node: n, depth },
  operator,
  gone,
  chosen,
  pointed,
  roomName,
  onFail,
  onOpen,
}: {
  row: Row;
  operator: boolean;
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
  if (operator) {
    if (n.level === "source") actions.push({ label: t("chain.edit_of", { name: n.name }), icon: Pencil, run: () => onOpen({ form: "source", id: n.id }) }, { label: t("chain.add.panel_of", { name: n.name }), icon: Plus, run: () => onOpen({ form: "panel", source: n.id }) });
    if (n.level === "panel") actions.push({ label: t("chain.edit_of", { name: n.name }), icon: Pencil, run: () => onOpen({ form: "panel", id: n.id }) }, { label: t("chain.add.circuit_of", { name: n.name }), icon: Plus, run: () => onOpen({ form: "circuit", panel: n.id }) });
    if (n.level === "circuit") actions.push({ label: t("chain.edit_of", { name: n.name }), icon: Pencil, run: () => onOpen({ form: "circuit", id: n.id }) }, { label: t("chain.plug_of", { name: n.name }), icon: Plus, run: () => onOpen({ plug: { id: n.id, name: n.name } }) });
    if (n.level === "pdu") actions.push({ label: t("chain.move_of", { name: n.name }), icon: Cable, run: () => onOpen({ move: { id: n.id, name: n.name, circuit: n.parent_id ?? null } }) });
  }
  const name: ReactNode =
    n.level === "pdu" ? (
      <Link to={`/devices/${n.id}`} className="hover:underline">
        {n.name}
      </Link>
    ) : (
      n.name
    );
  // How far in a line of the row stands, by its level, past extra px of its own.
  const indent = (extra: number) => ({ "--in": `${depth * 20 + extra}px`, "--in-sm": `${depth * 12 + extra}px` }) as CSSProperties;
  // A load summed from only some of its devices says so in words, which a phone cannot hover for.
  const partly = !n.measured && n.read < n.devices ? t("chain.read.part", { read: n.read, n: n.devices }) : "";
  const where = n.level === "panel" ? roomName(n.room_id) : n.level === "pdu" && n.rack_id ? <Link to={`/racks/${n.rack_id}`} className="mono hover:underline">{n.rack_name}</Link> : null;
  return (
    <tr ref={self} className={`${chosen || pointed ? "bg-[var(--hover)]" : ""} ${gone && !chosen ? "text-ink-2" : ""}`} aria-current={chosen || pointed || undefined}>
      {/* A source with a UPS has its state on a second line, which needs room above and below. */}
      <td className={n.ups ? "py-1.5 max-md:py-2" : "max-md:py-2"}>
        {/* 20 px a level: as far as a level's word is wide in the narrowest language; 12 on a phone,
            where the deepest level left the table wider than the window. */}
        <span className="flex min-w-0 items-baseline gap-2 pl-[var(--in)] max-sm:pl-[var(--in-sm)]" style={indent(0)}>
          {/* The slot of the dot of a part a failure takes with it is kept on every row, empty on the
              others: added on only those, it pushed their words out of line with the rest. */}
          {gone ? <span className="dot dot-bad flex-none self-center" title={t("chain.fail.legend.dark")} /> : <span className="w-2 flex-none" aria-hidden="true" />}
          <span className="w-14 flex-none text-xs text-ink-3">{t(`chain.level.${n.level}`)}</span>
          <span className={`min-w-0 [overflow-wrap:anywhere] ${n.level === "source" ? "font-semibold" : "font-medium"}`}>{name}</span>
          {n.level === "source" && n.side && <span className="tag md:hidden">{n.side}</span>}
        </span>
        {/* Under the name: past the dot's slot (16 px) and the level's word (64 px). */}
        {n.ups && (
          <span className="mt-0.5 flex pl-[var(--in)] text-xs max-sm:pl-[var(--in-sm)]" style={indent(80)}>
            <UPSWords ups={n.ups} />
          </span>
        )}
        {/* Under the name where the window has no column for the load. */}
        <span className="mt-0.5 flex flex-col pl-[var(--in-sm)] text-xs text-ink-2 sm:hidden" style={indent(80)}>
          <LoadWords load={n.load_w} rated={n.rated_w} />
          {partly && <span className="text-ink-3">{partly}</span>}
        </span>
      </td>
      <td className={cols.side}>{n.side}</td>
      <td className={`${cols.where} text-ink-2`}>{where}</td>
      <LoadCells load={n.load_w} rated={n.rated_w} worst={n.worst_w} className={cols.load} title={n.measured ? t("chain.measured") : t("chain.read", { read: n.read, n: n.devices })} note={partly} />
      <td className={cols.worst}>
        <WorstWords node={n} />
      </td>
      <td className={`${cols.devices} text-right tabular-nums`}>{n.devices}</td>
      <td className="w-0">
        {/* At least 10 px between the two buttons' edges. */}
        <span className="flex items-center justify-end gap-2.5">
          <button
            className={`btn btn-sm btn-icon ${chosen ? "!bg-[var(--press)]" : ""}`}
            onClick={() => onFail(n)}
            data-fail={keyOf(n.level, n.id)}
            aria-pressed={chosen}
            aria-label={t("chain.fail_of", { name: n.name })}
            title={t("chain.fail_of", { name: n.name })}
          >
            <ZapOff size={14} />
          </button>
          {actions.length > 0 && <MoreMenu bare label={t("chain.more_of", { name: n.name })} actions={actions} className="btn-sm btn-icon" />}
        </span>
      </td>
    </tr>
  );
}

// Racks is what each rack draws against its power budget and what is left, the least left first.
function Racks({ data, many }: { data?: S["PowerChain"]; many: boolean }) {
  const { t, locale } = useT();
  const racks = useMemo(
    () =>
      [...(data?.racks ?? [])]
        .filter((r) => r.budget_w != null || r.load_w != null)
        .sort((a, b) => (a.left_w ?? Infinity) - (b.left_w ?? Infinity) || a.rack_name.localeCompare(b.rack_name, undefined, { numeric: true })),
    [data],
  );
  if (data && racks.length === 0) return null;
  return (
    <section className="panel overflow-hidden">
      <div className="pane-head">
        <h2>{t("chain.racks")}</h2>
      </div>
      <div className="max-h-[560px] overflow-auto border-t border-line">
        <table className="table">
          <thead>
            <tr>
              <th>{t("chain.racks.col.rack")}</th>
              {many && <th className="hidden md:table-cell">{t("chain.room")}</th>}
              <th className="hidden sm:table-cell" colSpan={3}>
                {t("chain.racks.col.use")}
              </th>
              <th className="text-right">{t("chain.racks.col.left")}</th>
            </tr>
          </thead>
          <tbody>
            {!data && <SkeletonRows rows={4} cols={["", ...(many ? ["hidden md:table-cell"] : []), "hidden sm:table-cell", "hidden sm:table-cell", "hidden sm:table-cell", "num"]} />}
            {racks.map((r) => (
              <tr key={r.rack_id}>
                <td>
                  <Link to={`/racks/${r.rack_id}`} className="mono hover:underline">
                    {r.rack_name}
                  </Link>
                </td>
                {many && <td className="hidden text-ink-2 md:table-cell">{r.room_name}</td>}
                <LoadCells load={r.load_w ?? null} rated={r.budget_w} className="hidden sm:table-cell" title={t("chain.racks.read", { n: r.read })} none={t("chain.racks.no_budget")} unread={t("chain.racks.unread")} />
                {/* As wide as it is, as the load's cells are: the room to spare goes to the rack's name,
                    and the numbers stand together at the right. */}
                <td className={`w-[1%] text-right tabular-nums ${r.left_w != null && r.left_w < 0 ? "text-bad" : ""}`}>
                  {r.left_w == null ? (
                    <span className="text-ink-3">{t("chain.racks.no_budget")}</span>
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
      </div>
    </section>
  );
}
