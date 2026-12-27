// The front page: how everything is doing in four figures, then the wall of every rack, on which
// what is wrong is seen where it stands; what needs a look, with the faults themselves; power and
// air over the day; and what the installation is made of. Everything leads to the list it counts.
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { ChevronRight } from "lucide-react";
import { useMemo, useRef, useState, type CSSProperties, type ReactNode } from "react";
import { Link, useNavigate, useSearchParams } from "react-router";
import { ask } from "../api/ask";
import { api, call, type S } from "../api/client";
import { Ago } from "../components/Ago";
import { Empty, ErrorNote, PageHead, ProblemLine } from "../components/Bits";
import { Combo, Segmented } from "../components/Fields";
import { can } from "../components/Header";
import { FaultLine, HealthDot } from "../components/Health";
import { useNavigateHere } from "../components/Leave";
import { Blocks, Day, Figure, Parts, Warm } from "../components/Mini";
import { usePointer } from "../components/Chart";
import { Counts } from "../components/Counts";
import { Pulse } from "../components/Pulse";
import { peakOf, PlaceTrend, RackHeat, unread, usePlaceGraph, useRackHeat } from "../components/PlaceTrend";
import { Sk, SkText, useArrive, SkJump } from "../components/Skeleton";
import { TimeBar, useRange } from "../components/TimeBar";
import { useWall, Wall, WallKey } from "../components/Wall";
import { Tickets } from "../components/Tickets";
import { formatNumber, useT } from "../i18n";
import { useAlive } from "../lib/alive";
import { useBreath } from "../lib/breath";
import { nodePaint, nodeStates } from "../lib/cluster";
import { evenly } from "../lib/even";
import { kwText } from "../lib/facts";
import { allCodes, faultLine, faultName, issueLink, ofIssue } from "../lib/health";
import { useHeat } from "../lib/heat";
import { recall, keep } from "../lib/keep";
import { kinds } from "../lib/kinds";
import { useMatch, useWindow } from "../lib/match";
import { queryOf } from "../lib/range";
import { inOrder } from "../lib/text";
import { measures, type Measure } from "../lib/wall";
import { tooHeavy, weightText } from "../lib/weight";
import { Guide } from "./Guide";
import { FirstRoom, Floor } from "./plan/FirstRoom";
import { rackTrouble } from "./plan/paint";
import { everywhere, mayAt, narrow } from "../lib/where";
import { Jump } from "../components/Jump";

// The kinds of issue that have a line of their own among what needs a look, and are not counted twice.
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
// With more racks than this the wall shows one room at a time: all of a large site on one page is
// a texture and not a picture.
const WALL = 120;
// With no more racks than this the wall takes half the width.
const FEW = 10;

export function Overview({ me }: { me: S["Me"] }) {
  const { t, locale } = useT();
  const number = (n: number) => formatNumber(locale, n);
  const o = useQuery(ask.overview());
  const rooms = useQuery(ask.rooms());
  // Every rack with what its devices come to, for the fullest, the heaviest and the warmest: the
  // list of the racks page.
  const racks = useQuery(ask.racksCounted());
  const admin = can(me, "admin");
  // The page is drawn once all it shows has come (or failed), so it comes in one piece: drawn
  // with the counts alone, the rooms filled in under them.
  const settled = (q: { data?: unknown; error: unknown }) => q.data !== undefined || !!q.error;
  const ready = !!o.data && settled(rooms) && settled(racks);
  const columns = useWindow(({ w }) => kindColumns(w));
  // It fades in where its skeleton stood, when it had to wait.
  const arrive = useArrive(ready);
  const panes = useRef<HTMLDivElement>(null);
  if (o.error && !o.data)
    return (
      <>
        <PageHead title={t("overview.title")} />
        <ErrorNote error={o.error} retry={() => o.refetch()} />
      </>
    );
  const d = o.data;
  if (!d || !ready) return <OverviewSkeleton />;

  if (d.devices === 0 && d.racks === 0) {
    return (
      <div className={arrive}>
        <PageHead title={t("overview.title")} />
        {admin && <Guide o={d} />}
        <Begin me={me} rooms={rooms.data?.items ?? []} />
      </div>
    );
  }

  const attention: [number, string, string][] = (
    [
      // How many devices have something wrong, by the worst of it. That one did not answer is such
      // a fault too, so it has no tile of its own.
      [d.health.critical ?? 0, "overview.critical", "/devices?health=critical&sort=name"],
      [d.health.warning ?? 0, "overview.warning", "/devices?health=warning&sort=name"],
      [d.over_budget, "overview.over_budget", "/racks?show=over&sort=-power"],
      [d.over_weight, "overview.over_weight", "/racks?show=heavy&sort=-weight"],
      [d.drift, "overview.drift", "/drift"],
      [d.keys_changed, "overview.keys", "/access/keys"],
      [d.clusters_failing, "overview.clusters_failing", "/clusters"],
      [admin ? d.netboxes_failing : 0, "overview.netboxes_failing", "/import"],
      // Whoever relies on being told has to know that nothing arrives.
      [everywhere(me, "operator") ? d.channels_failing : 0, "overview.channels_failing", "/alerts"],
      // Collection sends these devices nothing until an admin confirms how they are reached.
      [d.reach_unconfirmed, "overview.reach", "/devices?unconfirmed=1"],
      [d.never_collected, "overview.never", "/devices?never=1"],
      [d.nodes_unmatched, "overview.nodes_unmatched", "/clusters?state=unmatched"],
      // Spare parts with fewer than the minimum to keep: to order before one is needed.
      [d.spares_low, "overview.spares_low", "/spares?low=1"],
      // Not a fault, a choice: grey, last, so that a device left off is not forgotten.
      [d.collect_off, "overview.collect_off", "/devices?collect_off=1"],
    ] as [number, string, string][]
  ).filter(([n]) => n > 0);
  // Green says that what collection saw agrees with the records, so it needs something seen:
  // before any device was collected there is nothing to agree, and the line says so in grey.
  // A collection that was tried and failed is said by its own tile: "nothing collected yet" beside
  // it was not so.
  const kindsOfFault = allCodes.filter((c) => (d.issues[c] ?? 0) > 0 && !counted.has(c)).sort((a, b) => (d.issues[b] ?? 0) - (d.issues[a] ?? 0));
  const nothingSeen = d.collected === 0 && d.failing === 0;
  const calm = !nothingSeen && attention.every(([, key]) => key === "overview.collect_off" || key === "overview.nodes_unmatched");

  const rackList = racks.data?.items ?? [];
  const roomList = rooms.data?.items ?? [];
  const roomsError = rooms.data && racks.data ? null : (rooms.error ?? racks.error);
  // Under the first two rows of the two tiles at the foot: power and clusters on one side, power and
  // weight on the other. The first of each stand on one line and so do the second, and the one that
  // has nothing beside it takes what is left.
  // A cluster that has not been read yet has no nodes: its part was a name with nothing under it.
  const nodes = nodeStates.some((s) => (d.nodes[s] ?? 0) > 0);
  const deep = d.devices > 0 && nodes ? 2 : 1;
  // How high what needs a look is, in pixels, which the panes beside it have as much to say for.
  const said = attention.length * 37 + (kindsOfFault.length ? Math.ceil(kindsOfFault.length / columns) * 28 + 17 : 0);
  // A few racks take half the width, and what needs a look stands beside them: across the whole
  // page they left half of it empty.
  const small = !roomsError && rackList.length <= FEW;
  // The example data is removed from the import page, by an admin; the head says it is there and
  // leads to it.
  const hasExample = admin && d.example;

  return (
    <div className={arrive}>
      <PageHead
        title={t("overview.title")}
        live={d.collected > 0 && <Pulse />}
        facts={
          hasExample && (
            // The words wrap under themselves on a phone, not under the dot.
            <span className="flex items-start gap-2">
              <span className="dot dot-info mt-[6px]" />
              <span>
                {t("overview.example")}{" "}
                <Link to="/import" className="whitespace-nowrap underline decoration-line-2 underline-offset-2 hover:decoration-[var(--ink)]">
                  {t("overview.example.remove")}
                </Link>
              </span>
            </span>
          )
        }
      />
      {/* The example has its accounts and its devices: there is nothing to set up in it. */}
      {admin && !hasExample && <Guide o={d} />}
      <Jump of={panes} />
      {/* In a wide window the four panes of the middle stand in one row, and the day of power under them. */}
      <div ref={panes} data-flow className="grid gap-4 lg:grid-cols-2 min-[2440px]:grid-cols-4">
        <Vitals o={d} racks={rackList} />
        {roomsError ? (
          <section className="panel p-5 lg:col-span-full">
            <ErrorNote error={roomsError} retry={() => (rooms.refetch(), racks.refetch())} />
          </section>
        ) : (
          <Halls rooms={roomList} racks={rackList} small={small} />
        )}

        <section className="panel @container flex min-w-0 flex-col">
          {/* The pane's head: its name, and on the same row what to do about it. */}
          <div className="pane-head">
            <h2>{t("overview.attention")}</h2>
            {nothingSeen && admin && (
              <Link to="/access" className="btn btn-sm ml-auto">
                {t("detail.state.access")}
              </Link>
            )}
          </div>
          {calm && (
            <p className="flex items-center gap-2.5 px-4 pb-4 text-ink-2 sm:px-5">
              <span className="dot dot-ok" />
              {t("overview.calm")}
            </p>
          )}
          {/* Before the first collection: grey; the way to give dcimsum its credentials is in
              the head, for an admin, who alone can. */}
          {nothingSeen && (
            <p className="flex items-center gap-2.5 px-4 pb-4 text-ink-2 sm:px-5">
              <span className="dot" />
              {t("overview.nothing_seen")}
            </p>
          )}
          {attention.length > 0 && (
            // A line each: the count, big, and what it counts beside it.
            <ul className="border-t border-line-soft">
              {attention.map(([n, key, to], i) => (
                <li key={key} className="border-b border-line-soft last:border-b-0">
                  {/* The focus ring is drawn inside the line: the pane clips what is outside it. The
                      last line of the pane has the pane's foot in it, so that its tone under the
                      pointer runs to the edge: as far as the head's words, or its button, are
                      from the top. */}
                  <Link to={to} className={`group grid min-h-9 grid-cols-[64px_minmax(0,1fr)_auto] items-center gap-x-3 px-4 pt-1 sm:px-5 hover:bg-[var(--hover)] focus-visible:outline-offset-[-3px] ${i < attention.length - 1 || kindsOfFault.length ? "pb-1" : nothingSeen && admin ? "pb-2.5" : "pb-[15px]"}`}>
                    <span className="flex items-center gap-2.5">
                      {key === "overview.critical" || key === "overview.warning" ? <HealthDot state={key.slice(9)} /> : <span className={`dot ${tone(key)}`} />}
                      <Figure value={n} className="text-[17px] leading-6" />
                    </span>
                    <span className={key === "overview.collect_off" ? "text-ink-3" : "text-ink-2"}>{t(`${key}.tile`)}</span>
                    <ChevronRight size={14} className="text-ink-3 transition-transform duration-150 group-hover:translate-x-0.5" />
                  </Link>
                </li>
              ))}
            </ul>
          )}
          {/* What is wrong, by kind, the most first: a slat for each fault, so that the kinds are
              told by length as well. Each leads to the devices that have it. */}
          {kindsOfFault.length > 0 && (
            // Its foot as far from the edge as the head's words, or its button, are from the top.
            <ul className={`grid gap-x-8 border-t border-line-soft px-4 pt-2 @min-[460px]:grid-cols-2 @min-[760px]:grid-cols-3 sm:px-5 ${nothingSeen && admin ? "pb-[3px]" : "pb-2"}`}>
              {kindsOfFault.map((c) => (
                <li key={c}>
                  <Link to={`/issues?code=${c}&acked=no`} className="grid h-7 grid-cols-[minmax(0,1fr)_fit-content(88px)_auto] items-center gap-x-3 text-ink-2 hover:text-ink">
                    <span className="truncate">{faultName(t, c)}</span>
                    <span data-drawing aria-hidden="true" className="flex h-2.5 justify-end gap-[2px] overflow-hidden">
                      {Array.from({ length: Math.min(18, d.issues[c] ?? 0) }, (_, i) => (
                        <span key={i} className="h-full w-[3px] flex-none bg-[var(--ink-2)]" />
                      ))}
                    </span>
                    <span className="min-w-4 text-right font-medium text-ink tabular-nums">{number(d.issues[c] ?? 0)}</span>
                  </Link>
                </li>
              ))}
            </ul>
          )}
        </section>
        <OpenIssues me={me} wide={small} failed={d.by_status.failed ?? 0} room={said} />

        <DayOfPower rooms={roomList} racks={rackList} />

        {/* Side by side they share their rows; one under the other each is as high as it is. */}
        <div data-flow className="grid min-w-0 gap-4 max-lg:order-1 lg:col-span-2 lg:grid-cols-2 lg:gap-y-0">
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
          <RackTile racks={rackList} deep={deep} many={roomList.length > 1} unplaced={d.unplaced} room={said} />
        </div>
      </div>
    </div>
  );
}

// Vitals is how everything is doing in four figures, each with its picture: how many devices and
// what state they are in, what they draw with the day behind it, the warmest air with the limits
// on its scale, and the units that are taken.
function Vitals({ o, racks }: { o: S["Overview"]; racks: Rack[] }) {
  const { t, locale } = useT();
  const limits = useHeat();
  const day = usePlaceGraph({}, 24).data;
  // The warmest air of the racks, with the rack it is in; a device in no rack that is warmer still
  // is named itself. The racks alone said nothing was read while a loose server read 24.8 °C.
  const at = racks.reduce<Rack | null>((a, r) => (r.stats?.inlet_max_c != null && (a === null || r.stats.inlet_max_c > a.stats!.inlet_max_c!) ? r : a), null);
  const loose = o.inlet_max_c != null && (at?.stats?.inlet_max_c == null || o.inlet_max_c > at.stats.inlet_max_c);
  const hottest = loose ? o.inlet_max_c : at?.stats?.inlet_max_c;
  const hotName = loose ? o.inlet_max_device : at?.name;
  const top = day ? peakOf(day) : 0;
  // What PDUs measure is power as well, where no BMC says any.
  const powered = o.power_read > 0 || o.power_metered > 0;
  const share = o.units_total ? (100 * o.units_used) / o.units_total : 0;
  const ill = (o.health.critical ?? 0) + (o.health.warning ?? 0);
  return (
    <section className="panel @container overflow-hidden lg:col-span-full">
      <ul data-flow className={`-mr-px -mb-px grid ${evenly(4).grid}`}>
        <Vital to="/devices" label={t("overview.devices")} more={ill > 0 ? t("overview.ill", { n: ill }) : undefined} figure={<Figure value={o.devices} className={HERO} />}>
          <Parts
            height={28}
            parts={[
              { key: "critical", value: o.health.critical ?? 0, label: t("health.critical"), colour: "var(--bad-dot)" },
              { key: "warning", value: o.health.warning ?? 0, label: t("health.warning"), colour: "var(--warn-dot)" },
              { key: "ok", value: o.health.ok ?? 0, label: t("health.ok"), colour: "var(--fine)" },
              { key: "unknown", value: o.health.unknown ?? 0, label: t("health.unknown"), colour: "var(--ink-3)", hollow: true },
            ]}
          />
        </Vital>
        <Vital to="/racks?sort=-power" label={t("place.power")} more={top > 0 ? t("place.top", { kw: kwText(locale, top) }) : undefined} figure={powered ? <Figure value={o.watts / 1000} unit="kW" digits={o.watts < 1000 ? 2 : 1} className={HERO} /> : <None />}>
          {!powered && !top && <Unread />}
          {day && (powered || top > 0) && <Day values={day.watts} form="columns" hue="watt" height={28} />}
        </Vital>
        <Vital to={loose ? "/devices?sort=-inlet" : "/racks?sort=-inlet"} label={t("place.inlet")} more={hotName || undefined} figure={hottest != null ? <Figure value={hottest} unit="°C" digits={1} className={HERO} /> : <None />}>
          {hottest == null && <Unread />}
          {hottest != null && (
            <div className="-mt-3 -mb-4">
              <Warm value={hottest} warmth={{ low: 15, warm: limits.warm, hot: limits.hot }} text={(v) => `${v}°`} />
            </div>
          )}
        </Vital>
        <Vital to="/racks?sort=-units" label={t("overview.space")} more={o.units_total ? t("overview.units", { used: o.units_used, total: o.units_total }) : undefined} figure={o.units_total ? <Figure value={Math.round(share)} unit="%" className={HERO} /> : <None />}>
          {o.units_total > 0 && <Blocks share={share} limit={90} rows={3} />}
        </Vital>
      </ul>
    </section>
  );
}

// The figures of the top of the page: the largest there are, a little smaller on a phone.
const HERO = "text-[26px] sm:text-[38px] sm:leading-[46px]";

// None is a figure that is not there: a dash on the line of the figures beside it. Those stand in a box
// with a quarter of their height over and under them, where the digits turn: without one as high the
// dash was some pixels higher than they are.
const None = () => (
  <span className={`readout inline-flex items-baseline leading-8 text-ink-3 ${HERO}`}>
    <span className="py-[0.25em] leading-none">-</span>
  </span>
);

// Unread stands where the picture of a figure would be, as high as one.
function Unread() {
  const { t } = useT();
  return <span className="flex h-7 items-center text-ink-3">{t("overview.unread")}</span>;
}

function Vital({ to, label, more, figure, children }: { to: string; label: string; more?: string; figure: ReactNode; children: ReactNode }) {
  return (
    <li className="border-r border-b border-line-soft">
      <Link to={to} className="flex h-full min-h-[148px] flex-col px-4 pt-4 pb-5 hover:bg-[var(--hover)] focus-visible:outline-offset-[-3px] sm:px-5">
        <span className="flex flex-wrap items-baseline gap-x-3 text-ink-2">
          {label}
          {more && <span className="ml-auto truncate text-ink-3 max-sm:hidden">{more}</span>}
        </span>
        <span className="mt-1 block">{figure}</span>
        <span className="mt-auto block pt-3">{children}</span>
      </Link>
    </li>
  );
}

// Halls is the wall of racks with the ways to look at it. What was looked at last is kept.
function Halls({ rooms, racks, small }: { rooms: S["Room"][]; racks: Rack[]; small: boolean }) {
  const { t } = useT();
  const [by, setByState] = useState<Measure>(() => measures.find((m) => m === recall("wall")) ?? "health");
  const setBy = (m: Measure) => {
    setByState(m);
    keep("wall", m);
  };
  const withRacks = rooms.filter((r) => racks.some((k) => k.room_id === r.id));
  const one = racks.length > WALL && withRacks.length > 1;
  // One room at a time on a large site: the one with the worst in it first.
  const worst = useMemo(() => {
    const bad = (id: number) => racks.filter((r) => r.room_id === id).reduce((a, r) => a + (rackTrouble(r) === "critical" ? 100 : rackTrouble(r) ? 1 : 0), 0);
    return [...withRacks].sort((a, b) => bad(b.id) - bad(a.id))[0]?.id ?? 0;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [racks, rooms]);
  const [picked, setPicked] = useState(0);
  const room = one ? (withRacks.some((r) => r.id === picked) ? picked : worst) : 0;
  const wall = useWall(room || undefined, racks.length > 0);
  const devices = wall.data?.items ?? [];
  return (
    <section className={`panel min-w-0 max-lg:order-1 ${small ? "" : "lg:col-span-full"}`}>
      <div className="pane-head flex-wrap gap-x-6 gap-y-2 max-sm:pt-3 sm:gap-y-1 sm:py-3">
        <h2>{t("overview.rooms")}</h2>
        {racks.length > 0 && (
          <>
            {one && (
              <span className="w-[200px]">
                <Combo value={room} onChange={setPicked} options={withRacks.map((r) => ({ value: r.id, label: r.name, text: r.name, hint: t("overview.room_racks", { n: r.racks }) }))} />
              </span>
            )}
            <Segmented<Measure> value={by} onChange={setBy} label={t("wall.by")} options={measures.map((m) => ({ value: m, label: t(`wall.${m}`) }))} />
            {/* In half the width it has a line of its own, from the left as the name over it. */}
            <span className={small ? "" : "sm:ml-auto"}>
              <WallKey by={by} devices={devices} room={room || undefined} others={racks.some((r) => r.taken?.length && (!room || r.room_id === room))} />
            </span>
          </>
        )}
      </div>
      <div className="px-4 pt-1 pb-4 max-sm:pb-[18px] sm:px-5">
        {wall.error && !wall.data ? (
          <ErrorNote error={wall.error} retry={() => wall.refetch()} />
        ) : rooms.length === 0 ? (
          <p className="text-ink-2">{t("overview.no_rooms")}</p>
        ) : racks.length === 0 ? (
          <p className="text-ink-2">{t("overview.no_racks")}</p>
        ) : (
          <Wall rooms={room ? rooms.filter((r) => r.id === room) : rooms} racks={racks} devices={devices} by={by} />
        )}
      </div>
    </section>
  );
}

// OpenIssues is the faults nobody has said they know of, the worst first: what to do next, without
// going through the list of devices to it. Beside the other pane it has as many lines as that one
// leaves room for, in pixels: with fewer its foot was empty while its head said that there are more.
function OpenIssues({ me, wide, failed, room }: { me: S["Me"]; wide: boolean; failed: number; room: number }) {
  const ctx = useT();
  const { t } = ctx;
  const beside = useMatch("(min-width: 1024px)") && !wide;
  const shown = beside ? Math.min(20, Math.max(5, Math.floor(room / 37))) : 9;
  const q = useQuery({ queryKey: ["issues", { front: shown }], queryFn: () => call(api.GET("/issues", { params: { query: { acked: "no", limit: shown } } })), placeholderData: keepPreviousData });
  const items = q.data?.items ?? [];
  // After the wall, which has the same ones where they stand.
  const breathing = useBreath(items.filter((i) => i.level === "critical").map((i) => i.id), 1);
  const list = useRef<HTMLUListElement>(null);
  useAlive(list, q.data, `${q.isPlaceholderData} ${shown}`);
  const rest = (q.data?.total ?? 0) - items.length;
  const ticketed = items.some((i) => i.tickets.length > 0);
  return (
    <section className={`panel flex min-w-0 flex-col ${wide ? "lg:col-span-2" : ""}`}>
      <div className="pane-head">
        <Link to="/issues?acked=no" className="group flex items-center gap-1 hover:text-ink">
          <h2>{t("overview.issues")}</h2>
          <ChevronRight size={14} className="text-ink-3 transition-transform duration-150 group-hover:translate-x-0.5" />
        </Link>
        {rest > 0 && <span className="ml-auto text-ink-3">{t("overview.issues.more", { n: rest })}</span>}
      </div>
      {q.error && !q.data ? (
        <div className="px-4 pb-4 sm:px-5">
          <ErrorNote error={q.error} retry={() => q.refetch()} />
        </div>
      ) : items.length === 0 ? (
        q.data && (
          // Beside a pane of several lines it is as high as that one is: the words stand in the middle of
          // it, where at its top they left the rest of it empty.
          <p className={`flex flex-wrap gap-x-4 px-4 pb-4 text-ink-2 sm:px-5 ${beside && room > 74 ? "flex-1 content-center justify-center" : ""}`}>
            {t("overview.issues.none")}
            {/* A device marked failed is critical without a fault that was found: the pane beside
                this one counted it, and here nothing was said to be wrong. */}
            {failed > 0 && (
              <Link to="/devices?status=failed" className="underline decoration-line-2 underline-offset-2 hover:decoration-[var(--ink)]">
                {t("overview.issues.failed", { n: failed })}
              </Link>
            )}
          </p>
        )
      ) : (
        // The names take the width of the longest, so that the fault has what is left of the row. The
        // rows reach out to the pane's edges: a padding of their own would be taken off the columns.
        <ul ref={list} className={`grid gap-x-3 border-t border-line-soft px-4 sm:px-5 ${ticketed ? "grid-cols-[8px_minmax(0,1fr)_auto] sm:grid-cols-[8px_fit-content(190px)_minmax(0,1fr)_auto_auto]" : "grid-cols-[8px_minmax(0,1fr)_auto] sm:grid-cols-[8px_fit-content(190px)_minmax(0,1fr)_auto]"}`}>
          {items.map((i, n) => (
            <li key={i.id} data-row={i.id} className="col-span-full -mx-4 grid grid-cols-subgrid border-b border-line-soft px-4 last:border-b-0 sm:-mx-5 sm:px-5">
              {/* The last row has the pane's foot in it, so that its tone under the pointer runs to
                  the edge: 4 px short of it, it was a second line beside the pane's. Beside the other
                  pane with fewer rows than it has room for, the list ends above the foot, and the
                  last row is as high as the others: taller, its tone ended 4 px past the line of
                  the other pane's row beside it. */}
              {/* The whole row leads to the issue, by a link that lies over it: its ticket, which leads
                  elsewhere, lies over that one and not in it. */}
              <div className={`relative col-span-full -mx-4 grid grid-cols-subgrid items-center px-4 sm:-mx-5 sm:px-5 hover:bg-[var(--hover)] ${n < items.length - 1 || (beside && items.length < shown) ? "min-h-9 py-1.5" : "min-h-10 pt-1.5 pb-2.5 max-sm:pb-3.5"}`}>
                <Link to={issueLink(i, me)} aria-label={`${ofIssue(i)}, ${faultLine(t, ctx.locale, i)}`} className="absolute inset-0 focus-visible:outline-offset-[-3px]" />
                <HealthDot state={i.level} breathes={breathing.has(i.id)} />
                <span className="min-w-0 truncate sm:pr-4">
                  {/* A fault of a rack names the rack alone; a device's has its rack beside it. */}
                  <span className={`font-medium ${!i.device_id && i.rack_id ? "mono" : ""}`}>{ofIssue(i)}</span>
                  {/* Where to walk to, beside the name. */}
                  {i.device_id > 0 && i.rack_name && (
                    <span className="mono ml-2 text-xs text-ink-3">
                      {i.rack_name}
                      {i.position_u != null && ` U${i.position_u}`}
                    </span>
                  )}
                </span>
                {/* Beside the other pane a row has one line, so that the lines of both run on: what is
                    cut there is in the hint and on the device's page. */}
                <span title={faultLine(t, ctx.locale, i)} className="min-w-0 max-sm:order-last max-sm:col-span-2 max-sm:col-start-2">
                  <FaultLine fault={i} />
                </span>
                {ticketed && (
                  <span className="min-w-0 max-sm:order-last max-sm:col-span-2 max-sm:col-start-2">
                    <Tickets list={i.tickets} short className="relative z-[1]" />
                  </span>
                )}
                {/* At the pane's edge, under what its head has there: from the left each ended at a place of
                    its own. */}
                <span className="text-right text-ink-3"><Ago at={i.opened_at} /></span>
              </div>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

// How far back the front page goes: by the hour, as all of a site is added up.
const days = ["24", "168", "720", "2160", "4320"] as const;

// DayOfPower is the last day of everything or of one room, or any other time: the power in columns,
// beside it the air at each rack as a strip, so that the place and the hour it got warm are read off
// together, and under both when issues began.
function DayOfPower({ rooms, racks }: { rooms: S["Room"][]; racks: Rack[] }) {
  const { t, locale } = useT();
  const [params, setParams] = useSearchParams();
  const ranged = useRange();
  const led = useRef(false);
  const withRacks = rooms.filter((r) => racks.some((k) => k.room_id === r.id));
  const room = withRacks.find((r) => r.id === Number(params.get("room")))?.id;
  const many = rooms.length > 1 && !room;
  const heat = useRackHeat(racks, many, ranged, room);
  const place = useMemo(() => (room ? { room } : {}), [room]);
  const read = usePlaceGraph(place, queryOf(ranged.range));
  const g = read.data;
  const failed = unread(read);
  // The pane is there once anything was read, whatever time is looked at.
  const ever = usePlaceGraph({}, 24).data?.watts.some((w) => w !== null) || heat.g?.racks.length || g?.watts.some((w) => w !== null);
  if (!failed && (!g || !ever)) return null;
  const top = g ? peakOf(g) : 0;
  return (
    <section
      id="trend"
      // Where the list of racks leads: this comes long after the page itself.
      ref={(el) => {
        if (el && location.hash === "#trend" && !led.current) {
          led.current = true;
          el.scrollIntoView({ block: "start" });
        }
      }}
      className="panel scroll-mt-16 max-lg:order-1 lg:col-span-full min-[2440px]:order-1"
    >
      <div className="pane-head flex-wrap gap-x-5 gap-y-1.5 max-sm:pt-[14px] sm:pt-[13px] sm:pb-[11px]">
        {/* On one line of writing: they are of two sizes, and one is in a field. */}
        <div className="flex flex-wrap items-baseline gap-x-5 gap-y-1.5">
          <h2>{t("place.title")}</h2>
          {withRacks.length > 1 && (
            <Combo
              // Without a frame, as the choices beside it: framed it was higher than they are, and the
              // name of this pane stood lower than the names of the others.
              className="h-[26px] w-auto max-w-[220px] border-transparent bg-transparent px-2 -mx-2 hover:bg-[var(--hover)]"
              label={t("devices.filter.room")}
              value={room ?? 0}
              onChange={(v) =>
                setParams(
                  (p) => {
                    const n = new URLSearchParams(p);
                    if (v) n.set("room", String(v));
                    else n.delete("room");
                    return n;
                  },
                  { replace: true, preventScrollReset: true },
                )
              }
              options={[{ value: 0, label: t("place.everywhere") }, ...withRacks.map((r) => ({ value: r.id, label: r.name, text: r.name }))]}
            />
          )}
          {top > 0 && <span className="text-ink-3">{t("place.top", { kw: kwText(locale, top) })}</span>}
        </div>
        <div className="sm:ml-auto">
          <TimeBar ranged={ranged} options={days} compare />
        </div>
      </div>
      {failed ? (
        <ErrorNote bare error={failed.error} retry={() => failed.refetch()} />
      ) : (
        <div className="px-4 pt-1 pb-5 sm:px-5">
          {/* With no rack's air read (devices in no rack only), the warmest air of all of them stands
              there instead: the strips of racks left half the pane empty. */}
          <PlaceTrend place={place} ranged={ranged} height={heat.height} beside={heat.g && heat.rows.length === 0 ? undefined : (p) => <RackHeat heat={heat} ranged={ranged} {...p} />} />
          <Began room={room} ranged={ranged} />
        </div>
      )}
    </section>
  );
}

// Began is how many issues began in each hour of that time: a night in which twenty began at once is
// seen without opening the list. A column leads to its issues.
function Began({ room, ranged }: { room?: number; ranged: ReturnType<typeof useRange> }) {
  const { t, locale } = useT();
  const go = useNavigate();
  const [at, setAt] = usePointer(ranged.key);
  const { fit: _, ...query } = queryOf(ranged.range);
  const read = useQuery({
    queryKey: ["issues", "graph", query, room ?? 0],
    queryFn: () => call(api.GET("/issues/graph", { params: { query: { ...query, room } } })),
    placeholderData: keepPreviousData,
  });
  const g = read.data;
  if (!g)
    return unread(read) ? (
      <div className="mt-5 flex flex-col gap-2">
        <span className="text-ink-3">{t("issues.began")}</span>
        <ProblemLine error={read.error} />
      </div>
    ) : null;
  const parts = [
    { key: "critical", label: t("health.critical"), values: g.critical, colour: "var(--bad-dot)" },
    { key: "warning", label: t("health.warning"), values: g.warning, colour: "var(--warn-dot)" },
  ];
  const all = [...g.critical, ...g.warning].reduce((a, b) => a + b, 0);
  return (
    <div className="mt-5">
      <div className="mb-2 flex min-h-5 flex-wrap items-center gap-x-4 gap-y-1">
        <span className="text-ink-3">{t("issues.began")}</span>
        {all > 0 ? <Counts.Names parts={parts} at={at} format={(v) => formatNumber(locale, v)} /> : <span className="text-ink-2">{t("issues.began.none")}</span>}
      </div>
      {all > 0 && (
        <Counts title={t("issues.began")} frame={{ from: new Date(g.from).getTime(), step: g.step, count: g.count }} parts={parts} height={104} at={at} onAt={setAt} onSpan={ranged.onSpan} onBack={ranged.onBack}
          onStep={(from, to) => void go(`/issues?state=all&from=${from}&to=${Math.min(to, Date.now())}${room ? `&room=${room}` : ""}`)} />
      )}
    </div>
  );
}

// load is how much of the weight it may carry a rack has.
const load = (r: Rack) => (r.weight_kg ?? 0) / r.max_weight_kg!;

// ranked is how many racks each of the three lists has, the fullest first: four, three and three, and where the four panes
// stand in one row as many as what needs a look (room) is high for. The parts of the two tiles share their rows, so a
// list is as long as what is beside it as well. A row is 26 px, a part 55 with its line and its name; the first part
// is a strip with its legend, and so are the kinds of devices beside the first list.
export function ranked(w: number, room: number, deep: number): [number, number, number] {
  if (w < 2440) return [4, 3, 3];
  // In how many lines the legends stand: the states of the devices, and their kinds.
  const lines = w >= 2840 ? [2, 3] : [3, 5];
  const first = 30 + 12 + 26 * lines[0]! - 6;
  let [a, b, c] = [Math.round((22 + 12 + 26 * lines[1]!) / 26), 3, 3];
  const part = (n: number) => 55 + 26 * n - 6;
  const high = () => 16 + first + part(a) + part(b) + (deep > 1 ? part(c) : 0);
  // One row more in turn, while there is room for it: beside each, one strip of the devices gets as much higher.
  for (let turn = 0; high() + 26 <= room && turn < 40; turn++) {
    const at = turn % (deep > 1 ? 3 : 2);
    if (at === 0) a++;
    else if (deep > 1) [b, c] = at === 1 ? [b + 1, c] : [b, c + 1];
    else [b, c] = [b + 1, c + 1];
  }
  return [a, b, c];
}
// kindColumns is in how many columns the kinds of faults stand in their pane, in a window so wide: by the pane's own width,
// as the styles have it (app.css, the grid under "overview.attention").
const kindColumns = (w: number) => {
  const page = Math.min(w, 3200) - (w >= 1920 ? 64 : w >= 1024 ? 48 : 32);
  const pane = (w >= 2440 ? (page - 48) / 4 : w >= 1024 ? (page - 16) / 2 : page) - 2;
  return pane >= 760 ? 3 : pane >= 460 ? 2 : 1;
};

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
// Beside what needs a look, in a wide window, its lists go on for as many racks as leave no hole in it (room, in pixels).
function RackTile({ racks, deep, many, unplaced, room }: { racks: Rack[]; deep: number; many: boolean; unplaced: number; room: number }) {
  const { t, locale } = useT();
  const lengths = useWindow(({ w }) => ranked(w, room, deep).join());
  const { fullest, heavy, loaded, watts } = runningOut(racks, lengths.split(",").map(Number));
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
      <span className="in-grow flex h-full w-full">
        <span className="block h-full" style={{ width: `${calm}%`, background: over ? "var(--bad-dot)" : `var(--${hue})` }} />
        {full > calm && <span className="block h-full bg-[var(--warn-dot)]" style={{ width: `${full - calm}%` }} />}
      </span>
    </span>
  );
}

// OverviewSkeleton is the front page while it waits: its title, and the panes in their places,
// their headings already in words (they are known), blocks for what is counted.
function OverviewSkeleton() {
  const { t } = useT();
  return (
    <div role="status" aria-live="polite">
      <span className="sr-only">{t("loading")}</span>
      <PageHead title={t("overview.title")} />
      <SkJump />
      <div className="grid gap-4 lg:grid-cols-2 min-[2440px]:grid-cols-4">
        {/* The four figures, each with its picture under it. */}
        <section className="panel @container overflow-hidden lg:col-span-full">
          <ul className={`-mr-px -mb-px grid ${evenly(4).grid}`}>
            {[t("overview.devices"), t("place.power"), t("place.inlet"), t("overview.space")].map((label) => (
              <li key={label} className="border-r border-b border-line-soft">
                <div className="flex h-full min-h-[148px] flex-col px-4 pt-4 pb-5 text-ink-2 sm:px-5">
                  {label}
                  <span className="mt-1 flex h-8 items-center sm:h-[46px]">
                    <Sk w={96} h={28} />
                  </span>
                  <span className="mt-auto pt-3">
                    <Sk h={28} />
                  </span>
                </div>
              </li>
            ))}
          </ul>
        </section>
        {/* The wall: racks side by side. */}
        <section className="panel max-lg:order-1 lg:col-span-full">
          <div className="pane-head">
            <h2>{t("overview.rooms")}</h2>
          </div>
          <div className="flex gap-1.5 overflow-hidden px-4 pt-[34px] pb-5 sm:px-5">
            {Array.from({ length: 20 }, (_, i) => (
              <Sk key={i} h={252} className="min-w-6 flex-1" />
            ))}
          </div>
        </section>
        {/* What needs a look, and the faults themselves. */}
        {[t("overview.attention"), t("overview.issues")].map((title) => (
          <section key={title} className="panel">
            <div className="pane-head">
              <h2>{title}</h2>
            </div>
            <ul className="border-t border-line-soft">
              {[140, 120, 160, 110, 150].map((w, i) => (
                <li key={i} className="flex h-[37px] items-center gap-4 border-b border-line-soft px-4 last:border-b-0 sm:px-5">
                  <Sk w={28} h={18} />
                  <SkText w={w} />
                </li>
              ))}
            </ul>
          </section>
        ))}
      </div>
    </div>
  );
}

// tone is the light of a kind of attention: red what failed, amber what waits on someone, blue what
// has not happened yet, grey what was chosen.
const tone = (key: string) =>
  key === "overview.collect_off" ? "" : key === "overview.never" || key === "overview.nodes_unmatched" ? "dot-info" : ["overview.drift", "overview.over_budget", "overview.over_weight", "overview.reach", "overview.keys", "overview.spares_low"].includes(key) ? "dot-warn" : "dot-bad";

type Rack = S["Rack"];

// Begin is the overview with nothing in it yet: the first room is made right here, or begun with
// the devices; a room that has no rack is drawn, with the way to its racks.
function Begin({ me, rooms }: { me: S["Me"]; rooms: S["Room"][] }) {
  const { t } = useT();
  const nav = useNavigateHere();
  const sites = useQuery({ queryKey: ["sites"], queryFn: () => call(api.GET("/sites")) });
  const room = rooms[0];
  // Somebody who is given places and has none yet, or none with anything in it.
  if (narrow(me) && !room)
    return (
      <div className="panel">
        <Empty
          of="people"
          title={
            <>
              <p className="mb-1.5 font-medium text-ink">{t("where.empty")}</p>
              <p>{t("where.empty.body")}</p>
            </>
          }
        />
      </div>
    );
  if (!everywhere(me, "operator"))
    return (
      <div className="panel">
        <Empty
          of="plan"
          title={t("overview.empty.title")}
          action={
            room && mayAt(me, "operator", { room_id: room.id }) ? (
              <Link to={`/plan/${room.id}?edit=1`} className="btn">
                {t("racks.to_plan")}
              </Link>
            ) : undefined
          }
        />
      </div>
    );
  const ways = (
    <div className="flex flex-wrap gap-3">
      {can(me, "admin") && (
        <Link to="/devices/find" className="btn">
          {t("overview.empty.find")}
        </Link>
      )}
      <Link to="/import" className="btn">
        {t("overview.empty.import")}
      </Link>
    </div>
  );
  if (!room) {
    if (!sites.data) return <ErrorNote error={sites.error} retry={() => sites.refetch()} />;
    return (
      <FirstRoom
        sites={sites.data.items}
        onMade={(id) => nav(`/plan/${id}?edit=1`)}
        also={
          <>
            <p className="mb-2.5 text-ink-2">{t("overview.empty.devices")}</p>
            {ways}
          </>
        }
      />
    );
  }
  return (
    <div className="panel grid overflow-hidden lg:grid-cols-[minmax(0,1.25fr)_minmax(340px,1fr)]">
      <div className="flex items-center border-b border-line bg-[var(--desk)] px-6 py-6 lg:border-r lg:border-b-0">
        <div className="h-[150px] w-full sm:h-[300px]">
          <Floor room={room} racks={[]} height="100%" />
        </div>
      </div>
      <div className="flex flex-col items-start justify-center gap-3 px-6 py-6">
        <h2>{t("overview.empty.racks", { room: room.name })}</h2>
        <p className="text-ink-2">{t("overview.empty.body")}</p>
        <div className="mt-2 flex flex-wrap gap-3">
          <Link to={`/plan/${room.id}?edit=1`} className="btn btn-primary">
            {t("overview.empty.plan")}
          </Link>
          {ways}
        </div>
      </div>
    </div>
  );
}

// legend is the grid of a tile's list of names and counts: as many columns as the tile has room for, up to three. Where the
// four panes stand in one row the narrow ones have the height for two.
const legend = "grid gap-x-6 gap-y-1.5 @min-[320px]:grid-cols-2 max-[2440px]:@min-[520px]:grid-cols-3 @min-[640px]:grid-cols-3";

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
