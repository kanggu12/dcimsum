// The outlets of PDUs that an order can switch instead of a BMC: those that the devices' power cables
// go to. The power dialog offers them for on, force off and force restart, and lists which outlets
// it will switch; a device without a BMC is switched this way alone. A PDU's own page switches one
// outlet.
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { api, call, type S } from "../api/client";
import { useT } from "../i18n";
import { Segmented } from "./Fields";
import { Confirm } from "./Layer";
import { MoreMenu } from "./MoreMenu";
import { useGive } from "./Power";
import { lookupOf, type Lookup, type Named } from "./PowerNodes";
import { outletOrders, type Via } from "./powerWay";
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
// says of those it cannot switch why.
export function OutletList({ devices, outlets }: { devices: Named[]; outlets: Outlet[] }) {
  const { t } = useT();
  if (outlets.length === 0) return null;
  const several = devices.length > 1;
  return (
    <div className="flex flex-col gap-1">
      <p className="text-ink-3">{t("outlets.list")}</p>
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
              {!o.switchable && <span className="block text-ink-2">{t("outlets.cannot", { why: o.why ?? "" })}</span>}
            </span>
          </li>
        ))}
      </ul>
      {outlets.length > NAMED && <p className="text-ink-3">{t("outlets.more", { n: outlets.length - NAMED })}</p>}
    </div>
  );
}

// The menu of one outlet of a PDU, on its page.
const outletMenu: { action: Action; icon: typeof Power; rule?: boolean }[] = [
  { action: "on", icon: Power },
  { action: "force_off", icon: PowerOff, rule: true },
  { action: "force_restart", icon: RotateCcw },
];

// OutletSwitch is the button of one outlet of a PDU and its menu, and the window that asks first.
// Switching it off cuts what is plugged in, so the name of that device is typed first, as for a
// forced order to it.
export function OutletSwitch({ pdu, outlet }: { pdu: S["Device"]; outlet: S["PDUOutlet"] }) {
  const { t } = useT();
  const give = useGive();
  const [asking, setAsking] = useState<Action | null>(null);
  const cuts = asking === "force_off" || asking === "force_restart";
  return (
    <>
      {/* The sign alone: the table of outlets is wide already, and the row says which outlet it is. */}
      <MoreMenu
        label={t("outlets.switch.of", { outlet: outlet.port })}
        icon={Power}
        bare
        className="btn-sm btn-icon"
        actions={outletMenu.map((m) => ({ label: t(`outlets.order.${m.action}`), icon: m.icon, rule: m.rule, danger: m.action !== "on", run: () => setAsking(m.action) }))}
      />
      {asking && (
        <Confirm
          title={t(`outlets.ask.${asking}`, { outlet: outlet.port, pdu: pdu.name })}
          action={t(`outlets.order.${asking}`)}
          danger={cuts}
          name={cuts ? outlet.device_name : undefined}
          onClose={() => setAsking(null)}
          onConfirm={async () => {
            await give([pdu], { action: asking, via: "outlet", outlet: outlet.port });
          }}
          body={
            <div className="flex flex-col gap-2">
              <p>{t(`outlets.does.${asking}`, { name: outlet.device_name })}</p>
            </div>
          }
        />
      )}
    </>
  );
}
