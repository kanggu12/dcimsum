// The small parts the pages of checks at the racks share: where a device is in a rack, what was
// found of it, and when each rack was last checked.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import { Link, useNavigate } from "react-router";
import { useBy } from "../../components/By";
import { ask } from "../../api/ask";
import { api, call, type S } from "../../api/client";
import { Ago } from "../../components/Ago";
import { useProblemText } from "../../components/Bits";
import { useToast } from "../../components/Layer";
import { ago, formatTime, useT } from "../../i18n";
import { plain } from "../../lib/markdown";

// Bays is which part of the width of its units a device takes, of how many.
type Bays = { bays?: number; bay?: number };

// units is where a device is, as a rack's labels say it: U17, U17-U18, or none; with the bay of one that
// shares its units, as the rack's page has it: four nodes of a chassis were four times the same place.
export function units(t: (k: string) => string, pos: number | null | undefined, height: number | null | undefined, { bays = 1, bay = 1 }: Bays = {}): string {
  if (pos == null) return t("check.no_unit");
  const top = pos + Math.max(1, height ?? 1) - 1;
  return `${top > pos ? `U${pos}-U${top}` : `U${pos}`}${bays > 1 ? ` ${bay}/${bays}` : ""}`;
}

// Where is a device's place in its rack, in the face of machine names, as the rack's labels are.
export function Where({ pos, height, bays, bay }: { pos: number | null | undefined; height: number | null | undefined } & Bays) {
  const { t } = useT();
  return <span className="mono">{units(t, pos, height, { bays, bay })}</span>;
}

// ReadSerial is the serial read off a device, and the one on record when it is another: the
// words in the page's face, the serials in that of machine names.
export function ReadSerial({ serial, recorded }: { serial: string; recorded?: string }) {
  const { t } = useT();
  return (
    <span>
      {t("drift.checks.read")} <span className="mono">{serial}</span>
      {recorded && recorded !== serial && (
        <>
          , {t("drift.checks.recorded")} <span className="mono">{recorded}</span>
        </>
      )}
    </span>
  );
}

// VerdictWord is a mark as a dot with its word: what was found, never by its color alone. A device
// as recorded is lit as well; missing is the bad light; different and not on record want a look.
export function VerdictWord({ verdict }: { verdict?: string }) {
  const { t } = useT();
  const dot = verdict === "as_recorded" ? "dot-ok" : verdict === "missing" ? "dot-bad" : verdict ? "dot-warn" : "";
  return (
    <span className="inline-flex items-center gap-2 whitespace-nowrap">
      <span className={`dot ${dot}`} aria-hidden="true" />
      {t(`check.verdict.${verdict ?? "none"}`)}
    </span>
  );
}

// useRacksChecked is when each rack, or the one asked for, was last checked at the rack, keyed by rack.
export function useRacksChecked(rack?: number) {
  const q = useQuery(ask.racksChecked(rack));
  const by = new Map<number, S["RackChecked"]>((q.data?.items ?? []).map((r) => [r.rack_id, r]));
  return { ...q, by };
}

// CheckFinding is what the last check of its rack found of a device that is not as recorded and is
// not settled yet, on the device's own page: missing, or different and how. It leads to where it is
// settled. Nothing when no check found anything of it.
export function CheckFinding({ device, alone }: { device: number; alone?: boolean }) {
  const ctx = useT();
  const { t } = ctx;
  const query = { device, unsettled: true, state: "done" as const, limit: 1 };
  const q = useQuery({ queryKey: ["rack-checks", query], queryFn: () => call(api.GET("/rack-checks", { params: { query } })) });
  const c = q.data?.items[0];
  const i = c?.findings.find((f) => f.device_id === device && !f.settled_at);
  if (!c || !i) return null;
  const how = [i.serial && `${t("drift.checks.read")} ${i.serial}`, plain(i.note ?? "")].filter(Boolean).join(", ");
  return (
    // A line of a panel, or a panel of its own where there is none to be a line of.
    <div className={`flex items-start gap-2.5 bg-[color-mix(in_oklab,var(--warn-dot),transparent_91%)] px-4 py-2.5 sm:px-5 ${alone ? "panel order-first" : "border-t border-line"}`}>
      <span className={`dot mt-1.5 ${i.verdict === "missing" ? "dot-bad" : "dot-warn"}`} />
      <span className="min-w-0 flex-1 [overflow-wrap:anywhere]">
        {t(`check.device.${i.verdict}`, { rack: c.rack_name })}
        {how && <span className="text-ink-2">: {how}</span>}
        <span className="ml-2 text-ink-3" title={formatTime(ctx, c.ended_at, "long")}>
          <Ago at={c.ended_at} />, {i.marked_by}
        </span>
      </span>
      <Link to="/drift/checks" className="btn btn-sm -my-0.5 flex-none">
        {t("check.to_drift")}
      </Link>
    </div>
  );
}

// useStartCheck begins a check of the rack, or joins the one under way there, and opens it.
export function useStartCheck(rack: number) {
  const { t } = useT();
  const toast = useToast();
  const problem = useProblemText();
  const qc = useQueryClient();
  const go = useNavigate();
  const [busy, setBusy] = useState(false);
  const start = async () => {
    setBusy(true);
    try {
      const sent = await api.POST("/rack-checks", { body: { rack_id: rack } });
      // call turns a refusal into the error the toast words; the answer's status is kept apart.
      const data = await call(Promise.resolve(sent));
      // 201 is a check begun now; 200 one somebody else began, which the person is now in too.
      toast(t(sent.response.status === 201 ? "check.started" : "check.joined", { rack: data.rack_name }));
      for (const k of ["racks-checked", "rack-checks"]) void qc.invalidateQueries({ queryKey: [k] });
      void go(`/checks/${data.id}`);
    } catch (e) {
      toast(problem(e), "bad");
    } finally {
      setBusy(false);
    }
  };
  return { start, busy };
}

// CheckFact is the rack page's fact of its checks: the one under way, which it opens; the last
// one, which it opens too; or, when one is due, that it is. Nothing when none was ever done and
// none is asked for.
export function CheckFact({ rack }: { rack: number }) {
  const ctx = useT();
  const by = useBy();
  const { t } = ctx;
  const c = useRacksChecked(rack).by.get(rack);
  if (!c) return null;
  if (c.checking)
    return (
      <Link to={`/checks/${c.checking}`} className="flex items-center gap-2 hover:text-ink hover:underline">
        <span className="dot dot-info dot-wait" aria-hidden="true" />
        {t("check.under_way")}
      </Link>
    );
  // A check ended with devices not marked, later than the last whole one, is said beside it: it
  // does not count as the rack checked, and is not hidden either.
  const partial = c.partial && (
    <Link to={`/checks/${c.partial.check_id}`} className="hover:text-ink hover:underline" title={formatTime(ctx, c.partial.ended_at, "long")}>
      <Ago at={c.partial.ended_at} say={(when) => t("check.fact.partial", { when, n: c.partial.unmarked })} />
    </Link>
  );
  if (!c.ended_at && !c.overdue) return partial || null;
  const last = { when: ago(ctx, c.ended_at), who: by(c.ended_by) };
  const words = c.ended_at ? t(c.overdue ? "check.fact.due" : "check.fact", last) : t("check.fact.due_never");
  // The warning's tone with the words that say it, never the tone alone.
  const tone = c.overdue ? "text-warn" : "";
  return (
    <>
      {c.check_id ? (
        <Link to={`/checks/${c.check_id}`} className={`hover:underline ${tone || "hover:text-ink"}`} title={formatTime(ctx, c.ended_at, "long")}>
          {words}
        </Link>
      ) : (
        <span className={tone}>{words}</span>
      )}
      {partial}
    </>
  );
}

// LastChecked is a rack's last check in a few words: being checked now, how long ago and by whom,
// or never. One whose check is due says so with the warning's light and its word. A check there is
// is a link to it, whose page says who did it and when: a hover was the only way to read that, which
// a phone has not.
// slot keeps the place of the light where there is none, in a list some of whose racks have one, so
// that the words of all stand in one column.
export function LastChecked({ c, slot }: { c?: S["RackChecked"]; slot?: boolean }) {
  const ctx = useT();
  const by = useBy();
  const { t } = ctx;
  // As high as the light too: the line of words takes its height from the first thing in it.
  const place = slot ? <span className="h-2 w-2 flex-none" aria-hidden="true" /> : null;
  if (!c)
    return (
      <span className="inline-flex items-center gap-2 text-ink-3">
        {place}-
      </span>
    );
  // In a row that opens the rack, the link opens the check alone.
  const link = (id: number, body: ReactNode, title?: string) => (
    <Link to={`/checks/${id}`} className="inline-flex items-center gap-2 whitespace-nowrap hover:underline" title={title} onClick={(e) => e.stopPropagation()}>
      {body}
    </Link>
  );
  if (c.checking)
    return link(
      c.checking,
      <>
        <span className="dot dot-info dot-wait" aria-hidden="true" />
        {t("check.under_way")}
      </>,
    );
  const when = c.ended_at ? <Ago at={c.ended_at} /> : t("check.never");
  const title = c.ended_at ? `${formatTime(ctx, c.ended_at, "long")}, ${by(c.ended_by)}` : undefined;
  const body = c.overdue ? (
    <>
      <span className="dot dot-warn" role="img" aria-label={t("check.overdue")} title={t("check.overdue")} />
      {when}
    </>
  ) : (
    <>
      {place}
      {when}
    </>
  );
  if (c.check_id) return link(c.check_id, body, title);
  return <span className={`inline-flex items-center gap-2 whitespace-nowrap ${c.ended_at || c.overdue ? "" : "text-ink-3"}`}>{body}</span>;
}
