// The log of messages, the newest first: what was sent where, what is waiting, and what did not
// arrive and why. A row opens the message with what it said, and can send it once more.
import { keepPreviousData, useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { RotateCw } from "lucide-react";
import { Fragment, useMemo, useState, type ReactNode } from "react";
import { Link, useSearchParams } from "react-router";
import { By } from "../../components/By";
import { api, call, type S } from "../../api/client";
import { Empty, ErrorNote, useProblemText } from "../../components/Bits";
import { withDays } from "../../components/Code";
import { Combo } from "../../components/Fields";
import { FaultText, HealthDot } from "../../components/Health";
import { Sheet, useToast } from "../../components/Layer";
import { ListBox, ListFoot } from "../../components/ListBox";
import { MoreRow } from "../../components/Pager";
import { SkeletonRows, useArrive } from "../../components/Skeleton";
import { TicketLink } from "../../components/Tickets";
import { formatTime, useT } from "../../i18n";
import type { Fault } from "../../lib/health";
import { olderThan, shownOf } from "../../lib/pages";
import { whyText } from "./words";
import { ClockTime, DayRow } from "../../components/DayRow";
import { byDays } from "../../lib/bydays";

const LIMIT = 50;
const states = ["sent", "waiting", "failed"] as const;
type State = (typeof states)[number] | "";

export function Sends({ channels, admin }: { channels: S["AlertChannel"][]; admin: boolean }) {
  const ctx = useT();
  const { t } = ctx;
  const [params, setParams] = useSearchParams();
  const channel = Number(params.get("channel")) || 0;
  const state = (states.find((s) => s === params.get("state")) ?? "") as State;
  const update = (k: string, v: string | number) => {
    const next = new URLSearchParams(params);
    if (v) next.set(k, String(v));
    else next.delete(k);
    setParams(next, { replace: true });
  };
  const [open, setOpen] = useState<S["AlertSend"] | null>(null);
  const log = useInfiniteQuery({
    queryKey: ["alert-sends", { channel, state }],
    queryFn: ({ pageParam }) => call(api.GET("/alert-sends", { params: { query: { channel: channel || undefined, state: state || undefined, before: pageParam || undefined, limit: LIMIT + 1 } } })),
    initialPageParam: 0,
    getNextPageParam: (last) => olderThan(last.items, LIMIT),
    placeholderData: keepPreviousData,
  });
  const items = useMemo(() => log.data?.pages.flatMap((p) => shownOf(p.items, LIMIT)) ?? [], [log.data]);
  const days = useMemo(() => byDays(items, (s) => s.created_at, ctx.tz), [items, ctx.tz]);
  const arrive = useArrive(!!log.data);
  return (
    <>
      <div className="mb-3 flex flex-wrap items-center gap-2.5">
        <div className="min-w-0 flex-1 sm:w-[200px] sm:flex-none">
          <Combo label={t("alerts.log.col.channel")} value={channel} onChange={(v) => update("channel", v)} options={[{ value: 0, label: t("alerts.log.any_channel") }, ...channels.map((c) => ({ value: c.id, label: c.name, text: c.name }))]} />
        </div>
        <div className="min-w-0 flex-1 sm:w-[160px] sm:flex-none">
          <Combo<State> label={t("alerts.log.col.result")} value={state} onChange={(v) => update("state", v)} options={[{ value: "", label: t("alerts.log.any_state") }, ...states.map((s) => ({ value: s as State, label: t(`alerts.state.${s}`) }))]} />
        </div>
        {log.data && <span className="ml-auto text-ink-2">{t(log.hasNextPage ? "alerts.log.shown_more" : "alerts.log.shown", { n: items.length })}</span>}
      </div>
      {log.error && !log.data ? (
        <ErrorNote error={log.error} retry={() => log.refetch()} />
      ) : (
        <div className="panel overflow-clip">
          <ListBox>
            <table className="table">
              <thead>
                <tr>
                  <th className="hidden sm:table-cell">{t("alerts.log.col.when")}</th>
                  <th>{t("alerts.log.col.message")}</th>
                  <th className="hidden md:table-cell">{t("alerts.log.col.channel")}</th>
                  <th>{t("alerts.log.col.result")}</th>
                  <th className="num hidden lg:table-cell">{t("alerts.log.col.tries")}</th>
                </tr>
              </thead>
              <tbody className={`${arrive} ${log.isPlaceholderData ? "opacity-60 transition-opacity" : ""}`}>
                {!log.data && <SkeletonRows rows={8} cols={["hidden sm:table-cell", "", "hidden md:table-cell", "", "num hidden lg:table-cell"]} />}
                {days.map((d) => (
                  <Fragment key={`${d.day} ${d.items[0]!.id}`}>
                    <DayRow day={d.day} cols={5} />
                    {d.items.map((s) => (
                  <tr key={s.id} className="cursor-default" onClick={() => setOpen(s)} tabIndex={0} onKeyDown={(e) => e.key === "Enter" && setOpen(s)}>
                    <td className="hidden text-ink-2 tabular-nums sm:table-cell">
                      <ClockTime at={s.created_at} day={d.day} />
                    </td>
                    <td className="max-w-[460px] !whitespace-normal">
                      <span className="block pt-1 font-medium sm:pb-1">{withDays(s.title)}</span>
                      {/* On a phone when and where to stand under it: five of the same title in a row said nothing. */}
                      <span className="flex gap-x-2.5 pb-1 text-xs text-ink-3 sm:hidden">
                        <ClockTime at={s.created_at} day={d.day} />
                        <span className="truncate">{s.channel_name}</span>
                        {s.ticket?.key && <span className="mono">{s.ticket.key}</span>}
                      </span>
                    </td>
                    <td className="hidden max-w-[260px] truncate text-ink-2 md:table-cell">
                      {s.channel_name}
                      {s.ticket?.key && <span className="mono ml-2 text-ink-3">{s.ticket.key}</span>}
                    </td>
                    <td>
                      <Result send={s} />
                    </td>
                    <td className="num hidden text-ink-2 lg:table-cell">{s.attempts}</td>
                  </tr>
                    ))}
                  </Fragment>
                ))}
              </tbody>
            </table>
            {log.data && items.length === 0 && <Empty of={channel || state ? "search" : "message"} title={t(channel || state ? "alerts.log.none_match" : "alerts.log.none")} />}
          </ListBox>
          {log.hasNextPage && (
            <ListFoot middle>
              <MoreRow busy={log.isFetchingNextPage} onClick={() => log.fetchNextPage()}>
                {t("audit.older")}
              </MoreRow>
            </ListFoot>
          )}
        </div>
      )}
      {open && <SendSheet send={open} admin={admin} onClose={() => setOpen(null)} />}
    </>
  );
}

// Result is how a message went, and why when it did not arrive.
function Result({ send: s }: { send: S["AlertSend"] }) {
  const { t } = useT();
  const dot = s.state === "failed" ? "dot-bad" : s.state === "sent" ? "dot-ok" : s.error ? "dot-warn" : "";
  return (
    <span className="inline-flex items-center gap-2">
      <span className={`dot ${dot}`} />
      <span>{t(`alerts.state.${s.state}`)}</span>
      {s.error && <span className="hidden text-ink-2 sm:inline">{whyText(t, s)}</span>}
    </span>
  );
}

// What a message holds (internal/alerts, Message), as far as it is shown.
type Told = Fault & { id: number; device_id: number; device: string; room: string; rack: string };
type Message = { event: string; opened_count: number; ended_count: number; again_count?: number; acked_count?: number; opened: Told[] | null; ended: Told[] | null; again?: Told[] | null; acked?: Told[] | null };
// A message of a whole room is a thousand issues: the first ones say what it was.
const SHOWN = 50;

function SendSheet({ send: listed, admin, onClose }: { send: S["AlertSend"]; admin: boolean; onClose: () => void }) {
  const ctx = useT();
  const { t } = ctx;
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  const full = useQuery({ queryKey: ["alert-send", listed.id], queryFn: () => call(api.GET("/alert-sends/{id}", { params: { path: { id: listed.id } } })) });
  const s = full.data ?? listed;
  const message = full.data?.message as Message | undefined;
  const again = useMutation({
    mutationFn: () => call(api.POST("/alert-sends/{id}/resend", { params: { path: { id: s.id } } })),
    onSuccess: () => {
      toast(t("alerts.log.resent", { name: s.channel_name }));
      onClose();
    },
    onError: (e) => toast(problem(e), "bad"),
    onSettled: () => {
      for (const k of ["alert-sends", "alert-channels"]) qc.invalidateQueries({ queryKey: [k] });
    },
  });
  const facts: [string, ReactNode][] = [
    [t("alerts.log.col.channel"), [s.channel_name, t(`alerts.kind.${s.channel_kind}`)].join(", ")],
    [t("alerts.log.col.result"), <Result key="r" send={{ ...s, error: "" }} />],
    [t("alerts.log.ticket"), s.ticket && <TicketLink key="k" ticket={s.ticket} />],
    [t("alerts.log.reason"), s.error && whyText(t, { error: s.error })],
    [t("alerts.log.answer"), s.status && <span className="mono">{s.status}</span>],
    [t("alerts.log.server"), s.detail && <span className="mono break-words">{s.detail}</span>],
    [t("alerts.log.col.tries"), s.attempts],
    [t("alerts.log.made"), formatTime(ctx, s.created_at, "long")],
    [s.state === "sent" ? t("alerts.log.arrived") : "", s.state === "sent" && formatTime(ctx, s.done_at, "long")],
    [s.state === "waiting" ? t("alerts.state.waiting") : "", s.state === "waiting" && s.next_at && t("alerts.log.next", { at: formatTime(ctx, s.next_at, "long") })],
    [t("alerts.log.by"), s.created_by && <By of={s.created_by} />],
    [t("alerts.log.again_of"), s.resend_of && <span className="mono">{s.resend_of}</span>],
    ["Idempotency-Key", <span key="k" className="mono break-all">{s.key}</span>],
  ];
  return (
    <Sheet
      title={s.title}
      onClose={onClose}
      width={600}
      footer={
        // A test is sent from its channel; what waits is on its way already.
        admin && s.kind === "issues" &&
        s.state !== "waiting" && (
          <button className="btn" disabled={again.isPending} onClick={() => again.mutate()}>
            <RotateCw size={14} /> {t("alerts.log.resend")}
          </button>
        )
      }
    >
      <dl className="grid grid-cols-[minmax(100px,auto)_1fr] gap-x-4 gap-y-2.5">
        {facts
          .filter(([, v]) => v || v === 0)
          .map(([k, v]) => (
            <div key={k} className="contents">
              <dt className="text-ink-3">{k}</dt>
              <dd className="min-w-0">{v}</dd>
            </div>
          ))}
      </dl>
      {full.error && (
        <div className="mt-5">
          <ErrorNote error={full.error} retry={() => full.refetch()} />
        </div>
      )}
      {message && message.event === "issues" && <Faults title={t("alerts.log.opened")} list={message.opened ?? []} total={message.opened_count} />}
      {message && message.event === "issues" && <Faults title={t("alerts.log.again")} list={message.again ?? []} total={message.again_count ?? 0} />}
      {message && message.event === "issues" && <Faults title={t("alerts.log.acked")} list={message.acked ?? []} total={message.acked_count ?? 0} over />}
      {message && message.event === "issues" && <Faults title={t("alerts.log.ended")} list={message.ended ?? []} total={message.ended_count} over />}
    </Sheet>
  );
}

// Faults are the issues a message told of, the worst first as the server has them.
function Faults({ title, list, total, over }: { title: string; list: Told[]; total: number; over?: boolean }) {
  const { t } = useT();
  if (!total) return null;
  const shown = list.slice(0, SHOWN);
  return (
    <section className="mt-5 border-t border-line pt-4">
      <h2 className="mb-3 flex items-baseline gap-2">
        {title} <span className="text-xs font-normal text-ink-3">{total}</span>
      </h2>
      <ul className="flex flex-col gap-2">
        {shown.map((f, n) => (
          <li key={f.id || n} className="flex items-start gap-2.5">
            <span className="flex h-5 items-center">
              <HealthDot state={over ? "unknown" : f.level} title={over ? title : undefined} />
            </span>
            <span className="min-w-0 flex-1">
              <span className="flex flex-wrap items-baseline gap-x-2">
                <Link to={f.device_id ? `/devices/${f.device_id}` : `/issues?id=${f.id}`} className="hover:underline">
                  {f.device}
                </Link>
                {/* What is wrong with a rack itself is told by the rack's name already. */}
                {f.rack && <span className="text-ink-3">{[f.room, f.rack !== f.device && f.rack].filter(Boolean).join(" / ")}</span>}
              </span>
              <FaultText fault={f} />
            </span>
          </li>
        ))}
      </ul>
      {total > shown.length && <p className="mt-3 text-ink-2">{t("alerts.log.rest", { n: total - shown.length })}</p>}
    </section>
  );
}
