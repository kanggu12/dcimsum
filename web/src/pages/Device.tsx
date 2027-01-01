// A device's own page: its name, health and place at the top with what can be done to it, and
// tabs for how it is and what it is (record beside what collection saw), the graphs of its
// readings, its hardware, what runs on it, its network, BMC, history and the raw output
// collection read.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { BellOff, Columns2, ImagePlus, ChevronDown, ChevronRight, ChevronUp, Gauge, PackageOpen, Recycle, RefreshCw, Tag, Trash2 } from "lucide-react";
import { useEffect, useRef, useState, type RefObject } from "react";
import { Link, Navigate, NavLink, useLocation, useParams, useSearchParams } from "react-router";
import { useBy } from "../components/By";
import { ask } from "../api/ask";
import { api, call, collectsNothing, ifMatch, type S } from "../api/client";
import { Ago } from "../components/Ago";
import { ErrorNote, PageHead, lost, PowerMark, StatusDot, useProblemText } from "../components/Bits";
import { ConsoleMenu } from "../components/console/Open";
import { DeleteDevices } from "../components/DeleteDevices";
import { DeviceForm, inputOf } from "../components/DeviceForm";
import { Flag } from "../components/Emphasis";
import { HealthDot } from "../components/Health";
import { can } from "../components/Header";
import { useJobEnd } from "../components/Job";
import { useToast } from "../components/Layer";
import { hasLimits, LimitsSheet } from "../components/Limits";
import { MoreMenu } from "../components/MoreMenu";
import { PhotoFact, useAlbum } from "../components/photos/album";
import { OrderWaits, PowerMenu } from "../components/Power";
import { hasBMC } from "../components/PowerWords";
import { QuietMark, QuietSheet } from "../components/Quiet";
import { GatewayNote, ReachNote } from "../components/Reach";
import { useWatchJob } from "../components/Watch";
import { formatTime, useT } from "../i18n";
import { comparePath } from "../lib/compare";
import { tabOf } from "../lib/health";
import { idOf, notThere } from "../lib/route";
import { newRma } from "../lib/rma";
import { hasWay, isPassive, lastTry, ways } from "../lib/ways";
import { timeIn } from "../lib/range";
import { useGone, useSeen } from "../lib/recent";
import { BmcTab, HardwareTab, SoftwareTab } from "./device/FactTabs";
import { HistoryTab } from "./device/HistoryTab";
import { NetworkTab } from "./device/NetworkTab";
import { OverviewTab } from "./device/OverviewTab";
import { RawTab } from "./device/RawTab";
import { TrendsTab } from "./device/TrendsTab";
import { DeviceProvider } from "./device/parts";
import { nextTo, useMates } from "./device/Seat";
import { useMoves } from "./rack/move";
import { SendSheet } from "./rack/Place";
import { useNavigateHere } from "../components/Leave";
import { SkeletonDevice, useArrive, longTabs } from "../components/Skeleton";
import { everywhere, useMeAt } from "../lib/where";
import { Jump } from "../components/Jump";

const tabs = ["overview", "trends", "hardware", "software", "network", "bmc", "history", "raw"] as const;
type Tab = (typeof tabs)[number];
// The tabs of what collection reads, which a patch panel has none of.
const collected = new Set<Tab>(["trends", "hardware", "software", "bmc", "raw"]);

// The states in which a job has stopped working.
const ended = new Set(["done", "failed", "canceled", "interrupted"]);

// The page starts afresh for each device: a collection followed on one is not shown on the next.
export default function DevicePage({ me }: { me: S["Me"] }) {
  const { id } = useParams();
  // The time chosen in the graphs goes along to the next device, and is there again after another tab.
  const chosen = useRef("");
  const n = idOf(id);
  const at = useQuery({ ...ask.device(n), enabled: n > 0 }).data;
  return <DeviceView key={id} me={useMeAt(me, at)} chosen={chosen} />;
}

function DeviceView({ me, chosen }: { me: S["Me"]; chosen: RefObject<string> }) {
  const { t } = useT();
  const params = useParams();
  // /devices/abc is a device that is not there, as /devices/9999 is: it went to the list before.
  const id = idOf(params.id);
  const tab = (params.tab ?? "overview") as Tab;
  const { hash } = useLocation();
  const operator = can(me, "operator");
  // What a device printed names what it is plugged into, wherever that is: it is for somebody who sees everything.
  const raw = everywhere(me, "operator");
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  // Where it goes once a save or delete is answered: nowhere if the person left meanwhile.
  const nav = useNavigateHere();
  // The form is open, at a field of it where one was asked for.
  const [editing, setEditing] = useState<boolean | "host_ip">(false);
  // A link to put something of its record right opens the form; once, as going back is not to.
  const [query, setQuery] = useSearchParams();
  if (tab === "trends") chosen.current = timeIn(query);
  const asked = operator && query.get("edit") === "1";
  useEffect(() => {
    if (!asked) return;
    setEditing(true);
    setQuery((q) => (q.delete("edit"), q), { replace: true });
  }, [asked, setQuery]);
  const [deleting, setDeleting] = useState(false);
  const [moving, setMoving] = useState(false);
  const moves = useMoves();
  const [quiet, setQuiet] = useState(false);
  const [limits, setLimits] = useState(false);
  const [jobID, setJobID] = useState<number | null>(null);
  const [collectOff, setCollectOff] = useState(false);
  const watch = useWatchJob();

  const device = useQuery({ ...ask.device(id), enabled: id > 0 });
  const rooms = useQuery(ask.rooms());

  // A collection started here is followed by its job, which events keep up to date.
  const job = useQuery({
    queryKey: ["job", jobID],
    queryFn: () => call(api.GET("/jobs/{id}", { params: { path: { id: jobID! } } })),
    enabled: jobID !== null,
  });
  const jobState = job.data?.state;
  const jobEnd = useJobEnd();
  useEffect(() => {
    if (!jobState || !ended.has(jobState) || !job.data) return;
    // Done: what it saw is fetched again, and the button can be pressed again. The note says
    // how it went: a collection whose every way failed did not finish well.
    qc.invalidateQueries({ queryKey: ["device", id] });
    jobEnd(job.data, { page: true }).then((e) => toast(e.text, e.tone));
    setJobID(null);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [jobState]);

  const collect = useMutation({
    mutationFn: () => call(api.POST("/collect", { body: { device_ids: [id] } })),
    onSuccess: (r) => {
      setJobID(r.job_id);
      toast(t("detail.collect.started"));
      // Followed past this page too: its end is told wherever the person is by then.
      watch({ job: r.job_id, to: `/devices/${id}`, name: device.data?.name, n: 1 });
    },
    onError: (e) => {
      // The page then says so where it matters.
      if (collectsNothing(e)) {
        setCollectOff(true);
        // Not a failure but how the server is set: said in the colour of advice.
        toast(t("devices.collect.off"), "info");
      } else toast(problem(e), "bad");
    },
  });

  const enable = useMutation({
    mutationFn: (d: S["Device"]) => call(api.PUT("/devices/{id}", { params: { path: { id: d.id } }, body: { ...inputOf(d), collect_enabled: true }, headers: ifMatch(d.version) })),
    onSuccess: (d) => {
      qc.setQueryData(["device", id], d);
      qc.invalidateQueries({ queryKey: ["devices"] });
      toast(t("detail.collect.enabled"));
    },
    onError: (e) => {
      // Someone saved the device in between: the page shows the newest, and nothing changed.
      qc.invalidateQueries({ queryKey: ["device", id] });
      toast(problem(e), "bad");
    },
  });

  // Remembered for the search to offer; one that was deleted is no longer offered.
  const seen = device.data;
  useSeen(seen ? { kind: "device", id: seen.id, name: seen.name, where: [seen.rack_name, seen.rack_name && seen.position_u ? `U${seen.position_u}` : ""].filter(Boolean).join(" ") } : null);
  useGone("device", id, lost(device));

  const { album, layers } = useAlbum({ device_id: id }, seen?.name ?? "", operator);

  // The page fades in where its skeleton stood, when it had to wait for the device.
  const arrive = useArrive(!!device.data);
  const part = useRef<HTMLDivElement>(null);

  if (!(id > 0) || lost(device)) {
    return (
      <>
        <PageHead
          title={t("detail.title")}
          actions={
            <Link to="/devices" className="btn">
              {t("detail.all_devices")}
            </Link>
          }
        />
        <ErrorNote error={id > 0 ? device.error : notThere} retry={id > 0 ? () => device.refetch() : undefined} />
      </>
    );
  }
  const d = device.data;
  // Waiting: the page's shape, its head with the buttons an operator will have, its tabs in
  // words, and the open tab's panes.
  if (!d) return <SkeletonDevice tab={tab} operator={operator} />;
  const passive = isPassive(d);
  if (!tabs.includes(tab) || (tab === "raw" && !raw) || (passive && collected.has(tab))) return <Navigate to={`/devices/${id}`} replace />;
  // A list of issues does not know that a switch, whose sensors SNMP reads, has no BMC.
  if (tab === "bmc" && hash && tabOf("sensor", d) !== "bmc") return <Navigate to={`/devices/${id}/${tabOf("sensor", d)}${hash}`} replace />;

  const room = rooms.data?.items.find((r) => r.id === d.room_id);
  // With no way to reach it, collection has nowhere to go: the server skips such a device, so the
  // button is off and says why beside it.
  const nowhere = !ways.some((w) => hasWay(d, w));
  const tried = ways.some((w) => lastTry(d.observed, w).at);
  const top = d.position_u != null && d.height_u > 1 ? d.position_u + d.height_u - 1 : null;
  // Alerts are quiet for it with its rack, its room or everything, too.
  // What nobody has said they know of.
  const wrong = d.issues.filter((i) => !i.acked);
  const place = { device: d.id, rack: d.rack_id, room: d.room_id };
  const units = d.position_u != null ? (top ? `U${d.position_u}-${top}` : `U${d.position_u}`) : "";

  return (
    <DeviceProvider
      value={{
        device: d,
        me,
        operator,
        collect: () => collect.mutate(),
        collecting: collect.isPending || jobID !== null,
        collectOff,
        edit: (at) => setEditing(at ?? true),
        enableCollect: () => enable.mutate(d),
        album,
      }}
    >
      {/* The head and the note under it fade in where the skeleton's stood; the tabs do not,
          since the skeleton had them in words in the same places. */}
      <div className={arrive}>
        <PageHead
          title={
            <span className="flex min-w-0 items-center gap-3">
              <HealthDot state={d.health} />
              <span className="truncate">{d.name}</span>
              <Beside device={d} tab={tab} time={chosen.current} />
            </span>
          }
          facts={
            <>
              <nav aria-label={t("detail.place")} className="flex min-w-0 max-w-full flex-wrap items-center gap-x-1.5">
                {d.rack_id ? (
                  <>
                    {room?.site_name && (
                      <>
                        <span className="max-w-full truncate" title={room.site_name}>{room.site_name}</span>
                        <ChevronRight size={14} className="flex-none text-ink-3" />
                      </>
                    )}
                    {d.room_id && (
                      <>
                        <Link to={`/plan/${d.room_id}?rack=${d.rack_id}`} className="max-w-[calc(100%-20px)] truncate hover:text-ink hover:underline" title={d.room_name}>
                          {d.room_name}
                        </Link>
                        <ChevronRight size={14} className="flex-none text-ink-3" />
                      </>
                    )}
                    <Link to={`/racks/${d.rack_id}`} className="mono text-ink hover:underline">
                      {d.rack_name}
                    </Link>
                    {units && <span className="mono">{units}</span>}
                  </>
                ) : (
                  <>
                    {/* A cooling unit or a UPS that stands on the floor is of the room whose plan it is on. */}
                    {d.room_id && (
                      <>
                        <Link to={`/plan/${d.room_id}`} className="max-w-full truncate hover:text-ink hover:underline" title={d.room_name}>
                          {d.room_name}
                        </Link>
                        <ChevronRight size={14} className="flex-none text-ink-3" />
                      </>
                    )}
                    <span className="text-ink-3">{t("device.no_rack")}</span>
                  </>
                )}
                {/* To another unit or rack with both in a drawing, as from the rack's page: the form
                    has a number to type and no word on what is free. */}
                {operator && (
                  <button type="button" className="ml-1 inline-flex items-center gap-1 text-ink-2 underline decoration-line-2 underline-offset-2 hover:text-ink hover:decoration-[var(--ink)]" onClick={() => setMoving(true)}>
                    {t(d.rack_id ? "rack.act.move" : "detail.mount")}
                  </button>
                )}
              </nav>
              {/* The light by the name is how it is doing; here is the status people gave it, where
                  it says something: a green word beside a red light read as two opposite answers. */}
              {d.status !== "active" && (
                <span className="inline-flex items-center gap-2">
                  <StatusDot status={d.status} />
                  {t(`status.${d.status}`)}
                </span>
              )}
              <PowerWord glance={d.observed} />
              {/* On each of its parts: what is wrong is written out on the first one only. */}
              {wrong.length > 0 && <Flag level={wrong.some((i) => i.level === "critical") ? "bad" : "warn"} of="issues.here" with={{ n: wrong.length }} to={`/devices/${d.id}`} />}
              {d.nodes.length > 0 && <OrderWaits id={d.id} />}
              <span>{[...new Set([t(`kind.${d.kind}`), d.role_name])].filter(Boolean).join(", ")}</span>
              <PhotoFact album={album} />
              <QuietMark place={place} onOpen={() => setQuiet(true)} />
            </>
          }
          actions={
            !operator ? (
              <>
                <Link to={`/labels?tab=device&device=${d.id}`} className="btn">
                  <Tag size={14} /> {t("labels.make")}
                </Link>
                <Link to={comparePath([d.id])} className="btn">
                  <Columns2 size={14} /> {t("compare.action")}
                </Link>
              </>
            ) : (
              <>
                {/* What is seldom done, first as on a rack's page, and last on a phone, where it is a
                    sign alone. */}
                <MoreMenu
                  label={t("action.more")}
                  bare="phone"
                  className="max-sm:order-last max-sm:ml-auto"
                  actions={[
                    { label: t("quiet.title"), icon: BellOff, run: () => setQuiet(true) },
                    ...(hasLimits(d.kind) ? [{ label: t("limits.title"), icon: Gauge, run: () => setLimits(true) }] : []),
                    { label: t("compare.action"), icon: Columns2, run: () => nav(comparePath([d.id])) },
                    { label: t("photos.add"), icon: ImagePlus, run: album.pick },
                    { label: t("labels.make"), icon: Tag, run: () => nav(`/labels?tab=device&device=${d.id}`) },
                    { label: t("rma.start"), icon: PackageOpen, rule: true, run: () => nav(newRma({ device: d.id })) },
                    { label: t("disposal.one"), icon: Recycle, run: () => nav(`/disposals?add=1&device=${d.id}`) },
                    { label: t("action.delete"), icon: Trash2, rule: true, danger: true, run: () => setDeleting(true) },
                  ]}
                />
                {/* On a phone the reason takes a line of its own over the buttons, so the
                    buttons stay together on the next. There each has its word or its sign, not
                    both, and the two that are seldom pressed are in a list, which lets them fit. */}
                {nowhere && !passive && <span className="w-full text-ink-3 sm:w-auto">{t("detail.collect.nowhere")}</span>}
                {/* A device whose connection waits for an admin is refused by collection until one
                    confirms it, so the button is not offered, as in the panels under it. */}
                {!d.reach_unconfirmed && !passive && (
                  <button className={`btn ${!tried && !nowhere && d.collect_enabled ? "btn-primary" : ""}`} disabled={nowhere || collect.isPending || jobID !== null || collectOff} onClick={() => collect.mutate()}>
                    <RefreshCw size={14} className="max-sm:hidden" /> {jobID !== null ? t("detail.collecting") : t("detail.collect")}
                  </button>
                )}
                {/* No order goes to a BMC whose address waits for an admin, as no collection does. */}
                {/* Without a BMC, the menu is there for a device on PDU outlets (PowerOutlets.tsx). */}
                {me.can_power && (hasBMC(d) ? !d.reach_unconfirmed : d.kind !== "pdu") && <PowerMenu devices={[d]} bare="phone" />}
                {!passive && <ConsoleMenu device={d} me={me} bare="phone" />}
                <button className="btn" onClick={() => setEditing(true)}>
                  {t("action.edit")}
                </button>
              </>
            )
          }
        />

        {/* A device whose connection waits for an admin says so over the tabs, so that each tab
            has it: collection sends it nothing until then. */}
        <ReachNote device={d} admin={can(me, "admin")} />
        <GatewayNote device={d} me={me} />
      </div>

      {/* On a phone the tabs are two rows of four, each row on its own line: in one row they do
          not fit, and a row that scrolls hides tabs without saying so. */}
      <nav className="mb-4 grid grid-cols-4 border-b border-line sm:flex sm:gap-6" aria-label={t("detail.tabs")}>
        {tabs
          // What is read over SNMP and has no BMC, as a switch, has its parts and sensors with the hardware: the tab only said so.
          .filter((x) => (x !== "raw" || raw) && !(passive && collected.has(x)) && !(x === "bmc" && tab !== x && hasWay(d, "snmp") && !hasBMC(d)))
          .map((x) => (
            <NavLink
              key={x}
              to={x === "overview" ? `/devices/${id}` : `/devices/${id}/${x}${x === "trends" ? chosen.current : ""}`}
              end
              className={({ isActive }) =>
                // On a phone a tab not shown draws the line of its row, at the foot of its own edge.
                `relative -mb-px flex h-9 min-w-0 items-center justify-center gap-1.5 border-b-2 transition-colors duration-150 sm:flex-none sm:justify-start ${
                  isActive
                    ? "border-[var(--accent)] text-ink"
                    : "border-transparent text-ink-2 after:absolute after:inset-x-0 after:-bottom-0.5 after:h-px after:bg-line hover:text-ink sm:after:hidden"
                }`
              }
            >
              {t(`detail.tab.${x}`)}
              {x === "overview" && d.drift_count > 0 && <span className="tag tag-warn h-[18px] px-1 max-sm:-ml-0.5 max-sm:px-[3px]">{d.drift_count}</span>}
            </NavLink>
          ))}
      </nav>

      {longTabs.has(tab) && <Jump key={tab} of={part} least={tab === "overview" ? 1 : 3} alone={`device ${tab}`} />}
      {/* The open tab, faded in where the skeleton's panes stood. */}
      <div ref={part} className={arrive}>
        {tab === "overview" && <OverviewTab />}
        {tab === "trends" && <TrendsTab />}
        {tab === "hardware" && <HardwareTab />}
        {tab === "software" && <SoftwareTab />}
        {tab === "network" && <NetworkTab />}
        {tab === "bmc" && <BmcTab />}
        {tab === "history" && <HistoryTab />}
        {tab === "raw" && <RawTab />}
      </div>

      {layers}
      {moving && <SendSheet devices={[d]} from={d.rack_id ? { id: d.rack_id } : undefined} move={moves.move} onClose={() => setMoving(false)} onDone={() => {}} />}
      {editing && <DeviceForm device={d} at={editing === true ? undefined : editing} onClose={() => setEditing(false)} />}
      {limits && <LimitsSheet of={{ scope: "devices", id: d.id, name: d.name, kind: d.kind }} onClose={() => setLimits(false)} />}
      {quiet && <QuietSheet about={{ scope: "device", id: d.id, name: d.name, place }} operator={operator} onClose={() => setQuiet(false)} />}
      {deleting && <DeleteDevices devices={[d]} onClose={() => setDeleting(false)} onDeleted={() => nav("/devices", { replace: true })} />}
    </DeviceProvider>
  );
}

// PowerWord is what the BMC said of the power. Once it has stopped answering that is only what
// it said last, and the words are in the past: a machine that lost its power with its BMC was
// shown as on for days.
function PowerWord({ glance: o }: { glance: S["Glance"] }) {
  const ctx = useT();
  const by = useBy();
  const { t } = ctx;
  if (o.power_state !== "on" && o.power_state !== "off") return null;
  if (o.power_stale)
    return (
      <span className="inline-flex items-center gap-2 text-ink-3" title={formatTime(ctx, o.bmc_seen_at, "long")}>
        <PowerMark state="off" sign />
        <Ago at={o.bmc_seen_at} say={(at) => t(`detail.power.was.${o.power_state}`, { at })} />
      </span>
    );
  // Off because someone turned it off from here: who and when, as it is no fault then.
  if (o.power_state === "off" && o.turned_off_at)
    return (
      <span className="inline-flex items-center gap-2" title={formatTime(ctx, o.turned_off_at, "long")}>
        <PowerMark state="off" sign />
        <Ago at={o.turned_off_at} say={(at) => t("detail.power.turned_off", { who: by(o.turned_off_by) || "dcimsum", at })} />
      </span>
    );
  return (
    <span className="inline-flex items-center gap-2">
      <PowerMark state={o.power_state} sign />
      {t(`detail.power.${o.power_state}`)}
    </span>
  );
}

// Beside steps to the devices mounted over and under this one, keeping the tab: to look at the
// same thing on each machine of a rack.
function Beside({ device: d, tab, time }: { device: S["Device"]; tab: Tab; time: string }) {
  const { t } = useT();
  const mates = useMates(d);
  if (d.rack_id == null || d.position_u == null) return null;
  const { above, below } = nextTo(d, mates.data?.items);
  const step = (to: S["Device"] | undefined, way: "above" | "below") => {
    const Icon = way === "above" ? ChevronUp : ChevronDown;
    const words = to ? t(`detail.${way}`, { name: to.name }) : t(`detail.${way}.none`);
    return to ? (
      <Link to={`/devices/${to.id}${tab === "overview" ? "" : `/${tab}`}${tab === "trends" ? time : ""}`} className="btn btn-sm btn-icon" aria-label={words} title={words}>
        <Icon size={14} />
      </Link>
    ) : (
      <button className="btn btn-sm btn-icon" disabled aria-label={words} title={words}>
        <Icon size={14} />
      </button>
    );
  };
  return (
    <span className="ml-1 flex flex-none gap-2 text-[13px]">
      {step(above, "above")}
      {step(below, "below")}
    </span>
  );
}
