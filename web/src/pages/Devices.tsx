// The device list: a dense table with its filters in the address bar (a filtered list can be
// sent as a link), sorting by column, paging, and actions on a selection. A row opens a quick
// look on the right; the name opens the device's page.
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowDown, ArrowUp, Plus, RefreshCw, Search, ShieldCheck, X } from "lucide-react";
import { useEffect, useMemo, useState, type ReactNode } from "react";
import { Link, useSearchParams } from "react-router";
import { ApiError, api, call, type S } from "../api/client";
import { useManyRooms } from "../api/queries";
import { Empty, ErrorNote, PageHead, Pager, PowerDot, Status, useProblemText } from "../components/Bits";
import { DeviceForm } from "../components/DeviceForm";
import { Combo, Field, useDebounced } from "../components/Fields";
import { can } from "../components/Header";
import { FaultText, HealthDot, HealthWord } from "../components/Health";
import { Sheet, useToast } from "../components/Layer";
import { ConfirmReach, ReachMark } from "../components/Reach";
import { useWatchJob } from "../components/Watch";
import { ago, formatTime, useT } from "../i18n";
import { withUnit } from "../lib/facts";
import { bytes, lastSeen } from "../lib/format";
import { codes, faultLine, faultName, healths, tabOf } from "../lib/health";
import { pastEnd } from "../lib/route";
import { useNavigateHere } from "../components/Leave";
import { useErrorText } from "./device/parts";
import { SkText, SkeletonRows, useArrive } from "../components/Skeleton";

const statuses = ["active", "planned", "staged", "offline", "decommissioning", "failed"] as const;
const kinds = ["server", "switch", "storage", "pdu", "patch_panel", "other"] as const;
type Status = (typeof statuses)[number];
type Kind = (typeof kinds)[number];
const PAGE = 50;

export function Devices({ me }: { me: S["Me"] }) {
  const { t, locale } = useT();
  const errorText = useErrorText();
  // Where it goes once a save or delete is answered: nowhere if the person left meanwhile.
  const nav = useNavigateHere();
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  const manyRooms = useManyRooms();
  const [params, setParams] = useSearchParams();
  const [text, setText] = useState(params.get("q") ?? "");
  const typed = useDebounced(text.trim(), 250);
  const [selected, setSelected] = useState<Set<number>>(new Set());
  const [peek, setPeek] = useState<S["Device"] | null>(null);
  const [adding, setAdding] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const [filtering, setFiltering] = useState(false);
  const watch = useWatchJob();

  // The filters live in the address bar.
  const get = (k: string) => params.get(k) ?? "";
  const status = get("status") as Status | "";
  const kind = get("kind") as Kind | "";
  const room = Number(get("room")) || 0;
  const power = get("power") as "" | "on" | "off" | "unknown";
  const health = get("health") as "" | (typeof healths)[number];
  const issue = get("issue");
  // "Show" narrows to one kind of trouble; it is one of these at a time.
  const show = (["drift", "failing", "never", "unconfirmed", "unplaced", "collect_off"] as const).find((k) => get(k) === "1") ?? "";
  const flags = {
    drift: show === "drift",
    failing: show === "failing",
    never: show === "never",
    unconfirmed: show === "unconfirmed",
    unplaced: show === "unplaced",
    collect_off: show === "collect_off",
  };
  const sort = get("sort") || "name";
  const offset = Number(get("offset")) || 0;
  // The search is the address bar's too: what is typed goes there once the typing settles, and
  // the list asks with what is there. An address that changes by other means (the menu's link
  // to the plain list, Back) puts its own text in the field; the field kept the old words, and
  // the list went on asking with them.
  const q = get("q");
  useEffect(() => {
    if (q !== typed) setText(q);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [q]);
  const update = (changes: Record<string, string | number | null>, keepPage = false) => {
    const next = new URLSearchParams(params);
    for (const [k, v] of Object.entries(changes)) {
      if (v === null || v === "" || v === 0 || v === "0") next.delete(k);
      else next.set(k, String(v));
    }
    if (!keepPage) next.delete("offset");
    setParams(next, { replace: true });
  };
  useEffect(() => {
    if (typed !== q) update({ q: typed });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [typed]);

  const query = {
    q: q || undefined,
    status: status ? [status] : undefined,
    kind: kind ? [kind] : undefined,
    room: room || undefined,
    power: power || undefined,
    health: health || undefined,
    issue: issue || undefined,
    drift: flags.drift || undefined,
    failing: flags.failing || undefined,
    never: flags.never || undefined,
    unconfirmed: flags.unconfirmed || undefined,
    unplaced: flags.unplaced || undefined,
    collect_off: flags.collect_off || undefined,
    sort,
    limit: PAGE,
    offset,
  };
  const list = useQuery({
    queryKey: ["devices", query],
    queryFn: () => call(api.GET("/devices", { params: { query } })),
    placeholderData: keepPreviousData,
  });
  const rooms = useQuery({ queryKey: ["rooms"], queryFn: () => call(api.GET("/rooms")) });
  const items = list.data?.items ?? [];
  const total = list.data?.total ?? 0;
  // The rows fade in where the skeleton stood, the first time they come (not on paging).
  const arrive = useArrive(!!list.data);
  // A device that left the page (deleted elsewhere, or filtered out by a change) leaves the
  // selection too: a bulk action went on to name it, and was refused for a device not shown.
  useEffect(() => {
    if (!list.data || list.isPlaceholderData) return;
    const shown = new Set(list.data.items.map((d) => d.id));
    setSelected((s) => ([...s].every((id) => shown.has(id)) ? s : new Set([...s].filter((id) => shown.has(id)))));
  }, [list.data, list.isPlaceholderData]);
  const filtered = !!(q || status || kind || room || power || health || issue || show);
  // An offset past the end (an old link, the last rows deleted) goes to the last page; until it
  // has, the list is not called empty.
  const past = list.data && !list.isPlaceholderData ? pastEnd(offset, PAGE, total) : null;
  useEffect(() => {
    if (past !== null) update({ offset: past }, true);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [past]);

  // A selection is of devices on the page being looked at; another page or filter starts again.
  useEffect(() => setSelected(new Set()), [params]);
  const allOnPage = items.length > 0 && items.every((d) => selected.has(d.id));
  const toggle = (id: number) =>
    setSelected((s) => {
      const n = new Set(s);
      if (n.has(id)) n.delete(id);
      else n.add(id);
      return n;
    });

  const collect = useMutation({
    mutationFn: (ids: number[]) => call(api.POST("/collect", { body: { device_ids: ids } })),
    onSuccess: (r, ids) => {
      toast(t("devices.collect.started", { n: ids.length }));
      qc.invalidateQueries({ queryKey: ["jobs"] });
      // Its end is told wherever the person is by then, with the way to the job.
      watch({ job: r.job_id, to: `/jobs/${r.job_id}`, n: ids.length });
    },
    onError: (e) => (e instanceof ApiError && e.status === 503 ? toast(t("devices.collect.off"), "info") : toast(problem(e), "bad")),
  });
  const bulk = useMutation({
    mutationFn: (set: S["BulkSet"]) =>
      call(api.POST("/devices/bulk", { body: { items: items.filter((d) => selected.has(d.id)).map((d) => ({ id: d.id, version: d.version })), set } })),
    onSuccess: (r) => {
      toast(t("devices.bulk.done", { n: r.items.length }));
      setSelected(new Set());
      qc.invalidateQueries({ queryKey: ["devices"] });
      qc.invalidateQueries({ queryKey: ["overview"] });
    },
    onError: (e) => toast(problem(e), "bad"),
  });

  const operator = can(me, "operator");
  const admin = can(me, "admin");
  // The selected devices that wait for an admin to confirm how they are reached: an admin can
  // confirm them from the bar, the others in the selection are left as they are.
  const waiting = items.filter((d) => selected.has(d.id) && d.reach_unconfirmed);
  // high is a reading: the first press puts the highest on top, which is what one looks for.
  const sortBy = (col: string, high?: boolean) => update({ sort: sort === (high ? `-${col}` : col) ? (high ? col : `-${col}`) : high ? `-${col}` : col });
  const Th = ({ col, high, children, className = "" }: { col?: string; high?: boolean; children?: React.ReactNode; className?: string }) => {
    const on = col && (sort === col || sort === `-${col}`);
    return (
      <th className={className} aria-sort={on ? (sort.startsWith("-") ? "descending" : "ascending") : undefined}>
        {col ? (
          <button className={`inline-flex items-center gap-1 ${on ? "text-ink" : "hover:text-ink"}`} onClick={() => sortBy(col, high)}>
            {children}
            {on && (sort.startsWith("-") ? <ArrowDown size={12} /> : <ArrowUp size={12} />)}
          </button>
        ) : (
          children
        )}
      </th>
    );
  };

  const roomOptions = useMemo(
    () => [{ value: 0, label: t("devices.any_room") }, ...(rooms.data?.items ?? []).map((r) => ({ value: r.id, label: r.name, text: r.name, hint: r.site_name }))],
    [rooms.data, t],
  );
  // The four "any …" filters share one width (150 px and an even share of what is left: they
  // were 130 to 160 and looked ragged); what to show takes more, for its longer choices.
  // The filters, each a combo: in a row on a wide window, in a sheet of labelled fields on a
  // phone. The room's only when there is more than one room to choose. A combo is made for the
  // id its label names in the sheet: made once without one, the sheet's labels named nothing.
  const filterBy: { key: string; label: string; width: string; combo: (id?: string) => ReactNode }[] = [
    {
      key: "health",
      label: t("health"),
      width: "sm:flex-[1_1_150px]",
      // How a device is doing, or one kind of fault: one choice of both, as a fault says the first.
      combo: (id) => (
        <Combo
          id={id}
          value={issue ? `issue:${issue}` : health}
          onChange={(v) => update(v.startsWith("issue:") ? { issue: v.slice(6), health: null } : { health: v, issue: null })}
          options={[
            { value: "", label: t("health.any") },
            ...healths.map((h) => ({ value: h as string, label: <HealthWord state={h} />, text: t(`health.${h}`) })),
            ...codes.map((c) => ({ value: `issue:${c}`, label: faultName(t, c), text: faultName(t, c) })),
          ]}
        />
      ),
    },
    {
      key: "status",
      label: t("device.status"),
      width: "sm:flex-[1_1_150px]",
      combo: (id) => (
        <Combo
          id={id}
          value={status}
          onChange={(v) => update({ status: v })}
          options={[{ value: "" as Status | "", label: t("devices.any_status") }, ...statuses.map((s) => ({ value: s as Status | "", label: <Status status={s} />, text: t(`status.${s}`) }))]}
        />
      ),
    },
    {
      key: "kind",
      label: t("device.kind"),
      width: "sm:flex-[1_1_150px]",
      combo: (id) => <Combo id={id} value={kind} onChange={(v) => update({ kind: v })} options={[{ value: "" as Kind | "", label: t("devices.any_kind") }, ...kinds.map((k) => ({ value: k as Kind | "", label: t(`kind.${k}`) }))]} />,
    },
    ...(roomOptions.length > 2
      ? [{ key: "room", label: t("devices.filter.room"), width: "sm:flex-[1_1_150px]", combo: (id?: string) => <Combo id={id} value={room} onChange={(v) => update({ room: v })} options={roomOptions} /> }]
      : []),
    {
      key: "power",
      label: t("devices.col.power"),
      width: "sm:flex-[1_1_150px]",
      combo: (id) => (
        <Combo
          id={id}
          value={power}
          onChange={(v) => update({ power: v })}
          options={[
            { value: "" as const, label: t("devices.any_power") },
            { value: "on" as const, label: t("power.on") },
            { value: "off" as const, label: t("power.off") },
            { value: "unknown" as const, label: t("power.unknown") },
          ]}
        />
      ),
    },
    {
      key: "show",
      label: t("devices.filter.show"),
      width: "sm:flex-[1_1_196px]",
      combo: (id) => (
        <Combo
          id={id}
          value={show}
          onChange={(v) => update({ drift: null, failing: null, never: null, unconfirmed: null, unplaced: null, collect_off: null, ...(v ? { [v]: "1" } : {}) })}
          options={[
            { value: "" as typeof show, label: t("devices.show_all") },
            ...(["failing", "drift", "unconfirmed", "never", "collect_off", "unplaced"] as const).map((k) => ({ value: k as typeof show, label: t(`devices.only_${k}`) })),
          ]}
        />
      ),
    },
  ];
  // How many of them are set, on the phone's button.
  const chosen = [status, kind, room, power, health || issue, show].filter(Boolean).length;
  const clearFilters = () => {
    setText("");
    setParams(new URLSearchParams(sort !== "name" ? { sort } : {}), { replace: true });
  };

  return (
    <>
      <PageHead
        title={t("devices.title")}
        // Waiting, a block holds the line of facts, so the head is as tall and the list stays put;
        // not when the list could not be read, which is said under it and waits for nothing.
        facts={list.data ? <span>{t("devices.count", { n: total })}</span> : !list.error && <SkText w={120} />}
        actions={
          // One primary button on a screen: with no device yet, the empty list's own is the one.
          operator &&
          !(list.data && total === 0 && !filtered) && (
            <button className="btn btn-primary" onClick={() => setAdding(true)}>
              <Plus size={15} /> {t("devices.add")}
            </button>
          )
        }
      />

      {/* On a phone the search and one button that opens the filters in a sheet: as a grid of
          combos the filters were 170 px of the first screen, over the list. Wider, the search
          and the filters grow to fill the row, so it ends where the list under it ends. */}
      <div className="mb-3 flex flex-wrap items-center gap-2">
        <div className="relative min-w-0 flex-1 sm:flex-[2_1_300px]">
          <Search size={14} className="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-ink-3" />
          {/* The placeholder names what is searched; the icon says it is a search. With the
              verb it did not fit beside the filters button on a phone. */}
          <input className="field pl-8" placeholder={t("devices.search.fields")} value={text} onChange={(e) => setText(e.target.value)} aria-label={t("devices.search")} />
        </div>
        <button className="btn flex-none sm:hidden" onClick={() => setFiltering(true)} aria-expanded={filtering}>
          {/* Words and the count only: with an icon too, the search beside it was too narrow
              for its placeholder once a filter was set. */}
          {t("devices.filters")}
          {chosen > 0 && <span className="text-ink-2">{chosen}</span>}
        </button>
        {filterBy.map((f) => (
          <div key={f.key} className={`hidden min-w-0 sm:block ${f.width}`}>
            {f.combo()}
          </div>
        ))}
        {filtered && (
          <button className="btn btn-quiet hidden sm:inline-flex" onClick={clearFilters}>
            <X size={14} /> {t("devices.clear_filters")}
          </button>
        )}
      </div>
      {filtering && (
        <Sheet
          title={t("devices.filters")}
          onClose={() => setFiltering(false)}
          width={360}
          footer={
            <>
              {filtered && (
                <button className="btn btn-quiet mr-auto" onClick={clearFilters}>
                  <X size={14} /> {t("devices.clear_filters")}
                </button>
              )}
              <button className="btn" onClick={() => setFiltering(false)}>
                {t("action.done")}
              </button>
            </>
          }
        >
          <div className="grid gap-4">
            {filterBy.map((f) => (
              <Field key={f.key} label={f.label}>
                {(id) => f.combo(id)}
              </Field>
            ))}
          </div>
        </Sheet>
      )}

      {list.error && !list.data ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      ) : (
        // The list scrolls in itself, and the page ends 8 px under it: with the room every page
        // leaves at its foot, the window had a second scrollbar for 56 px of nothing.
        <div className="panel overflow-hidden lg:-mb-14">
          <div className="max-h-[calc(100dvh-236px)] overflow-auto">
            <table className="table">
              <thead>
                <tr>
                  <th className="w-[36px] !pr-0">
                    <input
                      type="checkbox"
                      className="check"
                      ref={(el) => {
                        if (el) el.indeterminate = selected.size > 0 && !allOnPage;
                      }}
                      checked={allOnPage}
                      onChange={() => setSelected(allOnPage ? new Set() : new Set(items.map((d) => d.id)))}
                      aria-label={t("devices.select_all")}
                    />
                  </th>
                  <Th col="name">{t("devices.col.name")}</Th>
                  <Th col="status" className="hidden md:table-cell">
                    {t("device.status")}
                  </Th>
                  <Th col="kind" className="hidden md:table-cell">
                    {t("devices.col.kind")}
                  </Th>
                  <Th col="rack">{t("devices.col.place")}</Th>
                  <Th col="host_ip" className="hidden lg:table-cell">
                    {t("devices.col.ip")}
                  </Th>
                  <Th className="hidden min-[1400px]:table-cell">{t("devices.col.model")}</Th>
                  {/* How busy, full and hot it is, each a column to sort by: the busiest first. */}
                  <Th col="cpu" high className="num hidden xl:table-cell">
                    {t("devices.col.cpu")}
                  </Th>
                  <Th col="memory" high className="num hidden xl:table-cell">
                    {t("devices.col.memory")}
                  </Th>
                  <Th col="disk" high className="num hidden xl:table-cell">
                    {t("devices.col.disk")}
                  </Th>
                  <Th col="gpu" high className="num hidden 2xl:table-cell">
                    {t("devices.col.gpu")}
                  </Th>
                  <Th col="power" high className="num hidden xl:table-cell">
                    {t("devices.col.watts")}
                  </Th>
                  <Th col="inlet" high className="num hidden 2xl:table-cell">
                    {t("devices.col.inlet")}
                  </Th>
                  {/* 72 px: in 60 the word ran past the padding, and stood 18 px right of the dots under it. */}
                  <Th className="w-[72px] text-center">{t("devices.col.power")}</Th>
                  <Th className="hidden sm:table-cell">{t("devices.col.seen")}</Th>
                  <Th className="num w-[64px]">{t("devices.col.drift")}</Th>
                </tr>
              </thead>
              <tbody className={`${arrive} ${list.isPlaceholderData ? "opacity-60 transition-opacity" : ""}`}>
                {/* The first time only: the next page keeps the last one's rows, dimmed, meanwhile.
                    The columns hide at the widths their headings do. */}
                {!list.data && (
                  <SkeletonRows
                    rows={12}
                    cols={["!pr-0", "", "hidden md:table-cell", "hidden md:table-cell", "", "hidden lg:table-cell", "hidden min-[1400px]:table-cell", ...Array<string>(3).fill("num hidden xl:table-cell"), "num hidden 2xl:table-cell", "num hidden xl:table-cell", "num hidden 2xl:table-cell", "", "hidden sm:table-cell", "num"]}
                  />
                )}
                {items.map((d) => {
                  const seen = lastSeen(d);
                  return (
                    <tr key={d.id} aria-selected={selected.has(d.id)} onClick={() => setPeek(d)} className="cursor-default">
                      <td className="!pr-0" onClick={(e) => e.stopPropagation()}>
                        <input type="checkbox" className="check" checked={selected.has(d.id)} onChange={() => toggle(d.id)} aria-label={t("devices.select", { name: d.name })} />
                      </td>
                      <td>
                        <span className="flex items-center gap-2.5">
                          {/* How it is doing: what is wrong in words on the light. */}
                          <HealthDot state={d.health} title={[t(`health.${d.health}`), ...d.issues.map((i) => faultLine(t, locale, i))].join("\n")} />
                          <Link to={`/devices/${d.id}`} className="font-medium hover:underline" onClick={(e) => e.stopPropagation()}>
                            {d.name}
                          </Link>
                          {d.role_name && <span className="hidden text-ink-3 2xl:inline">{d.role_name}</span>}
                          {/* On a phone the column that says it in words is not shown. */}
                          {d.reach_unconfirmed && <ReachMark iconOnly className="sm:hidden" />}
                        </span>
                      </td>
                      {/* In words alone: with a light of its own beside the two others each row was
                          a line of green dots. */}
                      <td className={`hidden md:table-cell ${d.status === "failed" ? "text-bad" : "text-ink-2"}`}>{t(`status.${d.status}`)}</td>
                      <td className="hidden text-ink-2 md:table-cell">{t(`kind.${d.kind}`)}</td>
                      <td>
                        {d.rack_name ? (
                          <span className="mono flex items-baseline gap-1.5">
                            {/* Every room has its A01: with more than one room, which it is. */}
                            {manyRooms && <span className="hidden max-w-[130px] truncate font-sans text-ink-3 sm:inline">{d.room_name}</span>}
                            <span className="whitespace-nowrap">
                              {d.rack_name}
                              {d.position_u ? <span className="text-ink-3"> U{d.position_u}</span> : null}
                            </span>
                          </span>
                        ) : (
                          <span className="text-ink-3">{t("device.no_rack")}</span>
                        )}
                      </td>
                      <td className="mono hidden lg:table-cell">{d.host_ip}</td>
                      <td className="hidden max-w-[200px] truncate text-ink-2 min-[1400px]:table-cell">{d.observed.model || d.recorded_model}</td>
                      <Share v={d.observed.cpu_busy} className="hidden xl:table-cell" />
                      <Share v={d.observed.memory_used} at={faultOf(d, "memory")} className="hidden xl:table-cell" />
                      <Share v={d.observed.disk_used} at={faultOf(d, "filesystem")} title={d.observed.disk_mount} className="hidden xl:table-cell" />
                      <Share v={d.observed.gpu_busy} className="hidden 2xl:table-cell" />
                      <Read v={d.observed.power_stale ? null : d.observed.power_watts} unit="watts" className="hidden xl:table-cell" />
                      <Read v={d.observed.power_stale ? null : d.observed.inlet_c} unit="celsius" at={faultOf(d, "inlet")} className="hidden 2xl:table-cell" />
                      <td className="text-center">
                        {/* Not known: a grey dash, where a blank cell read as a dot that failed
                            to draw. */}
                        {(d.observed.power_state === "on" || d.observed.power_state === "off") && !d.observed.power_stale ? (
                          <PowerDot state={d.observed.power_state} />
                        ) : (
                          <span className="text-ink-3" title={t("power.unknown")}>
                            -
                          </span>
                        )}
                      </td>
                      <td className="hidden sm:table-cell">
                        {/* Waiting comes first: collection sends the device nothing, so its last
                            result says less than this. */}
                        {d.reach_unconfirmed ? (
                          <ReachMark />
                        ) : d.collect_enabled === false ? (
                          <span className="text-ink-3">{t("devices.not_collected")}</span>
                        ) : seen.failed ? (
                          // The reason in words beside it, smaller: a list of failures that
                          // all say "Failed" sends someone into each to learn which is which.
                          <span className="text-bad">
                            {t("devices.failed")}
                            {seen.error && <span className="text-[12px]">: {errorText(seen.error)}</span>}
                          </span>
                        ) : seen.at ? (
                          <span className="text-ink-2" title={seen.at}>
                            <TimeAgo iso={seen.at} />
                          </span>
                        ) : (
                          <span className="text-ink-3">{t("devices.never")}</span>
                        )}
                      </td>
                      <td className="num">{d.drift_count > 0 && <span className="tag tag-warn">{d.drift_count}</span>}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
            {list.data && items.length === 0 && past === null && (
              <Empty
                title={filtered ? t("devices.none_match") : t("devices.none")}
                action={
                  filtered ? undefined : operator ? (
                    <span className="flex flex-wrap justify-center gap-2">
                      <button className="btn btn-primary" onClick={() => setAdding(true)}>
                        <Plus size={15} /> {t("devices.add")}
                      </button>
                      {/* A list kept in a spreadsheet so far is the usual way in. */}
                      <Link to="/import" className="btn">
                        {t("overview.empty.import")}
                      </Link>
                    </span>
                  ) : undefined
                }
              />
            )}
          </div>
          {total > PAGE && (
            <div className="flex justify-end border-t border-line px-3 py-2">
              <Pager offset={offset} limit={PAGE} total={total} onChange={(o) => update({ offset: o }, true)} />
            </div>
          )}
        </div>
      )}

      {/* With devices selected, their actions are a bar across the foot of the window. The list
          passes under it as it passes under the header; a box floating over the list would lie
          across the edges of its rows. On a phone the count and the clear button are one row
          and the actions a grid of two columns under it, a last one alone taking both: in one
          row they ran off the window. */}
      {selected.size > 0 && (
        <div className="glass-strong fixed inset-x-0 bottom-0 z-30 border-x-0 border-b-0 [animation:fade-in_150ms_ease-out]">
          <div className="mx-auto flex max-w-[1680px] flex-wrap items-center gap-2 px-4 py-3 sm:h-14 sm:flex-nowrap sm:py-0 lg:px-6">
            <span className="mr-2 font-medium">{t("devices.selected", { n: selected.size })}</span>
            {(operator || (admin && waiting.length > 0)) && (
              <div className="order-2 grid w-full grid-cols-2 gap-2 sm:order-1 sm:flex sm:w-auto sm:items-center [&>:last-child:nth-child(odd)]:col-span-2">
                {operator && (
                  <>
                    <button className="btn" disabled={collect.isPending} onClick={() => collect.mutate([...selected])}>
                      <RefreshCw size={14} /> {t("devices.collect_now")}
                    </button>
                    <div className="sm:w-[170px]">
                      <Combo<Status | "">
                        value=""
                        placeholder={t("devices.set_status")}
                        onChange={(v) => v && bulk.mutate({ status: v })}
                        options={statuses.map((s) => ({ value: s, label: <Status status={s} />, text: t(`status.${s}`) }))}
                      />
                    </div>
                  </>
                )}
                {/* Only the selected devices that wait are confirmed; the dialog names them. */}
                {admin && waiting.length > 0 && (
                  <button className="btn" onClick={() => setConfirming(true)}>
                    <ShieldCheck size={14} /> {t("reach.confirm")}
                  </button>
                )}
              </div>
            )}
            <button className="btn btn-quiet btn-icon order-1 ml-auto sm:order-2" onClick={() => setSelected(new Set())} aria-label={t("action.clear")} title={t("action.clear")}>
              <X size={15} />
            </button>
          </div>
        </div>
      )}

      {confirming && <ConfirmReach devices={waiting} onClose={() => setConfirming(false)} onDone={() => setSelected(new Set())} />}
      {peek && <QuickLook device={peek} me={me} onClose={() => setPeek(null)} onOpen={() => nav(`/devices/${peek.id}`)} />}
      {adding && <DeviceForm onClose={() => setAdding(false)} onSaved={(id) => nav(`/devices/${id}`)} />}
    </>
  );
}

// faultOf is how bad a reading of a device is: the level of the fault it has opened.
const faultOf = (d: S["Device"], code: string) => d.issues.find((i) => i.code === code)?.level;
const loud = (at?: string) => (at === "critical" ? "text-bad font-medium" : at === "warning" ? "text-warn font-medium" : "");

// Share is a part of a whole as a number; Read a reading with its unit. Amber or red once the
// reading has opened a fault, a dash where nothing was read.
function Share({ v, at, title, className }: { v: number | null | undefined; at?: string; title?: string; className: string }) {
  return (
    <td className={`num tabular-nums ${className}`} title={title}>
      {v == null ? <span className="text-ink-3">-</span> : <span className={loud(at)}>{Math.round(v)}%</span>}
    </td>
  );
}

function Read({ v, unit, at, className }: { v: number | null | undefined; unit: string; at?: string; className: string }) {
  const { locale } = useT();
  return <td className={`num tabular-nums ${className}`}>{v == null ? <span className="text-ink-3">-</span> : <span className={loud(at)}>{withUnit(locale, unit === "watts" ? Math.round(v) : v, unit)}</span>}</td>;
}

function TimeAgo({ iso }: { iso: string }) {
  const ctx = useT();
  return <>{ago(ctx, iso)}</>;
}

// QuickLook is a device at a glance, without leaving the list.
function QuickLook({ device, me, onClose, onOpen }: { device: S["Device"]; me: S["Me"]; onClose: () => void; onOpen: () => void }) {
  const ctx = useT();
  const { t, locale } = ctx;
  const [editing, setEditing] = useState(false);
  // The list's row may be older than the device; the sheet shows the newest.
  const fresh = useQuery({ queryKey: ["device", device.id], queryFn: () => call(api.GET("/devices/{id}", { params: { path: { id: device.id } } })) });
  const d = fresh.data ?? device;
  const o = d.observed;
  const pct = (v: number | null | undefined) => (v == null ? "" : `${Math.round(v)}%`);
  const rows: [string, React.ReactNode][] = [
    [t("health"), <HealthWord state={d.health} />],
    [t("device.status"), <Status status={d.status} />],
    [
      t("device.location"),
      d.rack_name ? (
        // As the list under it writes a place.
        <span className="flex items-baseline gap-1.5">
          <span className="min-w-0 truncate">{d.room_name}</span>
          <span className="mono whitespace-nowrap">
            {d.rack_name}
            {d.position_u ? <span className="text-ink-3"> U{d.position_u}</span> : null}
          </span>
        </span>
      ) : (
        t("device.no_rack")
      ),
    ],
    [t("device.host_ip"), d.host_ip && <span className="mono">{d.host_ip}</span>],
    [t("device.bmc_address"), d.bmc_address && <span className="mono">{d.bmc_address}</span>],
    [t("device.model"), [o.manufacturer || d.recorded_manufacturer, o.model || d.recorded_model].filter(Boolean).join(" ")],
    [t("device.serial"), (o.serial || d.recorded_serial) && <span className="mono">{o.serial || d.recorded_serial}</span>],
    [t("device.os"), o.os],
    [t("device.cpu"), o.cpu],
    [t("device.memory"), o.memory_bytes ? bytes(o.memory_bytes) : ""],
    [t("now.cpu"), o.cpu_busy != null && [pct(o.cpu_busy), o.load_1m != null ? t("now.load_only", { load: Math.round(o.load_1m * 10) / 10 }) : ""].filter(Boolean).join(", ")],
    [t("trends.memory"), pct(o.memory_used)],
    [t("now.disk"), o.disk_used != null && <span>{pct(o.disk_used)} <span className="mono text-ink-3">{o.disk_mount}</span></span>],
    [t("now.gpu"), o.gpu_busy != null && [pct(o.gpu_busy), o.gpu_temp != null ? withUnit(locale, o.gpu_temp, "celsius") : ""].filter(Boolean).join(", ")],
    // Nothing of what a BMC said before it stopped answering stands here as what is now.
    [t("device.inlet"), o.inlet_c != null && !o.power_stale ? withUnit(locale, o.inlet_c, "celsius") : ""],
    [t("device.watts"), o.power_watts != null && !o.power_stale ? withUnit(locale, o.power_watts, "watts") : ""],
    [t("device.last_ssh"), o.last_ssh_at ? <CollectedAt at={o.last_ssh_at} outcome={o.last_ssh} error={o.last_ssh_error} /> : ""],
    [t("device.last_bmc"), o.last_bmc_at ? <CollectedAt at={o.last_bmc_at} outcome={o.last_bmc} error={o.last_bmc_error} /> : ""],
  ];
  if (editing) return <DeviceForm device={d} onClose={() => setEditing(false)} />;
  return (
    <Sheet
      title={d.name}
      subtitle={[...new Set([t(`kind.${d.kind}`), d.role_name])].filter(Boolean).join(", ")}
      onClose={onClose}
      width={440}
      footer={
        <>
          {can(me, "operator") && (
            <button className="btn" onClick={() => setEditing(true)}>
              {t("action.edit")}
            </button>
          )}
          <button className="btn btn-primary" onClick={onOpen}>
            {t("devices.open")}
          </button>
        </>
      }
    >
      {d.issues.length > 0 && (
        <ul className="mb-5 rounded-[var(--r-md)] border border-line">
          {d.issues.map((i) => (
            <li key={i.id} className="border-t border-line-soft first:border-t-0">
              <Link to={`/devices/${d.id}/${tabOf(i.code)}`} className={`flex items-center gap-2.5 px-3 py-2 hover:bg-[var(--hover)] ${i.acked ? "text-ink-2" : ""}`}>
                <HealthDot state={i.level} />
                <FaultText fault={i} />
              </Link>
            </li>
          ))}
        </ul>
      )}
      <dl className="grid grid-cols-[minmax(120px,auto)_1fr] gap-x-4 gap-y-2.5">
        {rows
          .filter(([, v]) => v)
          .map(([k, v]) => (
            <div key={k} className="contents">
              <dt className="text-ink-3">{k}</dt>
              <dd className="min-w-0 break-words">{v}</dd>
            </div>
          ))}
      </dl>
      {d.drift_count > 0 && (
        <Link to={`/devices/${d.id}`} className="mt-5 flex items-center gap-2 rounded-[var(--r-md)] border border-line px-3 py-2 hover:bg-[var(--hover)]">
          <span className="tag tag-warn">{d.drift_count}</span>
          {t("nav.drift")}
        </Link>
      )}
    </Sheet>
  );
}

// CollectedAt is when a way of collecting last ran, and why it failed in words when it did.
function CollectedAt({ at, outcome, error }: { at: string; outcome: string; error: string }) {
  const ctx = useT();
  const errorText = useErrorText();
  return (
    <span className={outcome === "failed" ? (error === "reach_unconfirmed" ? "text-warn" : "text-bad") : ""}>
      {formatTime(ctx, at)}
      {outcome === "failed" && error ? `, ${errorText(error)}` : ""}
    </span>
  );
}
