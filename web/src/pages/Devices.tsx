// The device list: a dense table with its filters in the address bar (a filtered list can be
// sent as a link), sorting by column, paging, and actions on a selection. A row opens a quick
// look on the right; the name opens the device's page.
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowDown, ArrowUp, CircleQuestionMark, Diff, Download, MapPinned, Plus, Radar, Recycle, RefreshCw, Search, ShieldCheck, Tag, SlidersHorizontal, Trash2, X } from "lucide-react";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { Link, useSearchParams } from "react-router";
import { ask, sizes } from "../api/ask";
import { api, call, collectsNothing, type S } from "../api/client";
import { useManyRooms } from "../api/queries";
import { Ago } from "../components/Ago";
import { Empty, ErrorNote, PageHead, PowerMark, Status, useProblemText } from "../components/Bits";
import { DeleteDevices } from "../components/DeleteDevices";
import { DeviceForm } from "../components/DeviceForm";
import { DevicesFile } from "../components/DevicesFile";
import { ChangeMany } from "../components/ChangeMany";
import { CompareButton } from "../components/CompareButton";
import { CustomCell, CustomChips, CustomPress, useCustomList } from "../components/CustomList";
import { Fact, LevelFlags } from "../components/Emphasis";
import { Combo, Field } from "../components/Fields";
import { FootBar } from "../components/FootBar";
import { QuickLook } from "../components/QuickLook";
import { can } from "../components/Header";
import { HealthDot, HealthWord } from "../components/Health";
import { KindIcon } from "../components/KindIcon";
import { Sheet, useToast } from "../components/Layer";
import { DeviceNodes, NodeWord } from "../components/NodeState";
import { PowerMenu } from "../components/Power";
import { ConfirmReach, GatewayMark, ReachMark } from "../components/Reach";
import { TeamMark, teamQuery, usePlaceFilter, useTeams } from "../components/Teams";
import { pressed, ViewActions, ViewRow } from "../components/Views";
import { useWatchJob } from "../components/Watch";
import { useT } from "../i18n";
import { useAdding } from "../lib/adding";
import { useAlive } from "../lib/alive";
import { joinFilter, nodeStates, splitFilter } from "../lib/cluster";
import { sayValue } from "../lib/custom";
import { withUnit } from "../lib/facts";
import { lastSeen } from "../lib/format";
import { useMatch } from "../lib/match";
import { codes, faultDetail, faultLine, faultName, healths } from "../lib/health";
import { kinds, type Kind } from "../lib/kinds";
import { allOf, keptIn, pageToggled, settled, toggled, type Picked } from "../lib/picked";
import { useSought } from "../lib/listquery";
import { offsetOf } from "../lib/route";
import { useNavigateHere } from "../components/Leave";
import { useErrorText } from "./device/parts";
import { SkText, SkeletonRows, useArrive } from "../components/Skeleton";
import { ListBox } from "../components/ListBox";
import { monthYear, WarrantyMonths, warrantyMonth } from "../components/WarrantyMonths";
import { TicketMark } from "../components/Tickets";
import { everywhere, noneFor } from "../lib/where";
import { PageFoot, usePaged } from "../components/Paged";
import { slat } from "../lib/slat";

const statuses = ["active", "planned", "staged", "offline", "decommissioning", "failed"] as const;
type Status = (typeof statuses)[number];
const PIECE = sizes.devices;
// The most that one change takes (POST /devices/bulk), that a place is looked for at once, and that an address holds for the
// labels: a proxy refuses one of more than some 8 KB.
const MOST = 5000;
const PLACED = 100;
const LABELLED = 1000;
const ASKED = 500;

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
  // The search is the address bar's too, and an address that changes by other means (the menu's link to the plain list, Back)
  // puts its own text in the field.
  const [text, setText] = useSought(params.get("q") ?? "", (typed) => update({ q: typed }));
  const [selected, setSelected] = useState<Picked<S["Device"]>>(new Map());
  const [peek, setPeek] = useState<S["Device"] | null>(null);
  const [adding, setAdding] = useState(false);
  useAdding(() => setAdding(true), can(me, "operator"));
  const [confirming, setConfirming] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [changing, setChanging] = useState(false);
  const [filtering, setFiltering] = useState(false);
  const [taking, setTaking] = useState(false);
  const watch = useWatchJob();

  // The filters live in the address bar.
  const get = (k: string) => params.get(k) ?? "";
  // A word that is no choice of a filter is left out: the server refuses it, and an old link or a
  // saved view then opened as an error.
  const one = <V extends string>(k: string, all: readonly V[]): V | "" => all.find((x) => x === get(k)) ?? "";
  const status = one("status", statuses);
  const kind = one("kind", kinds);
  const room = Number(get("room")) || 0;
  const team = Number(get("team")) || 0;
  const power = one("power", ["on", "off", "unknown"]);
  // The way they are reached, by a link from the list of access paths or of gateways.
  const path = Number(get("access_path")) || 0;
  const gateway = Number(get("gateway")) || 0;
  const health = one("health", healths);
  const issue = one("issue", codes);
  // What the clusters say: a state, a cluster, or a state in a cluster.
  const cluster = joinFilter(get("cluster"), get("node"));
  // "Show" narrows to one kind of trouble; it is one of these at a time.
  // The warranties that end soon go by the days of the settings, which the address carries: a link
  // sent keeps the days it was sent with.
  const within = Math.min(3650, Math.max(0, Math.trunc(Number(get("warranty_within")) || 0)));
  // A month of the chart of warranties, as 2027-03: its column leads here.
  const month = warrantyMonth(get("warranty_month"));
  const show =
    (["drift", "failing", "never", "unconfirmed", "unplaced", "mounted", "collect_off", "warranty_ended", "support_ended"] as const).find((k) => get(k) === "1") ??
    (within > 0 ? ("warranty_within" as const) : month ? ("warranty_month" as const) : "");
  const flags = {
    drift: show === "drift",
    failing: show === "failing",
    never: show === "never",
    unconfirmed: show === "unconfirmed",
    unplaced: show === "unplaced",
    mounted: show === "mounted",
    collect_off: show === "collect_off",
  };
  const sort = get("sort") || "name";
  const offset = offsetOf(params);
  const q = get("q");
  const update = (changes: Record<string, string | number | null>, keepPage = false) => {
    const next = new URLSearchParams(params);
    for (const [k, v] of Object.entries(changes)) {
      if (v === null || v === "" || v === 0 || v === "0") next.delete(k);
      else next.set(k, String(v));
    }
    if (!keepPage) next.delete("offset");
    setParams(next, { replace: true });
  };

  // By the fields of the installation's own, and which of them are columns.
  const custom = useCustomList("device", params, setParams);
  const query = {
    field: custom.asked.length ? custom.asked : undefined,
    q: q || undefined,
    status: status ? [status] : undefined,
    kind: kind ? [kind] : undefined,
    room: room || undefined,
    ...teamQuery(team),
    power: power || undefined,
    access_path: path || undefined,
    gateway: gateway || undefined,
    health: health || undefined,
    issue: issue || undefined,
    cluster: Number(get("cluster")) || undefined,
    node: ([...nodeStates, "none"] as const).find((s) => s === get("node")),
    drift: flags.drift || undefined,
    failing: flags.failing || undefined,
    never: flags.never || undefined,
    unconfirmed: flags.unconfirmed || undefined,
    unplaced: flags.unplaced || undefined,
    mounted: flags.mounted || undefined,
    collect_off: flags.collect_off || undefined,
    warranty_within: show === "warranty_within" ? within : undefined,
    warranty_month: show === "warranty_month" ? month : undefined,
    warranty_ended: show === "warranty_ended" || undefined,
    support_ended: show === "support_ended" || undefined,
    sort,
  };
  const list = usePaged((at) => ask.devices({ ...query, ...at }), offset, { piece: PIECE, enabled: custom.known });
  // How many of the same list are critical and how many have a warning, whichever of them is picked.
  const counted = (level: "critical" | "warning") => ask.devices({ ...query, sort: undefined, health: level, limit: 1 });
  const critical = useQuery({ ...counted("critical"), placeholderData: keepPreviousData, enabled: custom.known }).data?.total;
  const warning = useQuery({ ...counted("warning"), placeholderData: keepPreviousData, enabled: custom.known }).data?.total;
  // The column and the filter for what clusters say are there once there is a cluster to say it.
  const clusters = useQuery(ask.clusters()).data?.items ?? [];
  const clustered = clusters.length > 0;
  // The watts and the model make room for it on a narrower window: with all of them when the last
  // collection was stood outside the list.
  const modelAt = clustered ? "hidden min-[1664px]:table-cell" : "hidden min-[1400px]:table-cell";
  // The days of the warranty and of the model's support are columns while the list is about them.
  const life = show === "warranty_within" || show === "warranty_month" || show === "warranty_ended" || show === "support_ended" || /^-?(warranty|support)$/.test(sort);
  const warranties = useQuery(ask.warranties());
  const days = warranties.data?.days ?? 90;
  // The sign before the name says the kind as well, and in words it is there only where there is room to spare.
  const kindAt = "hidden min-[2400px]:table-cell";
  // What is wrong takes what the others leave, and about 430 px at the most: in a large window the eye lost the row between
  // a name and what is said of it. All of the columns share the rest.
  const issueWide = "w-full min-[1900px]:w-[23%] 3xl:w-[19%] min-[2800px]:w-[14%]";
  // What a large window has room for besides: what else a machine is looked up by.
  const moreAt = custom.columns.length > 2 ? "hidden" : "hidden 3xl:table-cell";
  // The team is a column while the list is about teams, and else where there is room for it.
  const teams = useTeams().data?.items;
  const teamed = !!teams?.length;
  const byTeam = team !== 0 || /^-?team$/.test(sort);
  const teamAt = byTeam ? "hidden md:table-cell" : "hidden min-[1664px]:table-cell";
  // Fields that somebody picked as columns are what they came for: the readings make room for them, each group from the
  // width on that has room for both. What the list is sorted by stays, or nothing would say so.
  // On a screen of 1440 one has the three beside it, also in Safari, which leaves the scroll bar out of the width.
  const taken = custom.columns.length * 150 + (teamed && byTeam ? 60 : 0);
  const room3 = useMatch(`(min-width: ${Math.min(1276 + taken, 1800)}px)`);
  const roomWatts = useMatch(`(min-width: ${Math.min((clustered ? 1400 : 1360) + taken + (taken ? 60 : 0), 2000)}px)`);
  const roomHot = useMatch(`(min-width: ${Math.min(1536 + taken, 2000)}px)`);
  const at = (col: string, room: boolean, from: string) => (room || sort === col || sort === `-${col}` ? from : "hidden");
  const busyAt = (col: "cpu" | "memory" | "disk") => at(col, room3, "hidden xl:table-cell");
  // Most machines have none: a column of dashes takes room only in a large window, or while the list goes by it.
  const hotAt = (col: "gpu" | "inlet") => at(col, roomHot, col === "gpu" && sort !== "gpu" && sort !== "-gpu" ? "hidden min-[2200px]:table-cell" : "hidden 2xl:table-cell");
  const wattsAt = at("power", roomWatts, clustered ? "hidden min-[1400px]:table-cell" : "hidden min-[1360px]:table-cell");
  const items = list.data?.items ?? [];
  const total = list.data?.total ?? 0;
  // The rows fade in where the skeleton stood, the first time they come (not on paging).
  const arrive = useArrive(!!list.data);
  useAlive(list.page.rows, list.data, `${list.isPlaceholderData} ${list.page.start} ${list.page.size} ${params}`);
  // What the filters leave, whatever page of it is in sight and in whatever order.
  const asked = JSON.stringify({ ...query, sort: undefined });
  // stillOf are those of the devices that are there and match the filters by now, asked for by their numbers: a few hundred in
  // one address, as a proxy refuses a long one.
  const stillOf = async (ids: number[]) => {
    const parts = Array.from({ length: Math.ceil(ids.length / ASKED) }, (_, i) => ids.slice(i * ASKED, (i + 1) * ASKED));
    return (await Promise.all(parts.map((id) => call(api.GET("/devices", { params: { query: { ...query, id, sort: undefined, limit: ASKED } } }))))).flatMap((r) => r.items);
  };
  // matching is all of it, as many as one change takes.
  const matching = () => call(api.GET("/devices", { params: { query: { ...query, limit: MOST } } }));
  const askedNow = useRef(asked);
  askedNow.current = asked;
  const everyOne = useMutation({
    mutationFn: async () => ({ of: asked, items: (await matching()).items }),
    // Not when the filters are others by now.
    onSuccess: (r) => r.of === askedNow.current && setSelected(new Map(r.items.map((d) => [d.id, d]))),
    onError: (e) => toast(problem(e), "bad"),
  });
  // now is what is selected as it is now: what is on other pages is read again, for its versions and for what is gone.
  const now = async (): Promise<Picked<S["Device"]>> => {
    if ([...selected.keys()].every((id) => items.some((d) => d.id === id))) return selected;
    const left = keptIn(selected, await stillOf([...selected.keys()]));
    setSelected(left);
    if (left.size < selected.size) toast(t("devices.selected.gone", { n: selected.size - left.size }), "info");
    return left;
  };
  // A device that left the list (deleted elsewhere, or filtered out by a change) leaves the
  // selection too: a bulk action went on to name it, and was refused for a device not shown.
  const seen = useRef({ asked: "", total: 0 });
  useEffect(() => {
    if (!list.data || list.isPlaceholderData) return;
    const was = seen.current;
    seen.current = { asked, total: list.data.total };
    // Another filter asks for other things: the selection starts again. Another page or order does not.
    if (was.asked !== asked) return;
    const { picked, ask } = settled(selected, list.data.items, list.data.total < was.total);
    if (picked !== selected) setSelected(picked);
    if (ask) void stillOf([...picked.keys()]).then((l) => setSelected((s) => new Map([...s].filter(([id]) => !picked.has(id) || l.some((d) => d.id === id)))), () => {});
    // eslint-disable-next-line react-hooks/exhaustive-deps -- once for each answer
  }, [list.data, list.isPlaceholderData]);
  const filtered = !!(q || status || kind || room || team || power || health || issue || show || cluster || path || gateway || custom.filters.length);
  // An offset past the end (an old link, the last rows deleted) goes to the last page; until it
  // has, the list is not called empty.
  const past = list.past;
  useEffect(() => {
    if (past !== null) update({ offset: past }, true);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [past]);

  useEffect(() => setSelected(new Map()), [asked]);
  const clear = () => setSelected(new Map());
  const chosenOnes = useMemo(() => [...selected.values()], [selected]);
  const allOnPage = allOf(selected, items);
  // others is whether there are more to select than the page whose box is ticked.
  const others = allOnPage && selected.size < Math.min(total, MOST);
  // open asks a question about what is selected once it is known as it is now, which takes a moment for thousands.
  const [opening, setOpening] = useState(false);
  const open = async (ask: (v: boolean) => void) => {
    setOpening(true);
    try {
      if ((await now()).size > 0) ask(true);
    } catch (e) {
      toast(problem(e), "bad");
    } finally {
      setOpening(false);
    }
  };

  const collect = useMutation({
    mutationFn: (ids: number[]) => call(api.POST("/collect", { body: { device_ids: ids } })),
    onSuccess: (r, ids) => {
      toast(t("devices.collect.started", { n: ids.length }));
      qc.invalidateQueries({ queryKey: ["jobs"] });
      // Its end is told wherever the person is by then, with the way to the job.
      watch({ job: r.job_id, to: `/jobs/${r.job_id}`, n: ids.length });
    },
    onError: (e) => (collectsNothing(e) ? toast(t("devices.collect.off"), "info") : toast(problem(e), "bad")),
  });
  const bulk = useMutation({
    mutationFn: async (set: S["BulkSet"]) => call(api.POST("/devices/bulk", { body: { items: [...(await now()).values()].map((d) => ({ id: d.id, version: d.version })), set } })),
    onSuccess: (r) => {
      toast(t("devices.bulk.done", { n: r.items.length }));
      clear();
      qc.invalidateQueries({ queryKey: ["devices"] });
      qc.invalidateQueries({ queryKey: ["overview"] });
    },
    // The dialog says itself what was wrong.
    onError: (e, set) => set.status && toast(problem(e), "bad"),
  });

  const operator = can(me, "operator");
  const admin = can(me, "admin");
  // The selected devices that wait for an admin to confirm how they are reached: an admin can
  // confirm them from the bar, the others in the selection are left as they are.
  // Those of them that are in no rack.
  const homeless = chosenOnes.filter((d) => !d.rack_id);
  const waiting = chosenOnes.filter((d) => d.reach_unconfirmed);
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

  // A room, or a team: one choice of both, as the row has no room for a filter more.
  const place = usePlaceFilter(room, team, update);
  // The filters of one choice share one width; what to show takes more, for its longer choices.
  // The filters, each a combo: in a row on a wide window, in a sheet of labelled fields on a
  // phone. The room's only when there is more than one room to choose. A combo is made for the
  // id its label names in the sheet: made once without one, the sheet's labels named nothing.
  const filterBy: { key: string; label: string; width: string; combo: (id?: string) => ReactNode }[] = [
    {
      key: "health",
      label: t("health"),
      width: "xl:flex-[1_1_114px]",
      // How a device is doing, or one kind of fault: one choice of both, as a fault says the first.
      combo: (id) => (
        <Combo
          id={id}
          value={issue ? `issue:${issue}` : health}
          onChange={(v) => update(v.startsWith("issue:") ? { issue: v.slice(6), health: null } : { health: v, issue: null })}
          options={[
            { value: "", label: t("health.any") },
            ...healths.map((h) => ({ value: h as string, label: <HealthWord state={h} />, text: t(`health.${h}`) })),
            ...codes.map((c, i) => ({ value: `issue:${c}`, label: faultName(t, c), text: faultName(t, c), rule: i === 0 })),
          ]}
        />
      ),
    },
    {
      key: "status",
      label: t("device.status"),
      width: "xl:flex-[1_1_114px]",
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
      width: "xl:flex-[1_1_114px]",
      combo: (id) => <Combo id={id} value={kind} onChange={(v) => update({ kind: v })} options={[{ value: "" as Kind | "", label: t("devices.any_kind") }, ...kinds.map((k) => ({ value: k as Kind | "", label: t(`kind.${k}`), icon: <KindIcon kind={k} plain className="text-ink-3" /> }))]} />,
    },
    ...(place.has ? [{ key: "room", label: place.label, width: "xl:flex-[1_1_114px]", combo: place.combo }] : []),
    {
      key: "power",
      label: t("devices.col.power"),
      // Its longest word whole at 1280 px, with all the filters of a row beside it.
      width: "xl:flex-[1_1_144px]",
      combo: (id) => (
        <Combo
          id={id}
          value={power}
          onChange={(v) => update({ power: v })}
          options={[
            { value: "" as const, label: t("devices.any_power") },
            { value: "on" as const, label: t("power.on"), icon: <PowerMark state="on" sign size={14} /> },
            { value: "off" as const, label: t("power.off"), icon: <PowerMark state="off" sign size={14} /> },
            { value: "unknown" as const, label: t("power.unknown"), icon: <CircleQuestionMark size={14} className="flex-none text-ink-3" /> },
          ]}
        />
      ),
    },
    ...(clustered
      ? [
          {
            key: "cluster",
            label: t("devices.filter.cluster"),
            width: "xl:flex-[1_1_114px]",
            combo: (id?: string) => (
              <Combo
                id={id}
                value={cluster}
                onChange={(v) => update(splitFilter(v))}
                options={[
                  { value: "", label: t("devices.any_node") },
                  ...nodeStates.map((s) => ({ value: s as string, label: <NodeWord state={s} />, text: t(`node.state.${s}`) })),
                  { value: "none", label: t("node.none"), text: t("node.none") },
                  ...(clusters.length > 1 || (get("cluster") && !get("node")) ? clusters.map((c, i) => ({ value: joinFilter(String(c.id), ""), label: c.name, text: c.name, hint: t(`clusters.kind.${c.kind}`), rule: i === 0 })) : []),
                  // Both at once come only with a link.
                  ...(get("cluster") && get("node")
                    ? [{ value: cluster, label: `${clusters.find((c) => String(c.id) === get("cluster"))?.name ?? ""} ${t(get("node") === "none" ? "node.none" : `node.state.${get("node")}`)}` }]
                    : []),
                ]}
              />
            ),
          },
        ]
      : []),
    {
      key: "show",
      label: t("devices.filter.show"),
      // As wide as the others while nothing is chosen, and wider once a choice is: the longest,
      // "Warranty ends in Feb 2027", was cut to "Warranty ends in Fe…", which left out the month
      // the list is of, and a wide field with nothing in it stood out of the row.
      width: show ? "xl:flex-[2_1_216px]" : "xl:flex-[1_1_140px]",
      combo: (id) => (
        <Combo
          id={id}
          value={show}
          onChange={(v) => {
            const next: Record<string, string | number | null> = { drift: null, failing: null, never: null, unconfirmed: null, unplaced: null, mounted: null, collect_off: null, warranty_within: null, warranty_month: null, warranty_ended: null, support_ended: null };
            if (v === "warranty_within") next.warranty_within = days;
            // Chosen again, the month stays the month: "1" is none.
            else if (v === "warranty_month") next.warranty_month = month;
            else if (v) next[v] = "1";
            update(next);
          }}
          options={[
            { value: "" as typeof show, label: t("devices.show_all") },
            ...(["failing", "drift", "unconfirmed", "never", "collect_off", "unplaced", "mounted"] as const).map((k) => ({ value: k as typeof show, label: t(`devices.only_${k}`) })),
            // The days of the devices' lives, apart from the troubles of collection.
            { value: "warranty_within" as typeof show, label: t("devices.only_warranty_within", { n: show === "warranty_within" ? within : days }), rule: true },
            // A month comes only with a link, from a column of the chart.
            ...(show === "warranty_month" ? [{ value: "warranty_month" as typeof show, label: t("devices.only_warranty_month", { month: monthYear(month, locale, true) }) }] : []),
            ...(["warranty_ended", "support_ended"] as const).map((k) => ({ value: k as typeof show, label: t(`devices.only_${k}`) })),
          ]}
        />
      ),
    },
  ];
  // How many of them are set, on the phone's button.
  // In two rows of filters the last one is two columns wide where it would stand beside an empty one.
  const lone = filterBy.length % 4 === 3 || filterBy.length % 4 === 1;
  const chosen = [status, kind, room || team, power, health || issue, cluster, path || gateway, show].filter(Boolean).length;
  const clearFilters = () => {
    setText("");
    // The order and the columns are no filters.
    setParams(new URLSearchParams({ ...(sort !== "name" ? { sort } : {}), ...(get("cols") ? { cols: get("cols") } : {}) }), { replace: true });
  };

  return (
    <>
      <PageHead
        title={t("devices.title")}
        // Waiting, a block holds the line of facts, so the head is as tall and the list stays put;
        // not when the list could not be read, which is said under it and waits for nothing.
        facts={
          list.data ? (
            <>
              <Fact of="devices.count" with={{ n: total }} />
              <LevelFlags of={{ critical: "rack.critical", warning: "rack.warning" }} critical={critical} warning={warning} at={health} onPick={(v) => update({ health: v, issue: null })} />
              <ViewActions page="devices" me={me} />
              <CustomPress list={custom} />
              {/* Up here in a wide window, where the filters fill their row: beside them it went to
                  a row of its own once the first letter was typed, and the list jumped down. */}
              {filtered && (
                <button type="button" className={`hidden xl:inline ${pressed}`} onClick={clearFilters}>
                  {t("devices.clear_filters")}
                </button>
              )}
            </>
          ) : (
            !list.error && <SkText w={120} />
          )
        }
        actions={
          <>
            {/* The list as it is filtered now; with nothing in it there is nothing to take. */}
            {total > 0 && (
              <button className="btn" onClick={() => setTaking(true)}>
                <Download size={14} /> {t("devices.file.open")}
              </button>
            )}
            {everywhere(me, "operator") && !(list.data && total === 0 && !filtered) && (
              // On a phone it keeps only its icon, so that the three stand in one line.
              <Link to="/devices/find" className="btn btn-icon-phone" aria-label={t("find.title")} title={t("find.title")}>
                <Radar size={14} /> <span className="max-sm:hidden">{t("find.title")}</span>
              </Link>
            )}
            {/* One primary button on a screen: with no device yet, the empty list's own is the one. */}
            {operator && !(list.data && total === 0 && !filtered) && (
              <button className="btn btn-primary" onClick={() => setAdding(true)}>
                <Plus size={14} /> {t("devices.add")}
              </button>
            )}
          </>
        }
      />

      <ViewRow page="devices" me={me} />
      {/* On a phone the search and one button that opens the filters in a sheet: as a grid of
          combos the filters were 170 px of the first screen, over the list. Wider, the search
          has a row and the filters the next, in columns of one width, and a wide window has
          all in one row: left to break where they would, one filter had a row to itself. */}
      <div className="mb-3 flex flex-wrap items-center gap-2.5">
        {/* With a cluster there are seven filters: they and the search are 1210 px together, a line
            at 1280 with a scroll bar, and the search is as wide as what it says it searches. */}
        <div className="relative min-w-0 flex-1 xl:flex-[2_1_216px]">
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
        {filtered && (
          <button className="btn btn-quiet hidden sm:inline-flex xl:hidden" onClick={clearFilters}>
            <X size={14} /> {t("devices.clear_filters")}
          </button>
        )}
        {/* One row from 1024 px, in shares of it: a chosen "other filter" takes a larger share, so
            that "Warranty ends in Feb 2027" is read whole and the others are not cut. Under that two rows, in as many
            columns as leave none alone in the second: the last, with the longest choices, takes two. */}
        <div className={`hidden basis-full gap-2.5 sm:grid lg:flex xl:contents ${[0, 3].includes(filterBy.length % 4) ? "sm:grid-cols-4" : "sm:grid-cols-3"}`}>
          {filterBy.map((f) => (
            <div key={f.key} className={`min-w-0 ${lone ? "sm:max-lg:last:col-span-2" : ""} ${f.key === "show" && show ? "lg:flex-[1.5_1_0%]" : "lg:flex-[1_1_0%]"} ${f.width}`}>
              {f.combo()}
            </div>
          ))}
        </div>
      </div>
      {(path > 0 || gateway > 0) && <WayChip path={path} gateway={gateway} onDrop={() => update({ access_path: null, gateway: null })} />}
      <CustomChips list={custom} />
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

      {/* While the list is about warranties: when they end, month by month. */}
      {(show === "warranty_within" || show === "warranty_month" || show === "warranty_ended" || /^-?warranty$/.test(sort)) && warranties.data && <WarrantyMonths data={warranties.data} />}
      {list.error && !list.data ? (
        <ErrorNote error={list.error} retry={() => list.refetch()} />
      ) : (
        <div className="panel overflow-clip">
          <ListBox>
            <table className="table">
              <thead>
                <tr>
                  <th className="w-[1%] !pr-2.5">
                    <input
                      type="checkbox"
                      className="check"
                      ref={(el) => {
                        if (el) el.indeterminate = !allOnPage && items.some((d) => selected.has(d.id));
                      }}
                      checked={allOnPage}
                      onChange={() => setSelected((s) => pageToggled(s, items))}
                      aria-label={t("devices.select_all")}
                    />
                  </th>
                  <Th col="name">{t("devices.col.name")}</Th>
                  {/* Why its light is what it is: without it each one had to be opened to see. */}
                  <Th col="health" high className={`hidden md:table-cell ${issueWide}`}>
                    {t("devices.col.issue")}
                  </Th>
                  <Th col="status" className="hidden md:table-cell">
                    {t("device.status")}
                  </Th>
                  {clustered && (
                    <Th col="cluster" high className="hidden xl:table-cell">
                      {t("devices.col.node")}
                    </Th>
                  )}
                  <Th col="kind" className={kindAt}>
                    {t("devices.col.kind")}
                  </Th>
                  <Th col="rack">{t("devices.col.place")}</Th>
                  {teamed && (
                    <Th col="team" className={teamAt}>
                      {t("teams.one")}
                    </Th>
                  )}
                  <Th col="host_ip" className="hidden lg:table-cell">
                    {t("devices.col.ip")}
                  </Th>
                  <Th className={moreAt}>{t("device.bmc_address")}</Th>
                  <Th className={modelAt}>{t("devices.col.model")}</Th>
                  <Th className={moreAt}>{t("device.serial")}</Th>
                  <Th className={moreAt}>{t("device.os")}</Th>
                  {custom.columns.map((f) => (
                    <Th key={f.key} col={`field.${f.key}`} className={`hidden sm:table-cell ${f.kind === "number" ? "num" : ""}`}>
                      <span className="max-w-[180px] truncate" title={f.name}>
                        {f.name}
                      </span>
                    </Th>
                  ))}
                  {life && (
                    <>
                      <Th col="warranty" className="hidden sm:table-cell">
                        {t("devices.col.warranty")}
                      </Th>
                      <Th col="support" className="hidden md:table-cell">
                        {t("devices.col.support")}
                      </Th>
                    </>
                  )}
                  {/* How busy, full and hot it is, each a column to sort by: the busiest first. */}
                  <Th col="cpu" high className={`num ${busyAt("cpu")}`}>
                    {t("devices.col.cpu")}
                  </Th>
                  <Th col="memory" high className={`num ${busyAt("memory")}`}>
                    {t("devices.col.memory")}
                  </Th>
                  <Th col="disk" high className={`num ${busyAt("disk")}`}>
                    {t("devices.col.disk")}
                  </Th>
                  <Th col="gpu" high className={`num ${hotAt("gpu")}`}>
                    {t("devices.col.gpu")}
                  </Th>
                  <Th col="power" high className={`num ${wattsAt}`}>
                    {t("devices.col.watts")}
                  </Th>
                  <Th col="inlet" high className={`num ${hotAt("inlet")}`}>
                    {t("devices.col.inlet")}
                  </Th>
                  {/* 72 px: in 60 the word ran past the padding, and stood 18 px right of the dots under it. */}
                  <Th className="w-[56px] sm:w-[72px] text-center">{t("devices.col.power")}</Th>
                  <Th className="hidden min-[712px]:table-cell">{t("devices.col.seen")}</Th>
                </tr>
              </thead>
              <tbody ref={list.page.body} className={`${arrive} ${list.isPlaceholderData ? "opacity-60 transition-opacity" : ""}`}>
                {/* The first time only: the next page keeps the last one's rows, dimmed, meanwhile.
                    The columns hide at the widths their headings do. */}
                {!list.data && (
                  <SkeletonRows
                    rows={list.page.size}
                    cols={["!pr-2.5", "", { cls: "hidden md:table-cell", w: 0 }, "hidden md:table-cell", ...(clustered ? ["hidden xl:table-cell"] : []), kindAt, "", ...(teamed ? [teamAt] : []), "hidden lg:table-cell", moreAt, modelAt, moreAt, moreAt, ...custom.columns.map(() => "hidden sm:table-cell"), ...(life ? ["hidden sm:table-cell", "hidden md:table-cell"] : []), `num ${busyAt("cpu")}`, `num ${busyAt("memory")}`, `num ${busyAt("disk")}`, `num ${hotAt("gpu")}`, `num ${wattsAt}`, `num ${hotAt("inlet")}`, "", "hidden min-[712px]:table-cell"]}
                  />
                )}
                {items.map((d) => {
                  const seen = lastSeen(d);
                  return (
                    <tr key={d.id} data-row={d.id} data-call={d.health === "critical" ? "bad" : undefined} aria-selected={selected.has(d.id)} onClick={() => setPeek(d)} className="cursor-default">
                      <td className="!pr-2.5" onClick={(e) => e.stopPropagation()}>
                        <input type="checkbox" className="check" checked={selected.has(d.id)} onChange={() => setSelected((s) => toggled(s, d))} aria-label={t("devices.select", { name: d.name })} />
                      </td>
                      <td className="max-md:py-2">
                        <span className="flex items-center gap-2.5">
                          {/* How it is doing: what is wrong in words on the light. */}
                          <HealthDot state={d.health} title={[t(`health.${d.health}`), ...d.issues.map((i) => faultLine(t, locale, i))].join("\n")} />
                          {/* What it is, in a sign: in words where there is room for the column. */}
                          <KindIcon kind={d.kind} className="text-ink-3 max-sm:hidden min-[2400px]:hidden" />
                          {/* A name may be a hundred letters long, and pushed every column out of sight. */}
                          <Link to={`/devices/${d.id}`} title={d.name.length > 24 ? d.name : undefined} className="max-w-[36vw] truncate font-medium hover:underline sm:max-w-[240px]" onClick={(e) => e.stopPropagation()}>
                            {d.name}
                          </Link>
                          {d.role_name && <span className="hidden text-ink-3 2xl:inline">{d.role_name}</span>}
                          {/* Few devices differ from their record: the mark stands with the name, as a
                              column of its own it was an empty one. */}
                          {d.drift_count > 0 && (
                            <span className="tag tag-warn gap-1" title={t("devices.drift_tag", { n: d.drift_count })}>
                              {/* In words where there is room: beside them the column took that of what is wrong. */}
                              <Diff size={12} className="min-[1440px]:hidden" aria-hidden />
                              <span className="min-[1440px]:hidden" aria-hidden>{d.drift_count}</span>
                              <span className="max-[1439px]:sr-only">{t("devices.drift_tag", { n: d.drift_count })}</span>
                            </span>
                          )}
                          {/* On a phone the column that says it in words is not shown. */}
                          {d.reach_unconfirmed && <ReachMark iconOnly className="sm:hidden" />}
                          <GatewayMark device={d} />
                        </span>
                        {/* On a phone the picked fields stand under the name, one after the other. */}
                        {custom.columns.length > 0 && (
                          <span className="block max-w-[40vw] truncate pl-[18px] text-xs text-ink-2 sm:hidden">
                            {custom.columns.map((f) => sayValue(t, locale, f, d.fields?.[f.key])).filter(Boolean).join(", ")}
                          </span>
                        )}
                        {/* On a phone under the name, where there is no column for it. */}
                        {/* While the list is about warranties it is the day, which has no column there: the
                            fault's words took its place, and were cut before it. */}
                        {life && (
                          <span className="block pl-[18px] text-xs sm:hidden">
                            <LifeDay day={/support/.test(show || sort) ? d.end_of_support : d.warranty_ends} warn={false} />
                          </span>
                        )}
                        <Wrong d={d} first={issue} className={`max-w-[40vw] pl-[18px] text-xs sm:max-w-[320px] md:hidden ${life ? "max-sm:hidden" : ""}`} />
                      </td>
                      {/* All that the other columns leave: what is wrong is read before anything else here. */}
                      <td className={`hidden max-w-0 min-w-[100px] md:table-cell lg:min-w-[130px] ${issueWide}`}>
                        <Wrong d={d} first={issue} />
                      </td>
                      {/* In words alone: with a light of its own beside the two others each row was
                          a line of green dots. What nearly all are in is the quietest. */}
                      <td className={`hidden md:table-cell ${d.status === "failed" ? "text-bad" : d.status === "active" ? "text-ink-3" : "text-ink"}`}>
                        {/* One long word of a few takes no room from what is wrong with all the others. */}
                        <span className="block truncate max-[1439px]:max-w-[92px]" title={t(`status.${d.status}`)}>
                          {t(`status.${d.status}`)}
                        </span>
                      </td>
                      {clustered && (
                        <td className="hidden xl:table-cell">
                          <DeviceNodes nodes={d.nodes} />
                        </td>
                      )}
                      <td className={`${kindAt} text-ink-2`}>{t(`kind.${d.kind}`)}</td>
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
                      {teamed && (
                        <td className={teamAt}>
                          <TeamMark team={d.team} />
                        </td>
                      )}
                      <td className="mono hidden lg:table-cell">{d.host_ip}</td>
                      <td className={`mono ${moreAt}`}>{d.bmc_address}</td>
                      <td className={`${modelAt} max-w-[150px] truncate text-ink-2 min-[1664px]:max-w-[160px] min-[2000px]:max-w-[220px]`}>{d.observed.model || d.recorded_model}</td>
                      <td className={`mono ${moreAt} max-w-[180px] truncate`}>{d.recorded_serial || d.observed.serial}</td>
                      <td className={`${moreAt} max-w-[240px] truncate text-ink-2`}>{d.observed.os}</td>
                      {custom.columns.map((f) => (
                        <CustomCell key={f.key} f={f} v={d.fields?.[f.key]} />
                      ))}
                      {life && (
                        <>
                          <td className="hidden whitespace-nowrap sm:table-cell">
                            <LifeDay day={d.warranty_ends} warn={d.issues.some((i) => i.code === "life.warranty_ending")} />
                          </td>
                          <td className="hidden whitespace-nowrap md:table-cell">
                            <LifeDay day={d.end_of_support} warn={d.issues.some((i) => i.code === "life.end_of_support")} />
                          </td>
                        </>
                      )}
                      <Share v={d.observed.reading_stale ? null : d.observed.cpu_busy} className={busyAt("cpu")} />
                      <Share v={d.observed.reading_stale ? null : d.observed.memory_used} at={faultOf(d, "memory")} hue="room" className={busyAt("memory")} />
                      <Share v={d.observed.reading_stale ? null : d.observed.disk_used} at={faultOf(d, "filesystem")} hue="room" title={d.observed.disk_mount} className={busyAt("disk")} />
                      <Share v={d.observed.reading_stale ? null : d.observed.gpu_busy} className={hotAt("gpu")} />
                      <Read v={d.observed.power_watts} unit="watts" className={wattsAt} />
                      <Read v={d.observed.power_stale ? null : d.observed.inlet_c} unit="celsius" at={faultOf(d, "inlet")} className={hotAt("inlet")} />
                      <td className="text-center">
                        {/* Not known: a grey dash, where a blank cell read as a dot that failed
                            to draw. */}
                        {(d.observed.power_state === "on" || d.observed.power_state === "off") && !d.observed.power_stale ? (
                          <span className="flex h-5 items-center justify-center">
                            <PowerMark state={d.observed.power_state} />
                          </span>
                        ) : (
                          <span className="text-ink-3" title={t("power.unknown")}>
                            -
                          </span>
                        )}
                      </td>
                      <td className="hidden min-[712px]:table-cell">
                        {/* Waiting comes first: collection sends the device nothing, so its last
                            result says less than this. */}
                        {d.reach_unconfirmed ? (
                          <ReachMark />
                        ) : d.collect_enabled === false ? (
                          <span className="text-ink-3">{t("devices.not_collected")}</span>
                        ) : seen.failed ? (
                          // Why, in red: a list of failures that all say "Failed" sends someone into each to learn which is
                          // which, and with both words the reason was cut.
                          <span className="block max-w-[112px] truncate text-bad" title={seen.error ? `${t("devices.failed")}: ${errorText(seen.error)}` : undefined}>
                            {seen.error ? errorText(seen.error) : t("devices.failed")}
                          </span>
                        ) : seen.at ? (
                          <span className="text-ink-3" title={seen.at}>
                            <TimeAgo iso={seen.at} />
                          </span>
                        ) : (
                          <span className="text-ink-3">{t("devices.never")}</span>
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
            {list.data && items.length === 0 && past === null && (
              <Empty
                of={filtered ? "search" : "devices"}
                title={filtered ? t("devices.none_match") : t(noneFor(me, "devices.none"))}
                action={
                  filtered ? undefined : operator ? (
                    <span className="flex flex-wrap justify-center gap-2">
                      {/* The quickest way to a full list is to have it found; only an admin starts that. */}
                      {admin && (
                        <Link to="/devices/find" className="btn btn-primary">
                          <Radar size={14} /> {t("find.title")}
                        </Link>
                      )}
                      <button className={`btn ${admin ? "" : "btn-primary"}`} onClick={() => setAdding(true)}>
                        <Plus size={14} /> {t("devices.add")}
                      </button>
                      {/* A list kept in a spreadsheet so far is the usual way in. */}
                      {everywhere(me, "operator") && (
                        <Link to="/import" className="btn">
                          {t("overview.empty.import")}
                        </Link>
                      )}
                    </span>
                  ) : undefined
                }
              />
            )}
          </ListBox>
          <PageFoot page={list.page} onChange={(o) => update({ offset: o }, true)} />
        </div>
      )}

      {/* With devices selected, their actions are a bar across the foot of the window. The list
          passes under it as it passes under the header; a box floating over the list would lie
          across the edges of its rows. Up to the width that holds all of it in one row the count
          and the clear button are one and the actions stand under them, on a phone as a grid of
          two columns, a last one alone taking both. */}
      {selected.size > 0 && (
        <FootBar>
          {/* With the word for all of them beside the count, one row takes a window that is wider. */}
          <div className={`frame flex flex-wrap items-center gap-2.5 py-3 ${others ? "xl:h-14 xl:pointer-coarse:h-16 xl:flex-nowrap xl:py-0" : "min-[1080px]:h-14 min-[1080px]:pointer-coarse:h-16 min-[1080px]:flex-nowrap min-[1080px]:py-0"}`}>
            <span className="mr-2 font-medium whitespace-nowrap">{t("devices.selected", { n: selected.size })}</span>
            {/* The box at the head is of the page; the rest of what the filters leave is picked here, as in the racks. */}
            {others && (
              <button className="btn btn-quiet" disabled={everyOne.isPending} onClick={() => everyOne.mutate()}>
                {t(total > MOST ? "devices.select_first" : "devices.select_matching", { n: Math.min(total, MOST) })}
              </button>
            )}
            <div className={`order-2 grid w-full grid-cols-2 gap-2.5 sm:flex sm:items-center ${others ? "xl:order-1 xl:w-auto" : "min-[1080px]:order-1 min-[1080px]:w-auto"} [&>:last-child:nth-child(odd)]:col-span-2`}>
              {operator && (
                <>
                  <button className="btn" disabled={collect.isPending} onClick={() => collect.mutate([...selected.keys()])}>
                    <RefreshCw size={14} /> {t("devices.collect_now")}
                  </button>
                  {me.can_power && <PowerMenu devices={chosenOnes} onDone={clear} />}
                  <div className="sm:w-[170px]">
                    <Combo<Status | "">
                      value=""
                      placeholder={t("devices.set_status")}
                      onChange={(v) => v && bulk.mutate({ status: v })}
                      options={statuses.map((s) => ({ value: s, label: <Status status={s} />, text: t(`status.${s}`) }))}
                    />
                  </div>
                  <button className="btn" disabled={opening} onClick={() => void open(setChanging)}>
                    <SlidersHorizontal size={14} /> {t("devices.change")}
                  </button>
                </>
              )}
              {/* A place for those that are in no rack, all together. */}
              {operator && homeless.length > 0 && homeless.length <= PLACED && (
                <Link to={`/racks/find?device=${homeless.map((d) => d.id).join(",")}`} className="btn">
                  <MapPinned size={14} /> {t("devices.find_place")}
                </Link>
              )}
              <CompareButton ids={[...selected.keys()]} />
              {/* The labels of several at once, as each has on its own page. */}
              {selected.size <= LABELLED && (
                <Link to={`/labels?tab=device&device=${[...selected.keys()].join(",")}`} className="btn">
                  <Tag size={14} /> {t("labels.make_many")}
                </Link>
              )}
              {operator && (
                <Link to={`/disposals?add=1&device=${[...selected.keys()].join(",")}`} className="btn">
                  <Recycle size={14} /> {t("disposal.one")}
                </Link>
              )}
              {operator && (
                <button className="btn btn-danger" disabled={opening} onClick={() => void open(setDeleting)}>
                  <Trash2 size={14} /> {t("action.delete")}
                </button>
              )}
              {/* Only the selected devices that wait are confirmed; the dialog names them. */}
              {admin && waiting.length > 0 && (
                <button className="btn" disabled={opening} onClick={() => void open(setConfirming)}>
                  <ShieldCheck size={14} /> {t("reach.confirm")}
                </button>
              )}
            </div>
            <button className={`btn btn-quiet btn-icon order-1 ml-auto ${others ? "xl:order-2" : "min-[1080px]:order-2"}`} onClick={clear} aria-label={t("action.clear")} title={t("action.clear")}>
              <X size={16} />
            </button>
          </div>
        </FootBar>
      )}

      {deleting && <DeleteDevices devices={chosenOnes} onClose={() => setDeleting(false)} onDeleted={clear} />}
      {changing && <ChangeMany devices={chosenOnes} fields={custom.fields} save={(set) => bulk.mutateAsync(set)} onDone={clear} onClose={() => setChanging(false)} />}
      {confirming && <ConfirmReach devices={waiting} onClose={() => setConfirming(false)} onDone={clear} />}
      {peek && <QuickLook device={peek} me={me} onClose={() => setPeek(null)} onOpen={() => nav(`/devices/${peek.id}`)} />}
      {/* Of the whole filtered list, not only the page in sight. */}
      {taking && <DevicesFile query={query} n={total} operator={everywhere(me, "operator")} onClose={() => setTaking(false)} />}
      {adding && <DeviceForm onClose={() => setAdding(false)} onSaved={(id) => nav(`/devices/${id}`)} />}
    </>
  );
}

// LifeDay is the end of a warranty or of a model's support in a cell: with the amber dot of its
// issue while there is one, and a dash where none is on record.
function LifeDay({ day, warn }: { day?: string | null; warn: boolean }) {
  if (!day) return <span className="text-ink-3">-</span>;
  return (
    <span className="mono inline-flex items-center gap-2">
      {warn && <span className="dot dot-warn" />}
      {day}
    </span>
  );
}

// Wrong is what is wrong with a device in a line, the worst of it or the kind the list is of, and
// how much more there is. What someone has said they know of is told in grey.
function Wrong({ d, first, className = "" }: { d: S["Device"]; first?: string; className?: string }) {
  const { t, locale } = useT();
  const i = d.issues.find((x) => x.code === first) ?? d.issues[0];
  // Red for what its record says alone.
  if (!i) return d.status === "failed" ? <span className={`block truncate ${className}`}>{t("devices.said_failed")}</span> : null;
  const about = faultDetail(t, locale, i);
  return (
    <span className={`flex items-baseline gap-1.5 ${className}`} title={d.issues.map((x) => faultLine(t, locale, x)).join("\n")}>
      <span className="min-w-0 truncate">
        <span className={i.acked ? "text-ink-3" : ""}>{faultName(t, i.code)}</span>
        {(about.subject || about.text) && <span className="text-ink-3"> {about.subject || about.text}</span>}
      </span>
      {/* A phone has room for the mark of the ticket or for how many more there are, and the words come before both. */}
      {d.issues.length > 1 && <span className={`flex-none text-ink-3 ${i.tickets[0] ? "max-sm:hidden" : ""}`}>+{d.issues.length - 1}</span>}
      {/* What is wrong comes first: the key of the ticket would leave it two letters. */}
      {i.tickets[0] && <TicketMark ticket={i.tickets[0]} />}
    </span>
  );
}

// faultOf is how bad a reading of a device is: the level of the fault it has opened.
const faultOf = (d: S["Device"], code: string) => d.issues.find((i) => i.code === code)?.level;
const loud = (at?: string) => (at === "critical" ? "text-bad font-medium" : at === "warning" ? "text-warn font-medium" : "");

// Share is a part of a whole as a number over a bar, so that a column is read by its lengths;
// Read a reading with its unit. Amber or red once the reading has opened a fault, a dash where
// nothing was read. hue is the measure's own colour: work, and what fills up.
function Share({ v, at, title, className, hue = "load" }: { v: number | null | undefined; at?: string; title?: string; className: string; hue?: "load" | "room" }) {
  const colour = at === "critical" ? "var(--bad-dot)" : at === "warning" ? "var(--warn-dot)" : `var(--${hue})`;
  return (
    <td className={`num tabular-nums ${className}`} title={title}>
      {v == null ? (
        <span className="text-ink-3">-</span>
      ) : (
        // The number on the line of the rest of the row, and the bar between it and the row's foot:
        // the two set in the middle together, the number stood 3 px over all others.
        <span className="relative inline-block w-[52px]">
          <span className={loud(at)}>{Math.round(v)}%</span>
          <span data-drawing aria-hidden="true" className="track absolute inset-x-0 top-[21px] block h-[3px]">
            <span className="in-grow block h-full" style={{ width: slat(v), background: colour }} />
          </span>
        </span>
      )}
    </td>
  );
}

function Read({ v, unit, at, className }: { v: number | null | undefined; unit: string; at?: string; className: string }) {
  const { locale } = useT();
  return <td className={`num tabular-nums ${className}`}>{v == null ? <span className="text-ink-3">-</span> : <span className={loud(at)}>{withUnit(locale, unit === "watts" ? Math.round(v) : v, unit)}</span>}</td>;
}

function TimeAgo({ iso }: { iso: string }) {
  return <Ago at={iso} />;
}

// WayChip says which access path or gateway the devices of the list go by. There is no filter for it in the row: it
// comes with a link from where these are.
function WayChip({ path, gateway, onDrop }: { path: number; gateway: number; onDrop: () => void }) {
  const { t } = useT();
  const paths = useQuery({ queryKey: ["access-paths"], queryFn: () => call(api.GET("/access-paths")), enabled: path > 0 }).data?.items;
  const gateways = useQuery({ queryKey: ["gateways"], queryFn: () => call(api.GET("/gateways")), enabled: gateway > 0 }).data?.items;
  const said = path > 0 ? t("devices.by_path", { name: paths?.find((p) => p.id === path)?.name ?? "" }) : t("devices.by_gateway", { name: gateways?.find((g) => g.id === gateway)?.name ?? "" });
  return (
    <div className="mb-3 flex">
      <span className="tag max-w-full gap-1">
        <span className="truncate" title={said}>
          {said}
        </span>
        <button type="button" className="text-ink-3 hover:text-ink" onClick={onDrop} aria-label={t("devices.by_path.drop")}>
          <X size={12} />
        </button>
      </span>
    </div>
  );
}
