// The log of one side of a machine, or of that side of all machines: how many entries there were over time, by how bad
// they are, and under it the entries themselves, the newest first. A BMC writes of the hardware and the kernel of what
// it met while it ran; each has a log of its own, on the page where that side is looked at.
import { useInfiniteQuery, useQuery, keepPreviousData } from "@tanstack/react-query";
import { X } from "lucide-react";
import { useEffect, useRef, useState, type CSSProperties, type ReactNode } from "react";
import { Link, useLocation, useNavigate, useSearchParams } from "react-router";
import { ask } from "../api/ask";
import type { S } from "../api/client";
import { formatTime, useT } from "../i18n";
import { logAt } from "../lib/health";
import { LOW, useMatch } from "../lib/match";
import { shownOf } from "../lib/pages";
import { reveal } from "../lib/parts";
import { ErrorNote } from "./Bits";
import { usePointer } from "./Chart";
import { Counts, type Part } from "./Counts";
import { Combo, Segmented } from "./Fields";
import { HealthDot } from "./Health";
import { MoreRow } from "./Pager";
import { Sk } from "./Skeleton";
import { LogFoot, useLog } from "./Paged";

type Source = "bmc" | "os";
type Event = S["DeviceEvent"];

// The kinds each side writes of, in the order the server has them (signs.Kinds).
const kindsOf: Record<Source, Event["kind"][]> = {
  bmc: ["memory", "cpu", "pcie", "gpu", "storage", "power", "temperature", "fan", "voltage", "network", "system", "on", "off", "boot", "access", "other"],
  os: ["memory", "cpu", "pcie", "gpu", "storage", "temperature", "network", "system", "boot", "other"],
};

const spans = ["24", "168", "720"] as const;
type Span = (typeof spans)[number];

const colourOf = { critical: "var(--bad-dot)", warning: "var(--warn-dot)", info: "var(--off-dot)" } as const;

export function EventLog({ source, title, device, room, page = 12, span: first = "168", aside, className = "", whole }: {
  source: Source;
  title: string;
  // Of one device, whose entries then have no name, or of a room, or of all.
  device?: number;
  room?: number;
  page?: number;
  span?: Span;
  aside?: ReactNode;
  className?: string;
  // whole is a log that is all of its page, which is read a page at a time.
  whole?: boolean;
}) {
  const ctx = useT();
  const { t } = ctx;
  // What is chosen is the address's: whoever opens a machine from here comes back to the same entries.
  const [params] = useSearchParams();
  const go = useNavigate();
  const { hash } = useLocation();
  const one = <V extends string>(k: string, all: readonly V[], otherwise: V): V => all.find((x) => x === params.get(k)) ?? otherwise;
  const keep = (k: string, v: string, otherwise: string) => {
    const n = new URLSearchParams(params);
    if (v === otherwise) n.delete(k);
    else n.set(k, v);
    // What an issue led to stands behind the #, and stays.
    go({ search: n.toString(), hash }, { replace: true });
  };
  const span = one("time", spans, first);
  const setSpan = (v: Span) => keep("time", v, first);
  // An issue of this log leads here, to the entries it was found from.
  const led = device ? logAt(hash, source) : null;
  const kinds = ["", ...kindsOf[source]] as const;
  const usual = kinds.find((k) => k === led) ?? "";
  const kind = one("kind", kinds, usual);
  const setKind = (v: Event["kind"] | "") => keep("kind", v, usual);
  const [part, setPart] = useState(led && !kind ? led : "");
  const box = useRef<HTMLElement>(null);
  useEffect(() => {
    if (led) reveal(box.current, "start");
  }, [led]);
  // Of all machines most entries are of no matter: a start, somebody who signed in. Of one they tell its story.
  const shown = device ? "all" : "bad";
  const bad = one("show", ["all", "bad"], shown) === "bad";
  const setBad = (v: boolean) => keep("show", v ? "bad" : "all", shown);
  const what = { source, device, room: room || undefined, kind: kind || undefined, q: part || undefined, bad: bad || undefined };
  const graph = useQuery({
    ...ask.eventsGraph(what, span),
    placeholderData: keepPreviousData,
  });
  const g = graph.data;
  // In a low window the entries are given some of the room of the graph over them.
  const high = useMatch(LOW) ? 56 : 104;
  const [at, setAt] = usePointer(`${span}${kind}${part}${bad}`);
  const list = useInfiniteQuery({
    ...ask.events(what, span, page),
    placeholderData: keepPreviousData,
  });
  const items = list.data?.pages.flatMap((p) => shownOf(p.items, page)) ?? [];
  // A time of another year says which, and takes more room: after New Year most of them do.
  const when = items.some((e) => /\d{4}/.test(formatTime(ctx, e.at))) ? "156px" : "112px";
  const log = useLog(items, list, `${source}${span}${kind}${part}${bad}${room ?? 0}`);
  const parts: Part[] = g
    ? ([["critical", g.critical], ["warning", g.warning], ...(bad ? [] : [["info", g.info]])] as [keyof typeof colourOf, number[]][]).map(([key, values]) => ({ key, label: t(`event.level.${key}`), values, colour: colourOf[key] }))
    : [];
  return (
    <section ref={box} data-called="log" data-log="" className={`panel flex min-w-0 scroll-mt-16 flex-col ${led ? "row-marked" : ""} ${className}`} aria-label={title}>
      <div className="pane-head flex-wrap gap-x-7 gap-y-2 py-2.5">
        <h2>{title}</h2>
        <span className="mr-auto">
          {part && (
            <button type="button" className="tag gap-1.5" onClick={() => setPart("")} aria-label={t("event.part.clear", { part })}>
              {part}
              <X size={12} aria-hidden="true" />
            </button>
          )}
        </span>
        {aside}
        <div className="w-[148px]">
          <Combo<Event["kind"] | ""> value={kind} onChange={(v) => setKind(v)} options={[{ value: "", label: t("event.kind.all") }, ...kindsOf[source].map((k) => ({ value: k, label: t(`event.kind.${k}`) }))]} label={t("event.kind")} />
        </div>
        <Segmented value={bad ? "bad" : "all"} onChange={(v) => setBad(v === "bad")} label={t("event.level")} options={[{ value: "bad", label: t("event.bad") }, { value: "all", label: t("event.all") }]} />
        <Segmented value={span} onChange={setSpan} label={t("event.span")} options={spans.map((s) => ({ value: s, label: t(`event.span.${s}`) }))} />
      </div>
      {graph.error && !g && list.error && !list.data ? null : graph.error && !g ? (
        <div className="px-5 pb-4">
          <ErrorNote error={graph.error} retry={() => graph.refetch()} />
        </div>
      ) : (
        <div className="border-t border-line-soft px-4 pt-3 pb-3 sm:px-5">
          <div className="mb-1.5 min-h-5">{g && <Counts.Names parts={parts} at={at} format={(v) => String(v)} />}</div>
          <div style={{ height: high }}>{g && <Counts title={title} frame={{ from: new Date(g.from).getTime(), step: g.step, count: g.count }} parts={parts} height={high} at={at} onAt={setAt} />}</div>
        </div>
      )}
      <ul ref={whole ? log.page.body : undefined} style={{ "--when": when } as CSSProperties} className={`@container border-t border-line ${whole && log.waits ? "opacity-60 transition-opacity" : ""}`}>
        {!list.data &&
          !list.error &&
          [62, 48, 71, 55].map((w, i) => (
            <li key={i} className="border-t border-line-soft px-4 py-2.5 first:border-t-0 sm:px-5">
              <span className="flex h-5 items-center">
                <Sk w={`${w}%`} h={10} />
              </span>
            </li>
          ))}
        {list.error && !list.data && (
          <li className="px-5 py-4">
            {/* One word for both when neither came. */}
            <ErrorNote error={list.error} retry={() => (list.refetch(), graph.error && graph.refetch())} />
          </li>
        )}
        {list.data && items.length === 0 && <li className="px-4 py-6 text-center text-ink-2 sm:px-5">{t(bad ? "event.none.bad" : "event.none")}</li>}
        {items.some((e) => e.private && !e.message) && <li className="border-t border-line-soft px-4 py-2.5 text-ink-3 first:border-t-0 sm:px-5">{t("event.private")}</li>}
        {(whole ? log.items : items).map((e) => (
          <Entry key={e.id} event={e} named={!device} time={formatTime(ctx, e.at)} />
        ))}
      </ul>
      {whole && <LogFoot log={log} />}
      {!whole && list.hasNextPage && (
        <div className="border-t border-line-soft">
          <MoreRow busy={list.isFetchingNextPage} onClick={() => list.fetchNextPage()}>
            {t("event.older")}
          </MoreRow>
        </div>
      )}
    </section>
  );
}

// Entry is one line: when, how bad, on which machine, of what, and the words of the machine itself.
function Entry({ event: e, named, time }: { event: Event; named: boolean; time: string }) {
  const { t } = useT();
  const words = e.message || (["on", "off", "boot"].includes(e.kind) ? t(`event.did.${e.kind}`) : t(`event.kind.${e.kind}`));
  return (
    <li className={`grid items-baseline gap-x-4 gap-y-0.5 border-t border-line-soft px-4 py-2.5 first:border-t-0 sm:px-5 ${named ? "grid-cols-[auto_minmax(0,1fr)] @min-[640px]:grid-cols-[var(--when)_84px_132px_minmax(0,1fr)]" : "grid-cols-[auto_minmax(0,1fr)] @min-[560px]:grid-cols-[var(--when)_132px_minmax(0,1fr)]"}`}>
      <span className="flex items-baseline gap-2.5 whitespace-nowrap text-ink-3 tabular-nums">
        <span className="self-center">
          <HealthDot state={e.level === "info" ? "unknown" : e.level} />
        </span>
        {time}
      </span>
      {named && (
        <Link to={`/devices/${e.device_id}/${e.source === "bmc" ? "bmc" : "software"}`} className="truncate font-medium hover:underline">
          {e.device_name}
        </Link>
      )}
      <span className={`truncate text-ink-2 ${named ? "@max-[640px]:col-start-1" : ""}`}>{e.part || t(`event.kind.${e.kind}`)}</span>
      <span className={`min-w-0 break-words ${named ? "@max-[640px]:col-start-2" : "@max-[560px]:col-span-2"} ${e.level === "info" ? "text-ink-2" : ""}`}>{words}</span>
    </li>
  );
}
