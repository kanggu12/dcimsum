// A baseline in words, with the version in the letters that versions have everywhere.
import type { S } from "../../api/client";
import { useT } from "../../i18n";

export function Wanted({ want }: { want: Pick<S["FirmwareWant"], "firmware" | "rule"> }) {
  const { t } = useT();
  // The version stands where the language has it.
  const [before, after] = t(want.rule === "exact" ? "firmware.exact" : "firmware.least", { version: "\n" }).split("\n");
  return (
    <>
      {before}
      <span className="mono">{want.firmware}</span>
      {after}
    </>
  );
}
