// What needs somebody to look at it, of all that is counted: how many, what of, and where the list of them is.
import type { S } from "../../api/client";
import { can } from "../../components/Header";
import { everywhere } from "../../lib/where";

export type Attention = { n: number; key: string; to: string };

export function attentionOf(d: S["Overview"], me: S["Me"]): Attention[] {
  const admin = can(me, "admin");
  const all: [number, string, string][] = [
    // How many devices have something wrong, by the worst of it. That one did not answer is such
    // a fault too, so it has no line of its own.
    [d.health.critical ?? 0, "overview.critical", "/devices?health=critical&sort=name"],
    [d.health.warning ?? 0, "overview.warning", "/devices?health=warning&sort=name"],
    [d.over_budget, "overview.over_budget", "/racks?show=over&sort=-power"],
    [d.over_weight, "overview.over_weight", "/racks?show=heavy&sort=-weight"],
    [d.drift, "overview.drift", "/drift"],
    [d.keys_changed, "overview.keys", "/access/keys"],
    [d.clusters_failing, "overview.clusters_failing", "/clusters"],
    [admin ? d.netboxes_failing : 0, "overview.netboxes_failing", "/import"],
    // Whoever relies on being told has to know that nothing arrives.
    [everywhere(me, "operator") ? d.channels_failing : 0, "overview.channels_failing", "/alerts"],
    // What was to be done so that something does not come again, and was not by its day.
    [d.actions_late, "overview.actions_late", "/rca/actions?show=late"],
    // Collection sends these devices nothing until an admin confirms how they are reached.
    [d.reach_unconfirmed, "overview.reach", "/devices?unconfirmed=1"],
    [d.never_collected, "overview.never", "/devices?never=1"],
    [d.nodes_unmatched, "overview.nodes_unmatched", "/clusters?state=unmatched"],
    // Spare parts with fewer than the minimum to keep: to order before one is needed.
    [d.spares_low, "overview.spares_low", "/spares?low=1"],
    // Not a fault, a choice: grey, last, so that a device left off is not forgotten.
    [d.collect_off, "overview.collect_off", "/devices?collect_off=1"],
  ];
  return all.filter(([n]) => n > 0).map(([n, key, to]) => ({ n, key, to }));
}

// tone is the light of a kind of attention: red what failed, amber what waits on someone, blue what
// has not happened yet, grey what was chosen.
export const tone = (key: string) =>
  key === "overview.collect_off" ? "" : key === "overview.never" || key === "overview.nodes_unmatched" ? "dot-info" : ["overview.drift", "overview.over_budget", "overview.over_weight", "overview.reach", "overview.keys", "overview.spares_low"].includes(key) ? "dot-warn" : "dot-bad";

// calmOf is whether nothing of it is a fault. It needs something seen: before any device was collected there is nothing to
// agree with the records, and a page that said so in green was wrong. seen is that.
export const calmOf = (list: Attention[], seen: boolean) => seen && list.every(({ key }) => key === "overview.collect_off" || key === "overview.nodes_unmatched");
