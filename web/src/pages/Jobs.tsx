// Jobs: long work, such as collecting from many devices, that goes on after the page that
// started it. The list shows each job's state and progress as events move it on; a job's page
// shows what was asked, how each device went and what the job said at the end.
import { keepPreviousData, useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Square } from "lucide-react";
import { Fragment, useMemo, useRef, useState, type ReactNode } from "react";
import { Link, useNavigate, useParams } from "react-router";
import { By, useBy } from "../components/By";
import { ask, sizes } from "../api/ask";
import { api, call, type S } from "../api/client";
import { Empty, ErrorNote, PageHead, lost, useProblemText, Under } from "../components/Bits";
import { MoreRow, Pager } from "../components/Pager";
import { SkText, SkeletonRows, SkeletonSections, useArrive } from "../components/Skeleton";
import { Toggle } from "../components/Fields";
import { can } from "../components/Header";
import { JobProgress, JobState, jobEnded, realFailed, useJobKind } from "../components/Job";
import { Confirm, useToast } from "../components/Layer";
import { useOrderWords } from "../components/PowerWords";
import { ListBox, ListFoot } from "../components/ListBox";
import { formatTime, useT } from "../i18n";
import { useAlive } from "../lib/alive";
import { duration, humanize, isData, lookup } from "../lib/facts";
import { shownOf } from "../lib/pages";
import { idOf, notThere } from "../lib/route";
import { sourceNames, wayOf, ways } from "../lib/ways";
import { PowerResults } from "./jobs/PowerResults";
import { FixLink, Outcome, Pairs, Section, toldInWords, useErrorText } from "./device/parts";
import { ClockTime, DayRow } from "../components/DayRow";
import { Sign } from "../components/Signs";
import { byDays } from "../lib/bydays";

export default function Jobs({ me }: { me: S["Me"] }) {
  const { id } = useParams();
  // A job's page starts afresh for each job: a filter or page of runs belongs to the job.
  return id ? <JobPage key={id} id={idOf(id)} me={me} /> : <JobList me={me} />;
}

// PAGE is how many jobs the list shows at first and adds each time.
const PAGE = sizes.jobs;

// took is how long a job ran, or has been running.
function took(locale: "en" | "ko", j: { started_at: string | null; finished_at: string | null }): string {
  if (!j.started_at || !j.finished_at) return "";
  return duration(locale, Math.max(0, (Date.parse(j.finished_at) - Date.parse(j.started_at)) / 1000));
}

// mayStop: orders to devices are stopped by those who may give them.
const mayStop = (me: S["Me"], j: S["Job"]) => (j.kind === "power" || j.kind === "put_back" ? me.can_power : can(me, "operator"));

// stopBody is what becomes of a job's work when it is stopped, by what it does.
const stopBody = (kind: string) => (kind === "power" ? "job.power.stop" : kind === "scan" ? "find.stop.body" : kind === "netbox" ? "netbox.job.stop" : "job.stop.body");

// useCancel stops a job, after asking.
function useCancel() {
  const { t } = useT();
  const toast = useToast();
  const problem = useProblemText();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => call(api.POST("/jobs/{id}/cancel", { params: { path: { id } } })),
    onSuccess: (_, id) => {
      toast(t("job.stopping"));
      qc.invalidateQueries({ queryKey: ["job", id] });
      qc.invalidateQueries({ queryKey: ["jobs"] });
    },
    onError: (e) => toast(problem(e), "bad"),
  });
}

// useJobTitle is what a job is called: an order by what was asked and of which device, or of how
// many ("Shut down, cn017"), and any other job by its kind.
function useJobTitle() {
  const { t } = useT();
  const kind = useJobKind();
  const { what } = useOrderWords();
  return (j: S["Job"]) => {
    if (j.kind !== "power" && j.kind !== "put_back") return kind(j.kind);
    const p = (j.params ?? {}) as unknown as Partial<Parameters<typeof what>[0]>;
    const asked = j.kind === "power" && p.action ? what(p as Parameters<typeof what>[0]) : kind(j.kind);
    return `${asked}, ${j.device || t("job.devices", { n: j.total })}`;
  };
}

function JobList({ me }: { me: S["Me"] }) {
  const ctx = useT();
  const { t, locale } = ctx;
  const title = useJobTitle();
  const operator = can(me, "operator");
  const [stopping, setStopping] = useState<S["Job"] | null>(null);
  const cancel = useCancel();
  // The newest jobs, and older ones a page at a time by "older than the last shown", as the audit
  // log pages; events about jobs fetch the list again, so progress moves without a reload.
  const jobs = useInfiniteQuery(ask.jobs());
  const items = useMemo(() => jobs.data?.pages.flatMap((p) => shownOf(p.items, PAGE)) ?? [], [jobs.data]);
  const days = useMemo(() => byDays(items, (j) => j.created_at, ctx.tz), [items, ctx.tz]);
  const running = items.filter((j) => !jobEnded(j.state)).length;
  // Devices held back for an admin to confirm their connection are counted in a column of their
  // own, there only when some job has any.
  const anyHeld = items.some((j) => j.held > 0);
  const nav = useNavigate();
  // The jobs fade in where the skeleton stood, the first time they come.
  const arrive = useArrive(!!jobs.data);
  const rows = useRef<HTMLTableSectionElement>(null);
  useAlive(rows, jobs.data, String(jobs.data?.pages.length));
  return (
    <>
      <PageHead
        title={t("jobs.title")}
        facts={
          // Waiting, a block holds the line of facts, so the head is as tall and the list stays put;
          // not when the list could not be read, which is said under it and waits for nothing.
          !jobs.data ? (
            !jobs.error && <SkText w={140} />
          ) : (
            items.length > 0 && (
              <>
                <span>{jobs.hasNextPage ? t("jobs.newest", { n: items.length }) : t("jobs.count", { n: items.length })}</span>
                {running > 0 && <span>{t("jobs.running", { n: running })}</span>}
              </>
            )
          )
        }
      />
      {jobs.error && !jobs.data ? (
        <ErrorNote error={jobs.error} retry={() => jobs.refetch()} />
      ) : (
        <div className="panel overflow-clip">
          {/* The table while the jobs come too, its rows blocks, so the panel has its shape. */}
          {(items.length > 0 || !jobs.data) && (
            <ListBox>
              <table className="table">
                <thead>
                  <tr>
                    <th>{t("jobs.col.job")}</th>
                    <th>{t("jobs.col.state")}</th>
                    {/* On a phone the progress goes under the state: as a column it ran off the side.
                        Below 1280 px it is as wide as the bar and its count, so that Stop is in sight. */}
                    <th className="hidden sm:table-cell xl:w-[34%]">{t("jobs.col.progress")}</th>
                    {/* On a phone the state and the bar under it say enough, and the job's own page has
                        the counts and Stop; with them here the last column was cut to its "F". */}
                    <th className="num hidden sm:table-cell">{t("jobs.col.failed")}</th>
                    {/* Below 1280 px the yellow of the bar and the state say that some wait: with a long state and a
                        long duration beside this column, Stop was past the side. */}
                    {anyHeld && <th className="num hidden xl:table-cell">{t("jobs.col.held")}</th>}
                    <th className="hidden lg:table-cell">{t("jobs.col.by")}</th>
                    <th className="hidden lg:table-cell">{t("jobs.col.started")}</th>
                    {/* The start and the duration say it too: below 1280 px Stop was past the side. */}
                    <th className="hidden xl:table-cell">{t("jobs.col.ended")}</th>
                    <th className="num hidden md:table-cell">{t("jobs.col.took")}</th>
                    {operator && <th className="hidden w-[60px] sm:table-cell" />}
                  </tr>
                </thead>
                <tbody ref={rows} className={arrive}>
                  {!jobs.data && (
                    <SkeletonRows
                      rows={12}
                      cols={["", "", "hidden sm:table-cell", "num hidden sm:table-cell", "hidden lg:table-cell", "hidden lg:table-cell", "hidden xl:table-cell", "num hidden md:table-cell", ...(operator ? [{ cls: "hidden sm:table-cell", w: 0 }] : [])]}
                    />
                  )}
                  {/* The whole row opens the job; the link in it is the way there by keyboard. A
                      press on the link is the link's alone: the row went there too, and Back
                      then had two entries to go through. */}
                  {days.map((d) => (
                    <Fragment key={`${d.day} ${d.items[0]!.id}`}>
                      <DayRow day={d.day} cols={12} />
                      {d.items.map((j) => (
                    <tr key={j.id} data-row={j.id} className="cursor-default" onClick={() => nav(`/jobs/${j.id}`)}>
                      {/* The words of these two go on a second line before Stop goes past the side. */}
                      <td className="py-[7px] whitespace-normal max-sm:wrap-anywhere">
                        <span className="signed">
                          <Sign of="job" kind={j.kind} />
                          <span>
                            <Link to={`/jobs/${j.id}`} className="font-medium hover:underline" onClick={(e) => e.stopPropagation()}>
                              {title(j)}
                            </Link>
                            <span className="mono ml-2 text-ink-3">#{j.id}</span>
                          </span>
                        </span>
                      </td>
                      {/* 10 px above and below the two lines on a phone, where the row grew to hold them. */}
                      <td className="py-[7px] whitespace-normal max-sm:py-2.5">
                        <JobState job={j} />
                        <div className="mt-1.5 sm:hidden">
                          <JobProgress job={j} />
                        </div>
                      </td>
                      <td className="hidden sm:table-cell">
                        <JobProgress job={j} />
                      </td>
                      <td className={`num hidden tabular-nums sm:table-cell ${realFailed(j) > 0 ? "text-bad" : "text-ink-3"}`}>{realFailed(j)}</td>
                      {anyHeld && <td className={`num hidden tabular-nums xl:table-cell ${j.held > 0 ? "text-warn" : "text-ink-3"}`}>{j.held}</td>}
                      <td className="hidden text-ink-2 lg:table-cell">{j.actor ? <By of={j.actor} /> : t("jobs.by_server")}</td>
                      <td className="hidden lg:table-cell">
                        <ClockTime at={j.started_at || j.created_at} day={d.day} />
                      </td>
                      <td className="hidden xl:table-cell">
                        <ClockTime at={j.finished_at} day={d.day} />
                      </td>
                      <td className="num hidden tabular-nums md:table-cell">{took(locale, j)}</td>
                      {operator && (
                        <td className="hidden text-right sm:table-cell">
                          {!jobEnded(j.state) && mayStop(me, j) && (
                            <button
                              className="btn btn-quiet btn-sm"
                              onClick={(e) => {
                                e.stopPropagation();
                                setStopping(j);
                              }}
                            >
                              <Square className="size-3!" fill="currentColor" /> {t("job.stop")}
                            </button>
                          )}
                        </td>
                      )}
                    </tr>
                      ))}
                    </Fragment>
                  ))}
                </tbody>
              </table>
            </ListBox>
          )}
          {jobs.hasNextPage && (
            <ListFoot middle>
              <MoreRow busy={jobs.isFetchingNextPage} onClick={() => jobs.fetchNextPage()}>
                {t("jobs.older")}
              </MoreRow>
            </ListFoot>
          )}
          {jobs.data && items.length === 0 && (
            <Empty
              of="log"
              title={t("jobs.none")}
              action={
                operator ? (
                  <Link to="/devices" className="btn">
                    {t("jobs.to_devices")}
                  </Link>
                ) : undefined
              }
            />
          )}
        </div>
      )}
      {stopping && (
        <Confirm
          title={t("job.stop.title", { job: `${title(stopping)} #${stopping.id}` })}
          body={t(stopBody(stopping.kind))}
          action={t("job.stop")}
          onClose={() => setStopping(null)}
          onConfirm={() => cancel.mutateAsync(stopping.id)}
        />
      )}
    </>
  );
}

const RUNS = 50;

function JobPage({ id, me }: { id: number; me: S["Me"] }) {
  const ctx = useT();
  const by = useBy();
  const { t, locale } = ctx;
  const title = useJobTitle();
  const errorText = useErrorText();
  const cancel = useCancel();
  const [stopping, setStopping] = useState(false);
  const [failedOnly, setFailedOnly] = useState(false);
  const [offset, setOffset] = useState(0);
  const orderWords = useOrderWords();
  // The job itself; events replace it in the cache as it moves on.
  const job = useQuery({ queryKey: ["job", id], queryFn: () => call(api.GET("/jobs/{id}", { params: { path: { id } } })), enabled: id > 0 });
  const runQuery = { failed: failedOnly || undefined, limit: RUNS, offset };
  const runs = useQuery({
    queryKey: ["jobs", "runs", id, runQuery],
    queryFn: () => call(api.GET("/jobs/{id}/runs", { params: { path: { id }, query: runQuery } })),
    placeholderData: keepPreviousData,
    // Orders to devices are no runs: their rows come from a list of their own. A NetBox has none.
    enabled: id > 0 && !!job.data && job.data.kind !== "power" && job.data.kind !== "netbox",
  });
  const j = job.data;
  const params = (j?.params && typeof j.params === "object" ? j.params : {}) as Record<string, unknown>;
  const deviceIDs = Array.isArray(params.devices) ? (params.devices as number[]) : [];
  // The names of the first devices asked for; a job of ten thousand devices is told by count.
  const shownIDs = deviceIDs.slice(0, 30);
  const names = useQuery({
    queryKey: ["devices", { id: shownIDs }],
    // The API reads a list as one comma-separated value (id=1,2,3), as its description says.
    queryFn: () => call(api.GET("/devices", { params: { query: { id: shownIDs, limit: shownIDs.length } } })),
    enabled: shownIDs.length > 0,
  });
  // The job's sections fade in where the skeleton stood, the first time the job comes.
  const arrive = useArrive(!!j);
  // And the results, when they come after the job.
  const runsArrive = useArrive(!!runs.data);

  if (!(id > 0) || lost(job)) {
    return (
      <>
        <PageHead title={<Under to="/jobs" of={t("jobs.title")} />} />
        <ErrorNote error={id > 0 ? job.error : notThere} retry={id > 0 ? () => job.refetch() : undefined} />
      </>
    );
  }
  // Waiting: the way back to the jobs with a block for the job's name, a line of facts, and its
  // sections, so the page stands as it will.
  if (!j) {
    return (
      <>
        <PageHead
          title={<Under to="/jobs" of={t("jobs.title")} waiting />}
          facts={<SkText w={320} />}
        />
        <SkeletonSections n={2} />
      </>
    );
  }
  const ended = j.summary && typeof j.summary === "object" && Object.keys(j.summary as object).length > 0 ? (j.summary as Record<string, unknown>) : null;
  // A NetBox is named above and its run is a link: their ids say nothing beside them.
  const known = (o: Record<string, unknown>, ...keys: string[]) => Object.fromEntries(Object.entries(o).filter(([k]) => !keys.includes(k)));
  const summary =
    ended && j.kind === "netbox"
      ? { ...Object.fromEntries(["created", "updated", "untouched", "problems", "kept", "gone", "removed"].filter((k) => k in ended).map((k) => [k, ended[k]])), ...known(ended, "netbox_id", "run_id", "name", "outcome") }
      : ended;
  const sources = Array.isArray(params.sources) ? (params.sources as string[]) : [];
  const order = j.kind === "power" ? (params as unknown as Parameters<typeof orderWords.what>[0]) : null;
  const rest = order ? [] : Object.entries(params).filter(([k]) => k !== "devices" && k !== "sources" && !(j.kind === "netbox" && k === "netbox_id"));
  const runItems = runs.data?.items ?? [];
  // A scan's input and counts have words of their own, and so has how a collection's runs ended; the
  // others' are read from their names.
  const named = (k: string) => (j.kind === "scan" ? t(`find.job.${k}`) : j.kind === "netbox" ? lookup(t, `netbox.job.${k}`, humanize(k)) : lookup(t, `job.count.${k}`, humanize(k)));

  return (
    <>
      <PageHead
        title={
          <Under to="/jobs" of={t("jobs.title")}>
            {title(j)}
            {/* No taller than its figures: with a line of the title's height it made the head 3 px taller
                than any other page's. */}
            <span className="mono ml-2 text-[15px] leading-none font-normal text-ink-3">#{j.id}</span>
          </Under>
        }
        facts={
          <>
            <JobState job={j} />
            <span title={j.actor || undefined}>{t("job.by", { who: by(j.actor) || t("jobs.by_server") })}</span>
            <span className="tabular-nums">{formatTime(ctx, j.started_at || j.created_at, "long")}</span>
          </>
        }
        actions={
          <>
            {/* What a look around the network found has a page of its own. */}
            {j.kind === "scan" && can(me, "operator") && (
              <Link to="/devices/find" className="btn">
                {t("find.results")}
              </Link>
            )}
            {j.kind === "netbox" && jobEnded(j.state) && can(me, "admin") && (
              <Link to={`/import?netbox=${String(params.netbox_id)}${ended?.run_id ? `&run=${String(ended.run_id)}` : ""}`} className="btn">
                {t("netbox.report")}
              </Link>
            )}
            {mayStop(me, j) && !jobEnded(j.state) && (
              <button className="btn" onClick={() => setStopping(true)}>
                <Square className="size-3!" fill="currentColor" /> {t("job.stop")}
              </button>
            )}
          </>
        }
      />
      <div className={`panel ${arrive}`}>
        <Section title={t("job.progress.title")}>
          <JobProgress job={j} wide />
          {/* Side by side, or one under the other on a phone, their values in one column. */}
          <dl className="mt-3 flex flex-wrap gap-x-8 gap-y-2.5 max-sm:grid max-sm:grid-cols-[110px_minmax(0,1fr)] max-sm:gap-x-3">
            <div className="flex gap-2 max-sm:contents">
              <dt className="text-ink-3">{t("jobs.col.started")}</dt>
              <dd className="tabular-nums">{formatTime(ctx, j.started_at, "long") || "-"}</dd>
            </div>
            {j.finished_at && (
              <>
                <div className="flex gap-2 max-sm:contents">
                  <dt className="text-ink-3">{t("jobs.col.ended")}</dt>
                  <dd className="tabular-nums">{formatTime(ctx, j.finished_at, "long")}</dd>
                </div>
                <div className="flex gap-2 max-sm:contents">
                  <dt className="text-ink-3">{t("jobs.col.took")}</dt>
                  <dd className="tabular-nums">{took(locale, j)}</dd>
                </div>
              </>
            )}
          </dl>
        </Section>

        {(deviceIDs.length > 0 || sources.length > 0 || rest.length > 0) && (
          <Section title={t("job.asked")}>
            <Pairs
              items={[
                ...(deviceIDs.length > 0
                  ? [
                      {
                        key: "devices",
                        label: t("job.devices", { n: deviceIDs.length }),
                        value: (
                          <span className="flex flex-wrap gap-x-3 gap-y-1">
                            {shownIDs.map((d) => {
                              const n = names.data?.items.find((x) => x.id === d);
                              return n ? (
                                <Link key={d} to={`/devices/${d}`} className="hover:underline">
                                  {n.name}
                                </Link>
                              ) : (
                                <span key={d} className="mono text-ink-3">
                                  #{d}
                                </span>
                              );
                            })}
                            {deviceIDs.length > shownIDs.length && <span className="text-ink-3">{t("detail.more", { n: deviceIDs.length - shownIDs.length })}</span>}
                          </span>
                        ),
                      },
                    ]
                  : []),
                ...(order ? [{ key: "order", label: t("bmcctl.col.what"), value: orderWords.what(order) }] : []),
                ...(sources.length > 0
                  ? [{ key: "sources", label: t("job.sources"), value: sources.map((s) => t((ways as readonly string[]).includes(s) ? `collect.source.${s}` : s)).join(", ") }]
                  : []),
                ...rest.map(([k, v]) => ({ key: k, label: named(k), value: <Plain v={v} /> })),
              ]}
            />
          </Section>
        )}

        {/* A look around the network leaves no runs: what it found is on its own page. Nor does a
            NetBox, whose results are with it. */}
        {j.kind === "scan" || j.kind === "netbox" ? null : j.kind === "power" || j.kind === "put_back" ? (
          <PowerResults job={j.id} steps={j.kind === "put_back" ? "only" : "also"} />
        ) : (
          <Section
            title={t("job.results")}
            extra={runs.data ? t("job.results.count", { n: runs.data.total }) : undefined}
          >
            {/* Beside the title on a wide window, and on its line. */}
            <div className="mb-3 flex flex-wrap items-center gap-3 lg:-mt-1 lg:h-[22px]">
              <Toggle
                checked={failedOnly}
                onChange={(v) => {
                  setFailedOnly(v);
                  setOffset(0);
                }}
                label={t("job.only_failed")}
              />
              <span className="flex-1" />
              {runs.data && <Pager offset={offset} limit={RUNS} total={runs.data.total} onChange={setOffset} />}
            </div>
            {runs.error && !runs.data ? (
              <ErrorNote error={runs.error} retry={() => runs.refetch()} />
            ) : runs.data && runItems.length === 0 ? (
              <p className="text-ink-2">{failedOnly ? t("job.no_failed") : t("job.no_runs")}</p>
            ) : (
              <ListBox of="" className="-mx-2.5">
                <table className="table">
                  <thead>
                    <tr>
                      <th>{t("job.col.device")}</th>
                      <th>{t("detail.history.way")}</th>
                      <th>{t("detail.history.result")}</th>
                      <th className="num">{t("detail.history.took")}</th>
                      <th className="max-sm:hidden">{t("detail.history.error")}</th>
                    </tr>
                  </thead>
                  <tbody className={`${runsArrive} ${runs.isPlaceholderData ? "opacity-60" : ""}`}>
                    {/* The first time only: another page or filter keeps the last rows, dimmed. */}
                    {!runs.data && <SkeletonRows rows={6} cols={["", "", "", "num", ""]} />}
                    {runItems.map((r) => {
                      const why = (
                        <>
                          {r.error_class === "reach_unconfirmed" ? (
                            // The device's page says who changed the connection, and an admin
                            // confirms it there.
                            <Link to={`/devices/${r.device_id}`} className="text-warn underline decoration-line-2 underline-offset-2 hover:decoration-[var(--ink)]">
                              {errorText(r.error_class)}
                            </Link>
                          ) : (
                            r.error_class && <span className={r.outcome === "failed" ? "text-bad" : "text-ink-2"}>{errorText(r.error_class)}</span>
                          )}
                          {r.error_detail && toldInWords(r.error_class ?? "", r.error_detail) && (
                            // Where it is put right is a click away, for the people who can do it there.
                            <span className="ml-2 text-ink-2">
                              {t(`collect.why.not_configured.${wayOf(r.source)}`)}
                              <FixLink cls="not_configured" source={wayOf(r.source)} device={r.device_id} admin={can(me, "admin")} />
                            </span>
                          )}
                          {r.error_detail && r.error_class !== "reach_unconfirmed" && !toldInWords(r.error_class ?? "", r.error_detail) && <span className="mono ml-2 text-[12px] text-ink-3">{r.error_detail}</span>}
                        </>
                      );
                      return (
                        <Fragment key={r.id}>
                          <tr className={r.error_class ? "max-sm:[&>td]:border-b-0" : ""}>
                            <td>
                              <Link to={`/devices/${r.device_id}`} className="font-medium hover:underline">
                                {r.device_name}
                              </Link>
                            </td>
                            <td>{sourceNames[r.source]}</td>
                            {/* Two lines on a phone if it must: "Waiting for confirmation" on one
                                pushed the duration a few pixels past the pane. */}
                            <td className="max-sm:py-2 max-sm:whitespace-normal">
                              <Outcome outcome={r.outcome} cls={r.error_class} />
                            </td>
                            <td className="num tabular-nums">{r.duration_ms != null ? duration(locale, r.duration_ms / 1000) : ""}</td>
                            {/* The reason wraps: cut to one line, the part that says why was the part cut. */}
                            <td className="min-w-[240px] py-1.5 whitespace-normal [overflow-wrap:anywhere] max-sm:hidden">{why}</td>
                          </tr>
                          {/* On a phone the reason has a line of its own, as wide as the table: in a
                              column past the edge, forty pixels of it were in sight. */}
                          {r.error_class && (
                            <tr className="sm:hidden">
                              <td colSpan={4} className="!h-auto !pt-0 !pb-2.5 whitespace-normal [overflow-wrap:anywhere]">
                                {why}
                              </td>
                            </tr>
                          )}
                        </Fragment>
                      );
                    })}
                  </tbody>
                </table>
              </ListBox>
            )}
          </Section>
        )}

        {/* What an order came to is in its rows; their counts under them would say it again. */}
        {summary && j.kind !== "power" && (
          <Section title={t("job.summary")}>
            <Summary value={summary} named={named} />
          </Section>
        )}
      </div>
      {stopping && (
        <Confirm
          title={t("job.stop.title", { job: `${title(j)} #${j.id}` })}
          body={t(stopBody(j.kind))}
          action={t("job.stop")}
          onClose={() => setStopping(false)}
          onConfirm={() => cancel.mutateAsync(j.id)}
        />
      )}
    </>
  );
}


// Plain writes any JSON value for a person: text as it is, numbers and identifiers in the data
// face, lists joined.
function Plain({ v }: { v: unknown }) {
  const { t } = useT();
  if (v === null || v === undefined || v === "") return <span className="text-ink-3">-</span>;
  if (typeof v === "boolean") return <>{v ? t("yes") : t("no")}</>;
  if (Array.isArray(v) && v.every((x) => typeof x !== "object")) return <span className={v.every(isData) ? "mono" : ""}>{v.join(", ")}</span>;
  if (typeof v === "object") return <span className="mono break-all text-ink-2">{JSON.stringify(v)}</span>;
  return <span className={isData(v) ? "mono" : ""}>{String(v)}</span>;
}

// Summary is what a job wrote when it ended. Its shape is the kind's own, so it is drawn by
// shape: an error first, plain values as names and values, lists of records as tables.
// named gives the plain ones their names.
function Summary({ value, named }: { value: Record<string, unknown>; named: (k: string) => string }) {
  const { t } = useT();
  const entries = Object.entries(value);
  const error = typeof value.error === "string" ? value.error : "";
  const plain = entries.filter(([k, v]) => k !== "error" && !(Array.isArray(v) && v.some((x) => typeof x === "object" && x !== null)));
  const tables = entries.filter(([, v]) => Array.isArray(v) && v.some((x) => typeof x === "object" && x !== null)) as [string, Record<string, unknown>[]][];
  return (
    <div className="flex flex-col gap-4">
      {error && (
        <div className="flex items-start gap-2.5">
          <span className="dot dot-bad mt-1.5" />
          <span className="text-bad">
            {t("job.error")}: <span className="mono">{error}</span>
          </span>
        </div>
      )}
      {plain.length > 0 && <Pairs items={plain.map(([k, v]) => ({ key: k, label: named(k), value: <Plain v={v} /> }))} />}
      {tables.map(([k, rows]) => {
        const cols = [...new Set(rows.flatMap((r) => (r && typeof r === "object" ? Object.keys(r) : [])))];
        return (
          <div key={k}>
            <h3 className="mb-2 font-semibold">{humanize(k)}</h3>
            <ListBox of="" className="-mx-2.5">
              <table className="table">
                <thead>
                  <tr>
                    {cols.map((c) => (
                      <th key={c}>{humanize(c)}</th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {rows.map((r, i) => (
                    <tr key={i}>
                      {cols.map((c) => (
                        <td key={c}>{cell(r, c)}</td>
                      ))}
                    </tr>
                  ))}
                </tbody>
              </table>
            </ListBox>
          </div>
        );
      })}
    </div>
  );
}

// cell writes one value of a summary table; a device's id links to it, by name when the row
// has one.
function cell(r: Record<string, unknown>, c: string): ReactNode {
  const v = r[c];
  if (c === "device_id" && typeof v === "number") {
    return (
      <Link to={`/devices/${v}`} className="hover:underline">
        {typeof r.device_name === "string" && r.device_name ? r.device_name : `#${v}`}
      </Link>
    );
  }
  return <Plain v={v} />;
}
