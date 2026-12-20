// Why a cluster could not be read, in the page's language.
import { useT } from "../../i18n";
import { useErrorText } from "../device/parts";

// useWhy gives a sentence for a class of failure. The classes are those of collection, and one
// without a sentence of its own here, as a changed host key, has collection's words.
export function useWhy() {
  const { t } = useT();
  const short = useErrorText();
  return (cls: string) => {
    const key = `clusters.why.${cls}`;
    const own = t(key);
    return own === key ? short(cls) : own;
  };
}
