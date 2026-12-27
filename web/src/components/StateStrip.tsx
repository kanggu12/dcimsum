// How a device was over time, a row for each way it is read and one for what was wrong with it: one
// that comes and goes is seen as such, and when it went and came back. The states are colours that say
// the same on every page: quiet while nothing is the matter, amber for now and then, red for not at
// all, and the grey of what is off.
import { useMemo } from "react";
import type { S } from "../api/client";
import { useT } from "../i18n";
import type { Shade } from "../lib/hues";
import { faultsAt, stateCodes, type StateCode } from "../lib/timeline";
import type { Frame } from "./Chart";
import { StateKey, Strip } from "./Strip";

const paint: Record<StateCode, string> = { ok: "var(--fine)", part: "var(--warn-dot)", failed: "var(--bad-dot)", off: "var(--ink-3)", warning: "var(--warn-dot)", critical: "var(--bad-dot)", none: "var(--track)" };
const shade = (v: number): Shade => {
  const code = stateCodes[v] ?? "none";
  return { key: code, css: paint[code] };
};

export function StateStrip({ timeline: g, at, onAt, onSpan, onBack, names }: { timeline: S["Timeline"]; at: number | null; onAt: (i: number | null) => void; onSpan?: (from: number, to: number) => void; onBack?: () => void; names?: number }) {
  const { t } = useT();
  const frame: Frame = { from: new Date(g.from).getTime(), step: g.step, count: g.count };
  const rows = useMemo(() => {
    const ways = g.ways.map((w) => ({ key: w.source, label: t(`collect.source.${w.source}`), values: w.states.map((s) => (s == null ? null : stateCodes.indexOf(s as StateCode))) }));
    return [...ways, { key: "issues", label: t("state.issues"), values: faultsAt(g).map((s) => stateCodes.indexOf(s)) }];
  }, [g, t]);
  const say = (v: number) => t(`state.${stateCodes[v] ?? "none"}`);
  // Only the states there are: a machine that was well all day needs no list of what it was not.
  const seen = new Set(rows.flatMap((r) => r.values));
  const key = (["ok", "part", "failed", "off"] as const).filter((c) => seen.has(stateCodes.indexOf(c)));
  return (
    <>
      <div className="mb-2 flex min-h-7 flex-wrap items-center gap-x-5 gap-y-1">
        {/* No part of its own: which times the graphs are of is read off it, whichever of them are in sight. */}
        <h2 data-part="">{t("state.title")}</h2>
        <StateKey items={key.map((c) => ({ css: paint[c], label: t(`state.${c}`) }))} />
      </div>
      <Strip title={t("state.title")} frame={frame} rows={rows} shade={shade} format={say} at={at} onAt={onAt} onSpan={onSpan} onBack={onBack} names={names} solid />
    </>
  );
}
