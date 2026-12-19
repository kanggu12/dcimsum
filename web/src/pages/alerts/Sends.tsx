// The log of messages, the newest first: what was sent where, what is waiting, and what did not
// arrive and why. A row opens the message with what it said, and can send it once more.
import { keepPreviousData, useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { RotateCw } from "lucide-react";
import { useMemo, useState, type ReactNode } from "react";
import { Link, useSearchParams } from "react-router";
import { api, call, type S } from "../../api/client";
import { Empty, ErrorNote, useProblemText } from "../../components/Bits";
import { Combo } from "../../components/Fields";
import { FaultText, HealthDot } from "../../components/Health";
import { Sheet, useToast } from "../../components/Layer";
import { ListBox } from "../../components/ListBox";
import { SkeletonRows, useArrive } from "../../components/Skeleton";
import { formatTime, useT } from "../../i18n";
import type { Fault } from "../../lib/health";
import { olderThan, shownOf } from "../../lib/pages";
import { whyText } from "./words";

const LIMIT = 50;
const states = ["sent", "waiting", "failed"] as const;
type State = (typeof states)[number] | "";

export function Sends({ channels }: { channels: S["AlertChannel"][] }) {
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
  const arrive = useArrive(!!log.data);
  return (
    <>
      <div className="mb-3 flex flex-wrap items-center gap-2">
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
        <div className="panel overflow-hidden">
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
                {items.map((s) => (
                  <tr key={s.id} className="cursor-default" onClick={() => setOpen(s)} tabIndex={0} onKeyDown={(e) => e.key === "Enter" && setOpen(s)}>
                    <td className="mono hidden text-ink-2 sm:table-cell">{formatTime(ctx, s.created_at)}</td>
                    <td className="max-w-[460px] !whitespace-normal">
                      <span className="block py-1 font-medium">{s.title}</span>
                    </td>
                    <td className="hidden max-w-[200px] truncate text-ink-2 md:table-cell">{s.channel_name}</td>
                    <td>
                      <Result send={s} />
                    </td>
                    <td className="num mono hidden text-ink-2 lg:table-cell">{s.attempts}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            {log.data && items.length === 0 && <Empty title={t(channel || state ? "alerts.log.none_match" : "alerts.log.none")} />}
          </ListBox>
          {log.hasNextPage && (
            <div className="flex justify-center border-t border-line px-3 py-2">
              <button className="btn" disabled={log.isFetchingNextPage} onClick={() => log.fetchNextPage()}>
                {log.isFetchingNextPage ? t("loading") : t("audit.older")}
              </button>
            </div>
          )}
        </div>
      )}
      {open && <SendSheet send={open} onClose={() => setOpen(null)} />}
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
type Message = { event: string; opened_count: number; ended_count: number; opened: Told[] | null; ended: Told[] | null };
// A message of a whole room is a thousand issues: the first ones say what it was.
const SHOWN = 50;

function SendSheet({ send: listed, onClose }: { send: S["AlertSend"]; onClose: () => void }) {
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
    [t("alerts.log.reason"), s.error && whyText(t, { error: s.error })],
    [t("alerts.log.answer"), s.status && <span className="mono">{s.status}</span>],
    [t("alerts.log.server"), s.detail && <span className="mono break-words">{s.detail}</span>],
    [t("alerts.log.col.tries"), s.attempts],
    [t("alerts.log.made"), formatTime(ctx, s.created_at, "long")],
    [s.state === "sent" ? t("alerts.log.arrived") : "", s.state === "sent" && formatTime(ctx, s.done_at, "long")],
    [s.state === "waiting" ? t("alerts.state.waiting") : "", s.state === "waiting" && s.next_at && t("alerts.log.next", { at: formatTime(ctx, s.next_at, "long") })],
    [t("alerts.log.by"), s.created_by],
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
        s.kind === "issues" &&
        s.state !== "waiting" && (
          <button className="btn" disabled={again.isPending} onClick={() => again.mutate()}>
            <RotateCw size={14} /> {t("alerts.log.resend")}
          </button>
        )
      }
    >
      <dl className="grid grid-cols-[minmax(100px,auto)_1fr] gap-x-4 gap-y-2">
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
      {message && <Faults title={t("alerts.log.opened")} list={message.opened ?? []} total={message.opened_count} />}
      {message && <Faults title={t("alerts.log.ended")} list={message.ended ?? []} total={message.ended_count} over />}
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
        {shown.map((f) => (
          <li key={f.id} className="flex items-start gap-2.5">
            <span className="flex h-5 items-center">
              <HealthDot state={over ? "unknown" : f.level} title={over ? t("issues.ended") : undefined} />
            </span>
            <span className="min-w-0 flex-1">
              <span className="flex flex-wrap items-baseline gap-x-2">
                <Link to={`/devices/${f.device_id}`} className="hover:underline">
                  {f.device}
                </Link>
                {f.rack && <span className="text-ink-3">{[f.room, f.rack].filter(Boolean).join(" ")}</span>}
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
