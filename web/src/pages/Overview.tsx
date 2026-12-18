// The front page: what needs a look first, then the counts that describe the installation, then
// the rooms. Everything is a link to the list it counts.
import { useQuery } from "@tanstack/react-query";
import { ChevronRight } from "lucide-react";
import type { ReactNode } from "react";
import { Link } from "react-router";
import { api, call, type S } from "../api/client";
import { ErrorNote, PageHead, StatusDot } from "../components/Bits";
import { can } from "../components/Header";
import { useT } from "../i18n";

const statuses = ["planned", "staged", "active", "decommissioning", "failed", "offline"] as const;
const kinds = ["server", "switch", "storage", "pdu", "patch_panel", "other"] as const;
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
  const { t } = useT();
  const o = useQuery({ queryKey: ["overview"], queryFn: () => call(api.GET("/overview")) });
  const rooms = useQuery({ queryKey: ["rooms"], queryFn: () => call(api.GET("/rooms")) });
  // Every rack, for the fullest ones and each room's fill: one list, already kept for the plan.
  const racks = useQuery({ queryKey: ["racks"], queryFn: () => call(api.GET("/racks")) });
  // What is left of the example data, which only an admin can see (and remove).
  const admin = can(me, "admin");
  const example = useQuery({ queryKey: ["example"], queryFn: () => call(api.GET("/example")), enabled: admin, retry: false });
  if (o.error) return <ErrorNote error={o.error} retry={() => o.refetch()} />;
  const d = o.data;
  if (!d) return null;

  if (d.devices === 0 && d.racks === 0) {
    return (
      <>
        <PageHead title={t("overview.title")} />
        {/* The heading's capitals stand as far in as the buttons' foot: 5 px less over it. */}
        <div className="panel flex flex-col items-start gap-3 px-6 pt-5 pb-6 sm:px-8 sm:pt-7 sm:pb-8">
          <h2>{t("overview.empty.title")}</h2>
          <p className="max-w-[60ch] text-ink-2">{t("overview.empty.body")}</p>
          {can(me, "operator") && (
            <div className="mt-2 flex flex-wrap gap-2">
              <Link to="/plan" className="btn btn-primary">
                {t("overview.empty.plan")}
              </Link>
              <Link to="/import" className="btn">
                {t("overview.empty.import")}
              </Link>
            </div>
          )}
        </div>
      </>
    );
  }

  const attention: [number, string, string][] = (
    [
      [d.failing, "overview.failing", "/devices?failing=1"],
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
  const nothingSeen = d.collected === 0;
  const calm = !nothingSeen && attention.every(([, key]) => key === "overview.collect_off");

  const rackList = racks.data?.items ?? [];
  const fullest = rackList
    .filter((r) => r.height_u > 0 && r.used_u > 0)
    .sort((a, b) => b.used_u / b.height_u - a.used_u / a.height_u || a.name.localeCompare(b.name, undefined, { numeric: true }))
    .slice(0, 5);
  const roomUnits = new Map<number, { used: number; total: number }>();
  for (const r of rackList) {
    const u = roomUnits.get(r.room_id) ?? { used: 0, total: 0 };
    roomUnits.set(r.room_id, { used: u.used + r.used_u, total: u.total + r.height_u });
  }
  // The example data is removed from the import page; the head says it is there and leads to it.
  const hasExample = Object.keys(example.data?.counts ?? {}).length > 0;

  return (
    <>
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
          <h2 className="px-5 pt-4 pb-2">{t("overview.attention")}</h2>
          {calm && (
            <p className={`flex items-center gap-2.5 px-5 text-ink-2 ${attention.length ? "pb-2" : "pb-4"}`}>
              <span className="dot dot-ok" />
              {t("overview.calm")}
            </p>
          )}
          {/* Before the first collection: grey, with the way to give dcimsum its credentials, for
              an admin, who alone can. The button's foot stands as far from the pane's as the
              heading's capitals from its top. */}
          {nothingSeen && (
            <div className={`flex flex-wrap items-center gap-x-3 gap-y-2 px-5 ${attention.length ? "pb-2" : "pb-[15px]"}`}>
              <span className="flex min-w-0 flex-[1_1_auto] items-center gap-2.5 text-ink-2">
                <span className="dot" />
                {t("overview.nothing_seen")}
              </span>
              {admin && (
                <Link to="/access" className="btn">
                  {t("detail.state.access")}
                </Link>
              )}
            </div>
          )}
          {attention.length > 0 && (
            // Rows reach the foot of the pane, so a row's wash, when lit, meets the pane's edge;
            // 16 px over and under a line (52 px for one) leaves the same room under the last
            // row's words as over the heading, also when they take two lines on a phone.
            <ul>
              {attention.map(([n, key, to]) => (
                <li key={key}>
                  <Link to={to} className="group flex min-h-[52px] items-center gap-3 px-5 py-4 hover:bg-[var(--hover)]">
                    <span
                      className={`dot ${key === "overview.collect_off" ? "" : key === "overview.never" ? "dot-info" : key === "overview.drift" || key === "overview.reach" ? "dot-warn" : "dot-bad"}`}
                    />
                    <span className={`flex-1 ${key === "overview.collect_off" ? "text-ink-2" : ""}`}>{t(key, { n })}</span>
                    <ChevronRight size={15} className="text-ink-3 transition-transform duration-150 group-hover:translate-x-0.5" />
                  </Link>
                </li>
              ))}
            </ul>
          )}
        </section>

        {/* Two tiles, each a whole: the devices by status, power and kind, and the rack space
            with the racks nearest full. Three tiles left the power tile holding the kinds to
            fill it, and the other two some 90 px short of it. */}
        <div className="grid gap-4 md:col-span-2 md:grid-cols-2 xl:col-span-3">
          <Tile title={t("overview.devices")} to="/devices" figure={d.devices}>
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
                    <span className="mono">{d.by_status[s] ?? 0}</span>
                  </Link>
                </li>
              ))}
            </ul>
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
                      <span className="mono text-ink">{d.power[p] ?? 0}</span>
                    </Link>
                  </li>
                ))}
              </ul>
            </Part>
            {d.devices > 0 && (
              <Part title={t("overview.by_kind")}>
                <ul className={legend}>
                  {kinds
                    .filter((k) => (d.by_kind[k] ?? 0) > 0)
                    .map((k) => (
                      <li key={k}>
                        <Link to={`/devices?kind=${k}`} className="flex items-center text-ink-2 hover:text-ink">
                          <span className="flex-1">{t(`kind.${k}`)}</span>
                          <span className="mono text-ink">{d.by_kind[k]}</span>
                        </Link>
                      </li>
                    ))}
                </ul>
              </Part>
            )}
          </Tile>

          <Tile title={t("overview.space")} to="/plan" figure={d.units_total ? `${Math.round((100 * d.units_used) / d.units_total)}%` : "-"}>
            {/* With no rack there is no space to measure: a sentence, not "0%" over an empty
                bar and "0 of 0 units". */}
            {d.units_total > 0 && (
              <Segments
                units
                total={d.units_total}
                parts={[{ key: "used", value: d.units_used, label: t("overview.units", { used: d.units_used, total: d.units_total }), className: "bg-[var(--ink-2)]" }]}
              />
            )}
            <ul className={`flex flex-col gap-1.5 text-ink-2 ${d.units_total > 0 ? "mt-3" : ""}`}>
              {d.units_total > 0 ? (
                <>
                  <li>{t("overview.units", { used: d.units_used, total: d.units_total })}</li>
                  <li>{t("overview.racks", { n: d.racks })}</li>
                </>
              ) : (
                <li>{t("overview.no_racks")}</li>
              )}
              {d.unplaced > 0 && (
                <li>
                  <Link to="/devices?unplaced=1" className="underline decoration-line-2 underline-offset-2 hover:decoration-[var(--ink)]">
                    {t("overview.unplaced", { n: d.unplaced })}
                  </Link>
                </li>
              )}
            </ul>
            {/* Where the room is running out: the five racks with the most of their units
                taken, each a link to its rack. Five rows bring the tile level with the
                devices tile beside it. */}
            {fullest.length > 0 && (
              <Part title={t("overview.fullest")}>
                <ul className="grid grid-cols-[auto_minmax(48px,1fr)_auto] items-center gap-x-3 gap-y-1.5">
                  {fullest.map((r) => (
                    <li key={r.id} className="contents">
                      <Link to={`/racks/${r.id}`} className="col-span-3 grid grid-cols-subgrid items-center text-ink-2 hover:text-ink">
                        <span className="mono text-ink">{r.name}</span>
                        <Fill used={r.used_u} total={r.height_u} />
                        <span className="mono text-right">{t("rack.units", { used: r.used_u, total: r.height_u })}</span>
                      </Link>
                    </li>
                  ))}
                </ul>
              </Part>
            )}
          </Tile>
        </div>

        <section className="panel md:col-span-2 xl:col-span-3">
          <h2 className="px-5 pt-4 pb-2">{t("overview.rooms")}</h2>
          {rooms.data && rooms.data.items.length === 0 ? (
            <p className="px-5 pb-4 text-ink-2">{t("overview.no_rooms")}</p>
          ) : (
            // As many columns as there are rooms, up to three: one room is a row across the
            // pane, not a third of a row. Rows of one line, as tall as the rows above. The
            // middle of a row is the room's fill, so that on a wide screen the name and the
            // count are not two words a pane apart.
            <ul className={`grid gap-px ${cols(rooms.data?.items.length ?? 0)}`}>
              {(rooms.data?.items ?? []).map((r) => {
                const u = roomUnits.get(r.id) ?? { used: 0, total: 0 };
                return (
                  <li key={r.id}>
                    <Link to={`/plan/${r.id}`} className="group flex h-[52px] items-center gap-3 px-5 hover:bg-[var(--hover)]">
                      <span className="max-w-[45%] min-w-0 truncate">
                        <span className="font-medium">{r.name}</span>
                        <span className="ml-2 text-ink-3">{r.site_name}</span>
                      </span>
                      {/* On a phone the bar gives its room to the name and the count; the
                          percentage after them still says how full. */}
                      <span className="flex flex-1 items-center sm:min-w-[48px]">{u.total > 0 && <span className="hidden w-full sm:block"><Fill used={u.used} total={u.total} /></span>}</span>
                      <span className="whitespace-nowrap text-ink-2">{t("overview.room_racks", { n: r.racks })}</span>
                      {u.total > 0 && <span className="mono w-10 text-right text-ink-3">{Math.round((100 * u.used) / u.total)}%</span>}
                      <ChevronRight size={15} className="text-ink-3 transition-transform duration-150 group-hover:translate-x-0.5" />
                    </Link>
                  </li>
                );
              })}
            </ul>
          )}
        </section>
      </div>
    </>
  );
}

// cols is the grid of a list of n rooms: no more columns than rooms.
const cols = (n: number) => (n >= 3 ? "sm:grid-cols-2 xl:grid-cols-3" : n === 2 ? "sm:grid-cols-2" : "");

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

// Fill is the units taken of a rack or a room, a 4 px bar; amber from 90%, as on the plan.
function Fill({ used, total }: { used: number; total: number }) {
  const pct = total ? Math.round((100 * used) / total) : 0;
  return (
    <span data-drawing className="units block h-1.5 w-full overflow-hidden bg-[var(--hover)]" aria-hidden="true">
      <span className={`block h-full origin-left [animation:grow_500ms_ease-out] ${pct >= 90 ? "bg-[var(--warn-dot)]" : "bg-[var(--ink-2)]"}`} style={{ width: `${pct}%` }} />
    </span>
  );
}

// Tile is one count with its breakdown: the name, the number, then what it is made of.
function Tile({ title, figure, to, children, className = "" }: { title: string; figure: ReactNode; to: string; children: ReactNode; className?: string }) {
  return (
    <section className={`panel flex flex-col px-5 pt-4 pb-4 ${className}`}>
      <Link to={to} className="group flex items-center gap-1 text-ink-2 hover:text-ink">
        <h2 className="text-[13px] font-medium">{title}</h2>
        <ChevronRight size={14} className="text-ink-3 transition-transform duration-150 group-hover:translate-x-0.5" />
      </Link>
      <div className="readout mt-1 mb-3 text-[28px] leading-[34px]">{figure}</div>
      {children}
    </section>
  );
}

// Segments is one whole split into parts: a thin bar, a 2px gap between parts, and each part's
// name and count on hover. The legend beside it names the parts in words.
// units draws the bar as a rack's units, one notch each, for a share of rack space.
function Segments({ parts, total, units }: { parts: { key: string; value: number; label: string; className: string }[]; total: number; units?: boolean }) {
  const shown = parts.filter((p) => p.value > 0);
  return (
    <div className={`flex h-2 w-full gap-[2px] overflow-hidden bg-[var(--hover)] ${units ? "units" : "rounded-xs"}`} role="img" aria-label={shown.map((p) => `${p.label} ${p.value}`).join(", ")}>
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
