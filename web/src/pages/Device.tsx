// A device's own page: its name, health and place at the top with what can be done to it, and
// tabs for how it is and what it is (record beside what collection saw), the graphs of its
// readings, its hardware, what runs on it, its network, BMC, history and the raw output
// collection read.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { BellOff, ChevronDown, ChevronRight, ChevronUp, RefreshCw, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";
import { Link, Navigate, NavLink, useParams } from "react-router";
import { ApiError, api, call, ifMatch, type S } from "../api/client";
import { ErrorNote, PageHead, lost, PowerMark, StatusDot, useProblemText } from "../components/Bits";
import { DeviceForm, inputOf } from "../components/DeviceForm";
import { Toggle } from "../components/Fields";
import { HealthDot } from "../components/Health";
import { can } from "../components/Header";
import { useJobEnd } from "../components/Job";
import { Confirm, useToast } from "../components/Layer";
import { PowerMenu } from "../components/Power";
import { hasBMC } from "../components/PowerWords";
import { QuietMark, QuietSheet } from "../components/Quiet";
import { ReachNote } from "../components/Reach";
import { useWatchJob } from "../components/Watch";
import { ago, formatTime, useT } from "../i18n";
import { idOf, notThere } from "../lib/route";
import { inOrder } from "../lib/text";
import { hasWay, lastTry, ways } from "../lib/ways";
import { BmcTab, HardwareTab, SoftwareTab } from "./device/FactTabs";
import { HistoryTab } from "./device/HistoryTab";
import { NetworkTab } from "./device/NetworkTab";
import { OverviewTab } from "./device/OverviewTab";
import { RawTab } from "./device/RawTab";
import { TrendsTab } from "./device/TrendsTab";
import { DeviceProvider } from "./device/parts";
import { useNavigateHere } from "../components/Leave";
import { SkeletonDevice, useArrive } from "../components/Skeleton";

const tabs = ["overview", "trends", "hardware", "software", "network", "bmc", "history", "raw"] as const;
type Tab = (typeof tabs)[number];

// The states in which a job has stopped working.
const ended = new Set(["done", "failed", "canceled", "interrupted"]);

// The page starts afresh for each device: a collection followed on one is not shown on the next.
export default function DevicePage({ me }: { me: S["Me"] }) {
  const { id } = useParams();
  return <DeviceView key={id} me={me} />;
}

function DeviceView({ me }: { me: S["Me"] }) {
  const { t } = useT();
  const params = useParams();
  // /devices/abc is a device that is not there, as /devices/9999 is: it went to the list before.
  const id = idOf(params.id);
  const tab = (params.tab ?? "overview") as Tab;
  const operator = can(me, "operator");
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  // Where it goes once a save or delete is answered: nowhere if the person left meanwhile.
  const nav = useNavigateHere();
  const [editing, setEditing] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [quiet, setQuiet] = useState(false);
  const [jobID, setJobID] = useState<number | null>(null);
  const [collectOff, setCollectOff] = useState(false);
  const watch = useWatchJob();

  const device = useQuery({
    queryKey: ["device", id],
    queryFn: () => call(api.GET("/devices/{id}", { params: { path: { id } } })),
    enabled: id > 0,
  });
  const rooms = useQuery({ queryKey: ["rooms"], queryFn: () => call(api.GET("/rooms")) });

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
      // 503 is a server that does not collect at all; the page then says so where it matters.
      if (e instanceof ApiError && e.status === 503) {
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

  // The page fades in where its skeleton stood, when it had to wait for the device.
  const arrive = useArrive(!!device.data);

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
  if (!tabs.includes(tab) || (tab === "raw" && !operator)) return <Navigate to={`/devices/${id}`} replace />;

  const room = rooms.data?.items.find((r) => r.id === d.room_id);
  // With no way to reach it, collection has nowhere to go: the server skips such a device, so the
  // button is off and says why beside it.
  const nowhere = !ways.some((w) => hasWay(d, w));
  const tried = ways.some((w) => lastTry(d.observed, w).at);
  const top = d.position_u != null && d.height_u > 1 ? d.position_u + d.height_u - 1 : null;
  // Alerts are quiet for it with its rack, its room or everything, too.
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
        edit: () => setEditing(true),
        enableCollect: () => enable.mutate(d),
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
              <Beside device={d} tab={tab} />
            </span>
          }
          facts={
            <>
              <nav aria-label={t("detail.place")} className="flex min-w-0 flex-wrap items-center gap-x-1.5">
                {d.rack_id ? (
                  <>
                    {room?.site_name && (
                      <>
                        <span>{room.site_name}</span>
                        <ChevronRight size={13} className="text-ink-3" />
                      </>
                    )}
                    {d.room_id && (
                      <>
                        <Link to={`/plan/${d.room_id}?rack=${d.rack_id}`} className="hover:text-ink hover:underline">
                          {d.room_name}
                        </Link>
                        <ChevronRight size={13} className="text-ink-3" />
                      </>
                    )}
                    <Link to={`/racks/${d.rack_id}`} className="mono text-ink hover:underline">
                      {d.rack_name}
                    </Link>
                    {units && <span className="mono">{units}</span>}
                  </>
                ) : (
                  <span className="text-ink-3">{t("device.no_rack")}</span>
                )}
              </nav>
              {/* The light by the name is how it is doing; here is the status people gave it. */}
              <span className="inline-flex items-center gap-2">
                <StatusDot status={d.status} />
                {t(`status.${d.status}`)}
              </span>
              <PowerWord glance={d.observed} />
              <span>{[...new Set([t(`kind.${d.kind}`), d.role_name])].filter(Boolean).join(", ")}</span>
              <QuietMark place={place} onOpen={() => setQuiet(true)} />
            </>
          }
          actions={
            operator && (
              <>
                {/* On a phone the reason takes a line of its own over the buttons, so the
                    buttons stay together on the next. There each has its word or its sign, not
                    both, which is what lets the five of them fit. */}
                {nowhere && <span className="w-full text-ink-3 sm:w-auto">{t("detail.collect.nowhere")}</span>}
                {/* A device whose connection waits for an admin is refused by collection until one
                    confirms it, so the button is not offered, as in the panels under it. */}
                {!d.reach_unconfirmed && (
                  <button className={`btn ${!tried && !nowhere && d.collect_enabled ? "btn-primary" : ""}`} disabled={nowhere || collect.isPending || jobID !== null || collectOff} onClick={() => collect.mutate()}>
                    <RefreshCw size={14} className="max-sm:hidden" /> {jobID !== null ? t("detail.collecting") : t("detail.collect")}
                  </button>
                )}
                {/* No order goes to a BMC whose address waits for an admin, as no collection does. */}
                {me.can_power && hasBMC(d) && !d.reach_unconfirmed && <PowerMenu devices={[d]} iconClass="max-sm:hidden" />}
                {/* On a phone its sign alone, so that the buttons stay on one line. */}
                <button className="btn max-sm:px-2" onClick={() => setQuiet(true)} aria-label={t("quiet.title")} title={t("quiet.title")}>
                  <BellOff size={14} /> <span className="hidden sm:inline">{t("quiet.title")}</span>
                </button>
                <button className="btn" onClick={() => setEditing(true)}>
                  {t("action.edit")}
                </button>
                <button className="btn btn-quiet btn-danger max-sm:px-2" onClick={() => setDeleting(true)} aria-label={t("action.delete")} title={t("action.delete")}>
                  <Trash2 size={14} /> <span className="hidden sm:inline">{t("action.delete")}</span>
                </button>
              </>
            )
          }
        />

        {/* A device whose connection waits for an admin says so over the tabs, so that each tab
            has it: collection sends it nothing until then. */}
        <ReachNote device={d} admin={can(me, "admin")} />
      </div>

      {/* On a phone the tabs are two rows of four, each row on its own line: in one row they do
          not fit, and a row that scrolls hides tabs without saying so. */}
      <nav className="mb-4 grid grid-cols-4 border-b border-line sm:flex sm:gap-5" aria-label={t("detail.tabs")}>
        {tabs
          .filter((x) => x !== "raw" || operator)
          .map((x) => (
            <NavLink
              key={x}
              to={x === "overview" ? `/devices/${id}` : `/devices/${id}/${x}`}
              end
              className={({ isActive }) =>
                // On a phone a tab not shown draws the line of its row, at the foot of its own edge.
                `relative -mb-px flex h-9 min-w-0 items-center justify-center gap-1.5 border-b-2 px-0.5 transition-colors duration-150 sm:flex-none sm:justify-start ${
                  isActive
                    ? "border-[var(--accent)] text-ink"
                    : "border-transparent text-ink-2 after:absolute after:inset-x-0 after:-bottom-0.5 after:h-px after:bg-line hover:text-ink sm:after:hidden"
                }`
              }
            >
              {t(`detail.tab.${x}`)}
              {x === "overview" && d.drift_count > 0 && <span className="tag tag-warn h-[18px] px-1">{d.drift_count}</span>}
            </NavLink>
          ))}
      </nav>

      {/* The open tab, faded in where the skeleton's panes stood. */}
      <div className={arrive}>
        {tab === "overview" && <OverviewTab />}
        {tab === "trends" && <TrendsTab />}
        {tab === "hardware" && <HardwareTab />}
        {tab === "software" && <SoftwareTab />}
        {tab === "network" && <NetworkTab />}
        {tab === "bmc" && <BmcTab />}
        {tab === "history" && <HistoryTab />}
        {tab === "raw" && <RawTab />}
      </div>

      {editing && <DeviceForm device={d} onClose={() => setEditing(false)} />}
      {quiet && <QuietSheet about={{ scope: "device", id: d.id, name: d.name, place }} operator={operator} onClose={() => setQuiet(false)} />}
      {deleting && <DeleteDevice device={d} onClose={() => setDeleting(false)} onDeleted={() => nav("/devices", { replace: true })} />}
    </DeviceProvider>
  );
}

// PowerWord is what the BMC said of the power. Once it has stopped answering that is only what
// it said last, and the words are in the past: a machine that lost its power with its BMC was
// shown as on for days.
function PowerWord({ glance: o }: { glance: S["Glance"] }) {
  const ctx = useT();
  const { t } = ctx;
  if (o.power_state !== "on" && o.power_state !== "off") return null;
  if (o.power_stale)
    return (
      <span className="inline-flex items-center gap-2 text-ink-3" title={formatTime(ctx, o.bmc_seen_at, "long")}>
        <PowerMark state="off" sign />
        {t(`detail.power.was.${o.power_state}`, { at: ago(ctx, o.bmc_seen_at) })}
      </span>
    );
  // Off because someone turned it off from here: who and when, as it is no fault then.
  if (o.power_state === "off" && o.turned_off_at)
    return (
      <span className="inline-flex items-center gap-2" title={formatTime(ctx, o.turned_off_at, "long")}>
        <PowerMark state="off" sign />
        {t("detail.power.turned_off", { who: o.turned_off_by || "dcimsum", at: ago(ctx, o.turned_off_at) })}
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
function Beside({ device: d, tab }: { device: S["Device"]; tab: Tab }) {
  const { t } = useT();
  const rack = useQuery({
    queryKey: ["devices", { rack: d.rack_id, beside: true }],
    queryFn: () => call(api.GET("/devices", { params: { query: { rack: d.rack_id!, limit: 200 } } })),
    enabled: d.rack_id != null && d.position_u != null,
  });
  if (d.rack_id == null || d.position_u == null) return null;
  // From the top of the rack down, as one sees it; two in one unit by their names.
  const list = (rack.data?.items ?? []).filter((x) => x.position_u != null).sort((a, b) => b.position_u! - a.position_u! || inOrder(a.name, b.name));
  const i = list.findIndex((x) => x.id === d.id);
  const step = (to: S["Device"] | undefined, way: "above" | "below") => {
    const Icon = way === "above" ? ChevronUp : ChevronDown;
    const words = to ? t(`detail.${way}`, { name: to.name }) : t(`detail.${way}.none`);
    return to ? (
      <Link to={`/devices/${to.id}${tab === "overview" ? "" : `/${tab}`}`} className="btn btn-sm btn-icon" aria-label={words} title={words}>
        <Icon size={15} />
      </Link>
    ) : (
      <button className="btn btn-sm btn-icon" disabled aria-label={words} title={words}>
        <Icon size={15} />
      </button>
    );
  };
  return (
    <span className="ml-1 flex flex-none gap-2 text-[13px]">
      {step(i > 0 ? list[i - 1] : undefined, "above")}
      {step(i >= 0 ? list[i + 1] : undefined, "below")}
    </span>
  );
}

// DeleteDevice asks for the device's name before deleting it, and whether its cables go too.
// A device with cables is not deleted without them: the server says which cables are in the way.
function DeleteDevice({ device: d, onClose, onDeleted }: { device: S["Device"]; onClose: () => void; onDeleted: () => void }) {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const [withCables, setWithCables] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const cables = useQuery({
    queryKey: ["cables", { device_id: d.id }],
    queryFn: () => call(api.GET("/cables", { params: { query: { device_id: d.id, limit: 1000 } } })),
  });
  const n = cables.data?.total ?? 0;
  const blocked = err instanceof ApiError && err.code === "in_use" && !withCables ? (err.problem.blockers ?? []) : null;
  return (
    <Confirm
      title={t("detail.delete.title", { name: d.name })}
      action={t("action.delete")}
      name={d.name}
      ownError
      again={withCables}
      onClose={onClose}
      onConfirm={async () => {
        setErr(null);
        try {
          await call(api.DELETE("/devices/{id}", { params: { path: { id: d.id }, query: { with_cables: withCables } }, headers: ifMatch(d.version) }));
        } catch (e) {
          setErr(e);
          throw e;
        }
        toast(t("detail.delete.done", { name: d.name }));
        qc.removeQueries({ queryKey: ["device", d.id] });
        qc.invalidateQueries({ queryKey: ["devices"] });
        qc.invalidateQueries({ queryKey: ["overview"] });
        onDeleted();
      }}
      body={
        <div className="flex flex-col gap-3">
          <p>{t("detail.delete.body")}</p>
          {n > 0 && <Toggle checked={withCables} onChange={(v) => (setWithCables(v), setErr(null))} label={t("detail.delete.cables", { n })} />}
          {blocked ? (
            // Cables in the way: say which, and that the switch above takes them along.
            <div className="flex items-start gap-2.5">
              <span className="dot dot-bad mt-1.5" />
              <span>
                {t("detail.delete.blocked")} <span className="text-ink-2">{blocked.map((b) => b.name).join(", ")}</span>
              </span>
            </div>
          ) : (
            err != null && <ErrorNote error={err} />
          )}
        </div>
      }
    />
  );
}
