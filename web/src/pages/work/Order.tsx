// One work order: its steps in order, each with where its device stands and goes and what changed
// in the records since it was planned, and beside them the racks as the plan will leave them. The
// steps are planned and marked done here; at the rack the step-through does the same on a phone.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowDown, ArrowRight, ArrowUp, Ban, Cable, Check, Footprints, Pencil, Plus, Tag, Ticket, Trash2, Undo2 } from "lucide-react";
import { useRef, useState } from "react";
import { Link, useNavigate } from "react-router";
import { useBy } from "../../components/By";
import { ApiError, api, call, ifMatch, type S } from "../../api/client";
import { useMe } from "../../api/queries";
import { Empty, ErrorNote, PageHead, Under, useProblemText } from "../../components/Bits";
import { can } from "../../components/Header";
import { Confirm, useToast } from "../../components/Layer";
import { MoreMenu, type Action } from "../../components/MoreMenu";
import { SkText, SkeletonPanel } from "../../components/Skeleton";
import { WorkTicket } from "../../components/Tickets";
import { formatTime, useT } from "../../i18n";
import { shortTime, spanOf } from "../../lib/quiet";
import { changeText, extraOf, labelsPath, over, placeOf, racksOf, subjectOf, whenOf, type Order, type Step } from "../../lib/work";
import { everywhere } from "../../lib/where";
import { opensTickets, type Kind } from "../alerts/form";
import { useDoStep } from "./DoStep";
import { Progress, StateWord } from "./List";
import { OrderForm } from "./OrderForm";
import { Preview } from "./Preview";
import { StepForm } from "./StepForm";
import { Sign } from "../../components/Signs";
import { Prose } from "../../components/Prose";
import { useTicks } from "../../components/ticks";

// useOrder is one work order with its steps.
export function useOrder(id: number) {
  return useQuery({ queryKey: ["work-order", id], queryFn: () => call(api.GET("/work-orders/{id}", { params: { path: { id } } })), enabled: id > 0 });
}

// useTrackers are the alert channels that open tickets, which a work order can have one in as well.
export function useTrackers(operator: boolean) {
  // The channels are of no place.
  const me = useMe().data;
  const list = useQuery({ queryKey: ["alert-channels"], queryFn: () => call(api.GET("/alert-channels")), enabled: operator && everywhere(me, "operator") }).data?.items ?? [];
  return list.filter((c) => c.enabled && opensTickets(c.kind as Kind));
}

// inputOf is a work order as it is saved.
const inputOf = (w: Order): S["WorkOrderInput"] => ({
  title: w.title,
  kind: w.kind,
  state: w.state,
  assignee_id: w.assignee_id,
  quiet_time_id: w.quiet_time_id,
  // The times of one that is done in a quiet time are that one's.
  starts_at: w.quiet_time_id ? undefined : (w.starts_at ?? undefined),
  ends_at: w.quiet_time_id ? undefined : (w.ends_at ?? undefined),
  ticket_url: w.ticket_url,
  notes: w.notes,
});

// Gone says the work order is not there, with the way back to the list.
export function Gone() {
  const { t } = useT();
  return (
    <Empty
      of="gone"
      title={t("work.gone")}
      action={
        <Link to="/work" className="btn">
          {t("work.to_list")}
        </Link>
      }
    />
  );
}

// useStepTicks stores the words of a step that has a box ticked, and nothing else of it.
export function useStepTicks(id: number) {
  return useTicks<Order, { step: number; text: string }>(
    ["work-order", id],
    async (now, { step, text }) => {
      const s = now.steps!.find((x) => x.id === step)!;
      const then = await call(api.PUT("/work-orders/{id}/steps/{step}/text", { params: { path: { id, step } }, body: { text }, headers: ifMatch(s.version) }));
      return { ...now, steps: now.steps!.map((x) => (x.id === step ? then : x)) };
    },
    ["work-orders"],
    (was, { step, text }) => ({ ...was, steps: was.steps?.map((x) => (x.id === step ? { ...x, text } : x)) }),
    (was, now) => ({ ...was, steps: was.steps?.map((x) => ({ ...x, version: now.steps?.find((y) => y.id === x.id)?.version ?? x.version })) }),
  );
}

export function OrderPage({ id, me }: { id: number; me: S["Me"] }) {
  const ctx = useT();
  const by = useBy();
  const { t, tz } = ctx;
  const operator = can(me, "operator");
  const go = useNavigate();
  const q = useOrder(id);
  const [editing, setEditing] = useState(false);
  const [stepping, setStepping] = useState<Step | "new" | null>(null);
  const [callingOff, setCallingOff] = useState(false);
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  const trackers = useTrackers(operator);
  const opening = useMutation({
    mutationFn: (channel_id: number) => call(api.POST("/work-orders/{id}/ticket", { params: { path: { id } }, body: { channel_id } })),
    onSuccess: (o) => toast(t("work.ticket.opened", { key: o.ticket?.key ?? "" })),
    onError: (e) => toast(problem(e), "bad"),
    onSettled: () => Promise.all(["work-orders", "work-order"].map((k) => qc.invalidateQueries({ queryKey: [k] }))),
  });
  const tick = useTicks<Order>(["work-order", id], (now) => call(api.PUT("/work-orders/{id}", { params: { path: { id } }, body: inputOf(now), headers: ifMatch(now.version) })), ["work-orders"]);
  if (q.error && !q.data) return q.error instanceof ApiError && q.error.status === 404 ? <Gone /> : <ErrorNote error={q.error} retry={() => q.refetch()} />;
  if (!q.data) return <Skeleton />;
  const w = q.data;
  const steps = w.steps ?? [];
  const open = !over(w);
  const when = whenOf(w, (a, b) => spanOf(a, b, tz), (a) => shortTime(a, tz));
  const left = steps.some((s) => !s.done_at);
  // The racks the steps still to do change, drawn beside them; with none the steps take the width.
  const drawn = racksOf(steps).length > 0;
  // What the done steps put in and connected, to be labelled next.
  const labels = labelsPath(steps);
  return (
    <>
      <PageHead
        title={
          <Under to="/work" of={t("work.title")}>
            {w.title}
          </Under>
        }
        facts={
          <>
            <StateWord state={w.state ?? "draft"} />
            <span>{t(`work.kind.${w.kind ?? "other"}`)}</span>
            <span className="mono">{when || (w.window ? t("work.in_window") : <span className="font-sans text-ink-3">{t("work.no_time")}</span>)}</span>
            {w.assignee && <span>{w.assignee}</span>}
            <WorkTicket of={w} />
          </>
        }
        actions={
          <>
            {operator && (
              <button className="btn" onClick={() => setEditing(true)}>
                <Pencil size={14} /> {t("action.edit")}
              </button>
            )}
            {labels && (
              <Link to={labels} className="btn">
                <Tag size={14} /> {t("labels.make_many")}
              </Link>
            )}
            {operator && open && left && (
              <Link to={`/work/${w.id}/steps`} className="btn btn-primary">
                <Footprints size={14} /> {t("work.go")}
              </Link>
            )}
            {/* Calling off is an action of its own, which asks: as a value of the state alone it
                was one pick in a list away from any other. */}
            {operator && open && (
              <MoreMenu
                label={t("action.more")}
                bare
                className="btn-icon"
                actions={[
                  ...(w.ticket_url ? [] : trackers.map((c) => ({ label: t("work.ticket.open_in", { name: c.name }), icon: Ticket, run: () => opening.mutate(c.id) }))),
                  { label: t("work.call_off"), icon: Ban, run: () => setCallingOff(true), danger: true, rule: !w.ticket_url && trackers.length > 0 },
                ]}
              />
            )}
          </>
        }
      />
      <div className={`grid gap-4 ${drawn ? "lg:grid-cols-[minmax(0,1fr)_400px]" : ""}`}>
        <div className="flex min-w-0 flex-col gap-4">
          {w.notes && (
            <section className="panel">
              <div className="pane-head">
                <h2>{t("work.notes")}</h2>
              </div>
              <Prose text={w.notes} onChange={operator ? (notes) => tick({ notes }) : undefined} className="px-4 pb-4 max-sm:pb-[15px] sm:px-5" />
            </section>
          )}
          <Steps order={w} operator={operator} onEdit={(s) => setStepping(s)} onAdd={() => setStepping("new")} />
          <p className="text-xs text-ink-3" title={w.created_by}>
            {t("work.made_by", { who: by(w.created_by) })}, {formatTime(ctx, w.created_at)}
          </p>
        </div>
        {/* On the page's ground, as the rack page draws its racks: a drawing is not put in a box. */}
        {drawn && (
          <section className="min-w-0 self-start" aria-labelledby="work-plan">
            {/* Its name on the line of the name of the pane beside it. */}
            <h2 id="work-plan" className="mb-3 lg:pt-4">
              {t("work.preview.title")}
            </h2>
            <Preview steps={steps} />
          </section>
        )}
      </div>
      {editing && <OrderForm order={w} onClose={() => setEditing(false)} onDeleted={() => void go("/work")} />}
      {stepping && <StepForm order={w} step={stepping === "new" ? undefined : stepping} onClose={() => setStepping(null)} />}
      {callingOff && (
        <Confirm
          title={t("work.call_off.title", { name: w.title })}
          body={t("work.call_off.body")}
          action={t("work.call_off")}
          onClose={() => setCallingOff(false)}
          onConfirm={async () => {
            // The work order as it is, with only its state changed.
            const body = { ...inputOf(w), state: "called_off" as const };
            await call(api.PUT("/work-orders/{id}", { params: { path: { id: w.id } }, body, headers: ifMatch(w.version) }));
            toast(t("work.called_off"));
            await Promise.all(["work-orders", "work-order", "calendar"].map((k) => qc.invalidateQueries({ queryKey: [k] })));
          }}
        />
      )}
    </>
  );
}

function Skeleton() {
  const { t } = useT();
  return (
    <>
      <PageHead title={<Under to="/work" of={t("work.title")} waiting />} facts={<SkText w={340} />} />
      <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_400px]">
        <SkeletonPanel lines={6} />
        <SkeletonPanel lines={10} className="max-lg:hidden" />
      </div>
    </>
  );
}

// Steps is the list of steps, each with what can be done to it.
// operator is whether the person may change the records; the steps of a work order that is over
// are planned no more, and those of one done may still be taken back.
function Steps({ order: w, operator: may, onEdit, onAdd }: { order: Order; operator: boolean; onEdit: (s: Step) => void; onAdd: () => void }) {
  const { t } = useT();
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  const steps = w.steps ?? [];
  const operator = may && !over(w);
  const [dropping, setDropping] = useState<Step | null>(null);
  // The pane's heading has the keyboard after a step is deleted: the button that had it went with
  // the step, and the keyboard was left on nothing.
  const heading = useRef<HTMLHeadingElement>(null);
  // So did that of a step marked done: the keyboard goes on to the next one still to do, or to the
  // heading when there is none.
  const doing = useDoStep(w, undefined, undefined, (s) =>
    window.setTimeout(() => {
      if (document.activeElement !== document.body) return;
      const marks = [...document.querySelectorAll<HTMLButtonElement>("button[data-mark]:not(:disabled)")];
      (marks.find((b) => Number(b.dataset.mark) >= s.seq) ?? marks[0] ?? heading.current)?.focus({ preventScroll: true });
    }, 0),
  );
  const refresh = () => Promise.all(["work-order", "work-orders", "calendar"].map((k) => qc.invalidateQueries({ queryKey: [k] })));
  // Moving a step names every step in its new order, at the version of the work order. Until the
  // order is read again the steps' menus wait: a second move sent the version before the first.
  const order = useMutation({
    mutationFn: (ids: number[]) => call(api.POST("/work-orders/{id}/steps/order", { params: { path: { id: w.id } }, body: { steps: ids }, headers: ifMatch(w.version) })),
    onError: (e) => toast(problem(e), "bad"),
    onSettled: refresh,
  });
  const shift = (i: number, by: number) => {
    const ids = steps.map((s) => s.id);
    const [moved] = ids.splice(i, 1);
    ids.splice(i + by, 0, moved!);
    order.mutate(ids);
  };
  // The steps for the cables that a device to be moved has where it is.
  const around = useMutation({
    mutationFn: (s: Step) => call(api.POST("/work-orders/{id}/steps/{step}/cables", { params: { path: { id: w.id, step: s.id } } })),
    onSuccess: (o) => toast(t("work.step.added_many", { n: (o.steps?.length ?? 0) - steps.length })),
    onError: (e) => toast(problem(e), "bad"),
    onSettled: refresh,
  });
  const tick = useStepTicks(w.id);
  const noRack = t("device.no_rack");
  // The one that comes next stands out on the line of them.
  const next = over(w) ? 0 : (steps.find((s) => !s.done_at)?.id ?? 0);
  return (
    <section className="panel" data-lit={next ? "now" : undefined}>
      <div className="pane-head">
        <h2 ref={heading} tabIndex={-1} className="outline-none">
          {t("work.steps")}
        </h2>
        <span className="text-ink-2">
          <Progress done={w.steps_done} n={w.step_count} />
        </span>
        {operator && (
          <button className="btn btn-sm ml-auto" onClick={onAdd}>
            <Plus size={14} /> {t("work.add_step")}
          </button>
        )}
      </div>
      {steps.length === 0 ? (
        <p className="px-4 pb-4 text-ink-2 sm:px-5">{t("work.through.empty")}</p>
      ) : (
        // A table, as the lists are: its rows run to the pane's edges, each with its line under it.
        <table className="table border-t border-line-soft">
          <tbody>
          {steps.map((s, i) => {
            const actions: Action[] = [];
            if (operator && !s.done_at) {
              actions.push({ label: t("action.edit"), icon: Pencil, run: () => onEdit(s) });
              if (i > 0) actions.push({ label: t("work.step.up", { n: s.seq }), icon: ArrowUp, run: () => shift(i, -1) });
              if (i < steps.length - 1) actions.push({ label: t("work.step.down", { n: s.seq }), icon: ArrowDown, run: () => shift(i, 1) });
              if (looseOf(s).length > 0) actions.push({ label: t("work.step.with_cables"), icon: Cable, run: () => around.mutate(s) });
              actions.push({ label: t("action.delete"), icon: Trash2, run: () => setDropping(s), danger: true, rule: true });
            }
            // A done step is taken back while the server can, also once the work order is done;
            // the steps of one called off stay as they are.
            if (may && s.done_at && s.undoable && w.state !== "called_off") actions.push({ label: t("work.step.undo"), icon: Undo2, run: () => void doing.undo(s) });
            const mark = operator && !s.done_at;
            const buttons = mark || actions.length > 0;
            return (
              <tr key={s.id}>
                {/* The number, the step and its buttons all start at the top: a step may take
                    several lines, and its number stands beside its first. */}
                <td className="steps w-[58px] align-top">
                  <span className={`step-stop ${s.done_at ? "step-done" : s.id === next ? "step-next" : ""}`}>
                    {s.done_at ? <Check size={12} strokeWidth={2.5} aria-label={String(s.seq)} /> : s.seq}
                  </span>
                </td>
                {/* A step with no buttons takes their cell too: on a phone its words wrapped early
                    beside an empty column. A long name or place breaks rather than push the table
                    past the pane's edge. */}
                <td colSpan={buttons ? 1 : 2} className={`py-2.5 align-top !whitespace-normal [overflow-wrap:anywhere]`}>
                  <StepBody step={s} noRack={noRack} onTick={operator ? (text) => tick({ step: s.id, text }) : undefined} />
                </td>
                {buttons && (
                  <td className="w-[1%] pt-[7px] pb-1.5 align-top">
                    {/* At least 10 px between the two buttons' edges, as between any two lines side by side. */}
                    <span className="flex items-center justify-end gap-2.5">
                      {mark && (
                        <button className="btn btn-sm" data-mark={s.seq} disabled={doing.busy !== null || s.waits_for.length > 0} onClick={() => doing.run(s)} aria-label={t("work.step.mark_what", { n: s.seq })}>
                          <Check size={14} /> {t("work.step.mark")}
                        </button>
                      )}
                      {actions.length > 0 && <MoreMenu label={t("work.step.more", { n: s.seq })} actions={actions} bare className="btn-sm btn-icon" disabled={order.isPending || around.isPending || doing.busy !== null} />}
                    </span>
                  </td>
                )}
              </tr>
            );
          })}
          </tbody>
        </table>
      )}
      {doing.dialogs}
      {dropping && (
        <Confirm
          title={t("work.step.delete_title", { n: dropping.seq })}
          body={subjectOf(dropping)}
          action={t("action.delete")}
          onClose={() => setDropping(null)}
          onConfirm={async () => {
            await call(api.DELETE("/work-orders/{id}/steps/{step}", { params: { path: { id: w.id, step: dropping.id } }, headers: ifMatch(dropping.version) }));
            toast(t("work.step.deleted", { n: dropping.seq }));
            await refresh();
            // Once the dialog is gone: it gives the keyboard back to the button that opened it,
            // which went with the step.
            window.setTimeout(() => heading.current?.focus({ preventScroll: true }), 0);
          }}
        />
      )}
    </section>
  );
}

// looseOf are the cables a device to be moved has where it is that no step takes out before it.
const looseOf = (s: Step) => s.plugged.filter((p) => !p.step_id);

// StepBody is what a step does, in a line or two: the device or cable, where it stands and goes,
// the words that go with it, what changed since it was planned, and who did it.
// onTick is for whoever may tick the boxes of its words, which is while it is not done.
export function StepBody({ step: s, noRack, large, onTick }: { step: Step; noRack: string; large?: boolean; onTick?: (text: string) => void }) {
  const ctx = useT();
  const by = useBy();
  const { t } = ctx;
  const from = placeOf(s.from);
  const to = placeOf(s.to);
  const extra = extraOf(t, s);
  return (
    <div className={`min-w-0 ${s.done_at ? "text-ink-2" : ""}`}>
      <div className={`flex flex-wrap items-baseline gap-x-2 ${large ? "text-md" : ""}`}>
        {/* On the line of the words after it: the sign stands by itself in the middle of that. */}
        <span className="flex items-baseline gap-2 text-ink-3">
          <Sign of="step" kind={s.kind} className="self-center" />
          {t(`work.step.short.${s.kind}`)}
        </span>
        {s.kind === "note" ? (
          <Prose text={s.text ?? ""} onChange={s.done_at ? undefined : onTick} className="w-full" />
        ) : s.device_id && (s.kind !== "install" || s.done_at) ? (
          <Link to={`/devices/${s.device_id}`} className="font-medium hover:underline">
            {s.subject}
          </Link>
        ) : (
          <span className="font-medium">{s.subject}</span>
        )}
        {extra && <span className="text-ink-2">{extra}</span>}
      </div>
      {(s.kind === "move" || s.kind === "remove" || s.kind === "install") && (from || to || s.kind === "remove") && (
        <div className={`mono mt-0.5 flex flex-wrap items-center gap-x-2 ${large ? "text-md" : "text-ink-2"}`}>
          {s.kind !== "install" && <span>{from || <span className="font-sans text-ink-3">{noRack}</span>}</span>}
          {s.kind !== "remove" && to && (
            <>
              {s.kind !== "install" && <ArrowRight size={14} className="text-ink-3" aria-hidden="true" />}
              <span className="font-medium text-ink">{to}</span>
              {s.to?.face === "rear" && <span className="font-sans text-ink-3">{t("rack.rear")}</span>}
            </>
          )}
        </div>
      )}
      {s.kind !== "note" && s.text && <Prose text={s.text} onChange={s.done_at ? undefined : onTick} className="mt-1 text-ink-2" />}
      {/* Planned so for a moved server where the new rack has no free outlet: whoever is at the rack
          picks one, and the step then says which. */}
      {s.kind === "connect" && !s.done_at && s.cable?.kind === "power" && !s.cable.b && <p className="mt-1 text-ink-2">{t("work.step.open_end")}</p>}
      {/* What is plugged in where the device is, unless steps take it out: it stays there when the
          device goes. */}
      {looseOf(s).length > 0 && (
        <p className="mt-1 text-ink-2 [overflow-wrap:anywhere]">
          {t("work.step.plugged", { n: looseOf(s).length })}
          {": "}
          {looseOf(s)
            .map((p) => p.to || `${p.port} ${t("cables.open_end")}`)
            .join(", ")}
        </p>
      )}
      {s.waits_for.map((x) => (
        <p key={x.id} className="mt-1 text-ink-2">
          {t("work.step.waits", { n: x.seq, name: x.name })}
        </p>
      ))}
      {!s.done_at && s.changes.length > 0 && (
        <div className="mt-1.5">
          {/* Its words wrap in a narrow cell rather than push the table past its pane. */}
          <span className="tag tag-warn !h-auto max-w-full !whitespace-normal">{t("work.step.changed")}</span>
          <ul className="mt-1 flex flex-col gap-0.5 text-ink-2">
            {s.changes.map((c, i) => (
              <li key={i}>{changeText(t, c, s, noRack)}</li>
            ))}
          </ul>
        </div>
      )}
      {s.done_at && (
        <p className="mt-0.5 flex items-center gap-2 text-xs text-ink-3" title={s.done_by}>
          <span className="dot dot-ok !h-[6px] !w-[6px]" />
          {t("work.step.done_by", { when: formatTime(ctx, s.done_at), who: by(s.done_by) })}
        </p>
      )}
    </div>
  );
}
