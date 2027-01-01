// What a device's own page says of the parts of it that go back to their maker, of the reports that are being written about
// it, and of its leaving.
import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router";
import { ask } from "../api/ask";
import type { S } from "../api/client";
import { useT } from "../i18n";
import { forIssue, newRma, repairable, stageName, type Kind } from "../lib/rma";

// ReturnOf stands beside an issue of something that a maker replaces: the return that is on its way for it, or the way to
// begin one.
export function ReturnOf({ device, issue }: { device: number; issue: S["DeviceIssue"] }) {
  const { t } = useT();
  const can = repairable(issue.code);
  const list = useQuery({ ...ask.rmas({ device, state: "open" }), enabled: can }).data?.items;
  if (!can || !list) return null;
  const has = forIssue(list, device, issue);
  return has ? (
    <Link to={`/rma/${has.id}`} className="tag hover:text-ink" title={has.name}>
      RMA {stageName(t, has.kind as Kind, has.stage)}
    </Link>
  ) : (
    <Link to={newRma({ device, issue: issue.id })} className="btn btn-sm btn-quiet" aria-label={t("rma.start")}>
      RMA
    </Link>
  );
}

// LeavingRows are the lines of it among the days of a device: its open returns and reports, and the day it is to leave.
export function LeavingRows({ device }: { device: number }) {
  const { t } = useT();
  const returns = useQuery(ask.rmas({ device, state: "open" })).data?.items ?? [];
  const reports = useQuery(ask.rcas({ device, state: "open" })).data?.items ?? [];
  const leaving = useQuery(ask.disposals({ device, state: "open" })).data?.items ?? [];
  return (
    <>
      {returns.length > 0 && (
        <>
          <dt className="text-ink-3">{t("rma.of_device")}</dt>
          <dd className="flex min-w-0 flex-col gap-1">
            {returns.map((r) => (
              <span key={r.id} className="flex flex-wrap gap-x-2">
                <Link to={`/rma/${r.id}`} className="min-w-0 truncate hover:underline">
                  {r.name}
                </Link>
                <span className="text-ink-3">{stageName(t, r.kind as Kind, r.stage)}</span>
              </span>
            ))}
          </dd>
        </>
      )}
      {reports.length > 0 && (
        <>
          <dt className="text-ink-3">{t("rca.of_device")}</dt>
          <dd className="flex min-w-0 flex-col gap-1">
            {reports.map((r) => (
              <span key={r.id} className="flex flex-wrap gap-x-2">
                <Link to={`/rca/${r.id}`} className="min-w-0 truncate hover:underline">
                  {r.title}
                </Link>
                <span className="text-ink-3">{t(`rca.state.${r.state}`)}</span>
              </span>
            ))}
          </dd>
        </>
      )}
      {leaving.map((d) => (
        <div key={d.id} className="contents">
          <dt className="text-ink-3">{t("nav.disposals")}</dt>
          <dd className="flex flex-wrap gap-x-2">
            <Link to={`/disposals?disposal=${d.id}`} className={`hover:underline ${d.planned_on ? "mono" : ""}`}>
              {d.planned_on || t("disposal.state.open")}
            </Link>
            <span className="text-ink-3">{t(`disposal.way.${d.way ?? "recycled"}`)}</span>
          </dd>
        </div>
      ))}
    </>
  );
}
