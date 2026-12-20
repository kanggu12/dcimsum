// Words of a followed NetBox that more than one of its parts say.
import { useT } from "../../i18n";
import { useErrorText } from "../device/parts";

// useNetBoxWhy gives a sentence for why a NetBox could not be read. A class of failure without one
// here has collection's words.
export function useNetBoxWhy() {
  const { t } = useT();
  const short = useErrorText();
  return (cls: string) => {
    const key = `netbox.why.${cls}`;
    const own = t(key);
    return own === key ? short(cls) : own;
  };
}

// useEvery says how often a NetBox is read.
export function useEvery() {
  const { t } = useT();
  return (hours: number) => ([0, 1, 24, 168].includes(hours) ? t(`netbox.every.${hours}`) : t("netbox.every.hours", { n: hours }));
}
