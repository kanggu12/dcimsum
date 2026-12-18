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
    ] as [number, string, string][]
  ).filter(([n]) => n > 0);

  return (
    <>
      <PageHead title={t("overview.title")} />
      <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
        <section className="panel md:col-span-2 xl:col-span-3">
          <h2 className="px-5 pt-4 pb-2">{t("overview.attention")}</h2>
          {attention.length === 0 ? (
            <p className="flex items-center gap-2.5 px-5 pb-4 text-ink-2">
              <span className="dot dot-ok" />
              {t("overview.calm")}
            </p>
          ) : (
            // Rows reach the foot of the pane, so a row's wash, when lit, meets the pane's edge;
            // 52 px leaves the same room under the last row's mark as over the heading.
            <ul>
              {attention.map(([n, key, to]) => (
                <li key={key}>
                  <Link to={to} className="group flex h-[52px] items-center gap-3 px-5 hover:bg-[var(--hover)]">
                    <span className={`dot ${key === "overview.never" ? "dot-info" : key === "overview.drift" || key === "overview.reach" ? "dot-warn" : "dot-bad"}`} />
                    <span className="flex-1">{t(key, { n })}</span>
                    <ChevronRight size={15} className="text-ink-3 transition-transform duration-150 group-hover:translate-x-0.5" />
                  </Link>
                </li>
              ))}
            </ul>
          )}
        </section>

        <Tile title={t("overview.devices")} to="/devices" figure={d.devices}>
          <Segments
            total={d.devices}
            parts={statuses.map((s) => ({ key: s, value: d.by_status[s] ?? 0, label: t(`status.${s}`), className: fill[s]! }))}
          />
          {/* One column on a phone: two did not hold a long status and its count. */}
          <ul className="mt-3 grid gap-x-4 gap-y-1.5 sm:grid-cols-2">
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
        </Tile>

        <Tile title={t("overview.space")} to="/plan" figure={d.units_total ? `${Math.round((100 * d.units_used) / d.units_total)}%` : "0%"}>
          <Segments
            total={d.units_total}
            parts={[{ key: "used", value: d.units_used, label: t("overview.units", { used: d.units_used, total: d.units_total }), className: "bg-[var(--ink-2)]" }]}
          />
          <ul className="mt-3 flex flex-col gap-1.5 text-ink-2">
            <li>{t("overview.units", { used: d.units_used, total: d.units_total })}</li>
            <li>{t("overview.racks", { n: d.racks })}</li>
            {d.unplaced > 0 && (
              <li>
                <Link to="/devices?unplaced=1" className="underline decoration-line-2 underline-offset-2 hover:decoration-[var(--ink)]">
                  {t("overview.unplaced", { n: d.unplaced })}
                </Link>
              </li>
            )}
          </ul>
        </Tile>

        <Tile
          title={t("overview.power")}
          to="/devices?power=off"
          figure={
            <>
              {d.power.on ?? 0}
              <span className="ml-1.5 text-[15px] font-normal text-ink-3">/ {d.devices}</span>
            </>
          }
          className="md:col-span-2 xl:col-span-1"
        >
          <Segments
            total={d.devices}
            parts={[
              { key: "on", value: d.power.on ?? 0, label: t("power.on"), className: "bg-[var(--ok-dot)]" },
              { key: "off", value: d.power.off ?? 0, label: t("power.off"), className: "bg-[var(--ink-3)]" },
              { key: "unknown", value: d.power.unknown ?? 0, label: t("power.unknown"), className: "bg-[var(--line-2)]" },
            ]}
          />
          {/* One column on a phone, as the status legend: three did not hold "Unknown" and
              its count. */}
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
          <div className="mt-4 border-t border-line pt-3">
            <div className="mb-1.5 text-ink-3">{t("overview.by_kind")}</div>
            <ul className="grid grid-cols-2 gap-x-4 gap-y-1">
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
          </div>
        </Tile>

        <section className="panel md:col-span-2 xl:col-span-3">
          <h2 className="px-5 pt-4 pb-2">{t("overview.rooms")}</h2>
          {rooms.data && rooms.data.items.length === 0 ? (
            <p className="px-5 pb-4 text-ink-2">{t("overview.no_rooms")}</p>
          ) : (
            // As many columns as there are rooms, up to three: one room is a row across the
            // pane, not a third of a row. Rows of one line, as tall as the rows above.
            <ul className={`grid gap-px ${cols(rooms.data?.items.length ?? 0)}`}>
              {(rooms.data?.items ?? []).map((r) => (
                <li key={r.id}>
                  <Link to={`/plan/${r.id}`} className="group flex h-[52px] items-center gap-3 px-5 hover:bg-[var(--hover)]">
                    <span className="min-w-0 flex-1 truncate">
                      <span className="font-medium">{r.name}</span>
                      <span className="ml-2 text-ink-3">{r.site_name}</span>
                    </span>
                    <span className="text-ink-2">{t("overview.room_racks", { n: r.racks })}</span>
                    <ChevronRight size={15} className="text-ink-3 transition-transform duration-150 group-hover:translate-x-0.5" />
                  </Link>
                </li>
              ))}
            </ul>
          )}
        </section>
      </div>
    </>
  );
}

// cols is the grid of a list of n rooms: no more columns than rooms.
const cols = (n: number) => (n >= 3 ? "sm:grid-cols-2 xl:grid-cols-3" : n === 2 ? "sm:grid-cols-2" : "");

// Tile is one count with its breakdown: the name, the number, then what it is made of.
function Tile({ title, figure, to, children, className = "" }: { title: string; figure: ReactNode; to: string; children: ReactNode; className?: string }) {
  return (
    <section className={`panel flex flex-col px-5 pt-4 pb-4 ${className}`}>
      <Link to={to} className="group flex items-center gap-1 text-ink-2 hover:text-ink">
        <h2 className="text-[13px] font-medium">{title}</h2>
        <ChevronRight size={14} className="text-ink-3 transition-transform duration-150 group-hover:translate-x-0.5" />
      </Link>
      <div className="mt-1 mb-3 text-[28px] leading-[34px] font-semibold tracking-tight tabular-nums">{figure}</div>
      {children}
    </section>
  );
}

// Segments is one whole split into parts: a thin bar, a 2px gap between parts, and each part's
// name and count on hover. The legend beside it names the parts in words.
function Segments({ parts, total }: { parts: { key: string; value: number; label: string; className: string }[]; total: number }) {
  const shown = parts.filter((p) => p.value > 0);
  return (
    <div className="flex h-2 w-full gap-[2px] overflow-hidden rounded-xs bg-[var(--hover)]" role="img" aria-label={shown.map((p) => `${p.label} ${p.value}`).join(", ")}>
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
