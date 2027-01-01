// What a rack has left, over the list of its devices: its units one by one, the power and the weight
// against what it is allowed, and its warmest air on the scale of the limits.
import type { ReactNode } from "react";
import type { S } from "../../api/client";
import { hatched } from "../../components/Elevation";
import { OfWhole } from "../../components/Emphasis";
import { Meter } from "../../components/Front";
import { Parts, Warm } from "../../components/Mini";
import { useT } from "../../i18n";
import { kwText, numberText } from "../../lib/facts";
import { inkOf, toneOf, useHeat } from "../../lib/heat";
import type { RackSum } from "../../lib/rackview";
import { kgText, tooHeavy } from "../../lib/weight";

// plain is without the padding and the line under it, for a panel that has its own. onWeigh opens
// the sheet that asks what the devices without a weight weigh.
export function RackVitals({ rack, sum, plain = false, onWeigh }: { rack: S["Rack"]; sum: Pick<RackSum, "watts" | "inlet" | "kg" | "unweighed">; plain?: boolean; onWeigh?: () => void }) {
  const { t, locale } = useT();
  const heat = useHeat();
  const budget = rack.power_budget_w;
  const over = sum.watts != null && !!budget && sum.watts > budget;
  const kw = (w: number) => kwText(locale, w);
  const limit = rack.max_weight_kg;
  const heavy = tooHeavy(sum.kg, limit);
  // What is reserved is not free, though nothing is in it yet.
  const kept = Math.min(rack.reserved_u, Math.max(0, rack.height_u - rack.used_u));
  const free = Math.max(0, rack.height_u - rack.used_u - kept);
  // Nor is the power and the weight of what the units are reserved for, in a rack with nothing in it as well.
  const watts = sum.watts ?? (rack.reserved_w > 0 ? 0 : null);
  const kg = sum.kg ?? (rack.reserved_kg > 0 ? 0 : null);
  return (
    <div className={`grid flex-none grid-cols-[minmax(0,1fr)] gap-4 ${plain ? "" : "border-b border-line px-4 pt-3.5 pb-5 sm:px-5"}`}>
      <Row label={t("rack.vital.units")} hint={kept > 0 ? t("rack.reserved_u", { n: kept }) : undefined} value={t("rack.units", { used: rack.used_u, total: rack.height_u })}>
        <Parts
          fill
          // As high as the bars under it.
          height={10}
          parts={[
            { key: "used", value: rack.used_u, label: t("rack.vital.used"), colour: "var(--room)" },
            { key: "reserved", value: kept, label: t("rack.vital.reserved"), colour: "var(--room)", hollow: true },
            { key: "free", value: free, label: t("rack.vital.free"), colour: "var(--track)" },
          ]}
        />
      </Row>
      {watts != null && (
        <Row
          label={t("place.power")}
          hint={[rack.pdu_power_w != null && t("place.metered"), rack.reserved_w > 0 && t("rack.reserved_kw", { n: kw(rack.reserved_w) })].filter(Boolean).join(", ") || undefined}
          tone={over ? "text-bad" : ""}
          value={budget ? t("racks.power_of", { now: kw(watts), budget: kw(budget) }) : t("racks.kw", { now: kw(watts) })}
        >
          {/* Only against what it is allowed is there a share to draw. */}
          {budget ? <Meter share={Math.min(1, watts / budget)} colour={over ? "var(--bad-dot)" : "var(--watt)"} coming={rack.reserved_w / budget} ink={hatched("watt")} /> : null}
        </Row>
      )}
      {(kg != null || limit) && (
        <Row label={t("rack.weight")} hint={rack.reserved_kg > 0 ? t("rack.reserved_kg", { n: kgText(locale, rack.reserved_kg) }) : undefined} tone={heavy ? "text-bad" : ""} value={limit ? t("rack.weight_of", { now: kgText(locale, sum.kg ?? 0), limit: kgText(locale, limit) }) : t("rack.weight_is", { now: kgText(locale, sum.kg ?? 0) })}>
          {limit ? <Meter share={Math.min(1, (sum.kg ?? 0) / limit)} colour={heavy ? "var(--bad-dot)" : "var(--steel)"} coming={rack.reserved_kg / limit} ink={hatched("steel")} /> : null}
          {/* The sum is of those alone whose weight is known: how many it leaves out is said with it. */}
          {sum.unweighed > 0 && (
            <p className="mt-1.5 text-ink-2" data-unweighed={sum.unweighed}>
              {onWeigh ? (
                <button type="button" className="text-left underline decoration-line underline-offset-4 hover:text-ink hover:decoration-current" onClick={onWeigh}>
                  {t("rack.unweighed", { n: sum.unweighed })}
                </button>
              ) : (
                t("rack.unweighed", { n: sum.unweighed })
              )}
            </p>
          )}
        </Row>
      )}
      {sum.inlet != null && (
        <Row label={t("place.inlet")} tone={inkOf(toneOf(sum.inlet, heat))} value={`${numberText(locale, sum.inlet, 1)} °C`}>
          <div className="-mt-1 -mb-1">
            <Warm value={sum.inlet} warmth={{ low: 15, ...heat }} text={(v) => `${v}°`} />
          </div>
        </Row>
      )}
    </div>
  );
}

function Row({ label, hint, value, tone = "", children }: { label: string; hint?: string; value: string; tone?: string; children: ReactNode }) {
  return (
    <div>
      <div className="flex items-baseline gap-3">
        <span className="flex-1 truncate text-ink-2">
          {label}
          {hint && <span className="ml-2 text-ink-3">{hint}</span>}
        </span>
        <span className={`font-semibold whitespace-nowrap tabular-nums ${tone}`}><OfWhole text={value} /></span>
      </div>
      {children && <div className="mt-2">{children}</div>}
    </div>
  );
}
