// Which of the devices a power order reaches, and by which way: through their BMCs, or through the
// PDU outlets their power cables go to; and for one outlet of a PDU, what keeps the device in it on
// besides. Kept apart from the dialogs (Power.tsx, PowerOutlets.tsx) so that what they decide can be
// tried without drawing them.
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
//
// An order through outlets switches all of a device's or none: a device with one outlet that cannot
// be switched is left out of it, and blocked says that this leaves none of those with outlets.
export function orderWay<D extends Device>(devices: D[], action: Action, outlets: Pick<S["PowerOutlet"], "device_id" | "switchable">[] | undefined, picked: Via | null, failed = false) {
  const corded = new Set((outlets ?? []).map((o) => o.device_id));
  const stuck = new Set((outlets ?? []).filter((o) => !o.switchable).map((o) => o.device_id));
  const canOutlets = outletOrders.has(action) && corded.size > 0;
  const bmcs = devices.some((d) => hasWay(d, "bmc"));
  // Through the BMC where a device has one, through the outlets where none does.
  const auto: Via = bmcs || !canOutlets ? "bmc" : "outlets";
  // A choice of outlets that no longer have a device in them (the records changed) is not kept.
  const via = picked === "outlets" && !canOutlets ? auto : (picked ?? auto);
  const chosen = via === "outlets" ? devices.filter((d) => corded.has(d.id) && !stuck.has(d.id)) : devices.filter((d) => hasWay(d, "bmc"));
  return {
    via,
    chosen,
    canOutlets,
    corded,
    // Those with outlets that this order leaves out, as one of theirs cannot be switched.
    stuck: via === "outlets" ? devices.filter((d) => stuck.has(d.id)) : [],
    blocked: via === "outlets" && chosen.length === 0,
    // The person chooses where both ways can carry the order out.
    choice: canOutlets && bmcs,
    // The outlets are still being read, and may yet be the way.
    reading: outletOrders.has(action) && outlets === undefined && !failed,
    // There is something to ask about only once the order reaches a device: never for none.
    ask: chosen.length > 0,
  };
}

type Waiting = Pick<S["PowerAction"], "state" | "drain" | "drain_wait"> & { sent_at?: string | null };

// minutesLeft is how long an order still waits at most for the nodes of its device to empty, in whole
// minutes, or null when it does not wait: from the last node taken out of work, until the wait has an
// end of its own among the steps.
export function minutesLeft(order: Waiting | undefined, steps: Pick<S["PowerStep"], "step" | "state" | "at">[] | undefined, now: number): number | null {
  if (!order?.drain || order.state !== "running" || order.sent_at || !steps || steps.some((s) => s.step === "wait")) return null;
  const out = steps.filter((s) => s.step === "drain" && (s.state === "done" || s.state === "already"));
  if (!out.length) return null;
  const until = new Date(out[out.length - 1]!.at).getTime() + order.drain_wait * 1000;
  return Math.max(1, Math.ceil((until - now) / 60_000));
}

type Plugged = Pick<S["PDUOutlet"], "port" | "device_id" | "cords">;

// What keeps a device on besides one outlet: another power cable to an outlet that its PDU said was
// on ("on"); no other power cable ("alone"); others whose outlets are all off ("off"); or nothing
// known of it ("unknown"), when a cable goes to something that is no PDU, a PDU does not say, or the
// cables could not be read.
export type Keeps = "on" | "alone" | "off" | "unknown";

// feedOf is what keeps the device in an outlet of a PDU on besides it, and its other power cables to
// PDU outlets. cords are the device's own (POST /power/outlets), undefined while they are read.
export function feedOf<O extends Pick<S["PowerOutlet"], "device_id" | "pdu_id" | "outlet" | "state">>(pdu: number, outlet: Plugged, cords: O[] | undefined): { keeps: Keeps; others: O[] } {
  if (!cords) return { keeps: "unknown", others: [] };
  const others = cords.filter((c) => c.device_id === outlet.device_id && !(c.pdu_id === pdu && c.outlet === outlet.port));
  // The device's power cables are counted whatever their other end is; those to no PDU outlet are
  // not among its outlets.
  const elsewhere = outlet.cords - 1 - others.length;
  if (others.some((c) => c.state === "on")) return { keeps: "on", others };
  if (others.length === 0 && elsewhere <= 0) return { keeps: "alone", others };
  if (elsewhere <= 0 && others.every((c) => c.state === "off")) return { keeps: "off", others };
  return { keeps: "unknown", others };
}

// outletWay is how the order of one outlet of a PDU is carried out, once the person has chosen what
// to do with the nodes of the device in it. An order to one outlet takes no node out of work (the
// server's rule: the order is the PDU's, a node of no cluster), so where the nodes are to be taken
// out first or put back after, the order goes to the device instead, through its outlets: that is
// this outlet alone when the device has no other power cable ("device"). Where it has others, the
// device's order would switch them too, and the person is sent to the device's own power dialog
// ("dialog"). Otherwise the outlet is switched as asked ("outlet").
export function outletWay(keeps: Keeps, wants: boolean): "outlet" | "device" | "dialog" {
  // Another cable keeps the device on: switching this outlet ends nothing that runs on it.
  if (!wants || keeps === "on") return "outlet";
  return keeps === "alone" ? "device" : "dialog";
}
