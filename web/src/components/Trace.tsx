// The way of a cable through patch panels, from the port of one device to the port at its far end:
// a column of the places it passes, with the cable between each two in its colour, and why it stops
// where it does when that is not a device's port. A sheet, opened from a port of the network tab, a
// row of the cable list or a cable of the map.
import { useQuery } from "@tanstack/react-query";
import { Route } from "lucide-react";
import { Fragment, type CSSProperties } from "react";
import { Link } from "react-router";
import { ApiError, api, call, type S } from "../api/client";
import { useT } from "../i18n";
import { ErrorNote } from "./Bits";
import { CableStatus, WireKind, wireOf } from "./CableForm";
import { Sheet } from "./Layer";
import { Sk, SkText } from "./Skeleton";

export type TraceOf = { cable: number } | { device: number; port: string };

// useTrace asks for the way of a cable, or of the cable in a device's port.
export function useTrace(of: TraceOf | null) {
  return useQuery({
    queryKey: ["cables", "trace", of],
    queryFn: () =>
      of && "cable" in of
        ? call(api.GET("/cables/{id}/trace", { params: { path: { id: of.cable } } }))
        : call(api.GET("/devices/{id}/trace", { params: { path: { id: of!.device }, query: { port: of!.port } } })),
    enabled: !!of,
    retry: (n, e) => !(e instanceof ApiError && e.status === 404) && n < 2,
  });
}

// Stop is a place the way passes: a device's port at either end, a panel in between (in at one
// port of a pair and out at the other), or where it stops for a reason of its own.
export type Stop = { end?: S["CableEnd"]; out?: string; reason?: string };

// stopsOf puts the cables of a way between the places they join: each cable's far end and the next
// one's near end are the two ports of one pair of a panel.
export function stopsOf(t: S["Trace"]): Stop[] {
  const hops = t.hops;
  const first = hops[0];
  const last = hops[hops.length - 1];
  if (!first || !last) return [];
  const stops: Stop[] = [{ end: first.from, reason: t.start === "device" ? undefined : t.start }];
  for (let i = 1; i < hops.length; i++) stops.push({ end: hops[i - 1]!.to, out: hops[i]!.from?.port });
  // A device that who is signed in does not see is no cable without an end.
  stops.push({ end: last.to, reason: t.end === "device" ? undefined : last.cable.elsewhere ? "elsewhere" : t.end });
  return stops;
}

// mate is the other port of a panel's pair: F3 for R3, R3 for F3.
export const mate = (port: string) => (/^F\d+$/.test(port) ? `R${port.slice(1)}` : /^R\d+$/.test(port) ? `F${port.slice(1)}` : port);

export function TraceSheet({ of, onClose }: { of: TraceOf; onClose: () => void }) {
  const { t } = useT();
  const way = useTrace(of);
  const tr = way.data;
  const gone = way.error instanceof ApiError && way.error.status === 404;
  const stops = tr ? stopsOf(tr) : [];
  const ids = tr?.hops.map((h) => h.cable.id) ?? [];
  const first = tr?.hops[0]?.from;
  const sum = tr && [t("trace.cables", { n: tr.hops.length }), tr.length_m != null ? t("trace.length", { m: tr.length_m }) : tr.hops.length > 1 ? t("trace.no_length") : ""].filter(Boolean).join(", ");
  return (
    <Sheet
      title={t("trace.title")}
      subtitle={tr ? sum : way.isLoading ? <SkText w={140} /> : undefined}
      onClose={onClose}
      footer={
        tr &&
        ids.length > 0 && (
          <>
            {first && (
              <Link to={`/cables/map?device=${first.device_id}`} className="btn">
                {t("detail.net.map")}
              </Link>
            )}
            <Link to={`/labels?cable=${ids.join(",")}`} className="btn">
              {t("trace.labels")}
            </Link>
          </>
        )
      }
    >
      {gone ? (
        <p className="text-ink-2">{t("trace.none")}</p>
      ) : way.error ? (
        <ErrorNote error={way.error} retry={() => way.refetch()} />
      ) : !tr ? (
        <Waiting />
      ) : (
        <ol aria-label={t("trace.title")}>
          {stops.map((s, i) => (
            <Fragment key={i}>
              <StopRow stop={s} />
              {i < tr.hops.length && <CableRow c={tr.hops[i]!.cable} />}
            </Fragment>
          ))}
        </ol>
      )}
    </Sheet>
  );
}

// StopRow is one place of the way: a square for a device's port, an outlined one for a panel the
// way goes through, and a status dot where it stops short, with the words of why.
function StopRow({ stop: s }: { stop: Stop }) {
  const { t } = useT();
  const e = s.end;
  const warn = s.reason === "loop";
  const mark = s.reason ? (
    <span className={`dot ${warn ? "dot-warn" : ""}`} />
  ) : s.out ? (
    <span className="block h-2.5 w-2.5 rounded-[2px] border-[1.5px] border-ink-2" />
  ) : (
    <span className="block h-2.5 w-2.5 rounded-[2px] bg-ink" />
  );
  const why =
    s.reason === "elsewhere" ? t("teams.elsewhere.device") : s.reason === "open" ? t("trace.end.open") : s.reason === "loose" ? t("trace.end.loose", { port: mate(e?.port ?? "") }) : s.reason === "unpaired" ? t("trace.end.unpaired") : s.reason === "loop" ? t("trace.end.loop") : "";
  const place = e && [e.room_name, e.rack_name].filter(Boolean).join(" ");
  return (
    <li className="flex gap-3" data-stop={e ? `${e.device_name} ${e.port}` : s.reason}>
      {/* The mark stands in the middle of the name's line, 20 px high. */}
      <span className="grid h-5 w-3 flex-none place-items-center">{mark}</span>
      <span className="flex min-w-0 flex-col">
        {e && (
          <span className="flex flex-wrap items-baseline gap-x-2">
            <Link to={`/devices/${e.device_id}/network`} className="font-medium hover:underline">
              {e.device_name}
            </Link>
            <span className="mono text-ink-2">{s.out ? `${e.port} / ${s.out}` : e.port}</span>
          </span>
        )}
        {place && <span className="text-xs text-ink-3">{place}</span>}
        {why && <span className={warn ? "text-warn" : "text-ink-2"}>{why}</span>}
      </span>
    </li>
  );
}

// CableRow is the cable between two places: a line down in its kind's colour beside its label, kind,
// length and state.
function CableRow({ c }: { c: S["TracedCable"] }) {
  return (
    <li className="flex gap-3">
      <span className="flex w-3 flex-none justify-center">
        <span data-drawing aria-hidden="true" className="w-[3px]" style={{ background: wireOf(c.kind) } as CSSProperties} />
      </span>
      <span className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 py-2.5 text-ink-2">
        <Link to={`/cables?cable=${c.id}`} className="mono text-ink hover:underline">
          {c.label || `#${c.id}`}
        </Link>
        <WireKind kind={c.kind} />
        {c.length_m != null && <span className="tabular-nums">{c.length_m} m</span>}
        {c.status !== "connected" && <CableStatus status={c.status} />}
      </span>
    </li>
  );
}

// Waiting is the column before the way comes: three places and two cables.
function Waiting() {
  return (
    <div className="flex flex-col gap-5" aria-hidden="true">
      {[0, 1, 2].map((i) => (
        <div key={i} className="flex items-center gap-3">
          <Sk w={10} h={10} />
          <SkText w={i === 1 ? 160 : 120} />
        </div>
      ))}
    </div>
  );
}

// FollowButton opens the way of a cable, or of the cable in a port, in its sheet: the sign alone
// where the row has no room for words. of names the cable or the port for a screen reader, which
// heard the same name on every row of a list.
export function FollowButton({ onClick, words = false, className = "", of }: { onClick: () => void; words?: boolean; className?: string; of?: string }) {
  const { t } = useT();
  return (
    <button
      className={`btn btn-sm btn-quiet ${words ? "" : "btn-icon"} ${className}`}
      onClick={(e) => {
        e.stopPropagation();
        onClick();
      }}
      aria-label={of ? t("trace.follow_of", { name: of }) : t("trace.follow")}
      title={t("trace.follow")}
    >
      <Route size={14} />
      {words && t("trace.follow.short")}
    </button>
  );
}
