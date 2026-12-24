// The limits of a rack that was found, each a bar from nothing to the limit: what is in it now, what is
// still to come, and what the devices asked for add. Units are counted, so they are slats; power and
// weight are not. A circuit has a second mark: how far it goes when the other side fails.
import type { ReactNode } from "react";
import type { S } from "../../api/client";
import { hatched } from "../../components/Elevation";
import { Parts } from "../../components/Mini";
import { useT } from "../../i18n";
import { kwText, kwTenths } from "../../lib/facts";
import type { Found } from "../../lib/reserve";
import { feedsShown } from "../../lib/space";
import { kgText } from "../../lib/weight";

type Level = S["SpaceLevel"];


function Line({ label, value, tone = "", title, children }: { label: ReactNode; value: ReactNode; tone?: string; title?: string; children: ReactNode }) {
  return (
    <div title={title}>
      <div className="flex items-baseline gap-2">
        <span className="min-w-0 flex-1 truncate text-ink-2">{label}</span>
        <span className={`flex-none whitespace-nowrap tabular-nums ${tone}`}>{value}</span>
      </div>
      <div className="mt-1.5">{children}</div>
    </div>
  );
}

// Bar has its parts in the measure's own colour, hatched for what is not there yet, and in the accent for what
// is asked about.
function Bar({ level: l, hue }: { level: Pick<Level, "now" | "held" | "adds" | "after"> & { limit: number }; hue: string }) {
  const pct = (v: number) => `${Math.min(100, Math.max(0, (100 * v) / l.limit))}%`;
  const over = l.after > l.limit;
  return (
    <span data-drawing className="track relative block h-2.5 overflow-hidden" aria-hidden="true">
      <span className="absolute inset-y-0 left-0" style={{ width: pct(l.now), background: `var(--${hue})` }} />
      <span className="absolute inset-y-0" style={{ left: pct(l.now), width: pct(l.held), background: hatched(hue) }} />
      <span className="absolute inset-y-0" style={{ left: pct(l.now + l.held), width: pct(l.adds), background: over ? "var(--bad-dot)" : "var(--accent)" }} />
    </span>
  );
}

// more is how many devices the numbers leave out, said with a plus after them.
const Plus = ({ n, title }: { n: number; title: string }) =>
  n > 0 ? (
    <span title={title} aria-label={title}>
      +
    </span>
  ) : null;

export function Levels({ found: r }: { found: Found }) {
  const { t, locale } = useT();
  const units = r.units;
  const feeds = feedsShown(r);
  const left = Math.max(0, r.height_u - units.after);
  return (
    <div className="flex flex-col gap-3">
      <Line label={t("space.units")} value={`${units.after} / ${r.height_u} U`}>
        <Parts
          fill
          height={10}
          parts={[
            { key: "now", value: units.now, label: t("space.key.now"), colour: "var(--room)" },
            { key: "held", value: units.held, label: t("space.key.held"), colour: "var(--room)", hollow: true },
            { key: "adds", value: units.adds, label: t("space.key.adds"), colour: "var(--accent)" },
            { key: "free", value: left, label: t("rack.vital.free"), colour: "var(--track)" },
          ]}
        />
      </Line>
      {(r.power.limit != null || r.power.adds > 0) && (
        <Line
          label={t("space.power.level")}
          title={r.power.unknown > 0 ? t("space.unknown.power", { n: r.power.unknown }) : undefined}
          value={
            <>
              {r.power.limit != null ? t("racks.power_of", { now: kwText(locale, r.power.after), budget: kwText(locale, r.power.limit) }) : t("racks.kw", { now: kwText(locale, r.power.after) })}
              <Plus n={r.power.unknown} title={t("space.unknown.power", { n: r.power.unknown })} />
            </>
          }
        >
          {r.power.limit != null && <Bar level={{ ...r.power, limit: r.power.limit }} hue="watt" />}
        </Line>
      )}
      {(r.weight.limit != null || r.weight.adds > 0) && (
        <Line
          label={t("space.weight.level")}
          title={r.weight.unknown > 0 ? t("space.unknown.weight", { n: r.weight.unknown }) : undefined}
          value={
            <>
              {[kgText(locale, r.weight.after, 0), r.weight.limit != null && kgText(locale, r.weight.limit, 0)].filter(Boolean).join(" / ")} kg
              <Plus n={r.weight.unknown} title={t("space.unknown.weight", { n: r.weight.unknown })} />
            </>
          }
        >
          {r.weight.limit != null && <Bar level={{ ...r.weight, limit: r.weight.limit }} hue="steel" />}
        </Line>
      )}
      {feeds.map((f) => (
        <Feed key={`${f.level}${f.id}`} f={f} />
      ))}
    </div>
  );
}

// Feed is a circuit, or another part that the rack hangs on: what it carries with the devices, and the line
// it goes up to when the other side fails.
function Feed({ f }: { f: S["SpaceFeed"] }) {
  const { t, locale } = useT();
  const pct = (v: number) => Math.min(100, Math.max(0, (100 * v) / f.rated_w));
  const [now, after, fails] = [pct(f.now_w), pct(f.after_w), pct(f.fails_w)];
  return (
    <Line
      label={
        <>
          <span className="mono">{f.name}</span>
          {f.panel && <span className="ml-1.5 text-ink-3">{f.panel}</span>}
        </>
      }
      title={f.if_fails ? `${t("space.key.fails")}: ${f.if_fails.name}` : undefined}
      tone={f.holds ? "" : "text-bad"}
      value={`${kwTenths(locale, f.fails_w)} / ${kwTenths(locale, f.rated_w)} kW`}
    >
      <span data-drawing data-holds={f.holds} className="track relative block h-2.5 overflow-hidden" aria-hidden="true">
        <span className="absolute inset-y-0 left-0" style={{ width: `${now}%`, background: "var(--watt)" }} />
        <span className="absolute inset-y-0" style={{ left: `${now}%`, width: `${after - now}%`, background: "var(--accent)" }} />
        {/* What moves onto it when the other side is gone. */}
        <span className="absolute inset-y-0" style={{ left: `${after}%`, width: `${fails - after}%`, background: f.holds ? hatched("watt") : "repeating-linear-gradient(135deg, var(--bad-dot) 0 2px, color-mix(in oklab, var(--bad-dot) 30%, transparent) 2px 5px)" }} />
      </span>
    </Line>
  );
}

// LevelsKey says what the parts of the bars are, once for all racks.
export function LevelsKey({ fails }: { fails: boolean }) {
  const { t } = useT();
  const parts: [string, string][] = [
    ["now", "var(--ink-3)"],
    ["held", "repeating-linear-gradient(135deg, var(--ink-3) 0 2px, transparent 2px 5px)"],
    ["adds", "var(--accent)"],
    ...(fails ? ([["fails", hatched("watt")]] as [string, string][]) : []),
  ];
  return (
    <span className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-ink-2">
      {parts.map(([k, background]) => (
        <span key={k} className="flex items-center gap-1.5">
          <span className="inline-block h-2.5 w-4 border border-line" style={{ background }} aria-hidden="true" />
          {t(`space.key.${k}`)}
        </span>
      ))}
    </span>
  );
}
