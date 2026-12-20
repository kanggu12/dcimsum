// RackLoad says that a rack would hold more than it may with these devices in it, where a device is
// added or moved. It is said and no more: a planner may know of a floor that was made stronger.
import { useT } from "../i18n";
import type { S } from "../api/client";
import { kgText, tooHeavy, weigh } from "../lib/weight";

export function RackLoad({ rack, devices, className = "" }: { rack: S["Rack"]; devices: readonly Pick<S["Device"], "weight_kg">[]; className?: string }) {
  const { t, locale } = useT();
  const { kg, unweighed } = weigh(devices);
  if (kg === null || !tooHeavy(kg, rack.max_weight_kg)) return null;
  return (
    <div className={`flex items-start gap-2.5 ${className}`} role="status" data-load={kg}>
      <span className="dot dot-bad mt-1.5" />
      <span className="min-w-0 [overflow-wrap:anywhere]">
        {t("rack.load.over", { rack: rack.name, now: kgText(locale, kg), limit: kgText(locale, rack.max_weight_kg!) })}
        {unweighed > 0 && <span className="block text-ink-2">{t("rack.unweighed", { n: unweighed })}</span>}
      </span>
    </div>
  );
}
