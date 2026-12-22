// The foot of a step: the way back at the left, what goes on at the right.
import type { ReactNode } from "react";
import { useT } from "../../i18n";

export function Foot({ back, busy, children }: { back?: () => void; busy?: boolean; children: ReactNode }) {
  const { t } = useT();
  return (
    <div className="mt-1 flex items-center gap-3">
      {back && (
        <button type="button" className="btn btn-quiet btn-lead" disabled={busy} onClick={back}>
          {t("setup.back")}
        </button>
      )}
      <div className="ml-auto flex gap-3">{children}</div>
    </div>
  );
}
