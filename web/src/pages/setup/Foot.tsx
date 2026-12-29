// The foot of a step: the way back at the left, what goes on at the right.
import type { ReactNode } from "react";
import { ErrorNote } from "../../components/Bits";
import { useT } from "../../i18n";

export function Foot({ back, busy, children }: { back?: () => void; busy?: boolean; children: ReactNode }) {
  const { t } = useT();
  return (
    // On a phone the buttons are in one line with the way back, and one that is as wide as the card has the next to itself.
    <div className="mt-1 flex items-center gap-3 max-sm:flex-wrap">
      {back && (
        <button type="button" className="btn btn-quiet btn-lead" disabled={busy} onClick={back}>
          {t("setup.back")}
        </button>
      )}
      <div className="ml-auto flex gap-3 max-sm:contents max-sm:[&>*:first-child]:ml-auto">{children}</div>
    </div>
  );
}

// Unread is a step whose data could not be read: why, the way to ask once more, and the ways back and on.
export function Unread({ of, back, over }: { of: { error?: unknown; retry: () => void }; back?: () => void; over: () => void }) {
  const { t } = useT();
  return (
    <div className="flex flex-col gap-4">
      <ErrorNote error={of.error} retry={of.retry} />
      <Foot back={back}>
        <button type="button" className="btn" onClick={over}>
          {t("setup.skip")}
        </button>
      </Foot>
    </div>
  );
}

// unread is what a step needs and could not be read, of all that it asks for, or null.
export function unread(asked: { error: unknown; data: unknown; refetch: () => unknown }[]) {
  const failed = asked.filter((q) => q.error && q.data === undefined);
  return failed[0] ? { error: failed[0].error, retry: () => failed.forEach((q) => void q.refetch()) } : null;
}
