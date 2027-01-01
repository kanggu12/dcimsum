// One return: how far it is, with the next step written down right under it, what goes back, and beside that who it goes to
// and what people wrote about it.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, FileText, Pencil, Trash2 } from "lucide-react";
import { useEffect, useRef, useState, type ReactNode, type RefObject } from "react";
import { Link, useNavigate } from "react-router";
import { ask } from "../../api/ask";
import { ApiError, api, call, ifMatch, type S } from "../../api/client";
import { Dash, Empty, ErrorNote, PageHead, Under, useProblemText } from "../../components/Bits";
import { By } from "../../components/By";
import { DateField, useThisDay } from "../../components/Calendar";
import { Copyable } from "../../components/Copyable";
import { useFieldText } from "../../components/EditSheet";
import { Combo, Field, Toggle } from "../../components/Fields";
import { can } from "../../components/Header";
import { Confirm, useToast } from "../../components/Layer";
import { Sign } from "../../components/Signs";
import { SkText, SkeletonPanel } from "../../components/Skeleton";
import { Write } from "../../components/Write";
import { Prose } from "../../components/Prose";
import { useTicks } from "../../components/ticks";
import { formatTime, useT } from "../../i18n";
import { dueText } from "../../lib/due";
import { dayOf, endOf, modelOf, outcomes, partName, stageName, stepName, stepsOf, type Item, type Kind, type Rma, type StepName } from "../../lib/rma";
import { useSending } from "../../lib/sending";
import { mayAt } from "../../lib/where";
import { inputOf, RmaForm, touched } from "./Form";
import { Statement } from "./Statement";

export function Gone() {
  const { t } = useT();
  return (
    <Empty
      of="gone"
      title={t("rma.gone")}
      action={
        <Link to="/rma" className="btn">
          {t("rma.to_list")}
        </Link>
      }
    />
  );
}

export function RmaPage({ id, me }: { id: number; me: S["Me"] }) {
  const { t } = useT();
  const go = useNavigate();
  const toast = useToast();
  const qc = useQueryClient();
  const q = useQuery(ask.rma(id));
  const [open, setOpen] = useState<"" | "edit" | "sheet" | "delete">("");
  // A step was just written down: the keyboard goes on with the next one.
  const goesOn = useRef(false);
  const tick = useTicks<Rma>(ask.rma(id).queryKey, (now) => call(api.PUT("/rmas/{id}", { params: { path: { id } }, body: inputOf(now), headers: ifMatch(now.version) })), touched);
  if (q.error && !q.data) return q.error instanceof ApiError && q.error.status === 404 ? <Gone /> : <ErrorNote error={q.error} retry={() => q.refetch()} />;
  if (!q.data)
    return (
      <>
        <PageHead title={<Under to="/rma" of={t("rma.title")} waiting />} facts={<SkText w={300} />} />
        <SkeletonPanel lines={3} className="mb-4" />
        <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_380px]">
          <SkeletonPanel lines={7} />
          <SkeletonPanel lines={8} className="max-lg:hidden" />
        </div>
      </>
    );
  const r = q.data;
  const kind = r.kind as Kind;
  // Whoever may change it where all its things are.
  const may = can(me, "operator") && r.items.every((i) => mayAt(me, "operator", { room_id: i.room_id, team: i.team_id ? { id: i.team_id } : null }));
  return (
    <>
      <PageHead
        title={
          <Under to="/rma" of={t("rma.title")}>
            {r.name}
          </Under>
        }
        facts={
          <>
            <span>{r.stage === "closed" && r.outcome ? t(`rma.outcome.${r.outcome}`) : stageName(t, kind, r.stage)}</span>
            <span>{t(`rma.kind.${kind}`)}</span>
            {r.by && <By of={r.by} />}
          </>
        }
        actions={
          <>
            {may && (
              <button className="btn" onClick={() => setOpen("edit")}>
                <Pencil size={14} /> {t("action.edit")}
              </button>
            )}
            {/* Until it was asked for, the statement is what is done next. */}
            <button className={`btn ${r.stage === "draft" ? "btn-primary" : ""}`} onClick={() => setOpen("sheet")}>
              <FileText size={14} /> {t("rma.statement")}
            </button>
          </>
        }
      />
      <Steps key={`${r.version}`} rma={r} may={may} goesOn={goesOn} />
      {/* The notes stand under the things, where there is room, and beside the vendor on a wide window. */}
      <div className="grid items-start gap-4 lg:grid-cols-[minmax(0,1fr)_380px] lg:grid-rows-[auto_1fr] min-[1600px]:grid-cols-[minmax(0,1fr)_360px_360px]">
        <section className="panel">
          <div className="pane-head">
            <h2>{t("rma.items")}</h2>
            {r.items.length > 1 && <span className="text-ink-3">{r.items.length}</span>}
          </div>
          {r.items.map((it, i) => (
            <Thing key={i} it={it} closed={r.stage === "closed"} />
          ))}
        </section>
        <section className="panel lg:row-span-2 min-[1600px]:row-span-1">
          <div className="pane-head">
            <h2>{r.vendor}</h2>
          </div>
          <Pairs
            of={[
              [t("rma.field.number"), r.rma_number && <Copyable className="mono" text={r.rma_number} />],
              [t("rma.field.case"), r.case_number && <Copyable className="mono" text={r.case_number} />],
              [t("rma.field.contract"), r.contract],
              [t("rma.field.vendor_contact"), r.vendor_contact],
              [t("rma.field.contact"), r.contact],
              [t("rma.field.ship_to"), r.ship_to],
              [t("rma.field.return_to"), r.return_to],
              [t("rma.field.received_tracking"), r.received_tracking && <Copyable text={r.received_tracking}>{carried(r.received_carrier, r.received_tracking)}</Copyable>],
              [t("rma.field.sent_tracking"), r.sent_tracking && <Copyable text={r.sent_tracking}>{carried(r.sent_carrier, r.sent_tracking)}</Copyable>],
              [t("rma.field.note"), r.note && <Prose text={r.note} onChange={may ? (note) => tick({ note }) : undefined} />],
            ]}
          />
        </section>
        <Notes rma={r} may={may} />
      </div>
      {open === "edit" && <RmaForm me={me} rma={r} onClose={() => setOpen("")} onDone={() => {}} onDeleting={() => setOpen("delete")} />}
      {open === "sheet" && <Statement rma={r} onClose={() => setOpen("")} />}
      {open === "delete" && (
        <Confirm
          title={t("rma.delete.title", { name: r.name })}
          body={t("rma.delete.body")}
          action={t("action.delete")}
          onClose={() => setOpen("")}
          onConfirm={async () => {
            await call(api.DELETE("/rmas/{id}", { params: { path: { id: r.id } }, headers: ifMatch(r.version) }));
            toast(t("rma.deleted", { name: r.name }));
            void go("/rma");
            for (const k of touched) void qc.invalidateQueries({ queryKey: [k] });
          }}
        />
      )}
    </>
  );
}

const carried = (by: string | undefined, number: string): ReactNode => (
  <>
    {by && <>{by} </>}
    <span className="mono">{number}</span>
  </>
);

// Pairs are the lines of a pane, without those that have nothing to say.
function Pairs({ of }: { of: [string, ReactNode][] }) {
  return (
    <dl className="grid grid-cols-[minmax(84px,auto)_minmax(0,1fr)] gap-x-4 gap-y-2 px-4 pb-4 sm:px-5">
      {of
        .filter(([, v]) => v)
        .map(([k, v]) => (
          <div key={k} className="contents">
            <dt className="text-ink-3">{k}</dt>
            <dd className="[overflow-wrap:anywhere] whitespace-pre-line">{v}</dd>
          </div>
        ))}
    </dl>
  );
}

// Thing is one of what goes back: what it is, what is wrong with it, and whether collection sees the new one already.
function Thing({ it, closed }: { it: Item; closed: boolean }) {
  const { t } = useT();
  const name = (
    <>
      {it.device_name || t("rma.no_device")}
      {it.part !== "device" && <span className="font-normal text-ink-2"> {partName(t, it)}</span>}
    </>
  );
  return (
    <div className="flex gap-3 border-t border-line-soft px-4 py-4 sm:px-5">
      <Sign of="part" kind={it.part ?? "other"} size={18} className="mt-px" />
      <div className="flex min-w-0 flex-1 flex-col gap-3">
        <div>
          <div className="flex flex-wrap items-baseline gap-x-3">
            {it.device_id ? (
              <Link to={`/devices/${it.device_id}`} className="font-medium hover:underline">
                {name}
              </Link>
            ) : (
              <span className="font-medium">{name}</span>
            )}
            <span className="text-ink-3">{it.place}</span>
          </div>
          {it.fault && <Prose text={it.fault} className="mt-1 text-ink-2" />}
        </div>
        <dl className="grid grid-cols-[repeat(auto-fill,minmax(130px,1fr))] gap-x-6 gap-y-3">
          {(
            [
              [t("device.model"), modelOf(it.part === "device" ? { model: it.device_model } : it)],
              [t("device.serial"), (it.part === "device" ? it.device_serial : it.serial) && <Copyable className="mono" text={(it.part === "device" ? it.device_serial : it.serial)!} />],
              [t("spares.col.number"), it.part_number && <Copyable className="mono" text={it.part_number} />],
              [t("rma.field.firmware"), it.firmware && <span className="mono">{it.firmware}</span>],
              [t("devices.col.warranty"), it.warranty_ends && <span className="mono">{it.warranty_ends}</span>],
              [t("rma.field.new_serial"), it.new_serial && <Copyable className="mono" text={it.new_serial} />],
              [t("rma.found"), !closed && it.found && t(`rma.found.${it.found}`)],
            ] as [string, ReactNode][]
          )
            .filter(([, v]) => v)
            .map(([k, v]) => (
              <div key={k} className="min-w-0">
                <dt className="text-xs text-ink-3">{k}</dt>
                <dd className="[overflow-wrap:anywhere]">{v}</dd>
              </div>
            ))}
        </dl>
        {it.evidence && <pre className="mono max-h-[220px] overflow-auto border-l-2 border-line-2 pl-3 text-xs whitespace-pre-wrap text-ink-2 [overflow-wrap:anywhere]">{it.evidence}</pre>}
      </div>
    </div>
  );
}

// Steps are the days of a return on one line. The one that comes next is written down in the line under them, with what is
// known from then on; one further on is picked when a step was passed over.
function Steps({ rma: r, may, goesOn }: { rma: Rma; may: boolean; goesOn: RefObject<boolean> }) {
  const { t } = useT();
  const today = useThisDay();
  const kind = r.kind as Kind;
  const steps = stepsOf[kind];
  const at = steps.indexOf(r.stage as StepName);
  const [picked, setPicked] = useState<StepName | "">("");
  const step = (picked || r.next) as StepName | "";
  const under = (s: StepName): ReactNode => {
    const day = dayOf(r, s);
    if (day) return <span className="mono text-ink-2">{day}</span>;
    if (s === "sent" && kind === "advance" && r.return_due)
      return (
        <span className={r.late ? "text-bad" : "text-ink-2"}>
          <span className="mono">{r.return_due}</span> {dueText(t, today, r.return_due)}
        </span>
      );
    return steps.indexOf(s) < at ? <Dash /> : null;
  };
  return (
    <section className="panel mb-4" data-lit={step ? "now" : undefined} aria-label={t("rma.col.stage")}>
      <ol className="rma-steps px-4 pt-4 pb-4 sm:px-5 sm:pt-[26px]" style={{ "--n": steps.length } as React.CSSProperties}>
        {steps.map((s, i) => {
          const done = i <= at;
          const open = may && !done;
          const body = (
            <>
              <span className={`step-stop ${done ? "step-done" : s === step ? "step-next" : ""}`}>{done ? <Check size={12} strokeWidth={2.5} aria-label={String(i + 1)} /> : i + 1}</span>
              <span className="min-w-0">
                <span className={`block ${s === step ? "font-semibold" : done ? "" : "text-ink-3"}`}>{stepName(t, kind, s)}</span>
                <span className="block min-h-[18px] text-xs">{under(s)}</span>
              </span>
            </>
          );
          return (
            <li key={s} data-done={i < at || undefined}>
              {open ? (
                <button type="button" aria-pressed={s === step} onClick={() => setPicked(s)}>
                  {body}
                </button>
              ) : (
                <div>{body}</div>
              )}
            </li>
          );
        })}
      </ol>
      {may && step && <Record key={step} rma={r} step={step} today={today} goesOn={goesOn} />}
    </section>
  );
}

// Record writes down one step, with what it brings.
function Record({ rma: r, step, today, goesOn }: { rma: Rma; step: StepName; today: string; goesOn: RefObject<boolean> }) {
  const { t } = useT();
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  const kind = r.kind as Kind;
  const [f, setF] = useState<S["RMAStep"]>({ step, on: today });
  const [serials, setSerials] = useState<string[]>(r.items.map((i) => i.new_serial ?? ""));
  // One goes back into stock for each that was taken out, and once.
  const spares = r.items.some((i) => i.spare_id && i.spare_moved !== "put");
  const [put, setPut] = useState(r.items.some((i) => i.spare_moved === "taken"));
  const form = useRef<HTMLFormElement>(null);
  useEffect(() => {
    if (!goesOn.current) return;
    goesOn.current = false;
    form.current?.querySelector("input")?.focus({ preventScroll: true });
  }, [goesOn]);
  const set = (change: Partial<S["RMAStep"]>) => setF((x) => ({ ...x, ...change }));
  const save = useMutation({
    mutationFn: () => call(api.POST("/rmas/{id}/steps", { params: { path: { id: r.id } }, headers: ifMatch(r.version), body: { ...f, ...(step === "received" ? { new_serials: serials, put_spares: spares && put } : {}) } })),
    onSuccess: (now) => {
      goesOn.current = !!now.next;
      toast(t("rma.recorded", { step: stageName(t, kind, now.stage) }));
    },
    // A day that cannot be is said at its field.
    onError: (e) => (e instanceof ApiError && e.problem.fields?.length ? undefined : toast(problem(e), "bad")),
    onSettled: () => Promise.all(touched.map((k) => qc.invalidateQueries({ queryKey: [k] }))),
  });
  const { fe } = useFieldText(save.error instanceof ApiError ? save.error : null);
  const typed = (k: "case_number" | "rma_number" | "carrier" | "tracking", label: string, mono = false, was = "") => (
    <Field key={k} label={label} optional className="min-w-[150px] flex-1 sm:max-w-[240px]">
      {(id) => <input id={id} className={`field ${mono ? "mono" : ""}`} spellCheck={false} autoComplete="off" value={f[k] ?? was} onChange={(e) => set({ [k]: e.target.value })} />}
    </Field>
  );
  return (
    <form
      ref={form}
      className="flex flex-wrap items-end gap-x-4 gap-y-3 border-t border-line-soft px-4 pt-3.5 pb-4 sm:px-5"
      onSubmit={(e) => {
        e.preventDefault();
        save.mutate();
      }}
    >
      <Field label={t("rma.day_of", { step: stepName(t, kind, step) })} error={fe(`${step}_on`)} className="w-[170px] max-sm:w-full">
        {(id) => <DateField id={id} value={f.on ?? ""} onChange={(on) => set({ on })} invalid={!!fe(`${step}_on`)} />}
      </Field>
      {(step === "requested" || step === "approved") && typed("case_number", t("rma.field.case"), true, r.case_number)}
      {step === "approved" && typed("rma_number", t("rma.field.number"), true, r.rma_number)}
      {kind === "advance" && (step === "approved" || step === "received") && (
        <Field label={t("rma.field.return_due")} optional error={fe("return_due")} className="w-[170px] max-sm:w-full">
          {(id) => <DateField id={id} value={f.return_due ?? r.return_due ?? ""} onChange={(return_due) => set({ return_due })} invalid={!!fe("return_due")} />}
        </Field>
      )}
      {((step === "approved" && kind === "advance") || step === "sent" || (step === "received" && kind === "repair")) && (
        <>
          {typed("carrier", t("rma.field.carrier"), false, step === "sent" ? r.sent_carrier : r.received_carrier)}
          {typed("tracking", t(step === "sent" ? "rma.field.sent_tracking" : "rma.field.received_tracking"), true, step === "sent" ? r.sent_tracking : r.received_tracking)}
        </>
      )}
      {step === "received" &&
        r.items.map((it, i) => (
          <Field key={i} label={r.items.length > 1 ? `${t("rma.field.new_serial")} ${[it.device_name, partName(t, it)].filter(Boolean).join(" ")}` : t("rma.field.new_serial")} optional className="min-w-[180px] flex-1 sm:max-w-[320px]">
            {(id) => <input id={id} className="field mono" spellCheck={false} autoComplete="off" value={serials[i] ?? ""} onChange={(e) => setSerials((x) => x.map((v, n) => (n === i ? e.target.value : v)))} />}
          </Field>
        ))}
      {step === "closed" && (
        <Field label={t("rma.field.outcome")} className="w-[170px] max-sm:w-full">
          {(id) => <Combo id={id} value={(f.outcome || endOf(kind)) as string} onChange={(v) => set({ outcome: v as S["RMAStep"]["outcome"] })} options={outcomes.map((o) => ({ value: o as string, label: t(`rma.outcome.${o}`), text: t(`rma.outcome.${o}`) }))} />}
        </Field>
      )}
      {step === "received" && spares && (
        <span className="flex h-[var(--field-h,32px)] items-center">
          <Toggle checked={put} onChange={setPut} label={t("rma.spare.put")} />
        </span>
      )}
      <button type="submit" className="btn btn-primary ml-auto max-sm:w-full" disabled={save.isPending || !f.on}>
        <Check size={14} /> {t("rma.record")}
      </button>
    </form>
  );
}

// Notes are what people wrote down about it: a call with the vendor, what was agreed.
function Notes({ rma: r, may }: { rma: Rma; may: boolean }) {
  const ctx = useT();
  const { t } = ctx;
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  const [text, setText] = useState("");
  const sending = useSending();
  const settled = {
    onError: (e: unknown) => toast(problem(e), "bad"),
    onSettled: () => qc.invalidateQueries({ queryKey: ["rma", r.id] }),
  };
  const add = useMutation({ mutationFn: () => call(api.POST("/rmas/{id}/notes", { params: { path: { id: r.id } }, body: { text: text.trim() } })), onSuccess: () => setText(""), ...settled });
  const drop = useMutation({ mutationFn: (note: number) => call(api.DELETE("/rmas/{id}/notes/{note}", { params: { path: { id: r.id, note } } })), ...settled });
  const notes = r.notes ?? [];
  if (!may && notes.length === 0) return null;
  return (
    <section className="panel">
      <div className="pane-head">
        <h2>{t("rma.notes")}</h2>
      </div>
      {may && (
        <form
          className="flex flex-col gap-2.5 px-4 pb-4 sm:px-5"
          onSubmit={(e) => {
            e.preventDefault();
            add.mutate();
          }}
        >
          <Write rows={2} label={t("rma.note.new")} placeholder={t("rma.note.new")} value={text} onChange={setText} />
          <button type="submit" className="btn btn-sm self-end" disabled={!text.trim() || add.isPending || sending}>
            {t("rma.note.add")}
          </button>
        </form>
      )}
      {[...notes].reverse().map((n) => (
        <div key={n.id} className="group flex items-start gap-3 border-t border-line-soft px-4 py-3 sm:px-5">
          <div className="min-w-0 flex-1">
            <Prose text={n.text} />
            <p className="mt-0.5 text-xs text-ink-3">
              <By of={n.actor} />, {formatTime(ctx, n.at)}
            </p>
          </div>
          {may && (
            <button className="btn btn-quiet btn-sm btn-icon -mr-1.5" disabled={drop.isPending} aria-label={t("rma.note.delete")} onClick={() => drop.mutate(n.id)}>
              <Trash2 size={14} />
            </button>
          )}
        </div>
      ))}
    </section>
  );
}
