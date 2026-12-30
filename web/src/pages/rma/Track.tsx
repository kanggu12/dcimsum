// How far a return is: a slat for each step of its kind, filled as far as it came, and beside it the word of where it is.
import { useT } from "../../i18n";
import { stageName, type Kind, type Rma } from "../../lib/rma";

export function Track({ of: r, bare }: { of: Pick<Rma, "kind" | "stage" | "steps" | "late" | "outcome">; bare?: boolean }) {
  const { t } = useT();
  const at = r.steps.indexOf(r.stage as never);
  const over = r.stage === "closed";
  return (
    <span className="inline-flex items-center gap-2.5 whitespace-nowrap">
      <span data-drawing aria-hidden="true" className="flex w-[78px] gap-[3px]">
        {r.steps.map((s, i) => (
          <span key={s} className={`h-2.5 flex-1 ${i <= at ? (over ? "bg-ink-3" : "bg-[var(--data)]") : i === at + 1 ? "border border-line-2" : "bg-[var(--track)]"}`} />
        ))}
      </span>
      {!bare && <span className={over ? "text-ink-2" : ""}>{over && r.outcome ? t(`rma.outcome.${r.outcome}`) : stageName(t, r.kind as Kind, r.stage)}</span>}
    </span>
  );
}
