// The front page: what needs a look first, then the counts that describe the installation, then
// the rooms. Everything is a link to the list it counts.
import { useQuery } from "@tanstack/react-query";
import { ChevronRight } from "lucide-react";
import type { ReactNode } from "react";
import { Link } from "react-router";
import { api, call, type S } from "../api/client";
import { ErrorNote, Level, PageHead, StatusDot } from "../components/Bits";
import { can } from "../components/Header";
import { HealthDot } from "../components/Health";
import { TrendPanel } from "../components/PlaceTrend";
import { Sk, SkText, useArrive } from "../components/Skeleton";
import { formatNumber, useT } from "../i18n";
import { codes, faultName } from "../lib/health";
import { inOrder } from "../lib/text";
import { rackTrouble } from "./plan/paint";

const statuses = ["planned", "staged", "active", "decommissioning", "failed", "offline"] as const;
const kinds = ["server", "switch", "storage", "pdu", "patch_panel", "other"] as const;
// Each kind of device takes a step of the ice blue, the commonest the strongest; what is not one of
// the named kinds is grey. Steps of one colour, so a kind is never read as a status.
const kindPaint: Record<(typeof kinds)[number], string> = {
  server: "bg-[var(--data-1)]",
  switch: "bg-[var(--data-2)]",
  storage: "bg-[var(--data-3)]",
  pdu: "bg-[var(--data-4)]",
  patch_panel: "bg-[var(--data-5)]",
  other: "bg-[var(--off-dot)]",
};
// The fill of each status in the bar: the same colour as its light.
const fill: Record<string, string> = {
  planned: "bg-[repeating-linear-gradient(135deg,var(--ink-3)_0_1.5px,transparent_1.5px_4px)]",
  staged: "bg-[var(--teal-dot)]",
  active: "bg-[var(--ok-dot)]",
  decommissioning: "bg-[var(--warn-dot)]",
  failed: "bg-[var(--bad-dot)]",
  offline: "bg-[var(--off-dot)]",
};

export function Overview({ me }: { me: S["Me"] }) {
  const { t, locale } = useT();
  const number = (n: number) => formatNumber(locale, n);
  const o = useQuery({ queryKey: ["overview"], queryFn: () => call(api.GET("/overview")) });
  const rooms = useQuery({ queryKey: ["rooms"], queryFn: () => call(api.GET("/rooms")) });
  // Every rack, for the fullest ones and each room's fill: one list, already kept for the plan.
  const racks = useQuery({ queryKey: ["racks"], queryFn: () => call(api.GET("/racks")) });
  // What is left of the example data, which only an admin can see (and remove).
  const admin = can(me, "admin");
  const example = useQuery({ queryKey: ["example"], queryFn: () => call(api.GET("/example")), enabled: admin, retry: false });
  // The page is drawn once all it shows has come (or failed), so it comes in one piece: drawn
  // with the counts alone, the rooms filled in under them, and the line about the example data
  // pushed the page down when it came.
  const settled = (q: { data?: unknown; error: unknown }) => q.data !== undefined || !!q.error;
  const ready = !!o.data && settled(rooms) && settled(racks) && !(admin && example.isPending);
  // It fades in where its skeleton stood, when it had to wait.
  const arrive = useArrive(ready);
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
        {/* 20 px in, as every pane: the words on the left, the first room still to draw on the right. */}
        <div className="panel grid items-center gap-8 p-5 md:grid-cols-[minmax(0,1fr)_minmax(0,380px)]">
          <div className="flex flex-col items-start gap-3">
            <h2>{t("overview.empty.title")}</h2>
            <p className="max-w-[60ch] text-ink-2">{t("overview.empty.body")}</p>
            {can(me, "operator") && (
              <div className="mt-2 flex flex-wrap gap-2">
                <Link to="/plan" className="btn btn-primary">
                  {t("overview.empty.plan")}
                </Link>
                {can(me, "admin") && (
                  <Link to="/devices/find" className="btn">
                    {t("overview.empty.find")}
                  </Link>
                )}
                <Link to="/import" className="btn">
                  {t("overview.empty.import")}
                </Link>
              </div>
            )}
          </div>
          <EmptyRoom />
        </div>
      </div>
    );
  }

  const attention: [number, string, string][] = (
    [
      // How many devices have something wrong, by the worst of it. That one did not answer is such
      // a fault too, so it has no tile of its own.
      [d.health.critical ?? 0, "overview.critical", "/devices?health=critical&sort=name"],
      [d.health.warning ?? 0, "overview.warning", "/devices?health=warning&sort=name"],
      [d.drift, "overview.drift", "/drift"],
      [d.keys_changed, "overview.keys", "/access/keys"],
      // Collection sends these devices nothing until an admin confirms how they are reached.
      [d.reach_unconfirmed, "overview.reach", "/devices?unconfirmed=1"],
      [d.never_collected, "overview.never", "/devices?never=1"],
      // Not a fault, a choice: grey, last, so that a device left off is not forgotten.
      [d.collect_off, "overview.collect_off", "/devices?collect_off=1"],
    ] as [number, string, string][]
  ).filter(([n]) => n > 0);
  // Green says that what collection saw agrees with the records, so it needs something seen:
  // before any device was collected there is nothing to agree, and the line says so in grey.
  // A collection that was tried and failed is said by its own tile: "nothing collected yet" beside
  // it was not so.
  const kindsOfFault = codes.filter((c) => (d.issues[c] ?? 0) > 0);
  const nothingSeen = d.collected === 0 && d.failing === 0;
  const calm = !nothingSeen && attention.every(([, key]) => key === "overview.collect_off");

  const rackList = racks.data?.items ?? [];
  const fullest = rackList
    .filter((r) => r.height_u > 0 && r.used_u > 0)
    .sort((a, b) => b.used_u / b.height_u - a.used_u / a.height_u || inOrder(a.name, b.name))
    .slice(0, 5);
  const roomUnits = new Map<number, { used: number; total: number }>();
  for (const r of rackList) {
    const u = roomUnits.get(r.room_id) ?? { used: 0, total: 0 };
    roomUnits.set(r.room_id, { used: u.used + r.used_u, total: u.total + r.height_u });
  }
  // The rooms, with their racks drawn, come first. A site of many rooms has a page of them, so
  // there the counts come first and the rooms after, a line each.
  const manyRooms = (rooms.data?.items.length ?? 0) > 1;
  const many = (rooms.data?.items.length ?? 0) > 6;
  const roomsError = rooms.data && racks.data ? null : (rooms.error ?? racks.error);
  const hall = (
    <Hall rooms={rooms.data?.items} racks={rackList} racksReady={racks.isSuccess} error={roomsError} retry={() => (rooms.refetch(), racks.refetch())} roomUnits={roomUnits} short={many} />
  );
  // The example data is removed from the import page; the head says it is there and leads to it.
  const hasExample = Object.keys(example.data?.counts ?? {}).length > 0;

  return (
    <div className={arrive}>
      <PageHead
        title={t("overview.title")}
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
      <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
        <section className="panel md:col-span-2 xl:col-span-3">
          {/* The pane's head: its name, and on the same row what to do about it. */}
          <div className="pane-head">
            <h2>{t("overview.attention")}</h2>
            {/* The rest of them, which need nothing. */}
            {!nothingSeen &&
              (["ok", "unknown"] as const).map((h) => (
                <Link key={h} to={`/devices?health=${h}`} className="flex items-center gap-2 text-ink-2 hover:text-ink first-of-type:ml-auto">
                  <HealthDot state={h} />
                  {t(`health.${h}`)}
                  <span className="font-medium text-ink">{number(d.health[h] ?? 0)}</span>
                </Link>
              ))}
            {nothingSeen && admin && (
              <Link to="/access" className="btn btn-sm ml-auto">
                {t("detail.state.access")}
              </Link>
            )}
          </div>
          {calm && (
            <p className={`flex items-center gap-2.5 px-5 text-ink-2 ${attention.length ? "pb-4" : "pb-5"}`}>
              <span className="dot dot-ok" />
              {t("overview.calm")}
            </p>
          )}
          {/* Before the first collection: grey; the way to give dcimsum its credentials is in
              the head, for an admin, who alone can. */}
          {nothingSeen && (
            <p className={`flex items-center gap-2.5 px-5 text-ink-2 ${attention.length ? "pb-4" : "pb-5"}`}>
              <span className="dot" />
              {t("overview.nothing_seen")}
            </p>
          )}
          {attention.length > 0 && (
            // One tile each: the count, big, and what it counts under it. Hairlines between the
            // tiles, none at the pane's edges; the tile's wash, when lit, meets them.
            <ul className={`grid overflow-hidden border-t border-line-soft ${tiles(attention.length)}`}>
              {attention.map(([n, key, to], i) => (
                <li key={key} className={`-mt-px -ml-px border-t border-l border-line-soft ${attention.length % 2 === 1 && attention.length > 3 && i === attention.length - 1 ? "sm:max-xl:col-span-2" : ""} ${attention.length === 7 && i === 6 ? "xl:col-span-2" : ""}`}>
                  {/* The focus ring is drawn inside the tile: the list clips what is outside it. */}
                  <Link to={to} className="group flex h-full flex-col gap-1 px-5 pt-3.5 pb-4 hover:bg-[var(--hover)] focus-visible:outline-offset-[-3px]">
                    <span className="flex items-center gap-2.5">
                      <span className="readout text-[26px] leading-8">{number(n)}</span>
                      {key === "overview.critical" || key === "overview.warning" ? <HealthDot state={key.slice(9)} /> : <span className={`dot ${tone(key)}`} />}
                      <ChevronRight size={15} className="ml-auto text-ink-3 transition-transform duration-150 group-hover:translate-x-0.5" />
                    </span>
                    <span className={key === "overview.collect_off" ? "text-ink-3" : "text-ink-2"}>{t(`${key}.tile`)}</span>
                  </Link>
                </li>
              ))}
            </ul>
          )}
          {/* What is wrong, by kind: each leads to the devices that have it. */}
          {kindsOfFault.length > 0 && (
            <ul className="flex flex-wrap gap-x-6 gap-y-1.5 border-t border-line-soft px-5 pt-3 pb-3.5">
              {kindsOfFault.map((c) => (
                <li key={c}>
                  <Link to={`/issues?code=${c}&acked=no`} className="flex items-baseline gap-2 text-ink-2 hover:text-ink">
                    {faultName(t, c)}
                    <span className="font-medium text-ink">{number(d.issues[c] ?? 0)}</span>
                  </Link>
                </li>
              ))}
            </ul>
          )}
        </section>

        {!many && hall}
        <TrendPanel place={{}} className="md:col-span-2 xl:col-span-3" />

        {/* Two tiles, each a whole: the devices by status, power and kind, and the rack space
            with the racks nearest full. They share two rows (Tile): the head, and the parts
            under it, so the first line across each stands at one height. */}
        <div className="grid gap-4 md:col-span-2 md:grid-cols-2 xl:col-span-3">
          <Tile
            title={t("overview.devices")}
            to="/devices"
            figure={number(d.devices)}
            head={
              <>
            <Segments
              total={d.devices}
              parts={statuses.map((s) => ({ key: s, value: d.by_status[s] ?? 0, label: t(`status.${s}`), className: fill[s]! }))}
            />
            {/* One column on a phone: two did not hold a long status and its count. Three on a
                wide screen, where the tile is half the page. */}
            <ul className={`mt-3 ${legend}`}>
              {statuses.map((s) => (
                <li key={s}>
                  <Link to={`/devices?status=${s}`} className="flex items-center gap-2 hover:text-ink">
                    <StatusDot status={s} />
                    <span className="flex-1 text-ink-2">{t(`status.${s}`)}</span>
                    <span className="font-medium text-ink">{number(d.by_status[s] ?? 0)}</span>
                  </Link>
                </li>
              ))}
            </ul>
              </>
            }
          >
            <Part title={t("overview.power")} to="/devices?power=off">
              <Segments
                total={d.devices}
                parts={[
                  { key: "on", value: d.power.on ?? 0, label: t("power.on"), className: "bg-[var(--ok-dot)]" },
                  { key: "off", value: d.power.off ?? 0, label: t("power.off"), className: "bg-[var(--ink-3)]" },
                  { key: "unknown", value: d.power.unknown ?? 0, label: t("power.unknown"), className: "bg-[var(--line-2)]" },
                ]}
              />
              {/* One column on a phone, as the status legend: three did not hold "Unknown"
                  and its count. */}
              <ul className="mt-3 grid gap-x-4 gap-y-1.5 sm:grid-cols-3">
                {(["on", "off", "unknown"] as const).map((p) => (
                  <li key={p}>
                    <Link to={`/devices?power=${p}`} className="flex items-center gap-2 text-ink-2 hover:text-ink">
                      <span className="flex-1">{t(`power.${p}`)}</span>
                      <span className="font-medium text-ink">{number(d.power[p] ?? 0)}</span>
                    </Link>
                  </li>
                ))}
              </ul>
            </Part>
            {d.devices > 0 && (
              <Part title={t("overview.by_kind")}>
                <Segments total={d.devices} parts={kinds.map((k) => ({ key: k, value: d.by_kind[k] ?? 0, label: t(`kind.${k}`), className: kindPaint[k] }))} />
                <ul className={`mt-3 ${legend}`}>
                  {kinds
                    .filter((k) => (d.by_kind[k] ?? 0) > 0)
                    .map((k) => (
                      <li key={k}>
                        <Link to={`/devices?kind=${k}`} className="flex items-center gap-2 text-ink-2 hover:text-ink">
                          {/* A square, so the kind's swatch is not taken for a status light. */}
                          <span className={`h-2 w-2 flex-none ${kindPaint[k]}`} aria-hidden="true" />
                          <span className="flex-1">{t(`kind.${k}`)}</span>
                          <span className="font-medium text-ink">{number(d.by_kind[k] ?? 0)}</span>
                        </Link>
                      </li>
                    ))}
                </ul>
              </Part>
            )}
          </Tile>

          <Tile
            title={t("overview.space")}
            to="/plan"
            figure={d.units_total ? `${Math.round((100 * d.units_used) / d.units_total)}%` : "-"}
            head={
              /* With no rack there is no space to measure: a sentence, not "0%" over an empty
                 bar and "0 of 0 units". With racks, names and counts in the same grid as the
                 devices' statuses beside it, so the two read as one table. */
              d.units_total > 0 ? (
                <>
                  <Segments
                    total={d.units_total}
                    parts={[{ key: "used", value: d.units_used, label: t("overview.units", { used: d.units_used, total: d.units_total }), className: "bg-[var(--data)]" }]}
                  />
                  <ul className={`mt-3 ${legend}`}>
                    <li className="flex items-center">
                      <span className="flex-1 text-ink-2">{t("overview.space.used")}</span>
                      <span className="font-medium">{t("overview.space.u", { n: d.units_used })}</span>
                    </li>
                    <li className="flex items-center">
                      <span className="flex-1 text-ink-2">{t("overview.space.free")}</span>
                      <span className="font-medium">{t("overview.space.u", { n: d.units_total - d.units_used })}</span>
                    </li>
                    <li className="flex items-center">
                      <span className="flex-1 text-ink-2">{t("overview.space.racks")}</span>
                      <span className="font-medium">{number(d.racks)}</span>
                    </li>
                    {d.unplaced > 0 && (
                      <li>
                        <Link to="/devices?unplaced=1" className="flex items-center hover:text-ink">
                          <span className="flex-1 text-ink-2 underline decoration-line-2 underline-offset-2">{t("overview.space.unplaced")}</span>
                          <span className="font-medium">{number(d.unplaced)}</span>
                        </Link>
                      </li>
                    )}
                  </ul>
                </>
              ) : (
                <p className="text-ink-2">{t("overview.no_racks")}</p>
              )
            }
          >
            {/* Where the room is running out: the five racks with the most of their units
                taken, each a link to its rack. Five rows bring the tile level with the
                devices tile beside it. */}
            {fullest.length > 0 && (
              <Part title={t("overview.fullest")}>
                <ul className="grid grid-cols-[auto_minmax(48px,1fr)_auto] items-center gap-x-3 gap-y-1.5">
                  {fullest.map((r) => (
                    <li key={r.id} className="contents">
                      <Link to={`/racks/${r.id}`} className="col-span-3 grid grid-cols-subgrid items-center text-ink-2 hover:text-ink">
                        <span className="flex items-baseline gap-1.5">
                          {manyRooms && <span className="max-w-[140px] truncate text-ink-3">{r.room_name}</span>}
                          <span className="mono text-ink">{r.name}</span>
                        </span>
                        <Fill used={r.used_u} total={r.height_u} />
                        <span className="text-right">{t("rack.units", { used: r.used_u, total: r.height_u })}</span>
                      </Link>
                    </li>
                  ))}
                </ul>
              </Part>
            )}
          </Tile>
        </div>
        {many && hall}
      </div>
    </div>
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
      <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
        {/* What needs a look: three tiles, each a big count and a line of what it counts. */}
        <section className="panel md:col-span-2 xl:col-span-3">
          <h2 className="px-5 pt-4 pb-2">{t("overview.attention")}</h2>
          <ul className="grid overflow-hidden border-t border-line-soft sm:grid-cols-3">
            {[0, 1, 2].map((i) => (
              <li key={i} className="-mt-px -ml-px flex flex-col gap-1 border-t border-l border-line-soft px-5 pt-3.5 pb-4">
                {/* The count's 32 px line, then the words' 20 px one. */}
                <span className="flex h-8 items-center">
                  <Sk w={36} h={22} />
                </span>
                <SkText w={[140, 120, 160][i]} />
              </li>
            ))}
          </ul>
        </section>
        {/* The rooms: each its name, place and fill on the left, its racks drawn small beside. */}
        <section className="panel md:col-span-2 xl:col-span-3">
          <h2 className="px-5 pt-4 pb-2">{t("overview.rooms")}</h2>
          <ul>
            {[10, 6].map((n, i) => (
              <li key={i} className="flex flex-col gap-3 border-t border-line-soft px-5 py-4 md:flex-row md:gap-6">
                <span className="flex flex-none flex-col gap-1 md:w-[200px]">
                  <SkText w={110} />
                  <SkText w={70} />
                  <span className="mt-2 flex h-6 items-center">
                    <Sk w={88} h={14} />
                  </span>
                  <Sk w="100%" h={6} className="mt-1 max-w-[200px]" />
                </span>
                {/* The cabinets: 40 px wide, 88 px tall, a name under each. */}
                <span className="flex min-w-0 flex-1 flex-wrap content-start gap-x-2 gap-y-3">
                  {Array.from({ length: n }, (_, c) => (
                    <span key={c} className="flex w-10 flex-col items-center gap-1.5">
                      <Sk w={40} h={88} />
                      <Sk w={28} h={8} />
                    </span>
                  ))}
                </span>
              </li>
            ))}
          </ul>
        </section>
        {/* The two tiles: devices by status and power, and rack space. */}
        <div className="grid gap-4 md:col-span-2 md:grid-cols-2 xl:col-span-3">
          {[t("overview.devices"), t("overview.space")].map((title) => (
            <section key={title} className="panel flex flex-col px-5 pt-4 pb-4">
              <h2 className="text-[13px] font-medium text-ink-2">{title}</h2>
              {/* The figure's 34 px line, 4 px under the name and 12 px over the bar. */}
              <span className="mt-1 mb-3 flex h-[34px] items-center">
                <Sk w={72} h={24} />
              </span>
              <Sk h={8} />
              <span className="mt-3 grid gap-x-4 gap-y-1.5 sm:grid-cols-2 xl:grid-cols-3">
                {Array.from({ length: 6 }, (_, i) => (
                  <SkText key={i} w={[96, 72, 84, 104, 64, 80][i]} />
                ))}
              </span>
            </section>
          ))}
        </div>
      </div>
    </div>
  );
}

// tiles is the grid of n tiles of what needs a look: no more columns than tiles, at most four on a
// wide screen and two on a narrow one; five and six are rows of three.
// Five tiles stand in one row on a wide screen and two columns below it, the last across both, so
// no cell is left empty with a hairline broken over it.
const tiles = (n: number) =>
  n === 1 ? "sm:grid-cols-[minmax(0,400px)]" : n === 2 ? "sm:grid-cols-2" : n === 3 ? "sm:grid-cols-3" : n === 4 ? "sm:grid-cols-2 xl:grid-cols-4" : n === 5 ? "sm:grid-cols-2 xl:grid-cols-5" : n === 6 ? "sm:grid-cols-2 xl:grid-cols-3" : "sm:grid-cols-2 xl:grid-cols-4";

// tone is the light of a kind of attention: red what failed, amber what waits on someone, blue what
// has not happened yet, grey what was chosen.
const tone = (key: string) =>
  key === "overview.collect_off" ? "" : key === "overview.never" ? "dot-info" : key === "overview.drift" || key === "overview.reach" || key === "overview.keys" ? "dot-warn" : "dot-bad";

type Rack = S["Rack"];

// Hall is every room with its racks drawn as they stand, a small cabinet each, filled to the units
// taken: where the room is full shows before any number is read. Each cabinet leads to its rack.
// Until the racks have come, a room says nothing of them rather than that it has none; when the
// rooms or the racks cannot be read, that is said in the pane.
function Hall({
  rooms,
  racks,
  racksReady,
  error,
  retry,
  roomUnits,
  short,
}: {
  rooms?: S["Room"][];
  racks: Rack[];
  racksReady: boolean;
  error: unknown;
  retry: () => void;
  roomUnits: Map<number, { used: number; total: number }>;
  // short: a line for each room, without its racks.
  short: boolean;
}) {
  const { t } = useT();
  const byRoom = new Map<number, Rack[]>();
  for (const r of racks) {
    const list = byRoom.get(r.room_id);
    if (list) list.push(r);
    else byRoom.set(r.room_id, [r]);
  }
  for (const list of byRoom.values()) list.sort((a, b) => inOrder(a.name, b.name));
  // Each rack's plates rise by themselves, which is a layer of its own for the browser: past a
  // few rows of racks they only fade in with the page.
  const still = racks.length > 150;
  return (
    <section className="panel md:col-span-2 xl:col-span-3">
      <div className="pane-head">
        <h2>{t("overview.rooms")}</h2>
      </div>
      {error ? (
        <div className="px-5 pb-4">
          <ErrorNote error={error} retry={retry} />
        </div>
      ) : rooms && rooms.length === 0 ? (
        <p className="px-5 pb-4 text-ink-2">{t("overview.no_rooms")}</p>
      ) : short ? (
        <ul className="grid md:grid-cols-2 md:gap-x-px xl:grid-cols-3">
          {(rooms ?? []).map((room) => {
            const u = roomUnits.get(room.id) ?? { used: 0, total: 0 };
            return (
              <li key={room.id} className="min-w-0 border-t border-line-soft">
                <Link to={`/plan/${room.id}`} className="grid grid-cols-[minmax(0,1fr)_72px_44px] items-center gap-x-3 px-5 py-2.5 hover:bg-[var(--hover)] focus-visible:outline-offset-[-3px]">
                  <span className="min-w-0">
                    <span className="block truncate font-medium">{room.name}</span>
                    <span className="block truncate text-xs text-ink-3">
                      {room.site_name}, {t("overview.room_racks", { n: room.racks })}
                    </span>
                  </span>
                  {u.total > 0 ? <Fill used={u.used} total={u.total} /> : <span />}
                  <span className="text-right text-ink-2">{u.total > 0 ? `${Math.round((100 * u.used) / u.total)}%` : ""}</span>
                </Link>
              </li>
            );
          })}
        </ul>
      ) : (
        <ul>
          {(rooms ?? []).map((room) => {
            const u = roomUnits.get(room.id) ?? { used: 0, total: 0 };
            const list = byRoom.get(room.id) ?? [];
            const pct = u.total ? Math.round((100 * u.used) / u.total) : 0;
            return (
              <li key={room.id} className="flex flex-col gap-3 border-t border-line-soft px-5 py-4 md:flex-row md:gap-6">
                {/* The room: its name and where it is, how many racks and how full. */}
                {/* The room beside its racks: its name on their top line, the bar on their foot. */}
                <Link to={`/plan/${room.id}`} className={`group flex flex-none flex-col gap-1 md:w-[200px] ${list.length ? "md:h-[88px]" : ""}`}>
                  {/* Pulled up 3 px, so its capitals stand on the racks' top edge. */}
                  <span className={`flex items-center gap-1 font-medium ${list.length ? "md:-mt-[3px]" : ""}`} title={room.name}>
                    <span className="truncate">{room.name}</span>
                    <ChevronRight size={14} className="flex-none text-ink-3 transition-transform duration-150 group-hover:translate-x-0.5" />
                  </span>
                  <span className="text-ink-3">{room.site_name}</span>
                  <span className="mt-2 flex items-baseline gap-2 text-ink-2 md:mt-auto">
                    {u.total > 0 && <span className={`readout text-[20px] leading-6 ${pct >= 90 ? "text-warn" : "text-ink"}`}>{pct}%</span>}
                    <span>{t("overview.room_racks", { n: room.racks })}</span>
                  </span>
                  {u.total > 0 && (
                    <span className="mt-1 block w-full max-w-[200px]">
                      <Fill used={u.used} total={u.total} />
                    </span>
                  )}
                </Link>
                {list.length === 0 ? (
                  racksReady && <p className="text-ink-3">{t("overview.no_racks")}</p>
                ) : (
                  <div className="flex min-w-0 flex-1 flex-wrap content-start gap-x-2 gap-y-3">
                    {list.map((r) => (
                      <Cabinet key={r.id} r={r} still={still} />
                    ))}
                  </div>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}

// EmptyRoom is what the first room will be, drawn small beside the words of an empty overview:
// the floor's tiles, a room's walls, and a row of racks still to place,
// dashed as a planned rack is on the plan, with the line of their fronts. Only on a screen wide
// enough to hold it.
function EmptyRoom() {
  const tiles = [];
  for (let x = 20; x < 380; x += 20) tiles.push(<line key={`x${x}`} x1={x} y1={0} x2={x} y2={160} />);
  for (let y = 20; y < 160; y += 20) tiles.push(<line key={`y${y}`} x1={0} y1={y} x2={380} y2={y} />);
  return (
    <svg viewBox="0 0 380 160" className="hidden h-[160px] w-full md:block" aria-hidden="true" data-drawing>
      <g style={{ stroke: "var(--line-soft)", strokeWidth: 1 }}>{tiles}</g>
      <rect x={0.5} y={0.5} width={379} height={159} fill="none" style={{ stroke: "var(--line-2)" }} />
      {[0, 1, 2, 3, 4, 5, 6].map((i) => (
        <rect
          key={i}
          x={80 + i * 32 + 1}
          y={41}
          width={30}
          height={38}
          style={{ fill: "var(--accent-soft)", stroke: "var(--data)", strokeDasharray: "4 3" }}
        />
      ))}
      <line x1={81} y1={80} x2={303} y2={80} style={{ stroke: "var(--ink-3)", strokeWidth: 2 }} />
    </svg>
  );
}

// Cabinet is one rack in small: the graphite frame, the units taken as ice-blue plates stacked from
// the foot (a measure, in the measure's colour: in grey an empty rack was the darkest block of the
// row and a full one the lightest, golden yellow past 90%, as on the plan), and its name under it. The
// light along the top is ice blue while it holds devices, and in the colour of what is wrong when
// something in it is, with the sign of it below: the rack to go to is seen from the front page.
function Cabinet({ r, still }: { r: Rack; still: boolean }) {
  const { t } = useT();
  const pct = r.height_u ? Math.min(100, (100 * r.used_u) / r.height_u) : 0;
  const trouble = rackTrouble(r);
  // The plates from the foot up to 90% of the rack are ice blue, and those over it golden.
  const plates = (colour: string) => `repeating-linear-gradient(to top, color-mix(in oklab, ${colour} 62%, var(--bay)) 0 2.5px, var(--bay) 2.5px 3.5px)`;
  const about = [t("rack.units", { used: r.used_u, total: r.height_u }), trouble && t(`health.${trouble}`)].filter(Boolean).join(", ");
  return (
    <Link to={`/racks/${r.id}`} title={`${r.name}: ${about}`} className="group flex w-10 flex-col items-center gap-1.5">
      <span
        data-drawing
        className="cabinet relative block h-[88px] w-full rounded-[2px] border border-black/60 bg-[var(--rail)] p-[3px] transition-colors duration-150 group-hover:border-[var(--ink-2)]"
      >
        <span className="relative block h-full w-full overflow-hidden bg-[var(--bay)]">
          {/* The plates: a unit's face every 3 px with a dark seam between. */}
          <span className={`absolute inset-x-0 bottom-0 block origin-bottom ${still ? "" : "[animation:rise_500ms_ease-out]"}`} style={{ height: `${pct}%`, backgroundImage: plates("var(--data)") }} />
          {pct > 90 && <span className="absolute inset-x-0 block" style={{ bottom: "90%", height: `${pct - 90}%`, backgroundImage: plates("var(--warn-dot)") }} />}
          {trouble && (
            // On a ground of its own, so that it is seen over the plates of a full rack.
            <span className="absolute top-1 left-1/2 flex h-4 w-4 -translate-x-1/2 items-center justify-center bg-[var(--bay)]">
              <HealthDot state={trouble} />
            </span>
          )}
        </span>
        {(pct > 0 || trouble) && <span className="absolute inset-x-[3px] top-[1px] h-[2px]" style={{ background: trouble === "critical" ? "var(--bad-dot)" : trouble ? "var(--warn-dot)" : "var(--data)" }} />}
      </span>
      <span className="mono text-[11px] leading-3 text-ink-2 group-hover:text-ink">{r.name}</span>
    </Link>
  );
}

// legend is the grid of a tile's list of names and counts: one column on a phone, two, and three
// on a wide screen where a tile is half the page.
const legend = "grid gap-x-4 gap-y-1.5 sm:grid-cols-2 xl:grid-cols-3";

// Part is a second breakdown in a tile: a line over it, its name (a link when it has a list of
// its own), and what it holds. 12 px between the line and the name, as between any two parts.
function Part({ title, to, children }: { title: string; to?: string; children: ReactNode }) {
  return (
    <div className="mt-4 border-t border-line pt-3">
      {to ? (
        <Link to={to} className="group mb-1.5 flex w-fit items-center gap-1 text-ink-3 hover:text-ink">
          {title}
          <ChevronRight size={13} className="transition-transform duration-150 group-hover:translate-x-0.5" />
        </Link>
      ) : (
        <div className="mb-1.5 text-ink-3">{title}</div>
      )}
      {children}
    </div>
  );
}

// Fill is the units taken of a rack or a room, a 6 px bar: ice blue, golden yellow past 90%, as on
// the plan.
function Fill({ used, total }: { used: number; total: number }) {
  const pct = total ? Math.round((100 * used) / total) : 0;
  return (
    <span data-drawing className="track block h-1.5 w-full" aria-hidden="true">
      <Level pct={pct} />
    </span>
  );
}

// Tile is one count with its breakdown: the name, the number and its bar and legend (head), then
// the parts it is made of. Tiles side by side share two rows of their grid (a subgrid), so the
// heads end, and the first part's line runs, at one height across them.
function Tile({ title, figure, to, head, children }: { title: string; figure: ReactNode; to: string; head: ReactNode; children?: ReactNode }) {
  return (
    <section className="panel row-span-2 grid grid-rows-subgrid gap-y-0 px-5 pb-[15px]">
      <div>
        <div className="pane-head -mx-5">
          <Link to={to} className="group flex items-center gap-1 hover:text-ink">
            <h2>{title}</h2>
            <ChevronRight size={15} className="text-ink-3 transition-transform duration-150 group-hover:translate-x-0.5" />
          </Link>
        </div>
        <div className="readout mb-3 text-[28px] leading-[34px]">{figure}</div>
        {head}
      </div>
      <div>{children}</div>
    </section>
  );
}

// Segments is one whole split into parts: a thin bar, a 2px gap between parts, and each part's
// name and count on hover. The legend beside it names the parts in words.
function Segments({ parts, total }: { parts: { key: string; value: number; label: string; className: string }[]; total: number }) {
  const shown = parts.filter((p) => p.value > 0);
  return (
    <div className="track flex h-2 w-full gap-[2px]" role="img" aria-label={shown.map((p) => `${p.label} ${p.value}`).join(", ")}>
      {shown.map((p) => (
        <div
          key={p.key}
          title={`${p.label}: ${p.value}`}
          className={`${p.className} h-full origin-left [animation:grow_500ms_ease-out]`}
          style={{ width: `${(100 * p.value) / Math.max(1, total)}%` }}
        />
      ))}
    </div>
  );
}
