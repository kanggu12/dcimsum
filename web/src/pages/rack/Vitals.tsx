// What a rack has left, over the list of its devices: its units one by one, the power against what
// it is allowed, and its warmest air on the scale of the limits.
import type { ReactNode } from "react";
import type { S } from "../../api/client";
import { Meter } from "../../components/Front";
import { Parts, Warm } from "../../components/Mini";
import { useT } from "../../i18n";
import { kwText, numberText } from "../../lib/facts";
import { inkOf, toneOf, useHeat } from "../../lib/heat";
import type { RackSum } from "../../lib/rackview";

// plain is without the padding and the line under it, for a panel that has its own.
export function RackVitals({ rack, sum, plain = false }: { rack: S["Rack"]; sum: Pick<RackSum, "watts" | "inlet">; plain?: boolean }) {
  const { t, locale } = useT();
  const heat = useHeat();
  const budget = rack.power_budget_w;
  const over = sum.watts != null && !!budget && sum.watts > budget;
  const kw = (w: number) => kwText(locale, w);
  const free = Math.max(0, rack.height_u - rack.used_u);
  return (
    <div className={`grid flex-none gap-4 ${plain ? "" : "border-b border-line px-4 pt-3.5 pb-4 sm:px-5"}`}>
      <Row label={t("rack.vital.units")} value={t("rack.units", { used: rack.used_u, total: rack.height_u })}>
        <Parts
          fill
          height={16}
          parts={[
            { key: "used", value: rack.used_u, label: t("rack.vital.used"), colour: "var(--room)" },
            { key: "free", value: free, label: t("rack.vital.free"), colour: "var(--track)" },
          ]}
        />
      </Row>
      {sum.watts != null && (
        <Row label={t("place.power")} tone={over ? "text-bad" : ""} value={budget ? t("racks.power_of", { now: kw(sum.watts), budget: kw(budget) }) : t("racks.kw", { now: kw(sum.watts) })}>
          {/* Only against what it is allowed is there a share to draw. */}
          {budget ? <Meter share={Math.min(1, sum.watts / budget)} colour={over ? "var(--bad-dot)" : "var(--watt)"} /> : null}
        </Row>
      )}
      {sum.inlet != null && (
        <Row label={t("place.inlet")} tone={inkOf(toneOf(sum.inlet, heat))} value={`${numberText(locale, sum.inlet, 1)} °C`}>
          <div className="-mt-1 -mb-3">
            <Warm value={sum.inlet} warmth={{ low: 15, ...heat }} text={(v) => `${v}°`} />
          </div>
        </Row>
      )}
    </div>
  );
}

function Row({ label, value, tone = "", children }: { label: string; value: string; tone?: string; children: ReactNode }) {
  return (
    <div>
      <div className="flex items-baseline gap-3">
        <span className="flex-1 truncate text-ink-2">{label}</span>
        <span className={`font-semibold whitespace-nowrap tabular-nums ${tone}`}>{value}</span>
      </div>
      {children && <div className="mt-2">{children}</div>}
    </div>
  );
}
