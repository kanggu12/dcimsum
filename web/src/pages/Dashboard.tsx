// The front page, in two views. Now is how everything is doing, as high as the window: four figures, the wall of every rack, on
// which what is wrong is seen where it stands, the issues nobody has said they know of, the last day of power and air, and what
// else needs a look. The breakdown is what all of it is made of. Everything leads to the list it counts. The same on a large
// screen that nobody sits at is a page of its own (Display.tsx).
import { useQuery } from "@tanstack/react-query";
import { Monitor } from "lucide-react";
import { useRef, type ReactNode } from "react";
import { Link, useLocation, useSearchParams } from "react-router";
import { ask } from "../api/ask";
import type { S } from "../api/client";
import { ErrorNote, PageHead } from "../components/Bits";
import { Segmented } from "../components/Fields";
import { can } from "../components/Header";
import { Pulse } from "../components/Pulse";
import { Sk, SkText, useArrive } from "../components/Skeleton";
import { useT } from "../i18n";
import { evenly } from "../lib/even";
import { useMatch } from "../lib/match";
import { shareOf, useRest } from "../lib/rest";
import { snapped } from "../lib/wall";
import { Attention } from "./dashboard/Attention";
import { Begin } from "./dashboard/Begin";
import { Breakdown } from "./dashboard/Breakdown";
import { Lately } from "./dashboard/DayOfPower";
import { Halls, OVER } from "./dashboard/Halls";
import { OpenIssues } from "./dashboard/OpenIssues";
import { Vitals } from "./dashboard/Vitals";
import { Guide } from "./Guide";

// The four figures are so high; under them two rows of panes share what is left of the window. In a low one, as on a laptop, the
// picture of a figure stands beside it, and the rest is as close as it still reads.
const ROOMY = { figures: 152, gap: 16, rows: [{ weight: 57, least: 252 }, { weight: 43, least: 228 }] };
const CLOSE = { figures: 88, gap: 12, rows: [{ weight: 57, least: 252 }, { weight: 43, least: 192 }] };
// Lower still, as on a small laptop, what needs a look is one line, and the last day of power and air is with the rest of the
// breakdown: with a row of its own it was under the foot of the window, where nobody saw that there is more.
const LOW = { figures: 88, gap: 12, rows: [{ weight: 1, least: 252 }, { weight: 0, least: 49 }] };
// So much of the last row may be under the foot before that.
const UNDER = 40;
const need = ({ figures, gap, rows }: typeof ROOMY) => figures + 2 * gap + rows.reduce((a, r) => a + r.least, 0);
// With no more racks than this the wall takes half the width.
const FEW = 10;
const grid = "grid lg:grid-cols-[minmax(0,3fr)_minmax(0,2fr)] xl:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]";

// useRows is how high the two rows are, and nothing where the panes stand one under the other, each as high as it is. The
// upper one is as high as the wall in it is drawn, in whole pixels for each of the units of the highest rack; the lower one has
// what that leaves.
function useRows(at: React.RefObject<HTMLElement | null>, units: number): { upper?: number; lower?: number; close: boolean; low: boolean } {
  const rest = useRest(at);
  const beside = useMatch("(min-width: 1024px)");
  if (!beside) return { close: false, low: false };
  const close = rest < need(ROOMY);
  const low = rest < need(CLOSE) - UNDER;
  const { figures, gap, rows } = low ? LOW : close ? CLOSE : ROOMY;
  const [upper, lower] = shareOf(rest - figures - gap, gap, rows) as [number, number];
  const wall = OVER + snapped(upper - OVER, units, rows[0]!.least - OVER);
  return { upper: wall, lower: low ? LOW.rows[1]!.least : Math.max(rows[1]!.least, upper + lower - wall), close, low };
}

export function Dashboard({ me }: { me: S["Me"] }) {
  const { t } = useT();
  const [params, setParams] = useSearchParams();
  const { hash } = useLocation();
  const o = useQuery(ask.overview());
  const rooms = useQuery(ask.rooms());
  // Every rack with what its devices come to, for the warmest and the fullest: the list of the racks page.
  const racks = useQuery(ask.racksCounted());
  const admin = can(me, "admin");
  const panes = useRef<HTMLDivElement>(null);
  // The page is drawn once all it shows has come (or failed), so it comes in one piece: drawn
  // with the counts alone, the rooms filled in under them.
  const settled = (q: { data?: unknown; error: unknown }) => q.data !== undefined || !!q.error;
  const ready = !!o.data && settled(rooms) && settled(racks);
  // It fades in where its skeleton stood, when it had to wait.
  const arrive = useArrive(ready);
  // The power of any time was on the one page there was: a link to it is of the breakdown.
  const view = params.get("view") === "detail" || hash === "#trend" || ["h", "from", "room"].some((k) => params.has(k)) ? "detail" : "now";
  const look = (v: "now" | "detail") =>
    setParams((p) => {
      const n = new URLSearchParams(p);
      if (v === "detail") n.set("view", v);
      else for (const k of ["view", "room", "h", "from", "to", "vs"]) n.delete(k);
      return n;
    });
  if (o.error && !o.data)
    return (
      <>
        <PageHead title={t("overview.title")} />
        <ErrorNote error={o.error} retry={() => o.refetch()} />
      </>
    );
  const d = o.data;
  const actions = (
    <>
      <Segmented value={view} onChange={look} label={t("overview.view")} options={[{ value: "now", label: t("overview.view.now") }, { value: "detail", label: t("overview.view.detail") }]} />
      <Link
        to="/display"
        className="btn"
        // A press is what a browser lets a page have all of the screen for.
        onClick={(e) => !(e.metaKey || e.ctrlKey || e.shiftKey) && void document.documentElement.requestFullscreen?.().catch(() => {})}
      >
        <Monitor size={14} /> {t("display.open")}
      </Link>
    </>
  );
  if (!d || !ready) return <Waiting actions={actions} detail={view === "detail"} />;
  if (d.devices === 0 && d.racks === 0)
    return (
      <div className={arrive}>
        <PageHead title={t("overview.title")} />
        {admin && <Guide o={d} />}
        <Begin me={me} rooms={rooms.data?.items ?? []} />
      </div>
    );
  const rackList = racks.data?.items ?? [];
  const roomList = rooms.data?.items ?? [];
  const failed = rooms.data && racks.data ? null : (rooms.error ?? racks.error);
  // The example data is removed from the import page, by an admin; the head says it is there and
  // leads to it.
  const example = admin && d.example;
  return (
    <div className={arrive}>
      <PageHead
        title={t("overview.title")}
        live={d.collected > 0 && <Pulse />}
        actions={actions}
        facts={
          example && (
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
      {admin && !example && <Guide o={d} />}
      {view === "detail" ? (
        <div data-flow className="grid gap-4 lg:grid-cols-2">
          <Breakdown o={d} rooms={roomList} racks={rackList} />
        </div>
      ) : (
        <Now panes={panes} few={rackList.length <= FEW} units={Math.max(1, ...rackList.map((r) => r.height_u))}>
          {(upper, lower, close, low) => (
            <>
              <Vitals o={d} racks={rackList} close={close} />
              {failed ? (
                <section className="panel p-5">
                  <ErrorNote error={failed} retry={() => (rooms.refetch(), racks.refetch())} />
                </section>
              ) : (
                <Halls rooms={roomList} racks={rackList} high={upper} />
              )}
              <OpenIssues me={me} failed={d.by_status.failed ?? 0} high={upper} />
              {!low && <Lately rooms={roomList} racks={rackList} high={lower} />}
              <Attention o={d} me={me} high={lower} strip={low} />
            </>
          )}
        </Now>
      )}
    </div>
  );
}

// Now is the panes of the view as high as the window leaves.
function Now({ panes, few, units = 42, children }: { panes: React.RefObject<HTMLDivElement | null>; few?: boolean; units?: number; children: (upper?: number, lower?: number, close?: boolean, low?: boolean) => ReactNode }) {
  const { upper, lower, close, low } = useRows(panes, units);
  return (
    <div ref={panes} data-flow className={`${few ? "grid lg:grid-cols-2" : grid} ${close ? "gap-3" : "gap-4"}`}>
      {children(upper, lower, close, low)}
    </div>
  );
}

// Waiting is the page while it waits: its title, and the panes in their places, their headings already in words (they are
// known), blocks for what is counted.
function Waiting({ actions, detail }: { actions: ReactNode; detail: boolean }) {
  const { t } = useT();
  const panes = useRef<HTMLDivElement>(null);
  const lines = (n: number) => (
    <ul className="border-t border-line-soft">
      {Array.from({ length: n }, (_, i) => (
        <li key={i} className="flex h-[37px] items-center gap-4 border-b border-line-soft px-4 last:border-b-0 sm:px-5">
          <Sk w={28} h={18} />
          <SkText w={[140, 120, 160, 110, 150][i % 5]} />
        </li>
      ))}
    </ul>
  );
  const pane = (title: string, high: number | undefined, body: ReactNode, cls = "") => (
    <section className={`panel min-w-0 ${cls}`} style={{ minHeight: high }}>
      <div className="pane-head">
        <h2>{title}</h2>
      </div>
      {body}
    </section>
  );
  return (
    <div role="status" aria-live="polite">
      <span className="sr-only">{t("loading")}</span>
      <PageHead title={t("overview.title")} actions={actions} />
      {detail ? (
        <div className="grid gap-4 lg:grid-cols-2">
          {pane(t("overview.devices"), 520, <div className="px-4 pt-1 sm:px-5"><Sk h={30} /></div>)}
          {pane(t("overview.space.racks"), 520, <div className="px-4 pt-1 sm:px-5"><Sk h={30} /></div>)}
        </div>
      ) : (
        <Now panes={panes}>
          {(upper, lower, close, low) => (
            <>
              {/* The four figures, each with its picture under it. */}
              <section className="panel @container overflow-hidden lg:col-span-full">
                <ul className={`-mr-px -mb-px grid ${evenly(4).grid}`}>
                  {[t("overview.devices"), t("place.power"), t("overview.inlet"), t("overview.space")].map((label) => (
                    <li key={label} className="border-r border-b border-line-soft">
                      <div className={`flex h-full flex-col px-4 text-ink-2 sm:px-5 ${close ? "pt-2.5 pb-2" : "min-h-[132px] pt-3.5 pb-4"}`}>
                        {label}
                        <span className="flex h-8 items-center gap-6 sm:h-[46px]">
                          <Sk w={96} h={28} />
                          {close && <Sk h={28} className="flex-1" />}
                        </span>
                        {!close && (
                          <span className="mt-auto pt-2.5">
                            <Sk h={28} />
                          </span>
                        )}
                      </div>
                    </li>
                  ))}
                </ul>
              </section>
              {/* The wall: racks side by side. */}
              {pane(
                t("overview.rooms"),
                upper,
                <div className="flex gap-1.5 overflow-hidden px-4 pt-[34px] pb-5 sm:px-5">
                  {Array.from({ length: 20 }, (_, i) => (
                    <Sk key={i} h={upper ? upper - 126 : 172} className="min-w-4 flex-1" />
                  ))}
                </div>,
                "max-lg:order-1",
              )}
              {pane(t("overview.issues"), upper, lines(upper ? Math.floor((upper - 54) / 37) : 6))}
              {!low && pane(t("place.title"), lower, <div className="px-4 pt-7 sm:px-5"><Sk h={lower ? lower - 106 : 160} /></div>, "max-lg:order-1")}
              {low ? <section className="panel lg:col-span-full" style={{ minHeight: lower }} /> : pane(t("overview.attention"), lower, lines(lower ? Math.floor((lower - 54) / 37) : 5))}
            </>
          )}
        </Now>
      )}
    </div>
  );
}
