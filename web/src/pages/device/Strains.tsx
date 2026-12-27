// What the operating system had to put up with over the last day: how long work waited for a processor, for memory and for
// the disks, and what its kernel counted that should not be there. The first are shares of time, the others are counts,
// and each is drawn as what it is.
import type { ReactNode } from "react";
import { Link } from "react-router";
import { HealthDot } from "../../components/Health";
import { Day, Figure } from "../../components/Mini";
import { useT } from "../../i18n";
import { evenly } from "../../lib/even";
import { rowsOf } from "../../lib/facts";
import { numberWriter } from "../../lib/writers";
import { useGraph } from "./Now";
import { useDevice } from "./parts";

const behind = ["pressure.cpu", "pressure.memory", "pressure.io", "cpu.throttled", "memory.corrected", "memory.uncorrected", "memory.oom", "pci.errors"];

export function Strains({ value }: { value: (key: string) => unknown }) {
  const { t, locale } = useT();
  const { device: d } = useDevice();
  const graph = useGraph(d.id, 24, behind);
  const lines = (metric: string) => graph.data?.lines.filter((l) => l.metric === metric) ?? [];
  const cells: { key: string; to: string; label: string; more?: ReactNode; figure: ReactNode; level?: "warning" | "critical"; picture: ReactNode }[] = [];
  for (const what of ["cpu", "memory", "io"] as const) {
    const v = value(`pressure.${what}_percent`);
    if (typeof v !== "number") continue;
    const day = lines(`pressure.${what}`)[0]?.avg ?? [];
    const top = Math.max(...day.map((x) => x ?? 0), 0);
    cells.push({
      key: what, to: "cpu", label: t(`os.wait.${what}`), figure: <Figure value={v} unit="%" digits={v < 10 ? 1 : 0} />, more: day.length > 0 && t("now.peak", { v: `${top < 10 ? Math.round(top * 10) / 10 : Math.round(top)}%` }),
      // Never on a scale of its own only: a tenth of a percent then looked like a hill.
      picture: graph.data && <Day values={day} form="area" hue="steel" min={0} max={Math.max(20, top)} height={36} />,
    });
  }
  // What is counted: how many there were in a day, by the hour, over all parts.
  const count = (key: string, label: string, metrics: string[], there: boolean, bad: string[] = []) => {
    if (!there) return;
    const of = metrics.flatMap(lines);
    const sums = (list: typeof of) => list.reduce((a, l) => a + (l.sum ?? []).reduce<number>((x, v) => x + (v ?? 0), 0), 0);
    const total = sums(of);
    const worst = sums(bad.flatMap(lines));
    const each = Array.from({ length: graph.data?.count ?? 0 }, (_, i) => of.reduce<number>((a, l) => a + (l.sum?.[i] ?? 0), 0));
    cells.push({
      key, to: "errors", label, level: worst > 0 ? "critical" : undefined, figure: graph.data ? <span className={worst > 0 ? "text-bad" : ""}><Figure value={total} /></span> : null,
      picture: graph.data && (total > 0 ? <Day values={each} form="columns" hue="steel" height={36} /> : <span className="block border-b border-line-2" style={{ height: 36 }} />),
      more: worst > 0 ? t("os.uncorrected", { n: numberWriter(locale === "ko" ? "ko-KR" : "en-US", {}).format(worst) }) : undefined,
    });
  };
  count("memory_errors", t("os.memory_errors"), ["memory.corrected", "memory.uncorrected"], rowsOf(value("memory.errors")).length > 0, ["memory.uncorrected"]);
  count("pci", t("os.pci_errors"), ["pci.errors"], rowsOf(value("pci.errors")).length > 0);
  count("throttled", t("os.throttled"), ["cpu.throttled"], rowsOf(value("cpu.throttling")).length > 0);
  count("oom", t("os.oom"), ["memory.oom"], typeof value("memory.new_oom_kills") === "number");
  if (cells.length === 0) return null;
  const row = evenly(cells.length);
  return (
    <ul data-flow className={`-mr-px -mb-px grid border-line ${row.grid}`}>
      {cells.map((c, i) => (
        <li key={c.key} className={`border-r border-b border-line-soft ${i ? "" : row.lead}`}>
          <Link to={`/devices/${d.id}/trends#${c.to}`} className="flex h-full flex-col px-4 pt-3.5 pb-4 hover:bg-[var(--hover)] focus-visible:outline-offset-[-3px] sm:px-5 low:pt-2.5 low:pb-2.5">
            <span className="flex items-center gap-2 text-ink-3">
              <span className="min-w-0 sm:truncate">{c.label}</span>
              {c.level && <HealthDot state={c.level} />}
              {c.more && <span className="ml-auto truncate max-lg:hidden">{c.more}</span>}
            </span>
            {/* In a low window the picture stands beside its figure. */}
            <span className="mt-auto block low:flex low:items-end low:gap-5">
              <span className="mb-3 block min-h-8 pt-0.5 low:mb-0 low:flex-none">{c.figure}</span>
              <span className="block low:min-w-0 low:flex-1">{c.picture}</span>
            </span>
          </Link>
        </li>
      ))}
    </ul>
  );
}
