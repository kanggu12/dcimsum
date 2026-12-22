// The outlets of PDUs that an order can switch instead of a BMC: those that the devices' power cables
// go to. The power dialog offers them for on, force off and force restart, and lists which outlets
// it will switch; a device without a BMC is switched this way alone. A PDU's own page switches one
// outlet.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link } from "react-router";
import { api, call, type S } from "../api/client";
import { useT } from "../i18n";
import { ErrorNote } from "./Bits";
import { Segmented } from "./Fields";
import { can } from "./Header";
import { Confirm, Dialog } from "./Layer";
import { MoreMenu } from "./MoreMenu";
import { ends, NodesRead, PowerConfirm, SignedIn, useGive, useSignedIn } from "./Power";
import { againKey, DrainChoice, drainBody, InClusters, LookupLine, lookupOf, minutesOk, offers, useNodesLookup, type Drain, type Lookup, type Named } from "./PowerNodes";
import { feedOf, outletOrders, outletWay, type Keeps, type Via } from "./powerWay";
import { Power, PowerOff, RotateCcw } from "lucide-react";

type Outlet = S["PowerOutlet"];
type Action = S["PowerAction"]["action"];
// The orders that outlets take, and the two ways, are with what decides the way (powerWay.ts).
export { outletOrders, type Via };

// How many outlets the dialog names; the rest are counted.
const NAMED = 8;

// useOutletsLookup is the outlets of the devices. The menu asks for them already, as it offers the
// order to devices without a BMC that have them.
export function useOutletsLookup(devices: Named[], enabled = true): Lookup<Outlet> {
  const ids = devices.map((d) => d.id);
  const on = enabled && ids.length > 0;
  const q = useQuery({
    queryKey: ["power", "outlets", ids],
    queryFn: () => call(api.POST("/power/outlets", { body: { device_ids: ids } })),
    enabled: on,
    staleTime: 15_000,
  });
  return lookupOf(q, on);
}

// ViaChoice is the choice between the BMC and the outlets, where both can carry the order out.
export function ViaChoice({ value, onChange }: { value: Via; onChange: (v: Via) => void }) {
  const { t } = useT();
  return (
    <Segmented<Via>
      label={t("outlets.via")}
      value={value}
      onChange={onChange}
      options={[
        { value: "bmc", label: t("outlets.via.bmc") },
        { value: "outlets", label: t("outlets.via.outlets") },
      ]}
    />
  );
}

// OutletList names the outlets an order switches, each with its state as its PDU said it last, and
// says of those it cannot switch why, with the way to put it right. label stands over them in place
// of "PDU outlets", and onLeave closes the window that a link in it leaves.
export function OutletList({ devices, outlets, label, onLeave }: { devices: Named[]; outlets: Outlet[]; label?: string; onLeave?: () => void }) {
  const { t } = useT();
  if (outlets.length === 0) return null;
  const several = devices.length > 1;
  return (
    <div className="flex flex-col gap-1">
      <p className="text-ink-3">{label ?? t("outlets.list")}</p>
      <ul className="flex flex-col gap-1">
        {outlets.slice(0, NAMED).map((o) => (
          <li key={`${o.device_id} ${o.pdu_id} ${o.outlet}`} className="flex items-baseline gap-2">
            {/* The light is how the outlet is now: off is grey, as nothing is wrong with it. */}
            <span className={`dot ${!o.switchable ? "dot-bad" : o.state === "on" ? "dot-ok" : ""} shrink-0 translate-y-[-1px]`} />
            <span className="min-w-0 [overflow-wrap:anywhere]">
              <span className="text-ink">
                {several && `${o.device_name} `}
                <span className="mono">{o.device_port}</span>
                {": "}
                {t("outlets.at", { pdu: o.pdu_name, outlet: o.outlet })}
              </span>
              {o.state && <span className="text-ink-2">, {t(`outlets.state.${o.state}`)}</span>}
              {!o.switchable && <Cannot outlet={o} onLeave={onLeave} />}
            </span>
          </li>
        ))}
      </ul>
      {outlets.length > NAMED && <p className="text-ink-3">{t("outlets.more", { n: outlets.length - NAMED })}</p>}
    </div>
  );
}

// Cannot is why an outlet cannot be switched, in the page's language, and where that is put right: a
// credential on the page of rules, the rest on the PDU's own page.
function Cannot({ outlet: o, onLeave }: { outlet: Outlet; onLeave?: () => void }) {
  const { t } = useT();
  const me = useQueryClient().getQueryData<S["Me"] | null>(["me"]);
  const code = o.why_code ?? "other";
  const why = code === "other" ? (o.why ?? "") : t(`outlets.why.${code}`, { pdu: o.pdu_name, other: o.shared_with ?? "" });
  const purpose = code === "no_credential" ? "snmp" : code === "no_write_credential" ? "snmp_write" : "";
  // Rules are an admin's to add; what a server or a PDU cannot do at all has nowhere to be changed.
  const to = purpose
    ? can(me, "admin") && { to: `/access/rules?new=1&device=${o.pdu_id}&purpose=${purpose}`, label: t("access.add.rules") }
    : code === "no_snmp" || code === "no_udp"
      ? { to: `/devices/${o.pdu_id}?edit=1`, label: t("outlets.edit_pdu") }
      : code === "shared" || code === "unconfirmed" || code === "other"
        ? { to: `/devices/${o.pdu_id}`, label: t("outlets.open_pdu") }
        : null;
  return (
    <span className="block text-ink-2">
      {t("outlets.cannot", { why })}
      {to && (
        <>
          {" "}
          <Link to={to.to} onClick={onLeave} className="whitespace-nowrap text-ink underline decoration-line-2 underline-offset-2 hover:decoration-[var(--ink)]">
            {to.label}
          </Link>
        </>
      )}
    </span>
  );
}

// The menu of one outlet of a PDU, on its page.
const outletMenu: { action: Action; icon: typeof Power; rule?: boolean }[] = [
  { action: "on", icon: Power },
  { action: "force_off", icon: PowerOff, rule: true },
  { action: "force_restart", icon: RotateCcw },
];

// OutletSwitch is the button of one outlet of a PDU and its menu, and the window that asks first.
// An outlet its PDU said is off is offered only to be switched on: off again, or off and on, would
// do nothing to the device in it but say it did.
export function OutletSwitch({ pdu, outlet }: { pdu: S["Device"]; outlet: S["PDUOutlet"] }) {
  const { t } = useT();
  const [asking, setAsking] = useState<Action | null>(null);
  // The device's own power dialog, where the person was sent to take its nodes out of work first,
  // with what they chose of the nodes.
  const [device, setDevice] = useState<{ action: Action; drain: Drain } | null>(null);
  const items = outletMenu.filter((m) => outlet.state !== "off" || m.action === "on");
  return (
    <>
      {/* The sign alone: the table of outlets is wide already, and the row says which outlet it is. */}
      <MoreMenu
        label={t("outlets.switch.of", { outlet: outlet.port })}
        icon={Power}
        bare
        className="btn-sm btn-icon"
        actions={items.map((m, i) => ({ label: t(`outlets.order.${m.action}`), icon: m.icon, rule: m.rule && i > 0, danger: m.action !== "on", run: () => setAsking(m.action) }))}
      />
      {asking && <OutletConfirm pdu={pdu} outlet={outlet} action={asking} onClose={() => setAsking(null)} onDevice={(drain) => setDevice({ action: asking, drain })} />}
      {device && <DeviceDialog id={outlet.device_id} action={device.action} drain={device.drain} onClose={() => setDevice(null)} />}
    </>
  );
}

// OutletConfirm asks before one outlet of a PDU is switched. Switching it off cuts what is plugged
// in, so the name of that device is typed first, as for a forced order to it. What runs on that
// device is said as the device's own power dialog says it: who is signed in, its nodes in the
// clusters and the choice to take them out of work first, and whether its other power cables keep
// it on. An order to one outlet takes no node out of work, so taking them out first is carried out
// by an order to the device through its outlets, or in the device's own power dialog (outletWay).
function OutletConfirm({ pdu, outlet, action, onClose, onDevice }: { pdu: S["Device"]; outlet: S["PDUOutlet"]; action: Action; onClose: () => void; onDevice: (d: Drain) => void }) {
  const { t } = useT();
  const give = useGive();
  const plugged: Named = { id: outlet.device_id, name: outlet.device_name };
  const cuts = action !== "on";
  const stops = ends.has(action);
  const starts = action !== "force_off";
  const nodes = useNodesLookup([plugged]);
  const told = useSignedIn([plugged], stops);
  const cords = useOutletsLookup([plugged]);
  const [drain, setDrain] = useState<Drain>({ drain: true, minutes: "60", putBack: true });
  const { keeps, others } = feedOf(pdu.id, outlet, cords.items);
  // Another power cable keeps the device on: nothing that runs on it ends, nor starts again. Until
  // its cables are read nothing is offered, so that a choice does not come and go.
  const changes = !cords.waiting && keeps !== "on";
  const offered = changes ? offers(nodes.items, drain, stops, starts) : { drain: false, back: false };
  const body = changes ? drainBody(nodes.items, drain, stops, starts) : {};
  const way = outletWay(keeps, !!(body.drain || body.put_back));
  const badWait = way !== "outlet" && !!body.drain && !minutesOk(drain);
  return (
    <Confirm
      title={t(`outlets.ask.${action}`, { outlet: outlet.port, pdu: pdu.name })}
      action={way === "dialog" ? t("outlets.to_device", { name: outlet.device_name }) : t(`outlets.order.${action}`)}
      danger={cuts && way !== "dialog"}
      name={cuts && way !== "dialog" ? outlet.device_name : undefined}
      onClose={onClose}
      again={againKey(drain, way)}
      // What the clusters, the sign-ins and the device's power cables say decides what is asked:
      // the button waits until they have answered, or the dialog says they could not be read.
      wait={nodes.waiting || told.waiting || cords.waiting || badWait}
      onConfirm={async () => {
        if (way === "dialog") onDevice(drain);
        // The device's own order through its outlets, which are this one alone: as its power
        // dialog sends it, with its nodes.
        else if (way === "device") await give([plugged], { action, ...body, via: "outlets" });
        else await give([pdu], { action, via: "outlet", outlet: outlet.port });
      }}
      body={
        <div className="flex flex-col gap-2">
          <p>{t(`outlets.does.${action}`, { name: outlet.device_name })}</p>
          {cuts ? <KeepsOn plugged={plugged} keeps={keeps} others={others} cords={cords} /> : <LookupLine of={cords} reading={t("power.lookup.outlets")} failed={t("power.lookup.outlets.bad")} />}
          {stops && <SignedIn devices={[plugged]} told={told} />}
          <NodesRead nodes={nodes} />
          {stops && <InClusters devices={[plugged]} nodes={nodes.items} />}
          {(offered.drain || offered.back) && <DrainChoice nodes={nodes.items} value={drain} onChange={setDrain} ends={stops} starts={starts} />}
          {way === "dialog" && <p>{t("outlets.to_device.body", { name: outlet.device_name })}</p>}
        </div>
      }
    />
  );
}

// KeepsOn says whether the device in an outlet stays on through its other power cables, and lists them.
function KeepsOn({ plugged, keeps, others, cords }: { plugged: Named; keeps: Keeps; others: Outlet[]; cords: Lookup<Outlet> }) {
  const { t } = useT();
  if (!cords.items) return <LookupLine of={cords} reading={t("power.lookup.outlets")} failed={t("power.lookup.outlets.bad")} />;
  return (
    <>
      <p className="text-ink">{t(`outlets.keeps.${keeps}`, { name: plugged.name })}</p>
      <OutletList devices={[plugged]} outlets={others} label={t("outlets.others")} />
    </>
  );
}

// DeviceDialog is the power dialog of the device in an outlet, as its own page opens it, with what
// was chosen of the nodes already: the device is read first, for its BMC.
function DeviceDialog({ id, action, drain, onClose }: { id: number; action: Action; drain: Drain; onClose: () => void }) {
  const { t } = useT();
  const q = useQuery({ queryKey: ["device", id], queryFn: () => call(api.GET("/devices/{id}", { params: { path: { id } } })) });
  if (q.error && !q.data)
    return (
      <Dialog title={t(`power.order.${action}`)} onClose={onClose} actions={<button className="btn" onClick={onClose} autoFocus>{t("action.close")}</button>}>
        <ErrorNote error={q.error} retry={() => q.refetch()} />
      </Dialog>
    );
  if (!q.data) return null;
  return <PowerConfirm devices={[q.data]} action={action} drain={drain} onClose={onClose} />;
}
