// The reports: what went wrong, by what cause, for how long, of what, and how much of what is to be done about it is done.
// Those that are not done come first. The filters live in the address bar, as on the other lists. A form for a new one
// opens over it, from here or from issues anywhere (newRca).
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Download, Plus, X } from "lucide-react";
import { useEffect, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router";
import { ask } from "../../api/ask";
import { api, type S } from "../../api/client";
import { Empty, ErrorNote, PageHead } from "../../components/Bits";
import { Fact, Flag } from "../../components/Emphasis";
import { Combo, SearchField, Segmented } from "../../components/Fields";
import { can } from "../../components/Header";
import { useToast } from "../../components/Layer";
import { ListBox } from "../../components/ListBox";
import { MoreMenu } from "../../components/MoreMenu";
import { PageFoot, useTurned } from "../../components/Paged";
import { SkText, SkeletonRows, useArrive } from "../../components/Skeleton";
import { formatTime, useT } from "../../i18n";
import { duration } from "../../lib/facts";
import { nameOf, save } from "../../lib/file";
import { useSought } from "../../lib/listquery";
import { causeKinds, counted, mainCause, ofWhat, severities, type Cause, type Rca, type Severity } from "../../lib/rca";
import { offsetOf } from "../../lib/route";
import { noneFor } from "../../lib/where";
import { CauseKind, RcaTabs, SeverityMark, Slats } from "./bits";
import { RcaForm } from "./Form";

type Show = "all" | "open" | "done";

export function RcaList({ me }: { me: S["Me"] }) {
  const ctx = useT();
  const { t, locale } = ctx;
  const go = useNavigate();
  const toast = useToast();
  const operator = can(me, "operator");
  const [params, setParams] = useSearchParams();
  const get = (k: string) => params.get(k) ?? "";
  const show = (["open", "done"].includes(get("show")) ? get("show") : "all") as Show;
  const severity = severities.find((x) => x === get("severity")) ?? "";
  const cause = causeKinds.find((x) => x === get("cause")) ?? "";
  const q = get("q");
  const device = Number(get("device")) || 0;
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
  const query = { state: show === "all" ? undefined : show, severity: severity || undefined, cause: cause || undefined, q: q || undefined, device: device || undefined };
  const list = useQuery({ ...ask.rcas(query), placeholderData: keepPreviousData });
  const { items, page } = useTurned<Rca>(list.data?.items ?? [], offsetOf(params));
  const arrive = useArrive(!!list.data);

  // A form that another page began: the address loses it at once, as in lib/adding.ts.
  const [from, setFrom] = useState<number[] | null>(null);
  const asked = get("add") === "1";
  useEffect(() => {
    if (!asked) return;
    if (operator) setFrom(get("issue").split(",").map(Number).filter((n) => Number.isInteger(n) && n > 0));
    const next = new URLSearchParams(params);
    for (const k of ["add", "issue"]) next.delete(k);
    setParams(next, { replace: true });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [asked]);

  const filtered = !!(q || device || severity || cause || show !== "all");
  const none = !!list.data && list.data.total === 0 && !filtered;
  const late = (list.data?.items ?? []).reduce((n, r) => n + r.numbers.late, 0);
  const add = (
    <button className="btn btn-primary" onClick={() => setFrom([])}>
      <Plus size={14} /> {t("rca.add")}
    </button>
  );
  const file = async (format: "csv" | "xlsx") => {
    const { data, response } = await api.GET("/rcas/export", { params: { query: { ...query, format } }, parseAs: "blob" }).catch(() => ({ data: undefined, response: undefined }));
    if (!response?.ok || !data) return toast(t("error.offline"), "bad");
    save(data as unknown as Blob, nameOf(response, `rca.${format}`));
  };
  return (
    <>
      <PageHead
        title={t("rca.title")}
        facts={
          list.data ? (
            <>
              <Fact of="rca.count" with={{ n: list.data.total }} />
              {late > 0 && <Flag level="bad" of="rca.late" with={{ n: late }} to="/rca/actions?show=late" />}
            </>
          ) : (
            !list.error && <SkText w={90} />
          )
        }
        actions={
          <>
            {!none && (
              <MoreMenu
                label={t("paper.file")}
                bare="phone"
                icon={Download}
                actions={[
                  { label: "Excel (.xlsx)", icon: Download, run: () => void file("xlsx") },
                  { label: "CSV (.csv)", icon: Download, run: () => void file("csv") },
                ]}
              />
            )}
            {operator && !none && add}
          </>
        }
      />
      <RcaTabs />
      <div className="mb-3 flex flex-wrap items-center gap-2.5">
        <SearchField label={t("rca.search")} text={text} setText={setText} className="max-sm:basis-full" />
        <div className="grid basis-full grid-cols-2 gap-2.5 sm:flex sm:basis-auto">
          <div className="min-w-0 sm:w-[150px]">
            <Combo<Severity | ""> label={t("rca.severity")} value={severity} onChange={(v) => update({ severity: v })} options={[{ value: "", label: t("rca.any_severity") }, ...severities.toReversed().map((v) => ({ value: v, label: <SeverityMark of={v} />, text: t(`rca.severity.${v}`) }))]} />
          </div>
          <div className="min-w-0 sm:w-[160px]">
            <Combo<Cause["kind"] | ""> label={t("rca.col.cause")} value={cause} onChange={(v) => update({ cause: v })} options={[{ value: "", label: t("rca.any_cause") }, ...causeKinds.map((v) => ({ value: v, label: <CauseKind of={v} />, text: t(`rca.kind.${v}`) }))]} />
          </div>
        </div>
        <Segmented<Show> label={t("rca.col.state")} value={show} onChange={(v) => update({ show: v === "all" ? null : v })} options={(["all", "open", "done"] as const).map((v) => ({ value: v, label: t(`rca.show.${v}`) }))} />
        {device > 0 && (
          <button className="btn btn-quiet" onClick={() => update({ device: null })}>
            <X size={14} /> {items.flatMap((r) => r.things ?? []).find((x) => x.device_id === device)?.name || t("audit.entity.device")}
          </button>
        )}
      </div>
      {list.error && !list.data ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      ) : (
        <div className="panel overflow-clip">
          <ListBox>
            <table className="table">
              <thead>
                <tr>
                  <th className="sm:w-[38%]">{t("rca.col.title")}</th>
                  <th className="hidden md:table-cell">{t("rca.col.cause")}</th>
                  <th className="hidden xl:table-cell">{t("rca.col.of")}</th>
                  <th className="hidden sm:table-cell">{t("rca.col.started")}</th>
                  <th className="num hidden lg:table-cell">{t("rca.col.lasted")}</th>
                  <th className="hidden sm:table-cell sm:w-[150px]">{t("rca.col.actions")}</th>
                  <th className="sm:w-[96px]">{t("rca.col.state")}</th>
                </tr>
              </thead>
              <tbody ref={page.body} className={`${arrive} ${list.isPlaceholderData ? "opacity-60 transition-opacity" : ""}`}>
                {!list.data && <SkeletonRows rows={6} cols={["", "hidden md:table-cell", "hidden xl:table-cell", "hidden sm:table-cell", "num hidden lg:table-cell", "hidden sm:table-cell", ""]} />}
                {items.map((r) => {
                  const main = mainCause(r);
                  return (
                    <tr key={r.id} data-call={r.numbers.late > 0 ? "bad" : undefined}>
                      <td className="!whitespace-normal">
                        <Link to={`/rca/${r.id}`} className="flex min-w-[150px] items-start gap-2.5 py-[7px] hover:underline">
                          <span className="flex h-5 flex-none items-center">
                            <SeverityMark of={r.severity} settled={r.state === "done"} bare />
                          </span>
                          <span className="flex min-w-0 flex-col">
                            <span className="font-medium [overflow-wrap:anywhere]">{r.title}</span>
                            {/* What the columns have no room for. */}
                            <span className="text-xs text-ink-3 xl:hidden">
                              {ofWhat(t, r)}
                              <span className="sm:hidden">
                                , {formatTime(ctx, r.started_at)}
                              </span>
                            </span>
                          </span>
                        </Link>
                      </td>
                      <td className="hidden md:table-cell">{main ? <CauseKind of={main.kind} /> : <span className="text-ink-3">{t("rca.no_cause")}</span>}</td>
                      <td className="hidden xl:table-cell">
                        <span className="flex items-baseline gap-1.5">
                          <span className="truncate">{ofWhat(t, r)}</span>
                          {(r.things?.length ?? 0) > 1 && <span className="text-ink-3">{counted(t, r.numbers)}</span>}
                        </span>
                      </td>
                      <td className="hidden text-ink-2 tabular-nums sm:table-cell" title={formatTime(ctx, r.started_at, "long")}>
                        {formatTime(ctx, r.started_at)}
                      </td>
                      <td className="num hidden lg:table-cell">{duration(locale, r.numbers.lasted_s)}</td>
                      <td className="hidden sm:table-cell">
                        <Slats of={r.actions} />
                      </td>
                      <td>
                        <span className={r.state === "done" ? "text-ink-2" : "font-medium"}>{t(`rca.state.${r.state}`)}</span>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
            {list.data && items.length === 0 && (
              <Empty
                of={filtered ? "search" : "calm"}
                title={filtered ? t("rca.none_match") : t(noneFor(me, "rca.none"))}
                action={
                  filtered ? (
                    <button className="btn" onClick={() => (setText(""), setParams(new URLSearchParams(), { replace: true }))}>
                      <X size={14} /> {t("devices.clear_filters")}
                    </button>
                  ) : (
                    operator && add
                  )
                }
              />
            )}
          </ListBox>
          <PageFoot page={page} onChange={(o) => update({ offset: o || null })} />
        </div>
      )}
      {from && <RcaForm me={me} issues={from} onClose={() => setFrom(null)} onDone={(r) => go(`/rca/${r.id}`)} />}
    </>
  );
}
