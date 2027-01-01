// What all the reports have to be done: the next day first, and each ticked off here as on its report. It is the list that
// somebody works through who did not write them.
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { X } from "lucide-react";
import { Link, useSearchParams } from "react-router";
import { ask } from "../../api/ask";
import type { S } from "../../api/client";
import { Empty, ErrorNote, PageHead } from "../../components/Bits";
import { useThisDay } from "../../components/Calendar";
import { Fact, Flag } from "../../components/Emphasis";
import { SearchField, Segmented } from "../../components/Fields";
import { can } from "../../components/Header";
import { useToast } from "../../components/Layer";
import { ListBox } from "../../components/ListBox";
import { PageFoot, useTurned } from "../../components/Paged";
import { SkText, SkeletonRows, useArrive } from "../../components/Skeleton";
import { Prose } from "../../components/Prose";
import { useT } from "../../i18n";
import { dueText } from "../../lib/due";
import { useListQuery } from "../../lib/listquery";
import { offsetOf } from "../../lib/route";
import { noneFor } from "../../lib/where";
import { firstLine } from "../../lib/markdown";
import { ActionFacts } from "./ActionList";
import { RcaTabs, RemedyKind, SeverityMark, useStep } from "./bits";

const shows = ["open", "late", "done", "all"] as const;
type Show = (typeof shows)[number];

export function RcaActions({ me }: { me: S["Me"] }) {
  const { t } = useT();
  const toast = useToast();
  const today = useThisDay();
  const [params] = useSearchParams();
  const { q, text, setText, update } = useListQuery();
  const show: Show = shows.find((s) => s === params.get("show")) ?? "open";
  const list = useQuery({ ...ask.rcaActions({ state: show === "all" ? undefined : show, q: q || undefined }), placeholderData: keepPreviousData });
  const late = useQuery(ask.rcaActions({ state: "late" })).data?.total ?? 0;
  const { items, page } = useTurned<S["RCATask"]>(list.data?.items ?? [], offsetOf(params));
  const arrive = useArrive(!!list.data);
  const step = useStep();
  const may = can(me, "operator");
  return (
    <>
      <PageHead
        title={t("rca.title")}
        facts={
          list.data ? (
            <>
              <Fact of="rca.task.count" with={{ n: list.data.total }} />
              {late > 0 && <Flag level="bad" of="rca.late" with={{ n: late }} on={show === "late"} onClick={() => update({ show: show === "late" ? null : "late" })} />}
            </>
          ) : (
            !list.error && <SkText w={90} />
          )
        }
      />
      <RcaTabs />
      <div className="mb-3 flex flex-wrap items-center gap-2.5">
        <SearchField label={t("rca.task.search")} text={text} setText={setText} className="max-sm:basis-full" />
        <Segmented<Show> label={t("rca.col.state")} value={show} onChange={(v) => update({ show: v === "open" ? null : v })} options={shows.map((v) => ({ value: v, label: t(`rca.task.${v}`) }))} />
      </div>
      {list.error && !list.data ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      ) : (
        <div className="panel overflow-clip">
          <ListBox>
            <table className="table">
              <thead>
                <tr>
                  <th className="w-[1%]" aria-label={t("rca.task.done")} />
                  <th className="w-[44%]">{t("rca.action.text")}</th>
                  <th className="hidden lg:table-cell">{t("rca.kind")}</th>
                  <th className="hidden sm:table-cell">{t("rca.action.owner")}</th>
                  <th>{t("rca.action.due")}</th>
                  <th className="hidden md:table-cell md:w-[26%]">{t("rca.col.title")}</th>
                </tr>
              </thead>
              <tbody ref={page.body} className={`${arrive} ${list.isPlaceholderData ? "opacity-60 transition-opacity" : ""}`}>
                {!list.data && <SkeletonRows rows={6} cols={["", "", "hidden lg:table-cell", "hidden sm:table-cell", "", "hidden md:table-cell"]} />}
                {items.map((a) => (
                  <tr key={`${a.rca.id} ${a.nr}`} data-call={a.late ? "bad" : undefined}>
                    <td className="align-top">
                      <input
                        type="checkbox"
                        className="check mt-[9px] flex-none"
                        checked={a.done}
                        disabled={!may || step.isPending}
                        aria-label={t("rca.action.done", { what: firstLine(a.text).slice(0, 80) })}
                        onChange={() => step.mutate({ id: a.rca.id, nr: a.nr, version: a.version, body: { done: !a.done } }, { onSuccess: () => toast(t(a.done ? "rca.action.was_opened" : "rca.action.was_done")) })}
                      />
                    </td>
                    <td className="!whitespace-normal">
                      <span className="flex min-w-[140px] flex-col py-[7px]">
                        <Prose text={a.text} className={a.done ? "text-ink-2" : ""} />
                        <ActionFacts of={a} bare />
                        {/* What the columns have no room for. */}
                        <Link to={`/rca/${a.rca.id}`} className="mt-0.5 text-xs text-ink-3 hover:underline md:hidden">
                          {a.rca.name}
                        </Link>
                      </span>
                    </td>
                    <td className="hidden lg:table-cell">
                      <RemedyKind of={a.kind} />
                    </td>
                    <td className="hidden sm:table-cell">{a.owner || <span className="text-ink-3">-</span>}</td>
                    <td className="tabular-nums">
                      {a.done ? (
                        <span className="text-ink-2">{t("rca.action.done_at", { day: a.done_on ?? "" })}</span>
                      ) : a.due_on ? (
                        <span className="flex gap-x-2 py-[7px] max-xl:flex-col">
                          <span className={a.late ? "text-bad" : ""}>{a.due_on}</span>
                          <span className={`max-xl:text-xs ${a.late ? "text-bad" : "text-ink-3"}`}>{dueText(t, today, a.due_on)}</span>
                        </span>
                      ) : (
                        <span className="text-ink-3">{t("rca.task.no_day")}</span>
                      )}
                    </td>
                    <td className="hidden !whitespace-normal md:table-cell">
                      <Link to={`/rca/${a.rca.id}`} className="flex min-w-0 items-baseline gap-2.5 py-[7px] hover:underline">
                        <SeverityMark of={a.severity} settled={a.rca.state === "done"} bare />
                        <span className="[overflow-wrap:anywhere]">{a.rca.name}</span>
                      </Link>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
            {list.data && items.length === 0 && (
              <Empty
                of={q ? "search" : "calm"}
                title={t(q ? "rca.task.none" : show === "late" ? "rca.task.none_late" : show === "open" ? noneFor(me, "rca.task.none_open") : "rca.task.none")}
                action={
                  q && (
                    <button className="btn" onClick={() => setText("")}>
                      <X size={14} /> {t("devices.clear_filters")}
                    </button>
                  )
                }
              />
            )}
          </ListBox>
          <PageFoot page={page} onChange={(o) => update({ offset: o || null })} />
        </div>
      )}
    </>
  );
}
