// The power that everything draws, and the air at each rack beside it.
import { ChevronRight } from "lucide-react";
import { useMemo, useRef } from "react";
import { Link, useSearchParams } from "react-router";
import type { S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { Combo } from "../../components/Fields";
import { peakOf, PlaceTrend, RackHeat, unread, usePlaceGraph, useRackHeat } from "../../components/PlaceTrend";
import { fitting } from "../../components/Strip";
import { TimeBar, useRange } from "../../components/TimeBar";
import { useT } from "../../i18n";
import { kwText } from "../../lib/facts";
import { queryOf } from "../../lib/range";

type Rack = S["Rack"];

// How many racks have a strip at the most, and what of the pane is not the graph: its head, what the graphs are of and its foot.
const MOST = 14;
const OVER = 105;

// Lately is the last day of it, as high as its pane is to be: the page of the numbers in full has any other time.
export function Lately({ rooms, racks, high }: { rooms: S["Room"][]; racks: Rack[]; high?: number }) {
  const { t, locale } = useT();
  // With fewer racks than go in, their strips are higher.
  const { rows, tall } = fitting((high ?? 300) - OVER, Math.max(1, Math.min(MOST, racks.filter((r) => r.stats?.inlet_max_c != null).length)));
  const heat = useRackHeat(racks, rooms.length > 1, undefined, undefined, rows);
  const read = usePlaceGraph({}, 24);
  const g = read.data;
  const failed = unread(read);
  const top = g ? peakOf(g) : 0;
  const ever = top > 0 || !!heat.g?.racks.length;
  return (
    <section className="panel flex min-w-0 flex-col max-lg:order-1" style={{ minHeight: high }}>
      <div className="pane-head">
        <Link to="/?view=detail#trend" className="group flex items-center gap-1 hover:text-ink">
          <h2>{t("place.title")}</h2>
          <ChevronRight size={14} className="text-ink-3 transition-transform duration-150 group-hover:translate-x-0.5" />
        </Link>
        <span className="ml-auto flex items-baseline gap-4 text-ink-3">
          {top > 0 && <span>{t("place.top", { kw: kwText(locale, top) })}</span>}
          {heat.rows.length > 0 && heat.left > 0 && (
            <Link to="/racks?sort=-inlet" className="hover:text-ink max-sm:hidden">
              {t("place.racks.more", { n: heat.left })}
            </Link>
          )}
        </span>
      </div>
      {failed ? (
        <ErrorNote bare error={failed.error} retry={() => failed.refetch()} />
      ) : g && !ever ? (
        <p className="flex flex-1 items-center justify-center px-4 pb-4 text-ink-3 sm:px-5">{t("overview.unread")}</p>
      ) : (
        <div className={`px-4 pt-1 pb-4 sm:px-5 ${high ? "" : "sm:pb-5"}`}>
          {/* With no rack's air read (devices in no rack only), the warmest air of all of them stands
              there instead: the strips of racks left half the pane empty. */}
          <PlaceTrend plain place={{}} height={tall} beside={heat.g && heat.rows.length === 0 ? undefined : (p) => <RackHeat plain heat={heat} tall={tall} {...p} />} />
        </div>
      )}
    </section>
  );
}

// How far back the front page goes: by the hour, as all of a site is added up.
const days = ["24", "168", "720", "2160", "4320"] as const;

// DayOfPower is the last day of everything or of one room, or any other time: the power in columns,
// beside it the air at each rack as a strip, so that the place and the hour it got warm are read off
// together.
export function DayOfPower({ rooms, racks }: { rooms: S["Room"][]; racks: Rack[] }) {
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
          el.scrollIntoView({ block: "nearest" });
        }
      }}
      className="panel scroll-mt-16 lg:col-span-full"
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
        </div>
      )}
    </section>
  );
}
