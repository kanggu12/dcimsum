// The two parts of the models: what each is like, and which firmware its devices run.
import { useT } from "../i18n";
import { Tabs } from "./Tabs";

export function ModelTabs() {
  const { t } = useT();
  return (
    <Tabs
      label={t("models.title")}
      items={[
        { to: "/models", label: t("models.title"), end: true },
        { to: "/models/firmware", label: t("firmware.title") },
      ]}
    />
  );
}
