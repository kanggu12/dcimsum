// The work orders: those to be done first, the soonest first, with how far each is and where. The
// filters live in the address bar, as on the other lists.
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Plus, Search, X } from "lucide-react";
import { useEffect, useState } from "react";
import { Link, useSearchParams } from "react-router";
import { ask, sizes } from "../../api/ask";
import { api, call, type S } from "../../api/client";
import { Empty, ErrorNote, PageHead, Pager } from "../../components/Bits";
import { Segmented, Toggle, useDebounced } from "../../components/Fields";
import { can } from "../../components/Header";
import { ListBox } from "../../components/ListBox";
import { SkText, SkeletonRows, useArrive } from "../../components/Skeleton";
import { WorkTicket } from "../../components/Tickets";
import { useT } from "../../i18n";
import { useAdding } from "../../lib/adding";
import { shortTime, spanOf } from "../../lib/quiet";
import { pastEnd } from "../../lib/route";
import { whenOf } from "../../lib/work";
import { OrderForm } from "./OrderForm";

const PAGE = sizes.work;
type Show = "open" | "done" | "all";

// StateWord is a work order's state: a dot as the devices' lights have it, and the word.
export function StateWord({ state }: { state: string }) {
  const { t } = useT();
  const dot = state === "done" ? "dot-ok" : state === "under_way" ? "dot-info" : "";
  return (
    <span className="inline-flex items-center gap-2 whitespace-nowrap">
      <span className={`dot ${dot}`} />
      {t(`work.state.${state}`)}
    </span>
  );
}

// Progress is how many of the steps are done, as a bar with the count beside it.
export function Progress({ done, n }: { done: number; n: number }) {
  const { t } = useT();
  if (n === 0) return <span className="text-ink-3">{t("work.no_steps")}</span>;
  return (
    <span className="flex items-center gap-2.5">
      {/* The slatted track the rack page fills with its units, here with the steps done. */}
      <span data-drawing className="track inline-block h-1.5 w-16 flex-none" aria-hidden="true">
        <span className="in-grow block h-full bg-[var(--data)]" style={{ width: `${(done / n) * 100}%` }} />
      </span>
      <span className="tabular-nums">{t("work.steps_of", { done, n })}</span>
    </span>
  );
}

export function WorkList({ me }: { me: S["Me"] }) {
  const { t, tz } = useT();
  const operator = can(me, "operator");
  const [params, setParams] = useSearchParams();
  const get = (k: string) => params.get(k) ?? "";
  const show = (["done", "all"].includes(get("show")) ? get("show") : "open") as Show;
  const mine = get("mine") === "1";
  const rack = Number(get("rack")) || 0;
  const offset = Number(get("offset")) || 0;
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
  // What is typed goes to the address once the typing settles, as on the other lists.
  const [text, setText] = useState(q);
  const typed = useDebounced(text.trim(), 250);
  useEffect(() => {
    if (q !== typed) setText(q);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [q]);
  useEffect(() => {
    if (typed !== q) update({ q: typed });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [typed]);

  const query = {
    q: q || undefined,
    open: show === "open" || undefined,
    state: show === "done" ? (["done", "called_off"] as ("done" | "called_off")[]) : undefined,
    mine: mine || undefined,
    rack: rack || undefined,
    limit: PAGE,
    offset,
  };
  const rackName = useQuery({ queryKey: ["rack", rack], queryFn: () => call(api.GET("/racks/{id}", { params: { path: { id: rack } } })), enabled: rack > 0 });
  const list = useQuery({ ...ask.work(query), placeholderData: keepPreviousData });
  const items = list.data?.items ?? [];
  const total = list.data?.total ?? 0;
  const ticketed = items.some((w) => w.ticket || w.ticket_url);
  const arrive = useArrive(!!list.data);
  const past = list.data && !list.isPlaceholderData ? pastEnd(offset, PAGE, total) : null;
  useEffect(() => {
    if (past !== null) update({ offset: past });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [past]);
  const filtered = !!(q || mine || rack || show !== "open");
  const [adding, setAdding] = useState(false);
  useAdding(() => setAdding(true), operator);
  const add = (
    <button className="btn btn-primary" onClick={() => setAdding(true)}>
      <Plus size={14} /> {t("work.new")}
    </button>
  );
  // One primary button on a screen: with none yet, the empty list's own is the one.
  const none = !!list.data && total === 0 && !filtered;
  const when = (w: S["WorkOrder"]) => whenOf(w, (a, b) => spanOf(a, b, tz), (a) => shortTime(a, tz)) || (w.window ? t("work.in_window") : "");

  return (
    <>
      <PageHead
        title={t("work.title")}
        facts={list.data ? <span>{t(show === "open" ? "work.count" : "work.count.all", { n: total })}</span> : !list.error && <SkText w={90} />}
        actions={operator && !none && add}
      />
      <div className="mb-3 flex flex-wrap items-center gap-2.5">
        <div className="relative min-w-0 basis-full sm:max-w-[420px] sm:flex-[2_1_240px]">
          <Search size={14} className="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-ink-3" />
          <input className="field pl-8" placeholder={t("work.search")} value={text} onChange={(e) => setText(e.target.value)} aria-label={t("work.search")} />
        </div>
        <span className="flex basis-full flex-wrap items-center gap-x-5 gap-y-2 sm:basis-auto">
          <Segmented<Show> value={show} onChange={(v) => update({ show: v === "open" ? null : v })} options={(["open", "done", "all"] as const).map((v) => ({ value: v, label: t(`work.show.${v}`) }))} />
          {operator && <Toggle checked={mine} onChange={(v) => update({ mine: v ? "1" : null })} label={t("work.mine")} />}
          {/* From a rack's page: those at that rack, until let go. */}
          {rack > 0 && (
            <button className="btn btn-quiet" onClick={() => update({ rack: null })} aria-label={t("work.at_rack.clear", { name: rackName.data?.name ?? "" })}>
              <X size={14} /> {t("work.at_rack", { name: rackName.data?.name ?? "" })}
            </button>
          )}
        </span>
      </div>

      {list.error && !list.data ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      ) : (
        <div className="panel overflow-hidden">
          <ListBox>
            <table className="table">
              <thead>
                <tr>
                  {/* In a large window no wider than a long title is: the columns share what is left. */}
                  <th className="min-[1900px]:w-[24%] min-[2800px]:w-[19%]">{t("work.col.title")}</th>
                  {ticketed && <th className="hidden lg:table-cell">{t("work.ticket")}</th>}
                  <th className="hidden md:table-cell min-[1900px]:w-[18%]">{t("work.col.when")}</th>
                  <th className="hidden lg:table-cell">{t("work.col.who")}</th>
                  <th className="hidden sm:table-cell">{t("work.col.racks")}</th>
                  <th className="hidden sm:table-cell sm:w-[180px]">{t("work.col.steps")}</th>
                  <th className="w-[1%]">{t("work.field.state")}</th>
                </tr>
              </thead>
              <tbody className={`${arrive} ${list.isPlaceholderData ? "opacity-60 transition-opacity" : ""}`}>
                {!list.data && <SkeletonRows rows={6} cols={["", "hidden md:table-cell", "hidden lg:table-cell", "hidden sm:table-cell", "hidden sm:table-cell", ""]} />}
                {items.map((w) => (
                  <tr key={w.id}>
                    <td className="!whitespace-normal">
                      <Link to={`/work/${w.id}`} className="flex min-w-[160px] flex-col py-[7px] hover:underline">
                        <span className="font-medium">{w.title}</span>
                        <span className="text-xs text-ink-3">
                          {t(`work.kind.${w.kind ?? "other"}`)}
                          {/* On a phone the columns beside have no room: when and how far stand under the title. */}
                          <span className="md:hidden">{when(w) && `, ${when(w)}`}</span>
                          <span className="sm:hidden">{w.step_count > 0 && `, ${t("work.steps_of", { done: w.steps_done, n: w.step_count })}`}</span>
                        </span>
                      </Link>
                      {(w.ticket || w.ticket_url) && (
                        <span className="flex pb-2 text-xs lg:hidden">
                          <WorkTicket of={w} />
                        </span>
                      )}
                    </td>
                    {ticketed && (
                      <td className="hidden max-w-[200px] lg:table-cell">
                        <WorkTicket of={w} />
                      </td>
                    )}
                    <td className="mono hidden text-ink-2 md:table-cell">{when(w) || <span className="font-sans text-ink-3">{t("work.no_time")}</span>}</td>
                    <td className="hidden lg:table-cell">{w.assignee || <span className="text-ink-3">{t("work.nobody")}</span>}</td>
                    <td className="hidden sm:table-cell">
                      <span className="flex flex-wrap gap-x-2">
                        {w.racks.map((r) => (
                          <Link key={r.id} to={`/racks/${r.id}`} className="mono hover:underline">
                            {r.name}
                          </Link>
                        ))}
                      </span>
                    </td>
                    <td className="hidden sm:table-cell">
                      <Progress done={w.steps_done} n={w.step_count} />
                    </td>
                    <td>
                      <StateWord state={w.state ?? "draft"} />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
            {list.data && items.length === 0 && past === null && (
              <Empty
                title={filtered ? t("work.none_match") : operator ? t("work.none") : t("work.none_viewer")}
                action={
                  filtered ? (
                    <button className="btn" onClick={() => (setText(""), setParams(new URLSearchParams(), { replace: true }))}>
                      <X size={14} /> {t("devices.clear_filters")}
                    </button>
                  ) : operator ? (
                    add
                  ) : undefined
                }
              />
            )}
          </ListBox>
          {total > PAGE && (
            <div className="flex justify-end border-t border-line px-4 py-2 sm:px-5">
              <Pager offset={offset} limit={PAGE} total={total} onChange={(o) => update({ offset: o || null })} />
            </div>
          )}
        </div>
      )}
      {adding && <OrderForm onClose={() => setAdding(false)} />}
    </>
  );
}
