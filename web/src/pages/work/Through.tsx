// The steps one at a time, for a phone held in one hand at the rack: the step large in the middle,
// and at the foot, under the thumb, the way back, "Done" and the way on. A step marked done moves
// on to the next one still to do, and one done in error is taken back from where "Done" stood.
import { ArrowLeft, Check, ChevronLeft, ChevronRight, Tag, Undo2 } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Link, useSearchParams } from "react-router";
import { ApiError, type S } from "../../api/client";
import { ErrorNote } from "../../components/Bits";
import { FootBar } from "../../components/FootBar";
import { can } from "../../components/Header";
import { SkText, SkeletonPanel } from "../../components/Skeleton";
import { useT } from "../../i18n";
import { useMatch } from "../../lib/match";
import { labelsPath, over } from "../../lib/work";
import { useTitle } from "../../lib/title";
import { useDoStep } from "./DoStep";
import { Gone, StepBody, useOrder, useStepTicks } from "./Order";
import { Preview } from "./Preview";

// How long the button takes no press after the step under it changed, in ms: longer than the second
// tap of a double one takes to come.
const SETTLE = 400;

export function Through({ id, me }: { id: number; me: S["Me"] }) {
  const { t } = useT();
  const q = useOrder(id);
  const [params, setParams] = useSearchParams();
  const steps = q.data?.steps ?? [];
  // The step in view is in the address, so that a reload or a link stays on it; at first it is
  // the first step still to do. From then on it is held by its id: someone else marks it done or puts
  // steps before it, and by its number the page showed another step under the thumb.
  const asked = Number(params.get("step")) || 0;
  const [held, setHeld] = useState<number>();
  const first = steps.find((s) => !s.done_at) ?? steps[steps.length - 1];
  const holding = steps.findIndex((s) => s.id === held);
  // Deleted by someone else, it is said to be, and the person goes on by themselves: the step that
  // has its number now would stand under their thumb.
  const gone = held !== undefined && holding < 0 && steps.length > 0;
  const seat = steps.findIndex((s) => s.seq >= (asked || (first?.seq ?? 0)));
  const at = holding >= 0 ? holding : seat < 0 ? Math.max(0, steps.length - 1) : seat;
  const step = gone ? undefined : steps[at];
  const goTo = (i: number) => setHeld(steps[i]?.id);
  const goToStep = (s: { id: number }) => setHeld(s.id);
  const [viewId, viewSeq] = [step?.id, step?.seq];
  useEffect(() => {
    if (!viewId) return;
    setHeld(viewId);
    if (viewSeq !== asked) setParams({ step: String(viewSeq) }, { replace: true });
  }, [viewId, viewSeq, asked, setParams]);
  // The line that says every step is done, which has the keyboard after the last Done: the button
  // that had it is gone then, and the keyboard was left on nothing.
  const finished = useRef<HTMLParagraphElement>(null);
  const [toEnd, setToEnd] = useState(false);
  // The step in view when an answer comes: the person may have gone to another one meanwhile, and
  // stays there.
  const viewing = useRef<number | undefined>(undefined);
  viewing.current = step?.id;
  // Whether the step in view was done when it came into view, or by this person: only then may it be
  // taken back where Done stood. When someone else marks it, a thumb on its way to Done would take
  // back what they did.
  const [doneHere, setDoneHere] = useState<number>();
  const came = useRef<{ id?: number; done: boolean }>({ done: false });
  if (step && came.current.id !== step.id) came.current = { id: step.id, done: !!step.done_at };
  // Taken back since, it is to be done again, by whoever is first.
  const undone = !!step && !step.done_at;
  if (undone) came.current.done = false;
  const wasDone = useRef(false);
  useEffect(() => {
    if (wasDone.current && undone) setDoneHere(undefined);
    wasDone.current = !undone;
  }, [undone]);
  // The next step comes under the thumb that just pressed Done: for a moment the button takes no
  // press, so that a double tap does not mark both.
  const [settling, setSettling] = useState(false);
  useEffect(() => {
    if (!settling) return;
    const id = window.setTimeout(() => setSettling(false), SETTLE);
    return () => window.clearTimeout(id);
  }, [settling]);
  // Turned off while it is on its way, the button lost the keyboard: it gets it back.
  const press = useRef<HTMLButtonElement>(null);
  const [regain, setRegain] = useState(false);
  const doing = useDoStep(
    q.data ?? ({ id, steps: [] } as unknown as S["WorkOrder"]),
    (done) => {
      setDoneHere(done.id);
      if (viewing.current !== done.id) return;
      setSettling(true);
      // On to the next step still to do after this one, or the first one before it.
      const rest = steps.filter((s) => !s.done_at && s.id !== done.id);
      const next = rest.find((s) => s.seq > done.seq) ?? rest[0];
      if (next) goToStep(next);
      else setToEnd(true);
    },
    // A step taken back is the one in view again, to be done when it is.
    (back) => {
      setSettling(true);
      came.current = { id: back.id, done: false };
      setDoneHere(undefined);
      goToStep(back);
    },
    () => setRegain(true),
  );
  const off = doing.busy !== null || settling;
  useEffect(() => {
    if (!regain || off) return;
    setRegain(false);
    if (document.activeElement === document.body) press.current?.focus({ preventScroll: true });
  }, [regain, off]);
  const allDone = steps.length > 0 && steps.every((s) => s.done_at);
  useEffect(() => {
    if (toEnd && allDone && finished.current) {
      finished.current.focus({ preventScroll: true });
      setToEnd(false);
    }
  }, [toEnd, allDone]);
  // Scrolled to the top for each step: on a phone the last one's end may be far down.
  useEffect(() => void window.scrollTo({ top: 0 }), [viewId]);
  const [showRack, setShowRack] = useState(false);
  // On a phone the buttons beside Done are their arrows alone, as icon buttons are elsewhere.
  const phone = useMatch("(max-width: 639.98px)");

  const tick = useStepTicks(id);
  useTitle(q.data && `${q.data.title} - ${t("nav.work")}`);

  if (q.error && !q.data) return q.error instanceof ApiError && q.error.status === 404 ? <Gone /> : <ErrorNote error={q.error} retry={() => q.refetch()} />;
  const back = (
    <Link to={`/work/${id}`} className="btn btn-quiet -ml-2.5 self-start">
      <ArrowLeft size={14} /> {q.data ? q.data.title : <SkText w={140} />}
    </Link>
  );
  if (!q.data)
    return (
      <div className="mx-auto flex max-w-[560px] flex-col gap-4 pt-4">
        {back}
        <SkeletonPanel lines={5} />
      </div>
    );
  const w = q.data;
  const operator = can(me, "operator") && !over(w);
  // Taken back also once the last step made the work order done, but not when it was called off.
  const undoable = can(me, "operator") && w.state !== "called_off" && !!step?.done_at && step.undoable && (came.current.done || doneHere === step.id);
  const labels = labelsPath(steps);
  const noRack = t("device.no_rack");
  const placed = step && (step.kind === "move" || step.kind === "install" || step.kind === "remove");
  return (
    <div className="mx-auto flex max-w-[560px] flex-col gap-4 pt-4">
      {back}
      {/* How far: a bar across, a mark per step, the one in view outlined. */}
      <div>
        <div className="mb-1.5 flex items-baseline justify-between text-ink-2">
          <span>{step ? t("work.through.of", { n: step.seq, total: steps.length }) : ""}</span>
          <span className="tabular-nums">{t("work.steps_of", { done: w.steps_done, n: w.step_count })}</span>
        </div>
        <div className="flex gap-[3px]" aria-hidden="true">
          {steps.map((s, i) => (
            <span key={s.id} className={`h-1.5 flex-1 rounded-[1px] ${s.done_at ? "bg-[var(--data)]" : "bg-[var(--track)]"} ${i === at ? "outline-[1.5px] outline-offset-1 outline-[var(--accent)] outline-solid" : ""}`} />
          ))}
        </div>
      </div>
      {!step ? (
        <section className="panel px-4 py-4 text-ink-2 sm:px-5">{t(gone ? "work.through.gone" : "work.through.empty")}</section>
      ) : (
        <section className="panel px-4 py-4 max-sm:pb-[15px] sm:px-5">
          <StepBody step={step} noRack={noRack} large onTick={operator ? (text) => tick({ step: step.id, text }) : undefined} />
        </section>
      )}
      {/* Where the device goes, drawn on its rack under the step when asked: on the page's ground,
          as racks are drawn, and only then, as it scrolls the step's buttons away on a phone. */}
      {step && placed && step.kind !== "remove" && !step.done_at && (showRack ? <Preview steps={[step]} compact /> : (
        <button className="btn self-start" onClick={() => setShowRack(true)}>
          {t("work.preview.title")}
        </button>
      ))}
      {allDone && (
        <p ref={finished} tabIndex={-1} className="flex items-center gap-2.5 text-ink-2 outline-none">
          <span className="dot dot-ok" />
          {t("work.through.finished")}
        </p>
      )}
      {/* What was put in and cabled is labelled next. */}
      {allDone && labels && (
        <Link to={labels} className="btn self-start">
          <Tag size={14} /> {t("labels.make_many")}
        </Link>
      )}
      {/* The thumb's bar: fixed at the foot, the main button in the middle taking what the two
          beside it leave; on a phone those two are their arrows alone, square as every such
          button. */}
      <FootBar still>
        <div className="mx-auto grid max-w-[592px] grid-cols-[auto_minmax(0,1fr)_auto] gap-2.5 px-4 py-3">
          <button className="btn btn-icon-phone justify-center" disabled={at <= 0} onClick={() => goTo(at - 1)} aria-label={t("work.through.prev")}>
            <ChevronLeft size={14} /> {!phone && t("work.through.prev")}
          </button>
          {operator && step && !step.done_at ? (
            <button ref={press} className="btn btn-primary justify-center" disabled={off || step.waits_for.length > 0} onClick={() => doing.run(step)}>
              <Check size={14} /> {doing.busy !== null ? t("action.saving") : t("work.step.mark")}
            </button>
          ) : undoable ? (
            <button ref={press} className="btn justify-center" disabled={off} onClick={() => void doing.undo(step)}>
              <Undo2 size={14} /> {doing.busy !== null ? t("action.saving") : t("work.step.undo")}
            </button>
          ) : (
            <span className="flex items-center justify-center gap-2 text-ink-2">{step?.done_at && <><span className="dot dot-ok" />{t("work.state.done")}</>}</span>
          )}
          <button className="btn btn-icon-phone justify-center" disabled={!gone && at >= steps.length - 1} onClick={() => goTo(gone ? at : at + 1)} aria-label={t("work.through.next")}>
            {!phone && t("work.through.next")} <ChevronRight size={14} />
          </button>
        </div>
      </FootBar>
      {doing.dialogs}
    </div>
  );
}
