import { useT } from "../../i18n";
import type { Machine } from "../../lib/found";

// SignWord is how signing in came out. When both sides were tried and differ, each is named.
export function SignWord({ m }: { m: Machine }) {
  const { t } = useT();
  const sides = [
    { name: "SSH", state: m.ssh?.sign_in },
    { name: "BMC", state: m.bmc?.sign_in },
  ].filter((s): s is { name: string; state: NonNullable<typeof s.state> } => !!s.state);
  // Before the scan signs in nothing is said of either side.
  if (sides.length === 0) return m.pending ? <span className="text-ink-3">{t("find.sign.waiting")}</span> : <span className="text-ink-3">-</span>;
  const same = sides.every((s) => s.state === sides[0]!.state);
  return (
    <span className="inline-flex flex-wrap gap-x-3">
      {(same ? sides.slice(0, 1) : sides).map((s) => (
        <span key={s.name} className={s.state === "ok" ? "text-ink-2" : s.state === "refused" || s.state === "failed" || s.state === "key_changed" ? "text-warn" : "text-ink-3"}>
          {!same && `${s.name}: `}
          {t(`find.sign.${s.state}`)}
        </span>
      ))}
    </span>
  );
}
