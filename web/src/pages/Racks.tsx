// Every rack of every server room in one table: how full it is, what it draws against its budget,
// the warmest air its devices take in and what in it needs a look, so that the rack with room for
// one more device, or the one that runs hot, is found without opening each. The search, the
// room and the order are in the address bar, as the device list's are.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowDown, ArrowUp, ChartColumn, Columns3, Images, MapPinned, Plus, Search, TextCursorInput, X } from "lucide-react";
import { useMemo, useState, type ReactNode } from "react";
import { Link, useSearchParams } from "react-router";
import { ask } from "../api/ask";
import { api, call, type S } from "../api/client";
import { Empty, ErrorNote, Level, PageHead } from "../components/Bits";
import { CustomCell, CustomChips, CustomPress, useCustomList } from "../components/CustomList";
import { CustomMany } from "../components/CustomMany";
import { hatched } from "../components/Elevation";
import { Fact, Flag, Flags, OfWhole } from "../components/Emphasis";
import { useToast } from "../components/Layer";
import { HealthDot, RackDot } from "../components/Health";
import { Combo, withGone } from "../components/Fields";
import { FootBar } from "../components/FootBar";
import { useNavigateHere } from "../components/Leave";
import { SkText, SkeletonRows, useArrive } from "../components/Skeleton";
import { ListBox } from "../components/ListBox";
import { can } from "../components/Header";
import { AssignTeam, NONE, TeamFilter, TeamMark, useTeams } from "../components/Teams";
import { ViewActions, ViewRow } from "../components/Views";
import { rackTrouble } from "./plan/paint";
import { AddRacks, useRooms } from "./rack/AddRacks";
import { besidePath, MOST } from "./rack/Beside";
import { RackTabs } from "./rack/RackTabs";
import { LastChecked, useRacksChecked } from "./rack/Checked";
import { useT } from "../i18n";
import { useAlive } from "../lib/alive";
import { matches, order, sayValue, type CustomField, type Values } from "../lib/custom";
import { kwText } from "../lib/facts";
import { useAdding } from "../lib/adding";
import { faultName } from "../lib/health";
import { toneOf, useHeat } from "../lib/heat";
import { heatOf } from "../lib/hues";
import { useSought } from "../lib/listquery";
import { inOrder } from "../lib/text";
import { tooHeavy, weightText } from "../lib/weight";
import { noneFor, placesFor, racksFor } from "../lib/where";
import { PageFoot, useTurned } from "../components/Paged";
import { offsetOf } from "../lib/route";
import { slat, slatFrom } from "../lib/slat";

type RackRow = S["Rack"];

// drawn is the power a rack draws as far as it is known: one with nothing in it draws none, and it
// is the first to look for when there is something to put up.
const drawn = (r: RackRow) => r.stats?.power_w ?? (r.devices === 0 ? 0 : undefined);

// weighs is what its devices weigh as far as that was entered, and nothing in an empty one.
const weighs = (r: RackRow) => r.weight_kg ?? (r.devices === 0 ? 0 : undefined);

// What each column sorts by. A rack that does not say (no BMC read in it) goes last in either
// direction, so it is undefined here and not zero.
const by = {
  name: (r: RackRow) => r.name,
  room: (r: RackRow) => r.room_name,
  // One of no team goes last in either direction.
  team: (r: RackRow) => r.team?.name,
  units: (r: RackRow) => r.used_u / r.height_u,
  devices: (r: RackRow) => r.devices,
  power: (r: RackRow) => drawn(r),
  weight: (r: RackRow) => weighs(r),
  inlet: (r: RackRow) => r.stats?.inlet_max_c ?? undefined,
  drift: (r: RackRow) => r.stats?.drift ?? 0,
  // One critical device comes before any number of those with a warning. What is open on the rack
  // itself (its check at the rack overdue) counts as one device more of its level.
  issues: (r: RackRow) => ((r.stats?.critical ?? 0) + (r.own_health === "critical" ? 1 : 0)) * 1e6 + (r.stats?.warning ?? 0) + (r.own_health === "warning" ? 1 : 0),
  // When it was last checked at the rack: the page fills it in from its own question (sorted's
  // checked), and a rack never checked is the oldest of all.
  checked: () => undefined as number | undefined,
} as const;
type Col = keyof typeof by;

// How many are drawn at once.

// sorted puts racks in the order asked for, and those that are equal in the order of their rooms
// and names.
export function sorted(racks: RackRow[], sort: string, checked?: Map<number, S["RackChecked"]>, fields: CustomField[] = []): RackRow[] {
  const down = sort.startsWith("-");
  const col = (down ? sort.slice(1) : sort) as Col;
  // By a field of the installation's own; a rack that has none comes last in either direction.
  const own = fields.find((f) => `field.${f.key}` === col);
  // Until the checks are known no rack says, and all go in their usual order.
  const lastChecked = (r: RackRow) => {
    const c = checked?.get(r.id);
    return c ? (c.ended_at ? Date.parse(c.ended_at) : 0) : undefined;
  };
  const key: (r: RackRow) => string | number | undefined = col === "checked" ? lastChecked : (by[col] ?? by.name);
  const usual = (a: RackRow, b: RackRow) => inOrder(a.room_name, b.room_name) || inOrder(a.name, b.name);
  if (own) {
    const v = (r: RackRow) => r.fields?.[own.key];
    return [...racks].sort((a, b) => {
      const x = v(a);
      const y = v(b);
      if (x == null || y == null) return x == null && y == null ? usual(a, b) : x == null ? 1 : -1;
      const c = order(own, x, y);
      return (down ? -c : c) || usual(a, b);
    });
  }
  return [...racks].sort((a, b) => {
    const x = key(a);
    const y = key(b);
    if (x === undefined || y === undefined) return x === y ? usual(a, b) : x === undefined ? 1 : -1;
    const c = typeof x === "string" ? inOrder(x, y as string) : x - (y as number);
    return (down ? -c : c) || usual(a, b);
  });
}

// matching is the racks that answer what is typed: every word of it in the name, the room, the
// row, a tag, the notes or a custom field.
export function matching(racks: RackRow[], text: string): RackRow[] {
  const words = text.toLowerCase().split(/\s+/).filter(Boolean);
  if (!words.length) return racks;
  return racks.filter((r) => {
    const all = [r.name, r.room_name, r.row_label, r.description, ...(r.tags ?? []), ...Object.values(r.fields ?? {}).filter((v) => typeof v !== "boolean")].join("\n").toLowerCase();
    return words.every((w) => all.includes(w));
  });
}

// ownWords is an issue of the rack itself in as few words as its column has room for.
export const short: Record<string, string> = { "check.overdue": "check.overdue", "space.reservation_over": "racks.reservation_over", "rack.power_over": "racks.power_over", "rack.weight_over": "racks.weight_over" };
const ownWords = (t: (k: string) => string, code: string) => (short[code] ? t(short[code]) : faultName(t, code));

// What the list can be cut down to, and whether a rack is of it.
const shows = ["issues", "over", "heavy", "free"] as const;
const shown: Record<(typeof shows)[number], (r: RackRow) => boolean> = {
  issues: (r) => (r.stats?.critical ?? 0) + (r.stats?.warning ?? 0) > 0 || !!r.own_health,
  over: (r) => !!r.power_budget_w && (r.stats?.power_w ?? 0) > r.power_budget_w,
  heavy: (r) => tooHeavy(r.weight_kg, r.max_weight_kg),
  // What is reserved is not free, though nothing is in it yet.
  free: (r) => r.used_u + r.reserved_u < r.height_u,
};

export default function Racks({ me }: { me: S["Me"] }) {
  const { t, locale } = useT();
  const heat = useHeat();
  const nav = useNavigateHere();
  const operator = can(me, "operator");
  const allRooms = useRooms(operator);
  // A rack goes into a room where they may change things.
  const roomList = useMemo(() => allRooms && placesFor(me, "operator", allRooms), [me, allRooms]);
  const [adding, setAdding] = useState(false);
  const [fielding, setFielding] = useState(false);
  const toast = useToast();
  const qc = useQueryClient();
  useAdding(() => setAdding(true), operator);
  // The column and the choice are there once there are teams.
  const teamed = !!useTeams().data?.items.length;
  const [params, setParams] = useSearchParams();
  const q = params.get("q") ?? "";
  const room = Number(params.get("room")) || 0;
  const team = Number(params.get("team")) || 0;
  const sort = params.get("sort") || "name";
  const show = shows.find((s) => s === params.get("show")) ?? "";
  const update = (changes: Record<string, string | number | null>) => {
    const next = new URLSearchParams(params);
    for (const [k, v] of Object.entries(changes)) {
      if (v === null || v === "" || v === 0) next.delete(k);
      else next.set(k, String(v));
    }
    // Other racks, or another order of them, begin at the first page.
    if (!("offset" in changes)) next.delete("offset");
    setParams(next, { replace: true });
  };
  const [text, setText] = useSought(q, (typed) => update({ q: typed }), 150);

  const list = useQuery(ask.racksCounted());
  const all = list.data?.items;
  // When each rack was last checked at the rack, asked once for all of them.
  const checked = useRacksChecked().by;
  const rooms = useMemo(() => [...new Map((all ?? []).map((r) => [r.room_id, r.room_name]))].sort((a, b) => inOrder(a[1], b[1])), [all]);
  // By the fields of the installation's own, and which of them are columns.
  const custom = useCustomList("rack", params, setParams);
  // What the filters and the order stand on: another order of the choices is another order of the racks.
  const asked = [...custom.asked, ...custom.fields.map((f) => `${f.id} ${f.version}`)].join("\n");
  const rows = useMemo(
    () => sorted(matching((all ?? []).filter((r) => (!room || r.room_id === room) && (!team || (team === NONE ? !r.team : r.team?.id === team)) && (!show || shown[show](r)) && custom.filters.every((x) => matches(custom.fields.find((f) => f.key === x.key)!, x, r.fields?.[x.key]))), q), sort, checked, custom.fields),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [all, room, team, show, q, sort, checked, asked],
  );
  // All of them are here, and a page of them is drawn. An address past the last page is of the last.
  const { items: page, page: turned } = useTurned(rows, offsetOf(params));
  // Fields that somebody picked as columns are what they came for: the readings make room for them.
  const own = custom.columns.length > 0;
  // The team takes the place of what is looked at the least on a window that has no room for all.
  const driftAt = own || teamed ? "xl:table-cell" : "lg:table-cell";
  const checkedAt = own ? "min-[1640px]:table-cell" : teamed ? "min-[1360px]:table-cell" : "xl:table-cell";
  const teamAt = own ? "min-[1640px]:table-cell" : "lg:table-cell";
  // Whether any of them has the light of a check that is due or under way beside when it was checked.
  const marked = rows.some((r) => checked.get(r.id)?.checking || checked.get(r.id)?.overdue);
  const arrive = useArrive(!!all);
  useAlive(turned.rows, all && page, `${turned.start} ${turned.size} ${params}`);
  const filtered = !!(q || room || team || show || custom.filters.length);
  const clear = () => {
    setText("");
    // The order and the columns are no filters.
    setParams(new URLSearchParams({ ...(sort !== "name" ? { sort } : {}), ...(params.get("cols") ? { cols: params.get("cols")! } : {}) }), { replace: true });
  };

  // The racks picked to be shown side by side. One that is out of the list by now is not among them.
  const [picked, setPicked] = useState<ReadonlySet<number>>(new Set());
  const chosen = rows.filter((r) => picked.has(r.id));
  // What changes them is there while all of them are theirs to change.
  const ours = racksFor(me, chosen).length === chosen.length;
  // The box at the head is of the racks that are drawn, as in the other lists; those of the other pages are picked by a word
  // for all of them.
  const here = page.filter((r) => picked.has(r.id)).length;
  const pickPage = () =>
    setPicked((s) => {
      const n = new Set(s);
      for (const r of page) if (here === page.length) n.delete(r.id);
      else n.add(r.id);
      return n;
    });
  const pick = (id: number) =>
    setPicked((s) => {
      const n = new Set(s);
      if (!n.delete(id)) n.add(id);
      return n;
    });

  // The fields of several racks are saved as a change of the plan is, a room at a time: each room's all or none.
  const setMany = async (fields: Values) => {
    for (const id of new Set(chosen.map((r) => r.room_id))) {
      const moves = chosen.filter((r) => r.room_id === id).map((r) => ({ entity: "rack" as const, id: r.id, version: r.version, x_mm: r.x_mm, y_mm: r.y_mm, rotation: r.rotation ?? 0, fields }));
      await call(api.POST("/rooms/{id}/layout", { params: { path: { id } }, body: { moves } }));
    }
    toast(t("custom.bulk.racks_done", { n: chosen.length }));
    setPicked(new Set());
    qc.invalidateQueries({ queryKey: ["racks"] });
    qc.invalidateQueries({ queryKey: ["rack"] });
  };

  // What the racks shown hold together.
  const used = rows.reduce((n, r) => n + r.used_u, 0);
  const units = rows.reduce((n, r) => n + r.height_u, 0);
  const reserved = rows.reduce((n, r) => n + r.reserved_u, 0);
  const watts = rows.reduce((n, r) => n + (r.stats?.power_w ?? 0), 0);
  const held = rows.reduce((n, r) => n + r.devices, 0);
  const drifted = rows.reduce((n, r) => n + (r.stats?.drift ?? 0), 0);
  const critical = rows.reduce((n, r) => n + (r.stats?.critical ?? 0), 0);
  const warning = rows.reduce((n, r) => n + (r.stats?.warning ?? 0), 0);
  const due = rows.filter((r) => r.own_issues.includes("check.overdue")).length;
  const kw = (w: number) => kwText(locale, w);

  const Th = ({ col, className, children }: { col: Col | `field.${string}`; className?: string; children: ReactNode }) => {
    const on = sort === col || sort === `-${col}`;
    return (
      <th className={className} aria-sort={on ? (sort === col ? "ascending" : "descending") : undefined}>
        {/* Words start from A, and checks from the oldest; a number is asked for to see the most of it. */}
        <button className="inline-flex items-center gap-1 hover:text-ink" onClick={() => update({ sort: on ? (sort === col ? `-${col}` : col) : col === "name" || col === "room" || col === "team" || col === "checked" || col.startsWith("field.") ? col : `-${col}` })}>
          {children}
          {on && (sort === col ? <ArrowUp size={12} /> : <ArrowDown size={12} />)}
        </button>
      </th>
    );
  };
  // A count that is worth a look in its tone; none is a quiet dash.
  // The devices that the flags count are those of the racks listed: of the room and the team that are picked.
  const within = `${room ? `&room=${room}` : ""}${team ? `&team=${team}` : ""}`;
  const count = (n: number, tone: string) => (n > 0 ? <span className={tone}>{n}</span> : <span className="text-ink-3">-</span>);

  return (
    <>
      <PageHead
        title={t("racks.title")}
        facts={
          all ? (
            <>
              <Fact of="racks.count" with={{ n: rows.length }} />
              {units > 0 && <Fact of="racks.sum.units" with={{ used, total: units }} />}
              {reserved > 0 && <Fact of="racks.reserved_u" with={{ n: reserved }} />}
              {held > 0 && <Fact of="plan.racks.devices" with={{ n: held }} />}
              {watts > 0 && <Fact of="rack.power" with={{ now: kw(watts) }} />}
              <Flags>
                {critical > 0 && <Flag level="bad" of="rack.critical" with={{ n: critical }} to={`/devices?health=critical${within}`} />}
                {warning > 0 && <Flag level="warn" of="rack.warning" with={{ n: warning }} to={`/devices?health=warning${within}`} />}
                {drifted > 0 && <Flag level="warn" of="rack.drift" with={{ n: drifted }} to={room ? `/drift?room=${room}` : "/drift"} />}
                {due > 0 && <Flag level="warn" of="racks.check_due" with={{ n: due }} />}
              </Flags>
              <ViewActions page="racks" me={me} />
              <CustomPress list={custom} />
            </>
          ) : (
            !list.error && <SkText w={240} />
          )
        }
        actions={
          <>
            {/* On a phone the four of them are in one row without their pictures. */}
            <Link to={room ? `/racks/find?room=${room}` : "/racks/find"} className="btn max-sm:[&>svg]:hidden">
              <MapPinned size={14} /> {t("racks.find_place")}
            </Link>
            {/* The power and the air of the room that is chosen, or of all, over time. */}
            <Link to={room ? `/?view=detail&room=${room}#trend` : "/?view=detail#trend"} className="btn max-sm:[&>svg]:hidden">
              <ChartColumn size={14} /> {t("detail.tab.trends")}
            </Link>
            <Link to={room ? `/photos?room=${room}` : "/photos"} className="btn max-sm:[&>svg]:hidden">
              <Images size={14} /> {t("photos.title")}
            </Link>
            {/* Without a room there is nowhere to add them to: the way to the plan stands in the list. */}
            {operator && (!all || !roomList || roomList.length > 0) && (
              <button className="btn btn-primary" onClick={() => setAdding(true)} disabled={!all || !roomList}>
                <Plus size={14} /> {t("racks.add")}
              </button>
            )}
          </>
        }
      />
      <RackTabs />
      <ViewRow page="racks" me={me} />
      <div className="mb-3 flex flex-wrap items-center gap-2.5">
        <div className="relative w-full min-w-0 md:w-auto md:max-w-[420px] md:flex-[2_1_190px]">
          <Search size={14} className="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-ink-3" />
          <input className="field pl-8" placeholder={t("racks.find")} value={text} onChange={(e) => setText(e.target.value)} aria-label={t("racks.find")} />
        </div>
        {(rooms.length > 1 || (room > 0 && !!all)) && (
          <div className="min-w-0 flex-[1_1_140px] sm:max-w-[200px] sm:flex-[1_1_120px]">
            <Combo value={room} onChange={(v) => update({ room: v })} label={t("racks.col.room")} options={withGone([{ value: 0, label: t("devices.any_room") }, ...rooms.map(([id, name]) => ({ value: id, label: name }))], room, !!all, t("views.gone"))} />
          </div>
        )}
        <TeamFilter value={team} onChange={(v) => update({ team: v })} className="min-w-0 flex-[1_1_140px] sm:max-w-[180px] sm:flex-[1_1_120px]" />
        <div className="min-w-0 flex-[1_1_140px] sm:max-w-[180px] sm:flex-[1_1_120px]">
          <Combo value={show} onChange={(v) => update({ show: v })} label={t("devices.filter.show")} options={[{ value: "" as typeof show, label: t("racks.show_all") }, ...shows.map((s) => ({ value: s as typeof show, label: t(`racks.only_${s}`) }))]} />
        </div>
        {filtered && (
          <button className="btn btn-quiet" onClick={clear}>
            <X size={14} /> {t("devices.clear_filters")}
          </button>
        )}
      </div>
      <CustomChips list={custom} />
      {list.error && !all ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      ) : (
        <div className="panel overflow-clip">
          <ListBox>
            <table className="table">
              <thead>
                <tr>
                  {/* Beside each other they need a window wider than a phone's. */}
                  <th className="w-[1%] !pr-2.5 max-sm:hidden">
                    <input
                      type="checkbox"
                      className="check"
                      ref={(el) => {
                        if (el) el.indeterminate = here > 0 && here < page.length;
                      }}
                      checked={page.length > 0 && here === page.length}
                      onChange={pickPage}
                      aria-label={t("rack.beside.select_all")}
                    />
                  </th>
                  <Th col="name">{t("racks.col.name")}</Th>
                  <Th col="room" className="hidden sm:table-cell">
                    {t("racks.col.room")}
                  </Th>
                  {teamed && (
                    <Th col="team" className={`hidden ${teamAt}`}>
                      {t("teams.one")}
                    </Th>
                  )}
                  {custom.columns.map((f) => (
                    <Th key={f.key} col={`field.${f.key}`} className={`hidden sm:table-cell ${f.kind === "number" ? "num" : ""}`}>
                      <span className="max-w-[180px] truncate" title={f.name}>
                        {f.name}
                      </span>
                    </Th>
                  ))}
                  <Th col="issues">{t("racks.col.issues")}</Th>
                  {/* On a phone the figures stand alone, at the right; elsewhere the bar before them leads. */}
                  <Th col="units" className="max-sm:text-right">
                    {t("racks.col.units")}
                  </Th>
                  <Th col="devices" className="num hidden lg:table-cell">
                    {t("racks.col.devices")}
                  </Th>
                  {/* As over the units: at the bar where there is one, and at the figures where they stand alone. */}
                  <Th col="power" className="text-right xl:text-left">
                    {t("racks.col.power")}
                  </Th>
                  <Th col="weight" className={`num hidden ${own ? "min-[1640px]:table-cell" : "lg:table-cell"}`}>
                    {t("racks.col.weight")}
                  </Th>
                  <Th col="inlet" className="num hidden sm:table-cell">
                    {t("racks.col.inlet")}
                  </Th>
                  <Th col="drift" className={`num hidden ${driftAt}`}>
                    {t("racks.col.drift")}
                  </Th>
                  <Th col="checked" className={`hidden ${checkedAt}`}>
                    {t("check.last")}
                  </Th>
                </tr>
              </thead>
              <tbody ref={turned.body} className={arrive}>
                {!all && (
                  <SkeletonRows rows={turned.size} cols={["!pr-2.5 max-sm:hidden", "", "hidden sm:table-cell", ...(teamed ? [`hidden ${teamAt}`] : []), ...custom.columns.map(() => "hidden sm:table-cell"), "", "", "num hidden lg:table-cell", "num", `num hidden ${own ? "min-[1640px]:table-cell" : "lg:table-cell"}`, "num hidden sm:table-cell", `num hidden ${driftAt}`, `hidden ${checkedAt}`]} />
                )}
                {page.map((r) => {
                  const s = r.stats;
                  const watts = drawn(r);
                  const over = watts != null && !!r.power_budget_w && watts > r.power_budget_w;
                  const tone = s?.inlet_max_c != null ? toneOf(s.inlet_max_c, heat) : undefined;
                  const trouble = rackTrouble(r);
                  return (
                    <tr key={r.id} data-row={r.id} data-call={trouble === "critical" ? "bad" : undefined} aria-selected={picked.has(r.id)} className="cursor-pointer" onClick={() => nav(`/racks/${r.id}`)}>
                      <td className="!pr-2.5 max-sm:hidden" onClick={(e) => e.stopPropagation()}>
                        <input type="checkbox" className="check" checked={picked.has(r.id)} onChange={() => pick(r.id)} aria-label={t("rack.beside.select", { name: r.name })} />
                      </td>
                      <td className="max-sm:py-2">
                        <span className="flex items-center gap-2.5">
                          <RackDot trouble={trouble} rack={r} />
                          <span className="flex min-w-0 flex-col">
                            <Link to={`/racks/${r.id}`} className="mono font-medium hover:underline" onClick={(e) => e.stopPropagation()}>
                              {r.name}
                            </Link>
                            {/* Without its column the room stands under the name: two rooms may each have an A01. */}
                            {rooms.length > 1 && <span className="max-w-[110px] truncate text-xs leading-4 text-ink-3 sm:hidden">{r.room_name}</span>}
                            {own && <span className="max-w-[30vw] truncate text-xs leading-4 text-ink-2 sm:hidden">{custom.columns.map((f) => sayValue(t, locale, f, r.fields?.[f.key])).filter(Boolean).join(", ")}</span>}
                          </span>
                        </span>
                      </td>
                      <td className="hidden text-ink-2 sm:table-cell">{r.room_name}</td>
                      {teamed && (
                        <td className={`hidden ${teamAt}`}>
                          {r.name_only ? <span className="text-ink-3">{t("teams.of_others")}</span> : <TeamMark team={r.team} />}
                        </td>
                      )}
                      {custom.columns.map((f) => (
                        <CustomCell key={f.key} f={f} v={r.fields?.[f.key]} />
                      ))}
                      <td>
                        {/* Each level by its own sign, as the devices have them. */}
                        {(s && s.critical + s.warning > 0) || r.own_health ? (
                          <span className="flex items-center gap-3 tabular-nums">
                            {(["critical", "warning"] as const).map(
                              (level) =>
                                !!s?.[level] && (
                                  <span key={level} className="flex items-center gap-1.5">
                                    <HealthDot state={level} />
                                    {s[level]}
                                  </span>
                                ),
                            )}
                            {/* What is open on the rack itself, by its words: a check at the rack overdue, a reservation past its day. */}
                            {r.own_health && (
                              <span className="flex items-center gap-1.5 whitespace-nowrap" title={r.own_issues.map((c) => faultName(t, c)).join(", ")}>
                                <HealthDot state={r.own_health} />
                                {ownWords(t, r.own_issues[0] ?? "")}
                                {r.own_issues.length > 1 && <span className="text-ink-3">+{r.own_issues.length - 1}</span>}
                              </span>
                            )}
                          </span>
                        ) : (
                          <span className="text-ink-3">-</span>
                        )}
                      </td>
                      <td>
                        <span className="flex items-center gap-2.5">
                          {/* Longer only where every column has its room: from 1536 px, and on with the window. */}
                          <span data-drawing className="track relative hidden h-2.5 w-20 flex-none overflow-hidden sm:block 2xl:w-[clamp(112px,9vw,280px)]" aria-hidden="true" title={r.reserved_u > 0 ? t("rack.reserved_u", { n: r.reserved_u }) : undefined}>
                            <Level pct={Math.round((100 * r.used_u) / r.height_u)} />
                            {/* What is reserved, after what is taken: hatched, as in the drawing of the rack. */}
                            {r.reserved_u > 0 && <span className="absolute inset-y-0" style={{ ...slatFrom((100 * r.used_u) / r.height_u, Math.min(100, (100 * (r.used_u + r.reserved_u)) / r.height_u)), backgroundImage: hatched("room") }} />}
                          </span>
                          {/* To the right, as all figures: "9 / 42" ended before the "21 / 42" over it. */}
                          <span className="min-w-[46px] text-right whitespace-nowrap tabular-nums max-sm:flex-1">
                            <OfWhole text={`${r.used_u} / ${r.height_u}`} />
                          </span>
                        </span>
                      </td>
                      <td className="num hidden lg:table-cell">{r.devices}</td>
                      {/* Where its bar leads it begins as far from the numbers before it as its heading does. */}
                      <td className={`num xl:pl-6 ${over ? "font-semibold text-bad" : ""}`}>
                       <span className="flex items-center justify-end gap-2.5 xl:justify-start">
                        {/* What it draws of what it is allowed; with no limit there is no share to draw. Under 1280 px
                            the numbers say it alone: with the bar the list went past its pane in English. */}
                        {watts != null && !!r.power_budget_w ? (
                          <span data-drawing className="track hidden h-2.5 w-20 flex-none text-left xl:block 2xl:w-[clamp(112px,9vw,280px)]" aria-hidden="true">
                            <span className="in-grow block h-full" style={{ width: slat((100 * watts) / r.power_budget_w), background: over ? "var(--bad-dot)" : "var(--watt)" }} />
                          </span>
                        ) : (
                          // Its room is left, so that the figures stand under each other.
                          <span className="hidden w-20 flex-none xl:block 2xl:w-[clamp(112px,9vw,280px)]" />
                        )}
                        <span className="xl:min-w-[92px]">
                        {watts != null && r.power_budget_w ? (
                          <OfWhole text={t("racks.power_of", { now: kw(watts), budget: kw(r.power_budget_w) })} />
                        ) : s?.power_w != null ? (
                          t("racks.kw", { now: kw(s.power_w) })
                        ) : (
                          <span className="text-ink-3">-</span>
                        )}
                        </span>
                       </span>
                      </td>
                      <td className={`num hidden ${own ? "min-[1640px]:table-cell" : "lg:table-cell"} ${tooHeavy(r.weight_kg, r.max_weight_kg) ? "font-semibold text-bad" : ""}`} title={r.unweighed > 0 ? t("rack.unweighed", { n: r.unweighed }) : undefined}>
                        {r.weight_kg != null || r.max_weight_kg ? <OfWhole text={weightText(locale, { kg: weighs(r) ?? 0, unweighed: r.unweighed }, r.max_weight_kg)} /> : <span className="text-ink-3">-</span>}
                      </td>
                      <td className={`num hidden sm:table-cell ${tone === "bad" ? "text-bad" : tone === "warn" ? "text-warn" : ""}`}>
                        {s?.inlet_max_c != null ? (
                          <span className="flex items-center justify-end gap-2.5">
                            {/* Its place on the scale of the limits, as a swatch of it. */}
                            <span data-drawing className="h-2.5 w-2.5 flex-none" style={{ background: heatOf(s.inlet_max_c, { low: 15, ...heat }).css }} aria-hidden="true" />
                            <span className="min-w-9">{Math.round(s.inlet_max_c)} °C</span>
                          </span>
                        ) : (
                          <span className="text-ink-3">-</span>
                        )}
                      </td>
                      <td className={`num hidden ${driftAt}`}>{count(s?.drift ?? 0, "text-warn")}</td>
                      <td className={`hidden ${checkedAt}`}>
                        <LastChecked c={checked.get(r.id)} slot={marked} />
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
            {all && rows.length === 0 && (
              <Empty
                of={filtered ? "search" : "racks"}
                title={filtered ? t("racks.none_match") : t(noneFor(me, "racks.none"))}
                action={
                  filtered ? (
                    <button className="btn" onClick={clear}>
                      {t("devices.clear_filters")}
                    </button>
                  ) : (
                    <Link to="/plan" className={`btn ${roomList?.length ? "" : "btn-primary"}`}>
                      {t("racks.to_plan")}
                    </Link>
                  )
                }
              />
            )}
          </ListBox>
          <PageFoot page={turned} onChange={(o) => update({ offset: o })} />
        </div>
      )}
      {chosen.length > 0 && (
        <FootBar>
          <div className="frame flex flex-wrap items-center gap-2.5 py-3 lg:h-14 lg:pointer-coarse:h-16 lg:flex-nowrap lg:py-0">
            <span className="mr-2 font-medium whitespace-nowrap">{t("rack.beside.selected", { n: chosen.length })}</span>
            {here === page.length && chosen.length < rows.length && (
              <button className="btn btn-quiet" onClick={() => setPicked(new Set(rows.map((r) => r.id)))}>
                {t("rack.beside.all", { n: rows.length })}
              </button>
            )}
            <div className="order-2 grid w-full grid-cols-2 gap-2.5 sm:flex sm:items-center lg:order-1 lg:w-auto lg:min-w-0 [&>:last-child:nth-child(odd)]:col-span-2">
              <button className="btn" disabled={chosen.length < 2 || chosen.length > MOST} onClick={() => nav(besidePath(chosen.map((r) => r.id)))}>
                <Columns3 size={14} /> {t("rack.beside.these")}
              </button>
              {operator && ours && teamed && <AssignTeam racks={chosen.map((r) => r.id)} onDone={() => setPicked(new Set())} />}
              {operator && ours && custom.fields.length > 0 && (
                <button className="btn" onClick={() => setFielding(true)}>
                  <TextCursorInput size={14} /> {t("custom.bulk")}
                </button>
              )}
              {chosen.length > MOST && <span className="truncate text-ink-3">{t("rack.beside.most", { n: MOST })}</span>}
            </div>
            <button className="btn btn-quiet btn-icon order-1 ml-auto lg:order-2" onClick={() => setPicked(new Set())} aria-label={t("action.clear")} title={t("action.clear")}>
              <X size={16} />
            </button>
          </div>
        </FootBar>
      )}
      {fielding && <CustomMany target="rack" fields={custom.fields} n={chosen.length} save={setMany} onClose={() => setFielding(false)} />}
      {adding && all && roomList && <AddRacks racks={all} rooms={roomList} room={room} onClose={() => setAdding(false)} />}
    </>
  );
}
