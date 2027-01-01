// The faults that nobody has said they know of.
import { useQuery } from "@tanstack/react-query";
import { ChevronRight } from "lucide-react";
import { useRef } from "react";
import { Link } from "react-router";
import { ask } from "../../api/ask";
import type { S } from "../../api/client";
import { Ago } from "../../components/Ago";
import { ErrorNote } from "../../components/Bits";
import { FaultLine, HealthDot } from "../../components/Health";
import { Tickets } from "../../components/Tickets";
import { useT } from "../../i18n";
import { useAlive } from "../../lib/alive";
import { useBreath } from "../../lib/breath";
import { useSize } from "../../lib/size";
import { faultLine, issueLink, ofIssue } from "../../lib/health";

// A row with the line under it.
const ROW = 37;

// OpenIssues is the faults nobody has said they know of, the worst first: what to do next, without
// going through the list of devices to it. It has as many lines as its pane is high for (high, in pixels), and
// the others are a press away.
export function OpenIssues({ me, failed, high }: { me: S["Me"]; failed: number; high?: number }) {
  const ctx = useT();
  const { t } = ctx;
  // The pane beside it may be higher than the window leaves the two: the rows go by how high this one is.
  const [box, { h }] = useSize<HTMLDivElement>();
  const shown = high ? Math.min(40, Math.max(4, Math.floor((h || high - 54) / ROW))) : 7;
  const q = useQuery(ask.front());
  const items = (q.data?.items ?? []).slice(0, shown);
  // After the wall, which has the same ones where they stand.
  const breathing = useBreath(items.filter((i) => i.level === "critical").map((i) => i.id), 1);
  const list = useRef<HTMLUListElement>(null);
  useAlive(list, q.data, String(shown));
  const rest = (q.data?.total ?? 0) - items.length;
  const ticketed = items.some((i) => i.tickets.length > 0);
  return (
    <section className="panel @container flex min-w-0 flex-col" data-lit={items[0]?.level === "critical" ? "bad" : undefined} style={{ minHeight: high }}>
      <div className="pane-head">
        <Link to="/issues?acked=no" className="group flex items-center gap-1 hover:text-ink">
          <h2>{t("overview.issues")}</h2>
          <ChevronRight size={14} className="text-ink-3 transition-transform duration-150 group-hover:translate-x-0.5" />
        </Link>
        {rest > 0 && <span className="ml-auto text-ink-3">{t("overview.issues.more", { n: rest })}</span>}
      </div>
      <div ref={box} className={high ? "flex min-h-0 flex-1 basis-0 flex-col overflow-hidden" : ""}>
      {q.error && !q.data ? (
        <div className="px-4 pb-4 sm:px-5">
          <ErrorNote error={q.error} retry={() => q.refetch()} />
        </div>
      ) : items.length === 0 ? (
        q.data && (
          // The words stand in the middle of a pane as high as the one beside it, where at its top they left the rest empty.
          <p className={`flex flex-wrap gap-x-4 px-4 pb-4 text-ink-2 sm:px-5 ${high ? "flex-1 content-center justify-center" : ""}`}>
            {t("overview.issues.none")}
            {/* A device marked failed is critical without a fault that was found: the pane beside
                this one counted it, and here nothing was said to be wrong. */}
            {failed > 0 && (
              <Link to="/devices?status=failed" className="underline decoration-line-2 underline-offset-2 hover:decoration-[var(--ink)]">
                {t("overview.issues.failed", { n: failed })}
              </Link>
            )}
          </p>
        )
      ) : (
        // The names take the width of the longest, so that the fault has what is left of the row. The
        // rows reach out to the pane's edges: a padding of their own would be taken off the columns.
        <ul ref={list} className={`grid gap-x-3 border-t border-line-soft px-4 sm:px-5 ${ticketed ? "grid-cols-[8px_minmax(0,1fr)_auto] sm:grid-cols-[8px_fit-content(190px)_minmax(0,1fr)_auto_auto] sm:@max-[480px]:grid-cols-[8px_fit-content(130px)_minmax(0,1fr)_auto]" : "grid-cols-[8px_minmax(0,1fr)_auto] sm:grid-cols-[8px_fit-content(190px)_minmax(0,1fr)_auto] sm:@max-[480px]:grid-cols-[8px_fit-content(130px)_minmax(0,1fr)_auto]"}`}>
          {items.map((i, n) => (
            <li key={i.id} data-row={i.id} className="col-span-full -mx-4 grid grid-cols-subgrid border-b border-line-soft px-4 sm:-mx-5 sm:px-5 last:border-b-0">
              {/* The whole row leads to the issue, by a link that lies over it: its ticket, which leads
                  elsewhere, lies over that one and not in it. */}
              <div className={`relative col-span-full -mx-4 grid grid-cols-subgrid items-center px-4 sm:-mx-5 sm:px-5 hover:bg-[var(--hover)] min-h-9 py-1.5 ${n === items.length - 1 ? "max-sm:pb-3.5" : ""}`}>
                <Link to={issueLink(i, me)} aria-label={`${ofIssue(i)}, ${faultLine(t, ctx.locale, i)}`} className="absolute inset-0 focus-visible:outline-offset-[-3px]" />
                <HealthDot state={i.level} breathes={breathing.has(i.id)} />
                <span className="min-w-0 truncate sm:pr-4">
                  {/* A fault of a rack names the rack alone; a device's has its rack beside it. */}
                  <span className={`font-medium ${!i.device_id && i.rack_id ? "mono" : ""}`}>{ofIssue(i)}</span>
                  {/* Where to walk to, beside the name. */}
                  {i.device_id > 0 && i.rack_name && (
                    <span className="mono ml-2 text-xs text-ink-3 sm:@max-[480px]:hidden">
                      {i.rack_name}
                      {i.position_u != null && ` U${i.position_u}`}
                    </span>
                  )}
                </span>
                {/* Beside the other pane a row has one line, so that the lines of both run on: what is
                    cut there is in the hint and on the device's page. */}
                <span title={faultLine(t, ctx.locale, i)} className="min-w-0 max-sm:order-last max-sm:col-span-2 max-sm:col-start-2">
                  <FaultLine fault={i} />
                </span>
                {ticketed && (
                  <span className="min-w-0 max-sm:order-last max-sm:col-span-2 max-sm:col-start-2 sm:@max-[480px]:hidden">
                    <Tickets list={i.tickets} short className="relative z-[1]" />
                  </span>
                )}
                {/* At the pane's edge, under what its head has there: from the left each ended at a place of
                    its own. */}
                <span className="text-right text-ink-3"><Ago at={i.opened_at} /></span>
              </div>
            </li>
          ))}
        </ul>
      )}
      </div>
    </section>
  );
}
