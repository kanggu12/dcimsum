// The way from an issue to the root cause analysis of it, and to a new one where there is none: on the list of issues, on a
// device's own page and among the longest outages.
import { useQuery } from "@tanstack/react-query";
import { SearchCheck } from "lucide-react";
import { Link } from "react-router";
import { ask } from "../api/ask";
import { useT } from "../i18n";
import { newRca, type Rca } from "../lib/rca";

// useReports is every report by the issues it is of, from the list that the page of them has as well.
export function useReports(enabled = true): Map<number, Rca> {
  const list = useQuery({ ...ask.rcas({}), enabled }).data?.items ?? [];
  const by = new Map<number, Rca>();
  // The newest of them, where an issue is in more than one.
  for (const r of list.toReversed()) for (const i of r.issues ?? []) by.set(i.issue_id, r);
  return by;
}

// ReportOf is the report an issue is in, or the way to begin one (start): a picture alone, as it stands in every row.
export function ReportOf({ issue, of, start, className = "" }: { issue: number; of: Map<number, Rca>; start?: boolean; className?: string }) {
  const { t } = useT();
  const has = of.get(issue);
  if (!has && !start) return null;
  const name = has ? `${t("rca.title")}: ${has.title}` : t("rca.start");
  return (
    <Link to={has ? `/rca/${has.id}` : newRca([issue])} className={`btn btn-sm btn-quiet btn-icon ${has ? "text-[var(--accent)]" : ""} ${className}`} aria-label={name} title={name}>
      <SearchCheck size={14} />
    </Link>
  );
}
