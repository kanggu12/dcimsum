// Why a console did not open, in words about a console: the classes are those of a collection run,
// and its words are about sudo and what was not collected.
import { ApiError } from "../../api/client";
import { useT } from "../../i18n";
import type { Kind } from "../../lib/console";
import { useErrorText } from "../../pages/device/parts";
import { useProblemText } from "../Bits";

export type Refusal = {
  text: string;
  // cls is the kind of failure, empty when it is none of the device's.
  cls: string;
  // detail is what the device or the way to it answered, in English, where the words leave it open.
  detail: string;
};

// The classes whose words say all there is.
const said = new Set(["auth", "paused", "serial_off", "permission"]);

export function useRefusal() {
  const { t } = useT();
  const problem = useProblemText();
  const errorText = useErrorText();
  return (e: unknown, kind: Kind | "screen"): Refusal => {
    if (!(e instanceof ApiError) || (e.code !== "console_failed" && e.code !== "console_busy")) return { text: problem(e), cls: "", detail: "" };
    if (e.code === "console_busy") {
      const by = (e.problem as { by?: string }).by;
      return { text: by ? t("console.why.busy.by", { who: by }) : t("error.console_busy"), cls: "", detail: "" };
    }
    const cls = (e.problem as { class?: string }).class ?? "";
    // The device's own shell, or its BMC.
    const at = kind === "ssh" ? "ssh" : "bmc";
    const words = [`console.why.${cls}.${kind}`, `console.why.${cls}.${at}`, `console.why.${cls}`].find((k) => t(k) !== k);
    return { text: words ? t(words) : errorText(cls) || problem(e), cls, detail: said.has(cls) ? "" : e.problem.detail };
  };
}
