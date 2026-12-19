// The two ways to look at the cables: the list and the drawing. What both can be narrowed by goes
// along from one to the other.
import { useSearchParams } from "react-router";
import { Tabs } from "../../components/Tabs";
import { useT } from "../../i18n";

export function CableTabs() {
  const { t } = useT();
  const [params] = useSearchParams();
  const kept = new URLSearchParams();
  for (const k of ["device", "kind"]) if (params.get(k)) kept.set(k, params.get(k) ?? "");
  const search = kept.size ? `?${kept}` : "";
  return (
    <Tabs
      label={t("cables.title")}
      items={[
        { to: `/cables${search}`, end: true, label: t("cables.tab.list") },
        { to: `/cables/map${search}`, label: t("cables.tab.map") },
      ]}
    />
  );
}
