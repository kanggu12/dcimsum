// How a look through the network goes, for the page of it and the first setup's step (setup/FindStep.tsx).
import type { S } from "../../api/client";
import { useT } from "../../i18n";
import { useErrorText } from "../device/parts";

// working is whether it is under way, or waits for its turn.
export const working = (s: S["Scan"] | null | undefined) => s?.state === "running" || s?.state === "queued";

// Progress is how far a look is, as a bar with the numbers beside it; once it is over, only what
// did not go as asked is said.
export function Progress({ scan, found, waiting, className = "border-b border-line px-4 py-3 sm:px-5" }: { scan: S["Scan"]; found: number; waiting: number; className?: string }) {
  const { t } = useT();
  const errorText = useErrorText();
  const lines: { dot: string; text: string; why?: string; detail?: string }[] = [];
  // In words where there are some for the class of it, and else as the server has it.
  const why = scan.error_class && errorText(scan.error_class) !== scan.error_class ? errorText(scan.error_class) : "";
  if (scan.state === "failed") lines.push({ dot: "dot-bad", text: t("find.failed"), why, detail: why ? undefined : scan.error });
  if (scan.state === "canceled" || scan.state === "interrupted") lines.push({ dot: "dot-warn", text: t(`find.${scan.state}`, { done: scan.done, total: scan.addresses }) });
  if (scan.unresolved.length > 0) lines.push({ dot: "dot-warn", text: t("find.unresolved", { names: scan.unresolved.join(", ") }) });
  if (!working(scan) && lines.length === 0) return null;
  return (
    <div className={`flex flex-col gap-1.5 ${className}`} role="status">
      {working(scan) && (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5">
          <span data-drawing className="h-2 flex-[1_1_200px] overflow-hidden rounded-xs bg-[var(--hover)]" role="progressbar" aria-valuemin={0} aria-valuemax={scan.addresses} aria-valuenow={scan.done}>
            <span className="block h-full bg-[var(--data)] transition-[width] duration-500 ease-out" style={{ width: `${(100 * scan.done) / Math.max(1, scan.addresses)}%` }} />
          </span>
          <span className="text-ink-2 tabular-nums">{t("find.progress", { done: scan.done, total: scan.addresses })}</span>
          <span className="text-ink-2 tabular-nums">{t("find.found", { n: found })}</span>
          {waiting > 0 && scan.done >= scan.addresses && <span className="text-ink-2 tabular-nums">{t("find.signing", { n: waiting })}</span>}
        </div>
      )}
      {lines.map((l) => (
        <div key={l.text} className="flex items-start gap-2.5">
          <span className={`dot ${l.dot} mt-1.5`} />
          <span className="min-w-0 [overflow-wrap:anywhere]">
            {l.text} {l.why && <span className="text-ink-2">{l.why}</span>}
            {l.detail && <span className="mono text-[12px] text-ink-3">{l.detail}</span>}
          </span>
        </div>
      ))}
    </div>
  );
}
