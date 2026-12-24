// The parts of the racks' page: the list of racks, and the units of them that are reserved.
import { useReservations } from "../../components/kept";
import { Tabs } from "../../components/Tabs";
import { useT } from "../../i18n";

export function RackTabs() {
  const { t } = useT();
  const n = useReservations().data?.total ?? 0;
  return (
    <Tabs
      label={t("racks.title")}
      items={[
        { to: "/racks", end: true, label: t("space.tab.racks") },
        { to: "/racks/reserved", label: t("space.tab.reserved"), badge: n > 0 && <span className="text-xs text-ink-3">{n}</span> },
      ]}
    />
  );
}
