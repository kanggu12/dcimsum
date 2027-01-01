// What is done about it: what ended it, what keeps it from coming again and what shows it sooner, each ticked off where it
// stands, and made into a work order where somebody has to go to the rack for it.
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { ArrowDown, ArrowUp, ClipboardList, PackageOpen, Pencil, Plus, Trash2 } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router";
import { api, call, ifMatch, type S } from "../../api/client";
import { useProblemText } from "../../components/Bits";
import { useThisDay } from "../../components/Calendar";
import { can } from "../../components/Header";
import { useToast } from "../../components/Layer";
import { MoreMenu } from "../../components/MoreMenu";
import { Prose } from "../../components/Prose";
import { useT } from "../../i18n";
import { dueText } from "../../lib/due";
import { inputOf, isEmpty, spotOf, type In, type Rca, type Remedy } from "../../lib/rca";
import { firstLine } from "../../lib/markdown";
import { ActionSheet } from "./ActionSheet";
import { RemedyKind, touched, useReportTicks, useStep, useWrite } from "./bits";
import { PartBox } from "./Page";

// useToWork makes an action into a work order, which has the words of it and where it comes from, and is done once that is.
export function useToWork() {
  const { t } = useT();
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  return useMutation({
    // Both in one write: where somebody saved the report meanwhile there is no work order either.
    mutationFn: ({ id, nr, version, title, action }: { id: number; nr: number; version: number; title: string; action: Remedy }) =>
      call(
        api.POST("/rcas/{id}/actions/{nr}", {
          params: { path: { id, nr } },
          body: { new_work: { title: firstLine(action.text).slice(0, 200), notes: `${t("rca.title")}: ${title}${firstLine(action.text) !== action.text.trim() ? `\n\n${action.text}` : ""}` } },
          headers: ifMatch(version),
        }),
      ),
    onSuccess: (now) => {
      qc.setQueryData(["rca", now.id], now);
      toast(t("rca.action.made_work"));
    },
    onError: (e) => toast(problem(e), "bad"),
    onSettled: () => Promise.all([...touched, "work-orders"].map((k) => qc.invalidateQueries({ queryKey: [k] }))),
  });
}

export function Actions({ rca: r, me, may, now }: { rca: Rca; me: S["Me"]; may: boolean; now: boolean }) {
  const { t } = useT();
  const toast = useToast();
  const [open, setOpen] = useState<number | "new" | null>(null);
  const step = useStep();
  const write = useWrite(r);
  const toWork = useToWork();
  const all = r.actions ?? [];
  // Each is found by what it says: where somebody else took one out or put one in meanwhile, its number is another's.
  const mine = inputOf(r).actions ?? [];
  const change = (i: number, to: (list: Remedy[], k: number) => Remedy[]) =>
    write.mutate((x: In) => {
      const k = spotOf(mine[i]!, i, x.actions);
      return k < 0 ? null : { ...x, actions: to([...x.actions!], k) };
    });
  const move = (i: number, by: -1 | 1) =>
    change(i, (list, k) => {
      const [one] = list.splice(k, 1);
      list.splice(Math.max(0, k + by), 0, one!);
      return list;
    });
  const tick = useReportTicks(r);
  return (
    <>
      <PartBox part="actions" now={now} empty={isEmpty(r, "actions")} action={may && { label: t("rca.action.add"), icon: Plus, run: () => setOpen("new") }}>
        <ul className="-mx-4 -mb-2 flex flex-col sm:-mx-5">
          {all.map((a, i) => (
            <li key={i} className="flex items-start gap-3 border-t border-line-soft px-4 py-2.5 first:border-t-0 sm:px-5">
              <input
                type="checkbox"
                className="check mt-[3px] flex-none"
                checked={!!a.done_on}
                disabled={!may || step.isPending}
                aria-label={t("rca.action.done", { what: firstLine(a.text).slice(0, 80) })}
                onChange={() => step.mutate({ id: r.id, nr: i + 1, version: r.version, body: { done: !a.done_on } }, { onSuccess: () => toast(t(a.done_on ? "rca.action.was_opened" : "rca.action.was_done")) })}
              />
              <div className="min-w-0 flex-1">
                <Prose text={a.text} onChange={may ? (text) => tick({ actions: all.map((x, n) => (n === i ? { ...x, text } : x)) }) : undefined} className={a.done_on ? "text-ink-2" : ""} />
                <ActionFacts of={a} />
              </div>
              {may && (
                <MoreMenu
                  label={t("rca.entry.more", { what: firstLine(a.text).slice(0, 80) })}
                  bare
                  className="btn-sm btn-quiet btn-icon -my-1 -mr-1.5"
                  disabled={write.isPending || toWork.isPending}
                  actions={[
                    { label: t("rca.action.edit"), icon: Pencil, run: () => setOpen(i) },
                    ...(!a.work_order_id && !a.done_on && can(me, "operator") ? [{ label: t("rca.action.to_work"), icon: ClipboardList, run: () => toWork.mutate({ id: r.id, nr: i + 1, version: r.version, title: r.title, action: a }) }] : []),
                    ...(all.length > 1
                      ? [
                          { label: t("rca.action.up"), icon: ArrowUp, run: () => move(i, -1), disabled: i === 0, rule: true },
                          { label: t("rca.action.down"), icon: ArrowDown, run: () => move(i, 1), disabled: i === all.length - 1 },
                        ]
                      : []),
                    { label: t("action.delete"), icon: Trash2, run: () => change(i, (list, k) => list.filter((_, n) => n !== k)), danger: true, rule: true },
                  ]}
                />
              )}
            </li>
          ))}
        </ul>
      </PartBox>
      {/* Beside the box, which draws nothing but its question while there is no action yet. */}
      {open !== null && <ActionSheet rca={r} at={open === "new" ? undefined : open} onClose={() => setOpen(null)} />}
    </>
  );
}

// ActionFacts is what there is to an action beside its words: what it is for, whose it is, by when, and where it goes on.
export function ActionFacts({ of: a, bare }: { of: Remedy; bare?: boolean }) {
  const { t } = useT();
  const today = useThisDay();
  return (
    <span className="mt-0.5 flex flex-wrap items-center gap-x-4 gap-y-0.5 text-xs text-ink-3">
      {!bare && <RemedyKind of={a.kind} />}
      {a.owner && !bare && <span className="text-ink-2">{a.owner}</span>}
      {!bare && (a.done_on ? <span className="tabular-nums">{t("rca.action.done_at", { day: a.done_on })}</span> : a.due_on && <span className={`tabular-nums ${a.late ? "text-bad" : ""}`}>{`${a.due_on} ${dueText(t, today, a.due_on)}`}</span>)}
      {a.work && (
        <Link to={`/work/${a.work.id}`} className="inline-flex min-w-0 items-center gap-1.5 hover:text-ink hover:underline" title={t("rca.action.by_work")}>
          <ClipboardList size={14} aria-hidden="true" className="flex-none" />
          <span className="truncate">{a.work.name}</span>
          <span>{t(`work.state.${a.work.state}`)}</span>
        </Link>
      )}
      {a.rma && (
        <Link to={`/rma/${a.rma.id}`} className="inline-flex min-w-0 items-center gap-1.5 hover:text-ink hover:underline">
          <PackageOpen size={14} aria-hidden="true" className="flex-none" />
          <span className="truncate">{a.rma.name}</span>
        </Link>
      )}
    </span>
  );
}
