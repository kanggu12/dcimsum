// Which of the devices a power order reaches, and by which way: through their BMCs, or through the
// PDU outlets their power cables go to. Kept apart from the dialog (Power.tsx) so that what it
// decides can be tried without drawing it.
import type { S } from "../api/client";
import { hasWay } from "../lib/ways";

type Action = S["PowerAction"]["action"];
type Device = Pick<S["Device"], "id" | "name" | "host_ip" | "bmc_address" | "bmc_protocol" | "snmp_enabled" | "snmp_address">;
export type Via = "bmc" | "outlets";

// The orders that outlets take: an outlet cannot ask an operating system to shut down.
export const outletOrders = new Set<Action>(["on", "force_off", "force_restart"]);

// orderWay is the way an order goes, and the devices that way reaches. outlets are those of the
// devices, undefined until they are read; failed is that reading them failed. picked is the way the
// person chose, null while they have not: the way is then worked out each time from what has been
// read, as the outlets often come after the first drawing of the dialog.
export function orderWay<D extends Device>(devices: D[], action: Action, outlets: Pick<S["PowerOutlet"], "device_id">[] | undefined, picked: Via | null, failed = false) {
  const corded = new Set((outlets ?? []).map((o) => o.device_id));
  const canOutlets = outletOrders.has(action) && corded.size > 0;
  const bmcs = devices.some((d) => hasWay(d, "bmc"));
  // Through the BMC where a device has one, through the outlets where none does.
  const auto: Via = bmcs || !canOutlets ? "bmc" : "outlets";
  // A choice of outlets that no longer have a device in them (the records changed) is not kept.
  const via = picked === "outlets" && !canOutlets ? auto : (picked ?? auto);
  const chosen = via === "outlets" ? devices.filter((d) => corded.has(d.id)) : devices.filter((d) => hasWay(d, "bmc"));
  return {
    via,
    chosen,
    canOutlets,
    corded,
    // The person chooses where both ways can carry the order out.
    choice: canOutlets && bmcs,
    // The outlets are still being read, and may yet be the way.
    reading: outletOrders.has(action) && outlets === undefined && !failed,
    // There is something to ask about only once the order reaches a device: never for none.
    ask: chosen.length > 0,
  };
}
