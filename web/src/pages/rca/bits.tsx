// What the pages of the root cause analyses have in common: how bad one was, how far it is, what a cause is of, how much of
// what is to be done is done, and the writing of a change of one.
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useRef, useState } from "react";
import { ApiError, api, call, ifMatch, type S } from "../../api/client";
import { useProblemText } from "../../components/Bits";
import { useSave } from "../../components/EditSheet";
import { can } from "../../components/Header";
import { useToast } from "../../components/Layer";
import { Sign } from "../../components/Signs";
import { Tabs } from "../../components/Tabs";
import { useTicks } from "../../components/ticks";
import { useT } from "../../i18n";
import { heirOf, inputOf, type Cause, type In, type Rca, type Severity } from "../../lib/rca";
import { mayAt } from "../../lib/where";

// What a change of a report makes old.
export const touched = ["rcas", "rca", "overview"];

export function RcaTabs() {
  const { t } = useT();
  return (
    <Tabs
      label={t("rca.title")}
      items={[
        { to: "/rca", label: t("rca.tab.list"), end: true },
        { to: "/rca/actions", label: t("rca.tab.actions") },
        { to: "/rca/analysis", label: t("rca.tab.analysis") },
      ]}
    />
  );
}

// mayWrite is whether somebody may change a report: who does operates all that it is of.
export const mayWrite = (me: S["Me"], r: Pick<Rca, "things">): boolean => can(me, "operator") && (r.things ?? []).every((x) => mayAt(me, "operator", { room_id: x.room_id, team: x.team_id ? { id: x.team_id } : null }));

const shape: Record<Severity, string> = { critical: "hp-critical", major: "hp-warning", minor: "hp-unknown" };

// How bad it was, by the shapes of the health of a device. In its colour while there is something to do about it: of what is
// settled the shape says it.
export function SeverityMark({ of, settled, bare }: { of: Severity; settled?: boolean; bare?: boolean }) {
  const { t } = useT();
  const words = `${t("rca.severity")}: ${t(`rca.severity.${of}`)}`;
  const dot = <span className={`dot ${shape[of]} ${settled ? "rca-settled" : ""}`} role={bare ? "img" : undefined} aria-hidden={bare ? undefined : true} aria-label={bare ? words : undefined} title={words} />;
  if (bare) return dot;
  return (
    <span className="inline-flex items-center gap-2 whitespace-nowrap" title={words}>
      {dot}
      {t(`rca.severity.${of}`)}
    </span>
  );
}

// CauseKind is what a cause is of, by its picture and its word.
export function CauseKind({ of }: { of: Cause["kind"] | string }) {
  const { t } = useT();
  return (
    <span className="inline-flex items-center gap-2 whitespace-nowrap">
      <Sign of="cause" kind={of} />
      {t(`rca.kind.${of}`)}
    </span>
  );
}

// RemedyKind is what an action is for, by its picture and its word.
export function RemedyKind({ of }: { of: string }) {
  const { t } = useT();
  return (
    <span className="inline-flex items-center gap-2 whitespace-nowrap">
      <Sign of="remedy" kind={of} />
      {t(`rca.remedy.${of}`)}
    </span>
  );
}

// Slats are the actions of a report, one for each, filled for those that are done; one whose day has passed is red. Of more
// than there is room for they are one bar.
const MOST = 10;
export function Slats({ of }: { of: Rca["actions"] }) {
  const { t } = useT();
  const all = of ?? [];
  const done = all.filter((a) => a.done_on).length;
  const late = all.filter((a) => a.late).length;
  if (!all.length) return <span className="text-ink-3">-</span>;
  const order = [...all].sort((a, b) => Number(!!b.done_on) - Number(!!a.done_on) || Number(!!b.late) - Number(!!a.late));
  return (
    <span className="inline-flex items-center gap-2.5 whitespace-nowrap" title={[t("rca.done_of", { n: done, total: all.length }), late > 0 && t("rca.late", { n: late })].filter(Boolean).join(", ")}>
      <span data-drawing aria-hidden="true" className="flex w-[78px] gap-[3px]">
        {all.length <= MOST ? (
          order.map((a, i) => <span key={i} className={`h-2.5 flex-1 ${a.done_on ? "bg-[var(--data)]" : a.late ? "bg-[var(--bad-dot)]" : "bg-[var(--track)]"}`} />)
        ) : (
          <span className="flex h-2.5 flex-1 bg-[var(--track)]">
            <span className="bg-[var(--data)]" style={{ width: `${(done / all.length) * 100}%` }} />
            <span className="bg-[var(--bad-dot)]" style={{ width: `${(late / all.length) * 100}%` }} />
          </span>
        )}
      </span>
      <span className={`tabular-nums ${late ? "text-bad" : ""}`}>
        {done}
        <span className="text-ink-3"> / {all.length}</span>
      </span>
    </span>
  );
}

// useWrite changes a report: change gives what it is then. Where somebody else saved it meanwhile, the same change is made to
// what they saved, or nothing where it cannot be: change gives null where what it is of is not there as it was.
export function useWrite(r: Rca, done?: (now: Rca) => void) {
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  const put = (body: In, version: number) => call(api.PUT("/rcas/{id}", { params: { path: { id: r.id } }, body, headers: ifMatch(version) }));
  return useMutation({
    mutationFn: async (change: (x: In) => In | null) => {
      try {
        return await put(change(inputOf(r)) ?? inputOf(r), r.version);
      } catch (e) {
        const cur = e instanceof ApiError && e.code === "version_conflict" ? (e.problem.current as Rca | undefined) : undefined;
        const then = cur?.version ? change(inputOf(cur)) : null;
        if (!then) throw e;
        return await put(then, cur!.version);
      }
    },
    onSuccess: (now) => {
      qc.setQueryData(["rca", r.id], now);
      done?.(now);
    },
    onError: (e) => toast(problem(e), "bad"),
    onSettled: () => Promise.all(touched.map((k) => qc.invalidateQueries({ queryKey: [k] }))),
  });
}

// useOne is the form of one cause or one action of a report, at the place at, or of a new one. What somebody else saved of the
// report meanwhile stays: of the newer version only this one is another.
export function useOne<K extends "causes" | "actions", T extends NonNullable<In[K]>[number]>(r: Rca, part: K, at: number | undefined, begin: (x: In) => T, clean: (x: T) => T, old: string[], onClose: () => void) {
  const qc = useQueryClient();
  const [base] = useState<In>(() => inputOf(r));
  const listOf = (x: In) => (x[part] ?? []) as T[];
  const [fresh] = useState<T>(() => (at === undefined ? undefined : listOf(base)[at]) ?? begin(base));
  const [one, setOne] = useState<T>(fresh);
  // What it is put into, and where: the report as the form was opened with it, or what somebody saved since.
  const into = useRef({ of: base, at: at ?? -1 });
  const state = useSave<Rca, T>({
    version: r.version,
    form: {
      start: fresh,
      value: clean(one),
      set: setOne,
      from: (now: Rca) => {
        const of = inputOf(now);
        const k = at === undefined ? -1 : heirOf(listOf(base), at, listOf(of));
        into.current = { of, at: k };
        // Of one that is there no more, or was never, nothing is changed but by this form: it is put at the end.
        return k < 0 ? fresh : listOf(of)[k]!;
      },
    },
    run: (version, v) => {
      const { of, at: k } = into.current;
      const list = k < 0 ? [...listOf(of), v] : listOf(of).map((x, i) => (i === k ? v : x));
      return call(api.PUT("/rcas/{id}", { params: { path: { id: r.id } }, body: { ...of, [part]: list }, headers: ifMatch(version) }));
    },
    done: (now) => {
      qc.setQueryData(["rca", r.id], now);
      for (const k of [...touched, ...old]) void qc.invalidateQueries({ queryKey: [k] });
      onClose();
    },
  });
  return { base, one, set: (change: Partial<T>) => setOne((x) => ({ ...x, ...change })), fresh, state, dirty: JSON.stringify(one) !== JSON.stringify(fresh) };
}

// useReportTicks stores a report that has a box of one of its texts ticked.
export const useReportTicks = (r: Rca) => useTicks<Rca>(["rca", r.id], (now) => call(api.PUT("/rcas/{id}", { params: { path: { id: r.id } }, body: inputOf(now), headers: ifMatch(now.version) })), touched);

// useStep changes one action of a report, as the list of all of them does.
export function useStep(done?: (now: Rca) => void) {
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  return useMutation({
    mutationFn: ({ id, nr, version, body }: { id: number; nr: number; version: number; body: S["RCAActionStep"] }) => call(api.POST("/rcas/{id}/actions/{nr}", { params: { path: { id, nr } }, body, headers: ifMatch(version) })),
    onSuccess: (now) => {
      qc.setQueryData(["rca", now.id], now);
      done?.(now);
    },
    onError: (e) => toast(problem(e), "bad"),
    onSettled: () => Promise.all([...touched, "work-orders"].map((k) => qc.invalidateQueries({ queryKey: [k] }))),
  });
}
