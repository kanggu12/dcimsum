// What the installation is made of: its devices by their state and their kind, what is to be had of the racks and what they
// run out of, the faults by what they are, and the power of any time.
import { ChevronRight } from "lucide-react";
import type { CSSProperties, ReactNode } from "react";
import { Link } from "react-router";
import type { S } from "../../api/client";
import { Parts } from "../../components/Mini";
import { formatNumber, useT } from "../../i18n";
import { nodePaint, nodeStates } from "../../lib/cluster";
import { kwText } from "../../lib/facts";
import { allCodes, faultName } from "../../lib/health";
import { kinds } from "../../lib/kinds";
import { inOrder } from "../../lib/text";
import { tooHeavy, weightText } from "../../lib/weight";
import { DayOfPower } from "./DayOfPower";
import { slat } from "../../lib/slat";

type Rack = S["Rack"];

// The kinds of issue that are counted among what needs a look, and are not counted twice.
const counted = new Set(["rack.power_over", "rack.weight_over", "cluster.unreachable", "netbox.failed", "alert.failed", "spare.low"]);

const statuses = ["planned", "staged", "active", "decommissioning", "failed", "offline"] as const;
// Each kind of device takes a step of the ice blue, the commonest the strongest; what is not one of
// the named kinds is grey. Steps of one colour, so a kind is never read as a status. There are five
// steps: a UPS, a cooling unit and a room sensor take the steps of the PDU, the patch panel and the
// storage drawn hollow.
const kindPaint: Record<(typeof kinds)[number], string> = {
  server: "var(--data-1)",
  switch: "var(--data-2)",
  storage: "var(--data-3)",
  pdu: "var(--data-4)",
  ups: "var(--data-4)",
  cooling: "var(--data-5)",
  sensor: "var(--data-3)",
  patch_panel: "var(--data-5)",
  other: "var(--off-dot)",
};
const hollowKinds = new Set<string>(["ups", "cooling", "sensor"]);
// The colour of each status in the strip: that of its light, but in service is the quiet blue the
// wall has for nothing wrong, as it is nearly all of the strip.
const statusPaint: Record<string, string> = {
  planned: "var(--ink-3)",
  staged: "var(--teal-dot)",
  active: "var(--fine)",
  decommissioning: "var(--warn-dot)",
  failed: "var(--bad-dot)",
  offline: "var(--off-dot)",
};

export function Breakdown({ o: d, rooms, racks }: { o: S["Overview"]; rooms: S["Room"][]; racks: Rack[] }) {
  const { t, locale } = useT();
  const number = (n: number) => formatNumber(locale, n);
  // Under the first two rows of the two tiles: power and clusters on one side, power and
  // weight on the other. The first of each stand on one line and so do the second, and the one that
  // has nothing beside it takes what is left.
  // A cluster that has not been read yet has no nodes: its part was a name with nothing under it.
  const nodes = nodeStates.some((s) => (d.nodes[s] ?? 0) > 0);
  const deep = d.devices > 0 && nodes ? 2 : 1;
  return (
    <>
      {/* Side by side they share their rows; one under the other each is as high as it is. */}
      <div data-flow className="grid min-w-0 gap-4 lg:col-span-2 lg:grid-cols-2 lg:gap-y-0">
        {/* With no device, a line says so: bars of nothing stood over zeros, under "By type". */}
        <Tile title={t("overview.devices")} to="/devices" figure={number(d.devices)} rows={2 + deep} whole={
          d.devices === 0 ? <p className="text-ink-3">{t("overview.devices.none")}</p> : <>
          <Parts parts={statuses.map((s) => ({ key: s, value: d.by_status[s] ?? 0, label: t(`status.${s}`), colour: statusPaint[s]!, hollow: s === "planned" }))} height={30} grow />
          <ul className={`mt-3 ${legend}`}>
            {statuses.map((s) => (
              <li key={s}>
                <Link to={`/devices?status=${s}`} className="flex items-center gap-2 hover:text-ink">
                  <Slat colour={statusPaint[s]!} hollow={s === "planned"} />
                  <span className="flex-1 text-ink-2">{t(`status.${s}`)}</span>
                  <span className="font-medium text-ink tabular-nums">{number(d.by_status[s] ?? 0)}</span>
                </Link>
              </li>
            ))}
          </ul>
          </>
        }>
          {d.devices > 0 && (<>
          <Part title={t("overview.by_kind")}>
            <Parts parts={kinds.map((k) => ({ key: k, value: d.by_kind[k] ?? 0, label: t(`kind.${k}`), colour: kindPaint[k], hollow: hollowKinds.has(k) }))} grow />
            <ul className={`mt-3 ${legend}`}>
              {kinds
                .filter((k) => (d.by_kind[k] ?? 0) > 0)
                .map((k) => (
                  <li key={k}>
                    <Link to={`/devices?kind=${k}`} className="flex items-center gap-2 text-ink-2 hover:text-ink">
                      <Slat colour={kindPaint[k]} hollow={hollowKinds.has(k)} />
                      <span className="flex-1">{t(`kind.${k}`)}</span>
                      <span className="font-medium text-ink tabular-nums">{number(d.by_kind[k] ?? 0)}</span>
                    </Link>
                  </li>
                ))}
            </ul>
          </Part>
          <Part title={t("overview.power")} to="/devices?power=off">
            <Parts
              parts={[
                { key: "on", value: d.power.on ?? 0, label: t("power.on"), colour: "var(--fine)" },
                { key: "off", value: d.power.off ?? 0, label: t("power.off"), colour: "var(--ink-2)" },
                { key: "unknown", value: d.power.unknown ?? 0, label: t("power.unknown"), colour: "var(--off-dot)", hollow: true },
              ]}
              grow
            />
            {/* One column on a phone, as the status legend: three did not hold "Unknown"
                and its count. */}
            <ul className="mt-3 grid gap-x-6 gap-y-1.5 @min-[400px]:grid-cols-3">
              {(["on", "off", "unknown"] as const).map((p) => (
                <li key={p}>
                  <Link to={`/devices?power=${p}`} className="flex items-center gap-2 text-ink-2 hover:text-ink">
                    <Slat colour={p === "on" ? "var(--fine)" : p === "off" ? "var(--ink-2)" : "var(--off-dot)"} hollow={p === "unknown"} />
                    <span className="flex-1">{t(`power.${p}`)}</span>
                    <span className="font-medium text-ink tabular-nums">{number(d.power[p] ?? 0)}</span>
                  </Link>
                </li>
              ))}
            </ul>
          </Part>
          {nodes && (
            <Part title={t("overview.nodes")} to="/clusters">
              <Parts parts={nodeStates.map((s) => ({ key: s, value: d.nodes[s] ?? 0, label: t(`node.state.${s}`), ...nodePaint[s] }))} grow />
              <ul className="mt-3 grid gap-x-6 gap-y-1.5 @min-[400px]:grid-cols-3">
                {nodeStates
                  .filter((s) => (d.nodes[s] ?? 0) > 0)
                  .map((s) => (
                    <li key={s}>
                      <Link to={`/clusters?state=${s}`} className="flex items-center gap-2 text-ink-2 hover:text-ink">
                        <Slat {...nodePaint[s]} />
                        <span className="flex-1">{t(`node.state.${s}`)}</span>
                        <span className="font-medium text-ink tabular-nums">{number(d.nodes[s] ?? 0)}</span>
                      </Link>
                    </li>
                  ))}
              </ul>
            </Part>
          )}
          </>)}
        </Tile>
        <RackTile racks={racks} deep={deep} many={rooms.length > 1} unplaced={d.unplaced} />
      </div>
      <Faults o={d} />
      <DayOfPower rooms={rooms} racks={racks} />
    </>
  );
}

// Faults is what is wrong by its kind, the most first: a slat for each, so that the kinds are told by length as well. Each
// leads to the issues of it.
function Faults({ o: d }: { o: S["Overview"] }) {
  const { t, locale } = useT();
  const list = allCodes.filter((c) => (d.issues[c] ?? 0) > 0 && !counted.has(c)).sort((a, b) => (d.issues[b] ?? 0) - (d.issues[a] ?? 0));
  if (!list.length) return null;
  return (
    <section className="panel @container min-w-0 lg:col-span-full">
      <div className="pane-head">
        <h2>{t("overview.by_fault")}</h2>
      </div>
      <ul className="grid gap-x-10 border-t border-line-soft px-4 py-2 @min-[460px]:grid-cols-2 @min-[760px]:grid-cols-3 @min-[1200px]:grid-cols-4 @min-[1700px]:grid-cols-5 sm:px-5">
        {list.map((c) => (
          <li key={c}>
            <Link to={`/issues?code=${c}&acked=no`} className="grid h-7 grid-cols-[minmax(0,1fr)_fit-content(88px)_auto] items-center gap-x-3 text-ink-2 hover:text-ink">
              <span className="truncate">{faultName(t, c)}</span>
              <span data-drawing aria-hidden="true" className="flex h-2.5 justify-end gap-[2px] overflow-hidden">
                {Array.from({ length: Math.min(18, d.issues[c] ?? 0) }, (_, i) => (
                  <span key={i} className="h-full w-[3px] flex-none bg-[var(--ink-2)]" />
                ))}
              </span>
              <span className="min-w-4 text-right font-medium text-ink tabular-nums">{formatNumber(locale, d.issues[c] ?? 0)}</span>
            </Link>
          </li>
        ))}
      </ul>
    </section>
  );
}

// load is how much of the weight it may carry a rack has.
const load = (r: Rack) => (r.weight_kg ?? 0) / r.max_weight_kg!;

// runningOut is the racks that come nearest to what each is allowed, of units, power and weight, so many of each.
function runningOut(racks: Rack[], many: number[]) {
  const fullest = racks
    .filter((r) => r.height_u > 0 && r.used_u > 0)
    .sort((a, b) => b.used_u / b.height_u - a.used_u / a.height_u || inOrder(a.name, b.name))
    .slice(0, many[0]);
  const watts = new Map(racks.flatMap((r) => (r.stats?.power_w != null ? [[r.id, r.stats.power_w] as const] : [])));
  // By how near each is to its own budget, where it has one; the others by what they draw.
  const near = (r: Rack) => (watts.get(r.id) ?? 0) / (r.power_budget_w || Infinity);
  const heavy = racks
    .filter((r) => watts.has(r.id))
    .sort((a, b) => near(b) - near(a) || watts.get(b.id)! - watts.get(a.id)!)
    .slice(0, many[1]);
  // By weight only those with a limit: what the others weigh says nothing of what they run out of.
  const loaded = racks
    .filter((r) => r.max_weight_kg && r.weight_kg)
    .sort((a, b) => load(b) - load(a) || inOrder(a.name, b.name))
    .slice(0, many[2]);
  return { fullest, heavy, loaded, watts };
}

// RackTile is what is to be had of the racks and what they run out of: units, and power and weight
// against what each is allowed. deep is how many parts the tile beside it has at its foot.
function RackTile({ racks, deep, many, unplaced }: { racks: Rack[]; deep: number; many: boolean; unplaced: number }) {
  const { t, locale } = useT();
  const { fullest, heavy, loaded, watts } = runningOut(racks, [4, 3, 3]);
  const most = Math.max(1, ...heavy.map((r) => watts.get(r.id)!));
  const share = (r: Rack) => r.used_u / Math.max(1, r.height_u);
  const fills = [
    { key: "full", n: racks.filter((r) => share(r) >= 0.9).length, colour: "var(--warn-dot)" },
    { key: "half", n: racks.filter((r) => share(r) >= 0.5 && share(r) < 0.9).length, colour: "var(--room)" },
    { key: "some", n: racks.filter((r) => r.used_u > 0 && share(r) < 0.5).length, colour: "color-mix(in oklab, var(--room) 45%, var(--track))" },
    { key: "empty", n: racks.filter((r) => r.used_u === 0).length, colour: "var(--ink-3)" },
  ];
  const free = racks.reduce((a, r) => a + Math.max(0, r.height_u - r.used_u), 0);
  const name = (r: Rack) => (
    <span className="flex min-w-0 items-baseline gap-1.5">
      {many && <span className="max-w-[140px] truncate text-ink-3">{r.room_name}</span>}
      <span className="mono text-ink">{r.name}</span>
    </span>
  );
  return (
    <Tile
      title={t("overview.space.racks")}
      to="/racks"
      figure={formatNumber(locale, racks.length)}
      rows={2 + deep}
      whole={
        racks.length === 0 ? (
          <p className="text-ink-2">{t("overview.no_racks")}</p>
        ) : (
          <>
            {/* A slat for each rack by how full it is, as beside it one for each device by its state. */}
            <Parts fill parts={fills.map((f) => ({ key: f.key, value: f.n, label: t(`overview.space.${f.key}`), colour: f.colour, hollow: f.key === "empty" }))} height={30} grow />
            <ul className={`mt-3 ${legend}`}>
              {fills.map((f) => (
                <li key={f.key} className="flex items-center gap-2 text-ink-2">
                  <Slat colour={f.colour} hollow={f.key === "empty"} />
                  <span className="flex-1">{t(`overview.space.${f.key}`)}</span>
                  <span className="font-medium text-ink tabular-nums">{formatNumber(locale, f.n)}</span>
                </li>
              ))}
              {/* These two are no part of the strip: the place of the swatch stays, so that the words of
                  a column start together. */}
              <li className="flex items-center gap-2 text-ink-2">
                <span className="w-1.5 flex-none" />
                <span className="flex-1">{t("overview.space.free")}</span>
                <span className="font-medium text-ink tabular-nums">{t("overview.space.u", { n: formatNumber(locale, free) })}</span>
              </li>
              <li>
                <Link to="/devices?unplaced=1" className="flex items-center gap-2 text-ink-2 hover:text-ink">
                  <span className="w-1.5 flex-none" />
                  <span className="flex-1">{t("overview.space.unplaced")}</span>
                  <span className="font-medium text-ink tabular-nums">{formatNumber(locale, unplaced)}</span>
                </Link>
              </li>
            </ul>
          </>
        )
      }
    >
      {racks.length > 0 && (
        <>
          {fullest.length > 0 && (
            <Part title={t("overview.fullest")} to="/racks?sort=-units">
              <ul className={bars}>
                {fullest.map((r) => (
                  <li key={r.id} className="contents">
                    <Link to={`/racks/${r.id}`} className={bar}>
                      {name(r)}
                      <Bar share={(100 * r.used_u) / r.height_u} limit={90} hue="room" />
                      <span className="text-right tabular-nums">{t("rack.units", { used: r.used_u, total: r.height_u })}</span>
                    </Link>
                  </li>
                ))}
              </ul>
            </Part>
          )}
          <Ends n={Number(heavy.length > 0) + Number(loaded.length > 0)} deep={deep}>
            {heavy.length > 0 && (
              <Part title={t("overview.heaviest")} to="/racks?sort=-power">
                <ul className={bars}>
                  {heavy.map((r) => {
                    const w = watts.get(r.id)!;
                    const budget = r.power_budget_w;
                    const over = !!budget && w > budget;
                    return (
                      <li key={r.id} className="contents">
                        <Link to={`/racks/${r.id}`} className={bar}>
                          {name(r)}
                          <Bar share={(100 * w) / (budget || most)} hue="watt" over={over} />
                          <span className={`text-right tabular-nums ${over ? "text-bad" : ""}`}>
                            {kwText(locale, w)}
                            {budget ? ` / ${kwText(locale, budget)} kW` : " kW"}
                          </span>
                        </Link>
                      </li>
                    );
                  })}
                </ul>
              </Part>
            )}
            {loaded.length > 0 && (
              <Part title={t("overview.loaded")} to="/racks?sort=-weight">
                <ul className={bars}>
                  {loaded.map((r) => {
                    const over = tooHeavy(r.weight_kg, r.max_weight_kg);
                    return (
                      <li key={r.id} className="contents">
                        <Link to={`/racks/${r.id}`} className={bar}>
                          {name(r)}
                          <Bar share={100 * load(r)} hue="steel" over={over} />
                          <span className={`text-right tabular-nums ${over ? "text-bad" : ""}`} title={r.unweighed > 0 ? t("rack.unweighed", { n: r.unweighed }) : undefined}>{weightText(locale, { kg: r.weight_kg ?? null, unweighed: r.unweighed }, r.max_weight_kg)}</span>
                        </Link>
                      </li>
                    );
                  })}
                </ul>
              </Part>
            )}
          </Ends>
        </>
      )}
    </Tile>
  );
}

// Ends holds the n parts at the foot of the racks' tile, beside the deep parts of the other: a row
// each when they are as many. Two beside one share its row, side by side where the tile is wide enough
// for their bars, and one beside two has both rows.
function Ends({ n, deep, children }: { n: number; deep: number; children: ReactNode }) {
  if (n === deep || n === 0) return children;
  if (n < deep) return <div className="lg:row-span-2">{children}</div>;
  return (
    <div className="@container">
      <div className="@min-[540px]:grid @min-[540px]:grid-cols-2 @min-[540px]:gap-x-8">{children}</div>
    </div>
  );
}

// The rows of a list of bars: name, bar, number, each in a column of its own across the rows. The
// numbers have the width of the widest usual one, so that the bars of the lists under each other end
// on one line too.
const bars = "grid grid-cols-[auto_minmax(48px,1fr)_minmax(88px,auto)] items-center gap-x-3 gap-y-1.5";
const bar = "col-span-3 grid grid-cols-subgrid items-center text-ink-2 hover:text-ink";

// Bar is a share as a row of slats: golden past a limit, and red all along when it is over what is
// allowed.
function Bar({ share, hue, limit, over }: { share: number; hue: "room" | "watt" | "steel"; limit?: number; over?: boolean }) {
  const full = Math.min(100, share);
  const calm = limit === undefined ? full : Math.min(full, limit);
  return (
    <span data-drawing className="track flex h-2.5 w-full" aria-hidden="true">
      <span className="in-grow relative block h-full w-full">
        {full > calm && <span className="absolute inset-y-0 left-0 bg-[var(--warn-dot)]" style={{ width: slat(full) }} />}
        <span className="absolute inset-y-0 left-0" style={{ width: full > calm ? `min(${slat(calm)}, ${slat(full)} - var(--slat))` : slat(calm), background: over ? "var(--bad-dot)" : `var(--${hue})` }} />
      </span>
    </span>
  );
}

// legend is the grid of a tile's list of names and counts: as many columns as the tile has room for, up to three.
const legend = "grid gap-x-6 gap-y-1.5 @min-[320px]:grid-cols-2 @min-[520px]:grid-cols-3";

// Part is a second breakdown in a tile: a line over it, its name (a link when it has a list of
// its own), and what it holds. 12 px between the line and the name, as between any two parts.
function Part({ title, to, children }: { title: string; to?: string; children: ReactNode }) {
  return (
    <div className="@container mt-4 flex flex-col border-t border-line pt-3">
      {to ? (
        <Link to={to} className="group mb-1.5 flex w-fit items-center gap-1 text-ink-3 hover:text-ink">
          {title}
          <ChevronRight size={14} className="transition-transform duration-150 group-hover:translate-x-0.5" />
        </Link>
      ) : (
        <div className="mb-1.5 text-ink-3">{title}</div>
      )}
      {children}
    </div>
  );
}

// Slat is the swatch of a strip's part: one of its slats, an outline where the part is one.
function Slat({ colour, hollow }: { colour: string; hollow?: boolean }) {
  return <span aria-hidden="true" className="h-2.5 w-1.5 flex-none" style={hollow ? { border: `1px solid ${colour}` } : { background: colour }} />;
}

// Tile is one count with what it is made of: the name, the number and the whole of it, and up to
// three parts under that. Each is a row of the page's grid, so that the lines between them run on in
// the tile beside it, whatever each holds; rows is how many both have, and the last part of a tile
// with fewer takes what is left.
function Tile({ title, figure, to, rows, whole, children }: { title: string; figure: ReactNode; to: string; rows: number; whole: ReactNode; children: ReactNode }) {
  return (
    // One column that can be narrower than the bars in it are now: in a window made wide enough for two
    // tiles in a row, they kept this one as wide as the page.
    <section className="panel min-w-0 px-4 pb-4 sm:px-5 lg:grid lg:[grid-row:span_var(--rows)] lg:grid-cols-[minmax(0,1fr)] lg:grid-rows-subgrid" style={{ "--rows": rows } as CSSProperties}>
      <div className="@container flex min-w-0 flex-col">
        {/* Its number is higher than the name of a pane, which stands as far from the top as the others. */}
        <div className="pane-head -mx-4 max-sm:py-3 sm:-mx-5">
          <Link to={to} className="group flex items-center gap-1 hover:text-ink">
            <h2>{title}</h2>
            <ChevronRight size={14} className="text-ink-3 transition-transform duration-150 group-hover:translate-x-0.5" />
          </Link>
          <span className="readout ml-auto text-[20px] leading-7">{figure}</span>
        </div>
        {whole}
      </div>
      {children}
    </section>
  );
}
