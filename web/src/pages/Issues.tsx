// The faults of every device in one list: what is wrong, on which machine and where, since when,
// and who has seen it. The filters live in the address bar, so a list can be sent as a link.
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { BellOff, Check, Search, X } from "lucide-react";
import { useEffect, useState } from "react";
import { Link, useSearchParams } from "react-router";
import { api, call, type S } from "../api/client";
import { useManyRooms } from "../api/queries";
import { Empty, ErrorNote, PageHead, Pager } from "../components/Bits";
import { Combo, Segmented, Toggle, useDebounced } from "../components/Fields";
import { can } from "../components/Header";
import { AckButton, AckDialog, AckedBy, FaultText, HealthDot } from "../components/Health";
import { QuietMark, QuietSheet, QuietTag } from "../components/Quiet";
import { SkText, SkeletonRows, useArrive } from "../components/Skeleton";
import { ListBox } from "../components/ListBox";
import { ago, formatTime, useT } from "../i18n";
import { codes, faultLine, faultName, tabOf } from "../lib/health";
import { pastEnd } from "../lib/route";

const PAGE = 50;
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
  const level = get("level") as Level;
  const code = get("code");
  const room = Number(get("room")) || 0;
  const unseen = get("acked") === "no";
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
  // What is typed goes to the address once the typing settles, and what the address says of
  // itself (Back, the menu's link) goes to the field, as in the list of devices.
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

  const query = { q: q || undefined, state, level: level || undefined, code: code || undefined, room: room || undefined, acked: unseen ? ("no" as const) : undefined, limit: PAGE, offset };
  const list = useQuery({
    queryKey: ["issues", query],
    queryFn: () => call(api.GET("/issues", { params: { query } })),
    placeholderData: keepPreviousData,
  });
  const rooms = useQuery({ queryKey: ["rooms"], queryFn: () => call(api.GET("/rooms")) });
  const items = list.data?.items ?? [];
  const total = list.data?.total ?? 0;
  const arrive = useArrive(!!list.data);
  const past = list.data && !list.isPlaceholderData ? pastEnd(offset, PAGE, total) : null;
  useEffect(() => {
    if (past !== null) update({ offset: past });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [past]);
  const filtered = !!(q || level || code || room || unseen || state !== "open");

  // The ones picked, to say of all at once that they are known: a rack that lost its power is
  // thirty of them.
  const [picked, setPicked] = useState<Set<number>>(new Set());
  const [asking, setAsking] = useState(false);
  useEffect(() => setPicked(new Set()), [params]);
  const open = items.filter((i) => !i.closed_at && !i.acked_at);
  const chosen = open.filter((i) => picked.has(i.id));
  const all = open.length > 0 && chosen.length === open.length;
  const toggle = (id: number) =>
    setPicked((s) => {
      const n = new Set(s);
      if (n.has(id)) n.delete(id);
      else n.add(id);
      return n;
    });
  const ended = state !== "open";
  const [quiet, setQuiet] = useState(false);

  return (
    <>
      <PageHead
        title={t("issues.title")}
        facts={
          <>
            {list.data ? <span>{t(state === "open" ? "issues.count" : "issues.count.all", { n: total })}</span> : !list.error && <SkText w={120} />}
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
      <div className="mb-3 flex flex-wrap items-center gap-2">
        <div className="relative min-w-0 basis-full sm:flex-[2_1_240px]">
          <Search size={14} className="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-ink-3" />
          <input className="field pl-8" placeholder={t("issues.search")} value={text} onChange={(e) => setText(e.target.value)} aria-label={t("issues.search")} />
        </div>
        <div className="min-w-0 flex-1 sm:flex-[1_1_150px]">
          <Combo<Level>
            value={level}
            onChange={(v) => update({ level: v })}
            options={[
              { value: "", label: t("issues.any_level") },
              ...(["critical", "warning"] as const).map((l) => ({ value: l as Level, label: <span className="inline-flex items-center gap-2"><HealthDot state={l} />{t(`health.${l}`)}</span>, text: t(`health.${l}`) })),
            ]}
          />
        </div>
        <div className="min-w-0 flex-1 sm:flex-[1_1_190px]">
          <Combo value={code} onChange={(v) => update({ code: v })} options={[{ value: "", label: t("issues.any_code") }, ...codes.map((c) => ({ value: c as string, label: faultName(t, c), text: faultName(t, c) }))]} />
        </div>
        {(rooms.data?.items.length ?? 0) > 1 && (
          <div className="min-w-0 flex-1 sm:flex-[1_1_160px]">
            <Combo value={room} onChange={(v) => update({ room: v })} options={[{ value: 0, label: t("devices.any_room") }, ...rooms.data!.items.map((r) => ({ value: r.id, label: r.name, text: r.name, hint: r.site_name }))]} />
          </div>
        )}
        <span className="flex basis-full flex-wrap items-center gap-x-5 gap-y-2 sm:basis-auto">
          <Segmented<State> value={state} onChange={(v) => update({ state: v === "open" ? null : v })} options={(["open", "closed", "all"] as const).map((v) => ({ value: v, label: t(`issues.state.${v}`) }))} />
          <Toggle checked={unseen} onChange={(v) => update({ acked: v ? "no" : null })} label={t("issues.ack.only_unseen")} />
        </span>
      </div>

      {list.error && !list.data ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      ) : (
        <div className="panel overflow-hidden lg:-mb-14">
          <ListBox>
            <table className="table">
              <thead>
                <tr>
                  {operator && (
                    <th className="w-[36px] !pr-0">
                      <input type="checkbox" className="check" disabled={open.length === 0} checked={all} onChange={() => setPicked(all ? new Set() : new Set(open.map((i) => i.id)))} aria-label={t("issues.select_all")} />
                    </th>
                  )}
                  <th>{t("issues.col.device")}</th>
                  <th>{t("issues.col.what")}</th>
                  <th className="hidden md:table-cell">{t("issues.col.place")}</th>
                  <th className="hidden sm:table-cell">{t("issues.col.since")}</th>
                  {ended && <th className="hidden sm:table-cell">{t("issues.col.ended")}</th>}
                  <th className="hidden lg:table-cell">{t("issues.col.ack")}</th>
                  {operator && <th />}
                </tr>
              </thead>
              <tbody className={`${arrive} ${list.isPlaceholderData ? "opacity-60 transition-opacity" : ""}`}>
                {!list.data && <SkeletonRows rows={10} cols={[...(operator ? ["!pr-0"] : []), "", "", "hidden md:table-cell", "hidden sm:table-cell", "hidden lg:table-cell", ...(operator ? [""] : [])]} />}
                {items.map((i) => {
                  const can = !i.closed_at && !i.acked_at;
                  return (
                    <tr key={i.id} aria-selected={picked.has(i.id)}>
                      {operator && (
                        <td className="!pr-0">{can && <input type="checkbox" className="check" checked={picked.has(i.id)} onChange={() => toggle(i.id)} aria-label={`${i.device_name}, ${faultLine(t, locale, i)}`} />}</td>
                      )}
                      <td>
                        <Link to={`/devices/${i.device_id}`} className="font-medium hover:underline">
                          {i.device_name}
                        </Link>
                      </td>
                      <td className="!whitespace-normal">
                        <Link to={`/devices/${i.device_id}/${tabOf(i.code)}`} className={`flex min-w-[180px] items-center gap-2.5 py-1 hover:underline ${i.closed_at || i.acked_at ? "text-ink-2" : ""}`}>
                          <HealthDot state={i.closed_at ? "unknown" : i.level} title={i.closed_at ? t("issues.ended") : undefined} />
                          <span className="flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-1">
                            <FaultText fault={i} />
                            {!i.closed_at && <QuietTag until={i.quiet_until} />}
                          </span>
                        </Link>
                      </td>
                      <td className="hidden md:table-cell">
                        {i.rack_name ? (
                          <span className="flex items-baseline gap-1.5">
                            {manyRooms && <span className="max-w-[140px] truncate text-ink-3">{i.room_name}</span>}
                            <Link to={`/racks/${i.rack_id}`} className="mono hover:underline">
                              {i.rack_name}
                            </Link>
                          </span>
                        ) : (
                          <span className="text-ink-3">{t("device.no_rack")}</span>
                        )}
                      </td>
                      <td className="hidden text-ink-2 sm:table-cell" title={formatTime(ctx, i.opened_at, "long")}>
                        {ago(ctx, i.opened_at)}
                      </td>
                      {ended && (
                        <td className="hidden text-ink-2 sm:table-cell" title={i.closed_at ? formatTime(ctx, i.closed_at, "long") : undefined}>
                          {i.closed_at ? ago(ctx, i.closed_at) : "-"}
                        </td>
                      )}
                      <td className="hidden max-w-[320px] truncate lg:table-cell">
                        <AckedBy issue={i} />
                      </td>
                      {operator && <td className="text-right">{!i.closed_at && <AckButton id={i.id} acked={!!i.acked_at} what={`${i.device_name}, ${faultLine(t, locale, i)}`} />}</td>}
                    </tr>
                  );
                })}
              </tbody>
            </table>
            {list.data && items.length === 0 && past === null && (
              <Empty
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
          {total > PAGE && (
            <div className="flex justify-end border-t border-line px-3 py-2">
              <Pager offset={offset} limit={PAGE} total={total} onChange={(o) => update({ offset: o || null })} />
            </div>
          )}
        </div>
      )}

      {/* The bar across the foot of the window, as the list of devices has it. */}
      {chosen.length > 0 && (
        <div className="glass-strong fixed inset-x-0 bottom-0 z-30 border-x-0 border-b-0 [animation:fade-in_150ms_ease-out]">
          <div className="mx-auto flex h-14 max-w-[1680px] items-center gap-3 px-4 lg:px-6">
            <span className="font-medium">{t("issues.selected", { n: chosen.length })}</span>
            <button className="btn" onClick={() => setAsking(true)}>
              <Check size={14} /> {t("issues.ack")}
            </button>
            <button className="btn btn-quiet btn-icon ml-auto" onClick={() => setPicked(new Set())} aria-label={t("action.clear")} title={t("action.clear")}>
              <X size={15} />
            </button>
          </div>
        </div>
      )}
      {quiet && <QuietSheet operator={operator} onClose={() => setQuiet(false)} />}
      {asking && <AckDialog ids={chosen.map((i) => i.id)} what={t("issues.selected", { n: chosen.length })} onClose={() => setAsking(false)} onDone={() => setPicked(new Set())} />}
    </>
  );
}
