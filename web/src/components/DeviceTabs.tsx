// The two lists under the menu's Devices: the devices, and the racks that hold them. Racks have
// no place of their own in the menu, which is as long as it can be read at a glance.
import { useT } from "../i18n";
import { Tabs } from "./Tabs";

export function DeviceTabs() {
  const { t } = useT();
  return (
    <Tabs
      label={t("devices.title")}
      items={[
        { to: "/devices", label: t("devices.title"), end: true },
        { to: "/racks", label: t("racks.tab"), end: true },
      ]}
    />
  );
}
