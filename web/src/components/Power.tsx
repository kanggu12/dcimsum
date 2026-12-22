// Turning devices on and off through their BMCs, or the outlets of PDUs their power cables go to: the
// menu of what can be asked, for one device or for the ones picked, and the window that says what will
// happen to which of them first.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Power, PowerOff, RotateCcw, RotateCw, Unplug, type LucideIcon } from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { Link, useNavigate } from "react-router";
import { api, call, type S } from "../api/client";
import { ago, useT } from "../i18n";
import { Confirm, Dialog, useToast } from "./Layer";
import { MoreMenu } from "./MoreMenu";
import { againKey, DrainChoice, InClusters, LookupLine, drainBody, lookupOf, minutesOk, useNodesLookup, useSteps, type Drain, type Lookup, type Named } from "./PowerNodes";
import { OutletList, useOutletsLookup, ViaChoice } from "./PowerOutlets";
import { minutesLeft, orderWay, outletOrders, type Via } from "./powerWay";
import { hasBMC, useOrderWords } from "./PowerWords";
import { useWatchJob } from "./Watch";

type Action = S["PowerAction"]["action"];
// The nodes of the devices in their clusters go with an order too (PowerNodes.tsx).
// So does the way it is carried out: by the BMC, or by the outlets of PDUs (PowerOutlets.tsx).
type Order = {
  action: Action;
  boot_device?: "none" | "network" | "disk" | "cd" | "bios";
  boot_always?: boolean;
  drain?: boolean;
  drain_wait_min?: number;
  put_back?: boolean;
  via?: "bmc" | "outlets" | "outlet";
  outlet?: string;
};

// What the menu offers: first what asks the operating system, then what does not.
const menu: { action: Action; icon: LucideIcon; rule?: boolean }[] = [
  { action: "on", icon: Power },
  { action: "shutdown", icon: PowerOff },
  { action: "restart", icon: RotateCw },
  { action: "force_off", icon: Unplug, rule: true },
  { action: "force_restart", icon: RotateCcw },
];
const forced = (a: Action) => a === "force_off" || a === "force_restart";

// How many of the picked devices the window names; the rest are counted.
const NAMED = 12;

// useOpenOrder is the order a device has going on, or undefined.
export function useOpenOrder(id: number, enabled = true) {
  const q = useQuery({
    queryKey: ["power", "open", id],
    queryFn: () => call(api.GET("/power/actions", { params: { query: { device_id: id, open: true, limit: 1 } } })),
    enabled,
  });
  return q.data?.items[0];
}

// OrderWaits says that an order to a device waits for its nodes to empty, for how long at most still,
// and leads to its job, where it can be stopped: an hour of "Shut down in progress" said nothing of why.
export function OrderWaits({ id }: { id: number }) {
  const { t } = useT();
  const open = useOpenOrder(id);
  const steps = useSteps({ power_action_id: open?.id }, !!open?.drain);
  const left = minutesLeft(open, steps, Date.now());
  // Drawn again as the minutes go by, while it waits.
  const [, tick] = useState(0);
  useEffect(() => {
    if (left === null) return;
    const every = setInterval(() => tick((n) => n + 1), 15_000);
    return () => clearInterval(every);
  }, [left === null]); // eslint-disable-line react-hooks/exhaustive-deps
  if (!open || left === null) return null;
  const said = t("power.waits", { what: t(`power.order.${open.action}`), n: left });
  return (
    <span className="inline-flex items-center gap-2">
      <span className="dot dot-info dot-wait" />
      {open.job_id ? (
        <Link to={`/jobs/${open.job_id}`} className="underline decoration-line-2 underline-offset-2 hover:text-ink hover:decoration-[var(--ink)]">
          {said}
        </Link>
      ) : (
        said
      )}
    </span>
  );
}

// useApart is the seconds between two machines that start, when several will. The menu asks for it
// already, so that the window opens with the line that says it.
function useApart(several: boolean) {
  const q = useQuery({ queryKey: ["settings"], queryFn: () => call(api.GET("/settings")), enabled: several });
  return Number(q.data?.items.find((s) => s.key === "power.stagger_sec")?.value) || 0;
}

// Orders that end the work of whoever is signed in.
export const ends = new Set<Action>(["shutdown", "restart", "force_off", "force_restart"]);

// useSignedIn is who was signed in to the devices when they were last collected. The menu asks for
// it already, as for the time between two starts.
export function useSignedIn(devices: Named[], enabled = true): Lookup<S["SignedIn"]> {
  const ids = devices.map((d) => d.id);
  const on = enabled && ids.length > 0;
  const q = useQuery({
    queryKey: ["power", "signed-in", ids],
    queryFn: () => call(api.POST("/power/signed-in", { body: { device_ids: ids } })),
    enabled: on,
    staleTime: 15_000,
  });
  return lookupOf(q, on);
}

// SignedIn says how many people an order would cut off, and who: for one device also that there is
// nobody, for several which of them have someone. told is what was read of the devices; while it is
// read, or where that failed, the line says so instead.
export function SignedIn({ devices, told: read }: { devices: Named[]; told: Lookup<S["SignedIn"]> }) {
  const ctx = useT();
  const { t } = ctx;
  if (!read.items) return <LookupLine of={read} reading={t("power.lookup.signed_in")} failed={t("power.lookup.signed_in.bad")} />;
  // Only the devices the order reaches: the reading was of all those the dialog was opened for.
  const told = read.items.filter((x) => devices.some((d) => d.id === x.device_id));
  if (!told.length) return null;
  const at = (x: S["SignedIn"]) => ago(ctx, x.observed_at);
  const busy = told.filter((x) => x.users.length > 0);
  if (devices.length === 1) {
    const x = told[0]!;
    return x.users.length === 0 ? (
      <p>{t("power.signed_in.none", { at: at(x) })}</p>
    ) : (
      <p className="text-ink">
        {t("power.signed_in", { n: x.users.length, at: at(x) })} <span className="mono break-words">{x.users.join(", ")}</span>
      </p>
    );
  }
  // Nobody on any of those that were read: said with the oldest of the readings.
  if (busy.length === 0) return <p>{t("power.signed_in.none_n", { n: told.length, at: at(told.reduce((a, b) => (a.observed_at < b.observed_at ? a : b))) })}</p>;
  const name = new Map(devices.map((d) => [d.id, d.name]));
  // The reading that is the furthest back says how far the whole sentence can be trusted.
  const oldest = busy.reduce((a, b) => (a.observed_at < b.observed_at ? a : b));
  return (
    <p className="text-ink">
      {t("power.signed_in_n", { n: busy.length, at: at(oldest) })}{" "}
      {busy.slice(0, NAMED).map((x) => t("power.signed_in.of", { name: name.get(x.device_id) ?? "", n: x.users.length })).join(", ")}
      {busy.length > NAMED && <span className="text-ink-2"> {t("power.more", { n: busy.length - NAMED })}</span>}
    </p>
  );
}

// useGive sends an order and follows it: what became of it is told wherever the person is by then.
export function useGive() {
  const { t } = useT();
  const toast = useToast();
  const qc = useQueryClient();
  const nav = useNavigate();
  const watch = useWatchJob();
  return async (devices: Named[], order: Order) => {
    const r = await call(api.POST("/power", { body: { device_ids: devices.map((d) => d.id), ...order } }));
    const one = devices.length === 1 ? devices[0] : undefined;
    // A device whose nodes are taken out of work first is followed where its steps are, and where it
    // is asked again if they do not empty in time.
    const to = one ? `/devices/${one.id}${order.drain || order.put_back ? "/bmc" : ""}` : `/jobs/${r.job_id}`;
    if (one) toast(t("power.started"));
    else toast(t("power.started_n", { n: devices.length }), "ok", { action: { label: t("watch.open"), run: () => nav(to) } });
    watch({ job: r.job_id, to, name: one?.name, n: devices.length, always: true });
    void qc.invalidateQueries({ queryKey: ["power"] });
    void qc.invalidateQueries({ queryKey: ["jobs"] });
  };
}

// PowerMenu is the button and its menu. For one device it says what is going on instead while an
// order is; for several it leaves out those with neither a BMC nor an outlet on record. Devices
// without a BMC are offered what outlets do. iconClass is for a row of buttons that has no room for
// signs on a phone, bare for one that has no room for words. home is where the keyboard goes when the
// menu or the window after it closes, in the place of the button, which is turned off while an order is
// carried out.
export function PowerMenu({ devices, onDone, className, iconClass, bare, home }: { devices: S["Device"][]; onDone?: () => void; className?: string; iconClass?: string; bare?: "phone"; home?: () => void }) {
  const { t } = useT();
  const [asking, setAsking] = useState<Action | null>(null);
  const { what } = useOrderWords();
  const one = devices.length === 1 ? devices[0]! : undefined;
  const open = useOpenOrder(one?.id ?? 0, !!one);
  const outlets = useOutletsLookup(devices).items;
  const corded = new Set((outlets ?? []).map((o) => o.device_id));
  const able = devices.filter((d) => hasBMC(d) || corded.has(d.id));
  const bmcs = able.some(hasBMC);
  useApart(able.length > 1);
  useSignedIn(able);
  useNodesLookup(able);
  // One device without a BMC and with no outlet on record has nothing to offer: no button.
  if (one && !hasBMC(one) && able.length === 0) return null;
  return (
    <>
      <MoreMenu
        label={open ? t("power.going", { what: t(`power.order.${open.action}`) }) : t("power.menu")}
        icon={Power}
        className={className}
        iconClass={iconClass}
        bare={bare}
        home={home}
        disabled={!!open || able.length === 0}
        title={open ? what(open) : able.length === 0 ? t("power.no_way") : undefined}
        actions={menu
          .filter((m) => bmcs || outletOrders.has(m.action))
          .map((m) => ({ label: t(`power.order.${m.action}`), icon: m.icon, rule: m.rule, danger: forced(m.action), run: () => setAsking(m.action) }))}
      />
      {/* The dialog reads the outlets of all the devices, as the menu did: it opens with them. */}
      {asking && <PowerConfirm devices={able} among={devices} skipped={devices.length - able.length} action={asking} onClose={() => setAsking(null)} onDone={onDone} />}
    </>
  );
}

// PowerConfirm says what will happen to which devices. Something that is forced, or done to
// several, is not done on a slipped click: the name is typed first, or how many there are.
// now starts with switching at once chosen, as when the nodes did not empty in time before, and via
// with the way that order went. among are the devices the menu read the outlets of, which the dialog
// reads under the same name so that it opens with them. drain is what was chosen of the nodes
// already, in the window of a PDU's outlet that sent the person here.
export function PowerConfirm({ devices, among, skipped = 0, action, onClose, onDone, now, via: start, drain: chosenDrain }: { devices: S["Device"][]; among?: S["Device"][]; skipped?: number; action: Action; onClose: () => void; onDone?: () => void; now?: boolean; via?: Via; drain?: Drain }) {
  const { t } = useT();
  const give = useGive();
  const apart = useApart(devices.length > 1);
  const starts = action === "on" || action === "restart" || action === "force_restart";
  const stops = ends.has(action);
  // What the clusters say of the devices, and what to do with their nodes; taking them out of work
  // first is what is offered first, where a cluster lets dcimsum.
  const nodes = useNodesLookup(devices, stops || starts);
  const told = useSignedIn(devices, stops);
  const [drain, setDrain] = useState<Drain>(chosenDrain ?? { drain: !now, minutes: "60", putBack: true });
  // Through the BMC where every device has one, through the outlets where none does; the person
  // chooses where both can, and the devices that the way chosen cannot reach are left out. Until
  // the person chooses, the way follows what has been read: the outlets may come after the dialog.
  const read = useOutletsLookup(among ?? devices, outletOrders.has(action));
  const outlets = read.items?.filter((o) => devices.some((d) => d.id === o.device_id));
  const [picked, setPicked] = useState<Via | null>(start ?? null);
  const way = orderWay(devices, action, outlets, picked, !!read.error);
  const { via, chosen, stuck } = way;
  const n = chosen.length;
  const one = n === 1 ? chosen[0]! : undefined;
  const left = skipped + devices.length - n - stuck.length;
  const theirs = (list: Named[]) => (outlets ?? []).filter((o) => list.some((d) => d.id === o.device_id));
  // The nodes of the devices the order reaches: those of a device left out go on as they are.
  const mine = nodes.items?.filter((x) => chosen.some((d) => d.id === x.device_id));
  const body = drainBody(mine, drain, stops, starts);
  // A time to wait that the server does not take is said at its field, and the button waits for
  // one it takes.
  const badWait = !!body.drain && !minutesOk(drain);
  // Nothing is asked for no device: while the outlets are read, or once nothing can carry the order
  // out, the dialog says so and only closes.
  if (!way.ask)
    return (
      <Dialog
        title={t(`power.order.${action}`)}
        onClose={onClose}
        actions={
          <button className="btn" onClick={onClose} autoFocus>
            {way.reading ? t("action.cancel") : t("action.close")}
          </button>
        }
      >
        {way.blocked && !way.reading ? (
          // What is missing for each outlet, and the way to put it right, in place of a name to type
          // for an order that could only fail.
          <div className="flex flex-col gap-3">
            {way.choice && <ViaChoice value={via} onChange={setPicked} />}
            <p className="text-ink">{t(devices.length === 1 ? "outlets.none" : "outlets.none_n")}</p>
            <OutletList devices={devices} outlets={theirs(stuck)} onLeave={onClose} />
          </div>
        ) : way.reading || read.error ? <LookupLine of={read} reading={t("power.lookup.outlets")} failed={t("power.lookup.outlets.bad")} /> : <p>{t("power.no_way")}</p>}
      </Dialog>
    );
  const notes: ReactNode[] = [
    t(via === "outlets" ? `outlets.does_n.${action}` : `power.does.${action}`),
    n > 1 && starts && apart > 0 && via === "bmc" ? t("power.apart", { n: apart }) : "",
    left > 0 ? t(via === "outlets" ? "outlets.skipped" : "power.skipped", { n: left }) : "",
    stuck.length > 0 ? t("outlets.stuck", { n: stuck.length }) : "",
  ].filter(Boolean);
  return (
    <Confirm
      title={one ? t(`power.ask.${action}`, { name: one.name }) : t(`power.ask_n.${action}`, { n })}
      action={t(`power.order.${action}`)}
      danger={forced(action)}
      name={one ? (forced(action) ? one.name : undefined) : String(n)}
      nameLabel={one ? undefined : t("power.type_n", { n })}
      onClose={onClose}
      again={againKey(drain, via)}
      // What the clusters and the sign-ins say decides what is asked: the button waits until they
      // have answered, or the dialog says they could not be read.
      wait={nodes.waiting || told.waiting || badWait}
      onConfirm={async () => {
        await give(chosen, { action, ...body, ...(via === "outlets" ? { via } : {}) });
        onDone?.();
      }}
      body={
        <div className="flex flex-col gap-2">
          {way.choice && <ViaChoice value={via} onChange={setPicked} />}
          {n > 1 && (
            <p className="text-ink">
              {chosen.slice(0, NAMED).map((d) => d.name).join(", ")}
              {n > NAMED && <span className="text-ink-2"> {t("power.more", { n: n - NAMED })}</span>}
            </p>
          )}
          {stops && <SignedIn devices={chosen} told={told} />}
          <NodesRead nodes={nodes} />
          {stops && <InClusters devices={chosen} nodes={mine} />}
          {via === "outlets" && <OutletList devices={chosen} outlets={theirs(chosen)} />}
          {notes.map((x, i) => (
            <p key={i}>{x}</p>
          ))}
          {stuck.length > 0 && <OutletList devices={devices} outlets={theirs(stuck).filter((o) => !o.switchable)} label={t("outlets.stuck.list")} onLeave={onClose} />}
          <DrainChoice nodes={mine} value={drain} onChange={setDrain} ends={stops} starts={starts} />
        </div>
      }
    />
  );
}

// NodesRead says that the clusters are being read for the dialog, or that they could not be.
export function NodesRead({ nodes }: { nodes: Lookup<unknown> }) {
  const { t } = useT();
  return <LookupLine of={nodes} reading={t("power.lookup.nodes")} failed={t("power.lookup.nodes.bad")} />;
}
