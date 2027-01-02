// The faults of every device in one list: what is wrong, on which machine and where, since when,
// and who has seen it. The filters live in the address bar, so a list can be sent as a link.
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { BellOff, Check, Search, SearchCheck, X } from "lucide-react";
import { useEffect, useState } from "react";
import { Link, useSearchParams } from "react-router";
import { ask, sizes } from "../api/ask";
import { api, call, type S } from "../api/client";
import { useManyRooms } from "../api/queries";
import { Ago } from "../components/Ago";
import { Empty, ErrorNote, PageHead } from "../components/Bits";
import { usePointer } from "../components/Chart";
import { Counts } from "../components/Counts";
import { Fact, LevelFlags } from "../components/Emphasis";
import { Combo, Segmented, Toggle } from "../components/Fields";
import { FootBar } from "../components/FootBar";
import { can } from "../components/Header";
import { AckButton, AckDialog, AckedBy, FaultText, HealthDot } from "../components/Health";
import { NothingYet } from "../components/NothingYet";
import { QuietMark, QuietSheet, QuietTag } from "../components/Quiet";
import { Tickets } from "../components/Tickets";
import { usePlaceFilter } from "../components/Teams";
import { ReportOf, useReports } from "../components/Reports";
import { SkText, SkeletonRows, useArrive } from "../components/Skeleton";
import { ListBox } from "../components/ListBox";
import { TimeFilter } from "../components/TimeBar";
import { ViewActions, ViewRow } from "../components/Views";
import { formatNumber, formatTime, useT } from "../i18n";
import { useAlive } from "../lib/alive";
import { useBreath } from "../lib/breath";
import { duration } from "../lib/facts";
import { allCodes, faultLine, faultName, groups, issueLink, ofIssue, placePath } from "../lib/health";
import { useSought } from "../lib/listquery";
import { ends, readRange, writeRange, zoomed, type Range } from "../lib/range";
import { offsetOf } from "../lib/route";
import { spanOf, ticksOf, windowOf } from "../lib/spans";
import { newRca } from "../lib/rca";
import { mayNear } from "../lib/where";
import { PageFoot, usePaged } from "../components/Paged";

type State = "open" | "closed" | "all";
type Level = "" | "critical" | "warning";

export default function Issues({ me }: { me: S["Me"] }) {
  const ctx = useT();
  const { t, locale } = ctx;
  const operator = can(me, "operator");
  const manyRooms = useManyRooms();
  const [params, setParams] = useSearchParams();
  const get = (k: string) => params.get(k) ?? "";
  const state = (["closed", "all"].includes(get("state")) ? get("state") : "open") as State;
  // A kind of fault or a level there is not is left out, as on the list of devices.
  const level = (["critical", "warning"] as const).find((l) => l === get("level")) ?? "";
  const code = allCodes.find((c) => c === get("code")) ?? "";
  const group = groups.find((g) => g.name === get("group"))?.name ?? "";
  // The issues of one alert, or one of them: where the links in a message lead. They are listed in whatever state they
  // are, as what became of them is what someone who comes late wants to know.
  const told = /^[0-9a-f]+$/.test(get("told")) ? get("told") : "";
  const ids = get("id").split(",").map(Number).filter((n) => Number.isInteger(n) && n > 0);
  const byLink = !!told || ids.length > 0;
  const room = Number(get("room")) || 0;
  const team = Math.max(0, Number(get("team")) || 0);
  const unseen = get("acked") === "no";
  const offset = offsetOf(params);
  const q = get("q");
  const update = (changes: Record<string, string | number | null>) => {
    const next = new URLSearchParams(params);
    for (const [k, v] of Object.entries(changes)) {
      if (v === null || v === "" || v === 0) next.delete(k);
      else next.set(k, String(v));
    }
    if (!("offset" in changes)) next.delete("offset");
    setParams(next, { replace: true });
  };
  const [text, setText] = useSought(q, (typed) => update({ q: typed }));

  // A time keeps the issues that began or ended in it, as last night; none is all there are.
  const timed = params.has("h") || params.has("from");
  const range: Range | null = timed ? readRange(params) : null;
  const setRange = (r: Range | null) => {
    const next = r ? writeRange(params, r, "") : new URLSearchParams(params);
    if (!r) for (const k of ["h", "from", "to"]) next.delete(k);
    next.delete("offset");
    // What went on in a time is looked at whole: in the list of what is open it is most often nothing.
    if (r && !timed && !next.has("state")) next.set("state", "all");
    setParams(next, { replace: !r || r.from === undefined });
  };
  // Asked for by the minute, so that the same question is the same one while the page is drawn again.
  const minute = Math.floor(Date.now() / 60_000) * 60_000;
  const from = range ? Math.round(ends(range, minute)[0]) : undefined;
  const query = { q: q || undefined, state, from, to: range?.to, level: level || undefined, code: code || undefined, group: (group || undefined) as S["AlertExcept"]["groups"] extends (infer G)[] | undefined ? G | undefined : never, told: told || undefined, id: ids.length ? ids : undefined, room: room || undefined, team: team || undefined, acked: unseen ? ("no" as const) : undefined, };
  const list = usePaged((at) => ask.issues({ ...query, ...at }), offset, { piece: sizes.issues });
  // How many of the same list are critical and how many have a warning, whichever of them is picked. One that is over needs
  // nobody.
  const counted = (of: "critical" | "warning") => ask.issues({ ...query, level: of, limit: 1 });
  const critical = useQuery({ ...counted("critical"), placeholderData: keepPreviousData, enabled: state === "open" }).data?.total;
  const warning = useQuery({ ...counted("warning"), placeholderData: keepPreviousData, enabled: state === "open" }).data?.total;
  const place = usePlaceFilter(room, team, update, false);
  const items = list.data?.items ?? [];
  const total = list.data?.total ?? 0;
  const arrive = useArrive(!!list.data);
  const breathing = useBreath(items.filter((i) => i.level === "critical" && !i.acked_at && !i.closed_at).map((i) => i.id));
  useAlive(list.page.rows, list.data, `${list.isPlaceholderData} ${list.page.start} ${list.page.size} ${JSON.stringify(query)}`);
  const past = list.past;
  useEffect(() => {
    if (past !== null) update({ offset: past });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [past]);
  const filtered = !!(q || level || code || group || room || team || unseen || byLink || timed || state !== "open");
  // With nothing found wrong, whether anything was looked at.
  const overview = useQuery({ queryKey: ["overview"], queryFn: () => call(api.GET("/overview")), enabled: !!list.data && items.length === 0 && !filtered });

  // The ones picked, to say of all at once that they are known, or to write down what was behind them: a rack that lost its
  // power is thirty of them.
  const [picked, setPicked] = useState<Set<number>>(new Set());
  const [asking, setAsking] = useState(false);
  useEffect(() => setPicked(new Set()), [params]);
  const open = items.filter((i) => !i.closed_at && !i.acked_at);
  const mine = (i: S["Issue"]) => operator && mayNear(me, "operator", i.room_id);
  const pickable = items.filter(mine);
  const chosen = pickable.filter((i) => picked.has(i.id));
  const unknown = open.filter((i) => mine(i) && picked.has(i.id));
  const all = pickable.length > 0 && chosen.length === pickable.length;
  const reports = useReports(items.length > 0);
  const toggle = (id: number) =>
    setPicked((s) => {
      const n = new Set(s);
      if (n.has(id)) n.delete(id);
      else n.add(id);
      return n;
    });
  const ended = state !== "open" || byLink;
  // A column for them where there are any: most installations open none.
  const ticketed = items.some((i) => i.tickets.length > 0);
  // The link in an alert opens the question by itself; nothing is said until its button is pressed.
  const [asked, setAsked] = useState(false);
  const askTold = !!told && operator && get("ack") === "1" && !asked && open.length > 0;
  // The axis every row's bar is on: as long as most of the faults of this page need.
  const now = Date.now();
  const axis = windowOf(items.map((i) => Date.parse(i.opened_at)), now);
  const [quiet, setQuiet] = useState(false);

  return (
    <>
      <PageHead
        title={t("issues.title")}
        facts={
          <>
            {list.data ? <Fact of={state === "open" && !byLink ? "issues.count" : "issues.count.all"} with={{ n: total }} /> : !list.error && <SkText w={120} />}
            {list.data && state === "open" && <LevelFlags of={{ critical: "issues.critical", warning: "issues.warning" }} critical={critical} warning={warning} at={level} onPick={(v) => update({ level: v })} />}
            {list.data && <ViewActions page="issues" me={me} />}
            {/* Only a quiet time for everything covers this whole list. */}
            <QuietMark place={{}} onOpen={() => setQuiet(true)} />
          </>
        }
        actions={
          <button className="btn" onClick={() => setQuiet(true)}>
            <BellOff size={14} /> {t("quiet.title")}
          </button>
        }
      />
      <ViewRow page="issues" me={me} />
      <div className="mb-3 flex flex-wrap items-center gap-2.5">
        <div className="relative min-w-0 basis-full sm:flex-[2_1_200px]">
          <Search size={14} className="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-ink-3" />
          <input className="field pl-8" placeholder={t("issues.search")} value={text} onChange={(e) => setText(e.target.value)} aria-label={t("issues.search")} />
        </div>
        {/* All of it is one row in a wide window. In a narrower one what is open and what is closed stands beside the
            search, and the filters share a row of their own: left to break where they would, those two had one to
            themselves. */}
        <div className="grid basis-full grid-cols-2 gap-2.5 sm:order-1 sm:flex min-[1320px]:contents">
          <div className="min-w-0 sm:flex-[1_1_130px]">
            <Combo<Level>
              value={level}
              onChange={(v) => update({ level: v })}
              options={[
                { value: "", label: t("issues.any_level") },
                ...(["critical", "warning"] as const).map((l) => ({ value: l as Level, label: <span className="inline-flex items-center gap-2"><HealthDot state={l} />{t(`health.${l}`)}</span>, text: t(`health.${l}`) })),
              ]}
            />
          </div>
          <div className="min-w-0 sm:flex-[1_1_160px]">
            <Combo<string>
              value={group ? `group:${group}` : code}
              onChange={(v) => update(v.startsWith("group:") ? { group: v.slice(6), code: null } : { code: v, group: null })}
              options={[
                { value: "", label: t("issues.any_code") },
                // Each group, and under it its kinds.
                ...groups.flatMap((g) => [
                  { value: `group:${g.name}`, label: <span className="font-medium">{t(`issue.group.${g.name}`)}</span>, text: t(`issue.group.${g.name}`) },
                  ...g.codes.map((c) => ({ value: c, label: <span className="pl-3">{faultName(t, c)}</span>, text: faultName(t, c) })),
                ]),
              ]}
            />
          </div>
          {place.has && <div className="min-w-0 sm:flex-[1_1_140px]">{place.combo()}</div>}
          <div className={`min-w-0 ${range?.from ? "sm:flex-[1_1_230px]" : "sm:flex-[1_1_140px]"}`}>
            <TimeFilter range={range} onChange={setRange} />
          </div>
        </div>
        <span className="flex basis-full flex-wrap items-center gap-x-5 gap-y-2 sm:basis-auto">
          {!byLink && <Segmented<State> value={state} onChange={(v) => update({ state: v === "open" ? null : v })} options={(["open", "closed", "all"] as const).map((v) => ({ value: v, label: t(`issues.state.${v}`) }))} />}
          <Toggle checked={unseen} onChange={(v) => update({ acked: v ? "no" : null })} label={t("issues.ack.only_unseen")} />
        </span>
      </div>

      {byLink && (
        <div className="mb-3 flex flex-wrap items-center gap-x-4 gap-y-2">
          <span className="font-medium">{t(told ? "issues.of_alert" : "issues.of_link", { n: total })}</span>
          <span className="ml-auto flex gap-2">
            {told && operator && open.length > 0 && (
              <button className="btn btn-primary" onClick={() => (setAsked(false), update({ ack: 1 }))}>
                <Check size={14} /> {t("issues.ack.all", { n: open.length })}
              </button>
            )}
            <button className="btn" onClick={() => setParams(new URLSearchParams(), { replace: true })}>
              {t("issues.see_all")}
            </button>
          </span>
        </div>
      )}
      {(ended || timed) && <Began range={range ?? { hours: "168" }} timed={timed} filter={{ q: q || undefined, state, level: level || undefined, code: code || undefined, group: query.group, room: room || undefined, team: team || undefined, acked: unseen ? "no" : undefined }} onRange={(r) => setRange(r)} />}

      {list.error && !list.data ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      ) : (
        <div className="panel overflow-clip">
          <ListBox>
            <table className="table">
              <thead>
                <tr>
                  {operator && (
                    <th className="w-[1%] !pr-2.5">
                      <input type="checkbox" className="check" disabled={pickable.length === 0} checked={all} onChange={() => setPicked(all ? new Set() : new Set(pickable.map((i) => i.id)))} aria-label={t("issues.select_all")} />
                    </th>
                  )}
                  <th className="hidden sm:table-cell">{t("issues.col.device")}</th>
                  {/* The widest: its words went to five lines beside an empty column. */}
                  <th className="lg:w-[30%] min-[1800px]:w-auto">{t("issues.col.what")}</th>
                  <th className="hidden md:table-cell">{t("issues.col.place")}</th>
                  {ticketed && <th className="hidden lg:table-cell">{t("issues.col.ticket")}</th>}
                  <th className="hidden sm:table-cell">{t("issues.col.since")}</th>
                  {/* With the tickets beside them, the words of an issue need its room on a small window. */}
                  <th className={`hidden w-[14%] min-[1800px]:w-[22%] ${ticketed ? "min-[1440px]:table-cell" : "xl:table-cell"}`}>
                    <span className="flex justify-between font-normal text-ink-3">
                      <span>{t("issues.axis.ago", { span: duration(locale, axis / 1000) })}</span>
                      <span>{t("issues.axis.now")}</span>
                    </span>
                  </th>
                  {ended && <th className="hidden sm:table-cell">{t("issues.col.ended")}</th>}
                  {/* Both as wide as their longest words: an issue acknowledged changed the words in
                      them, and every column moved. */}
                  <th className="hidden w-[150px] min-[1100px]:table-cell min-[1800px]:w-[240px]">{t("issues.col.ack")}</th>
                  {operator && <th className="sm:w-[136px]" />}
                </tr>
              </thead>
              <tbody ref={list.page.body} className={`${arrive} ${list.isPlaceholderData ? "opacity-60 transition-opacity" : ""}`}>
                {!list.data && <SkeletonRows rows={10} cols={[...(operator ? ["!pr-2.5"] : []), "hidden sm:table-cell", "", "hidden md:table-cell", "hidden sm:table-cell", "hidden xl:table-cell", "hidden min-[1100px]:table-cell", ...(operator ? [""] : [])]} />}
                {items.map((i) => {
                  const may = mine(i);
                  return (
                    <tr key={i.id} data-row={i.id} aria-selected={picked.has(i.id)}>
                      {operator && (
                        <td className="!pr-2.5">{may && <input type="checkbox" className="check" checked={picked.has(i.id)} onChange={() => toggle(i.id)} aria-label={`${ofIssue(i)}, ${faultLine(t, locale, i)}`} />}</td>
                      )}
                      <td className="hidden max-w-[200px] truncate sm:table-cell 2xl:max-w-[320px]" title={ofIssue(i)}>
                        {/* A fault of a rack, such as a check due, has the rack where a device stands, and one of the
                            installation dcimsum. */}
                        <Led to={placePath(i, me)} className={`font-medium ${!i.device_id && i.rack_id ? "mono" : ""}`}>
                          {ofIssue(i)}
                        </Led>
                      </td>
                      <td className="!whitespace-normal">
                        <Led to={issueLink(i, me)} className={`flex min-w-[150px] items-center gap-2.5 py-[7px] ${i.closed_at || i.acked_at ? "text-ink-2" : ""}`}>
                          <HealthDot state={i.closed_at ? "unknown" : i.level} title={i.closed_at ? t("issues.ended") : undefined} breathes={breathing.has(i.id)} />
                          <span className="flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-1">
                            {/* On a phone the device heads its fault: as a column of its own, it
                                pushed the button to acknowledge out of the screen. */}
                            <span className="basis-full font-medium [overflow-wrap:anywhere] sm:hidden">{ofIssue(i)}</span>
                            <FaultText fault={i} />
                            {!i.closed_at && <QuietTag until={i.quiet_until} />}
                            {/* Where the columns for them have no room, the place and the time are
                                under the fault: whoever reads this on a phone is on the way there. */}
                            <span className="flex basis-full gap-x-2.5 text-xs text-ink-3 sm:hidden">
                              {i.rack_name && <span className="mono">{[i.rack_name, i.position_u && `U${i.position_u}`].filter(Boolean).join(" ")}</span>}
                              <span><Ago at={i.opened_at} /></span>
                            </span>
                          </span>
                        </Led>
                        {/* Beside the link and not in it: it leads elsewhere. */}
                        <Tickets list={i.tickets} className="ml-[18px] pb-2 text-xs lg:!hidden" />
                      </td>
                      <td className="hidden md:table-cell">
                        {i.rack_name ? (
                          <span className="flex items-baseline gap-1.5">
                            {manyRooms && <span className="max-w-[140px] truncate text-ink-3">{i.room_name}</span>}
                            <Link to={`/racks/${i.rack_id}`} className="mono hover:underline">
                              {i.rack_name}
                            </Link>
                            {i.position_u != null && <span className="mono text-ink-3">U{i.position_u}</span>}
                          </span>
                        ) : (
                          <span className="text-ink-3">{i.device_id ? t("device.no_rack") : i.device_name || i.room_name !== ofIssue(i) ? i.room_name : ""}</span>
                        )}
                      </td>
                      {ticketed && (
                        <td className="hidden max-w-[200px] lg:table-cell">
                          <Tickets list={i.tickets} />
                        </td>
                      )}
                      <td className="hidden text-ink-2 sm:table-cell" title={formatTime(ctx, i.opened_at, "long")}>
                        <Ago at={i.opened_at} />
                      </td>
                      <td className={`hidden ${ticketed ? "min-[1440px]:table-cell" : "xl:table-cell"}`}>
                        <SpanBar issue={i} now={now} axis={axis} />
                      </td>
                      {ended && (
                        <td className="hidden text-ink-2 sm:table-cell" title={i.closed_at ? formatTime(ctx, i.closed_at, "long") : undefined}>
                          {i.closed_at ? <Ago at={i.closed_at} /> : "-"}
                        </td>
                      )}
                      <td className="hidden max-w-[150px] truncate min-[1100px]:table-cell min-[1800px]:max-w-[240px]">
                        <AckedBy issue={i} />
                      </td>
                      {operator && (
                        <td className="text-right">
                          <span className="inline-flex items-center gap-2">
                            <ReportOf issue={i.id} of={reports} className="max-sm:hidden" />
                            {may && !i.closed_at && <AckButton small id={i.id} acked={!!i.acked_at} what={`${ofIssue(i)}, ${faultLine(t, locale, i)}`} />}
                          </span>
                        </td>
                      )}
                    </tr>
                  );
                })}
              </tbody>
            </table>
            {list.data && items.length === 0 && past === null && !filtered && overview.data?.collected === 0 ? (
              <NothingYet me={me} devices={overview.data.devices} words={t("issues.nothing_seen")} />
            ) : list.data && items.length === 0 && past === null && (filtered || !overview.isPending) && (
              <Empty
                of={filtered ? "search" : "calm"}
                title={filtered ? t("issues.none_match") : t("issues.none")}
                action={
                  filtered ? (
                    <button className="btn" onClick={() => (setText(""), setParams(new URLSearchParams(), { replace: true }))}>
                      <X size={14} /> {t("devices.clear_filters")}
                    </button>
                  ) : undefined
                }
              />
            )}
          </ListBox>
          <PageFoot page={list.page} onChange={(o) => update({ offset: o || null })} />
        </div>
      )}

      {/* The bar across the foot of the window, as the list of devices has it. */}
      {chosen.length > 0 && (
        <FootBar>
          <div className="frame flex h-14 pointer-coarse:h-16 items-center gap-3">
            <span className="font-medium">{t("issues.selected", { n: chosen.length })}</span>
            {unknown.length > 0 && (
              <button className="btn" onClick={() => setAsking(true)}>
                <Check size={14} className="max-sm:hidden" /> {t("issues.ack")}
              </button>
            )}
            <Link className="btn" to={newRca(chosen.map((i) => i.id))}>
              <SearchCheck size={14} className="max-sm:hidden" /> {t("rca.of_device")}
            </Link>
            <button className="btn btn-quiet btn-icon ml-auto" onClick={() => setPicked(new Set())} aria-label={t("action.clear")} title={t("action.clear")}>
              <X size={16} />
            </button>
          </div>
        </FootBar>
      )}
      {quiet && <QuietSheet operator={operator} onClose={() => setQuiet(false)} />}
      {askTold && (
        <AckDialog
          told={told}
          what={t("issues.selected", { n: open.length })}
          onClose={() => {
            setAsked(true);
            update({ ack: null });
          }}
        />
      )}
      {asking && <AckDialog ids={unknown.map((i) => i.id)} what={t("issues.selected", { n: unknown.length })} onClose={() => setAsking(false)} onDone={() => setPicked(new Set())} />}
    </>
  );
}

// Began is when the issues of the list began, over it: the hours in which many did are seen at once, and
// dragged out they are what is listed. Of the same as the list is, and of the last week where no time is
// chosen.
function Began({ range, timed, filter, onRange }: { range: Range; timed: boolean; filter: { q?: string; state: State; level?: "critical" | "warning"; code?: string; group?: S["AlertExcept"]["groups"] extends (infer G)[] | undefined ? G | undefined : never; room?: number; team?: number; acked?: "no" }; onRange: (r: Range) => void }) {
  const { t, locale } = useT();
  const minute = Math.floor(Date.now() / 60_000) * 60_000;
  const [from, to] = ends(range, minute);
  const [at, setAt] = usePointer(`${from} ${to}`);
  const query = { from: Math.round(from), to: Math.round(to), ...filter };
  const g = useQuery({ queryKey: ["issues", "graph", query], queryFn: () => call(api.GET("/issues/graph", { params: { query } })), placeholderData: keepPreviousData }).data;
  if (!g) return null;
  const parts = [
    { key: "critical", label: t("health.critical"), values: g.critical, colour: "var(--bad-dot)" },
    { key: "warning", label: t("health.warning"), values: g.warning, colour: "var(--warn-dot)" },
  ];
  const all = [...g.critical, ...g.warning].reduce((a, b) => a + b, 0);
  if (!all) return null;
  return (
    <section className="panel mb-4 px-4 pt-[15px] pb-5 sm:px-5">
      <div className="mb-2 flex min-h-5 flex-wrap items-center gap-x-4 gap-y-1">
        {/* On one line of writing, as they are of two sizes. */}
        <span className="flex items-baseline gap-x-4">
          <h2>{t("issues.began")}</h2>
          {!timed && <span className="text-ink-3">{t("range.7d")}</span>}
        </span>
        <Counts.Names parts={parts} at={at} format={(v) => formatNumber(locale, v)} />
      </div>
      <Counts title={t("issues.began")} frame={{ from: new Date(g.from).getTime(), step: g.step, count: g.count }} parts={parts} height={104} at={at} onAt={setAt} onSpan={(a, b) => onRange(zoomed(range, a, b))} onStep={(a, b) => onRange(zoomed(range, a, b))} />
    </section>
  );
}

// SpanBar is how long a fault has been there, on the axis all the rows share: faults that began
// together, as when a feed went, begin at the same place. Where someone said they know of it, the
// bar goes on thinner.
function SpanBar({ issue: i, now, axis }: { issue: S["Issue"]; now: number; axis: number }) {
  const from = Date.parse(i.opened_at);
  const to = i.closed_at ? Date.parse(i.closed_at) : now;
  const known = i.acked_at ? Math.min(to, Math.max(from, Date.parse(i.acked_at))) : to;
  const colour = i.closed_at ? "var(--off-dot)" : i.level === "critical" ? "var(--bad-dot)" : "var(--warn-dot)";
  const whole = spanOf(from, to, now, axis);
  const loud = spanOf(from, known, now, axis);
  return (
    <span data-drawing aria-hidden="true" className="relative block h-[18px]">
      {/* The axis, in days where it is some days long, in the hours or months it is made of else. */}
      {ticksOf(axis).map((x) => (
        <span key={x} className="absolute inset-y-0 w-px bg-line" style={{ left: `calc(${x * 100}% - ${x}px)` }} />
      ))}
      <span className="absolute top-[7px] h-1 min-w-[3px]" style={{ left: `${whole.left * 100}%`, width: `${whole.width * 100}%`, background: colour, opacity: 0.55 }} />
      <span className="absolute top-[4px] h-2.5 min-w-[3px]" style={{ left: `min(${loud.left * 100}%, calc(100% - 3px))`, width: `${loud.width * 100}%`, background: colour, ...(loud.cut ? { maskImage: "linear-gradient(to right, transparent, black 18px)" } : {}) }} />
    </span>
  );
}

// Led is a link, or words alone where an issue leads no further than this page.
function Led({ to, className, children }: { to: string; className: string; children: React.ReactNode }) {
  if (to === "/issues") return <span className={className}>{children}</span>;
  return (
    <Link to={to} className={`hover:underline ${className}`}>
      {children}
    </Link>
  );
}
