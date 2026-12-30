// The parts of the page of the power: the chain, what each rack has left of its budget, and the energy of each month.
import type { S } from "../../api/client";
import { Tabs } from "../../components/Tabs";
import { useT } from "../../i18n";

// shownRack is whether a rack is in the list of the budgets. An empty rack without a budget says nothing: it was here with
// 0 kW, and one whose devices are not read was not.
export const shownRack = (r: S["PowerChain"]["racks"][number]) => r.budget_w != null || r.read > 0;

// noChain is whether there is no chain on record. PDUs alone are none: they are what is plugged into one.
export const noChain = (data: S["PowerChain"] | undefined) => !!data && !data.nodes.some((n) => n.level !== "pdu");

// whole is the chain of all rooms, data that of the room picked, which the two tabs of the chain keep in their address.
export function PowerTabs({ whole, data = whole, room = 0 }: { whole?: S["PowerChain"]; data?: S["PowerChain"]; room?: number }) {
  const { t } = useT();
  const search = room ? `?room=${room}` : "";
  const over = (data?.racks ?? []).filter((r) => r.left_w != null && r.left_w < 0).length;
  const budgets = (data?.racks ?? []).filter(shownRack).length;
  return (
    <Tabs
      label={t("chain.title")}
      items={[
        { to: `/power${search}`, end: true, label: t("chain.tab.tree") },
        // Without a chain the racks stand under the words that say so.
        ...(noChain(whole) ? [] : [{ to: `/power/racks${search}`, label: t("chain.racks"), badge: over > 0 ? <span className="tag tag-bad">{over}</span> : budgets > 0 && <span className="text-xs text-ink-3">{budgets}</span> }]),
        { to: "/power/energy", label: t("chain.tab.energy") },
      ]}
    />
  );
}
