// One report: how long it went on and what it was of, with the issues over their time, and under that what people wrote
// beside what was recorded. What is written is changed where it stands, with the timeline in sight. The first part that
// says nothing yet is what comes next.
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowRight, Check, CornerDownRight, FileText, Pencil, Plus, Undo2 } from "lucide-react";
import { useState, type ReactNode } from "react";
import { Link, useNavigate } from "react-router";
import { ask } from "../../api/ask";
import { ApiError, api, call, ifMatch, type S } from "../../api/client";
import { Empty, ErrorNote, PageHead, Under } from "../../components/Bits";
import { By } from "../../components/By";
import { useSave } from "../../components/EditSheet";
import { Flag } from "../../components/Emphasis";
import { Confirm, Dialog, useEscape, useToast } from "../../components/Layer";
import { MoreMenu } from "../../components/MoreMenu";
import { SkText, SkeletonPanel } from "../../components/Skeleton";
import { useUnsaved } from "../../components/Unsaved";
import { Write } from "../../components/Write";
import { Prose } from "../../components/Prose";
import { useTicks } from "../../components/ticks";
import { formatTime, useT } from "../../i18n";
import { duration } from "../../lib/facts";
import { byRole, counted, inputOf, isEmpty, nextPart, ofWhat, type In, type Part, type Rca, type State } from "../../lib/rca";
import { firstLine } from "../../lib/markdown";
import { Actions } from "./ActionList";
import { CauseKind, mayWrite, SeverityMark, touched, useWrite } from "./bits";
import { CauseSheet } from "./CauseSheet";
import { RcaForm } from "./Form";
import { Lanes } from "./Lanes";
import { RcaPaper } from "./Paper";
import { Timeline } from "./Timeline";

export function Gone() {
  const { t } = useT();
  return (
    <Empty
      of="gone"
      title={t("rca.gone")}
      action={
        <Link to="/rca" className="btn">
          {t("rca.to_list")}
        </Link>
      }
    />
  );
}

// What a report becomes next, and how it goes back.
const next: Partial<Record<State, State>> = { draft: "review", review: "done" };
const back: Partial<Record<State, State>> = { review: "draft", done: "review" };

export function RcaPage({ id, me }: { id: number; me: S["Me"] }) {
  const ctx = useT();
  const { t } = ctx;
  const go = useNavigate();
  const toast = useToast();
  const qc = useQueryClient();
  const q = useQuery(ask.rca(id));
  const [open, setOpen] = useState<"" | "edit" | "paper" | "delete">("");
  // The line of the timeline that a bar of the picture led to, and the time under the pointer.
  const [mark, setMark] = useState<number | null>(null);
  const [at, setAt] = useState<number | null>(null);
  if (q.error && !q.data) return q.error instanceof ApiError && q.error.status === 404 ? <Gone /> : <ErrorNote error={q.error} retry={() => q.refetch()} />;
  if (!q.data)
    return (
      <>
        <PageHead title={<Under to="/rca" of={t("rca.title")} waiting />} facts={<SkText w={300} />} />
        <SkeletonPanel lines={5} className="mb-4" />
        <div className="grid gap-4 lg:grid-cols-2">
          <SkeletonPanel lines={9} />
          <SkeletonPanel lines={9} className="max-lg:hidden" />
        </div>
      </>
    );
  const r = q.data;
  const may = mayWrite(me, r);
  return (
    <>
      <PageHead
        title={
          <Under to="/rca" of={t("rca.title")}>
            {r.title}
          </Under>
        }
        facts={
          <>
            <span className={r.state === "done" ? "" : "font-medium text-ink"}>{t(`rca.state.${r.state}`)}</span>
            <SeverityMark of={r.severity} settled={r.state === "done"} />
            {r.numbers.late > 0 && <Flag level="bad" of="rca.late" with={{ n: r.numbers.late }} />}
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
            <button className={`btn ${r.state === "done" ? "btn-primary" : ""}`} onClick={() => setOpen("paper")}>
              <FileText size={14} /> {t("rca.paper")}
            </button>
            {may && <Move rca={r} />}
          </>
        }
      />
      <section className="panel mb-4">
        <Figures rca={r} />
        {(r.issues?.length ?? 0) > 0 && (
          <div className="border-t border-line-soft px-4 pt-3.5 pb-3 sm:px-5">
            <Lanes rca={r} at={at} onEntry={setMark} />
          </div>
        )}
      </section>
      <div className="grid gap-4 lg:grid-cols-2">
        <Written rca={r} me={me} may={may} />
        <div className="flex min-w-0 flex-col gap-4 [&>:first-child]:grow">
          <Timeline rca={r} may={may} mark={mark} onAt={setAt} onMark={setMark} />
          <Related rca={r} />
        </div>
      </div>
      {open === "edit" && <RcaForm me={me} rca={r} onClose={() => setOpen("")} onDone={() => {}} onDeleting={() => setOpen("delete")} />}
      {open === "paper" && <RcaPaper rca={r} onClose={() => setOpen("")} />}
      {open === "delete" && (
        <Confirm
          title={t("rca.delete.title")}
          body={t("rca.delete.body", { name: r.title })}
          action={t("action.delete")}
          onClose={() => setOpen("")}
          onConfirm={async () => {
            await call(api.DELETE("/rcas/{id}", { params: { path: { id: r.id } }, headers: ifMatch(r.version) }));
            toast(t("rca.deleted", { name: r.title }));
            void go("/rca");
            for (const k of touched) void qc.invalidateQueries({ queryKey: [k] });
          }}
        />
      )}
    </>
  );
}

// Move takes a report on: from writing to those who read it, and from them to done. The way back is behind a menu. It is the
// button of the page once every part says something.
function Move({ rca: r }: { rca: Rca }) {
  const { t } = useT();
  const toast = useToast();
  const write = useWrite(r, (now) => toast(t(`rca.moved.${now.state}`)));
  const to = next[r.state];
  const from = back[r.state];
  const move = (state: State) => write.mutate((x) => ({ ...x, state }));
  return (
    <>
      {to && (
        <button className={`btn ${nextPart(r) ? "" : "btn-primary"}`} disabled={write.isPending} onClick={() => move(to)}>
          {to === "done" ? <Check size={14} /> : <ArrowRight size={14} />} {t(`rca.next.${r.state}`)}
        </button>
      )}
      {from && <MoreMenu label={t("rca.entry.more", { what: r.title })} bare className="btn-icon" disabled={write.isPending} actions={[{ label: t(`rca.back.${r.state}`), icon: Undo2, run: () => move(from) }]} />}
    </>
  );
}

// Figures are what it comes to: how long it went on first.
function Figures({ rca: r }: { rca: Rca }) {
  const ctx = useT();
  const { t, locale } = ctx;
  const n = r.numbers;
  const total = r.actions?.length ?? 0;
  const list: { key: string; label: string; value: ReactNode; sub?: ReactNode; title?: string; bad?: boolean }[] = [
    {
      key: "lasted",
      label: t(r.ended_at ? "rca.lasted" : "rca.lasting"),
      value: duration(locale, n.lasted_s),
      bad: !r.ended_at,
      sub: (
        <>
          {formatTime(ctx, r.started_at)} ~ {r.ended_at ? formatTime(ctx, r.ended_at) : <span className="text-bad">{t("rca.not_over")}</span>}
        </>
      ),
    },
    { key: "noticed", label: t("rca.noticed_after"), value: n.noticed_s != null && duration(locale, n.noticed_s), sub: r.noticed_at && formatTime(ctx, r.noticed_at) },
    { key: "down", label: t("rca.down"), value: n.down_s > 0 && duration(locale, n.down_s), title: t("rca.down.hint") },
    { key: "of", label: t("rca.of"), value: counted(t, n), sub: ofWhat(t, r), title: (r.things ?? []).map((x) => x.name || x.place).join(", ") },
    { key: "actions", label: t("rca.actions"), value: total > 0 && `${total - n.open} / ${total}`, sub: n.late > 0 && <span className="text-bad">{t("rca.an.late", { n: n.late })}</span> },
  ];
  return (
    <dl className="grid grid-cols-2 gap-x-5 gap-y-4 px-4 pt-4 pb-3.5 sm:grid-cols-3 sm:px-5 xl:grid-cols-[1.4fr_repeat(4,minmax(0,1fr))]">
      {list.map((f, i) => (
        <div key={f.key} data-figure={f.key} className={`min-w-0 ${i === 0 ? "max-sm:col-span-2" : ""}`} title={f.title}>
          <dt className="text-ink-2">{f.label}</dt>
          <dd>
            <span className={`readout flex h-9 items-baseline pt-1 text-[19px] leading-8 min-[400px]:text-[22px] whitespace-nowrap ${i === 0 ? "readout-lead" : ""} ${f.bad ? "text-[var(--bad)]" : ""}`}>
              {f.value ? <span>{f.value}</span> : <span className="font-sans text-[13px] font-normal text-ink-3">-</span>}
            </span>
            <span className="block min-h-[18px] truncate text-xs leading-[18px] text-ink-3">{f.sub}</span>
          </dd>
        </div>
      ))}
    </dl>
  );
}

// Written is what people say of it, part by part.
function Written({ rca: r, me, may }: { rca: Rca; me: S["Me"]; may: boolean }) {
  const { t } = useT();
  const [cause, setCause] = useState<number | "new" | null>(null);
  const todo = may ? nextPart(r) : undefined;
  return (
    <section className="panel flex min-w-0 flex-col" aria-label={t("rca.report")}>
      <TextPart key="summary" rca={r} part="summary" may={may} now={todo === "summary"} />
      <TextPart key="impact" rca={r} part="impact" may={may} now={todo === "impact"} />
      <PartBox
        part="causes"
        now={todo === "causes"}
        empty={isEmpty(r, "causes")}
        action={may && { label: t("rca.cause.add"), icon: Plus, run: () => setCause("new") }}
      >
        <ol className="flex flex-col gap-4">
          {byRole(r.causes).map(({ cause: c, at }) => (
            <li key={at} className="group flex items-start gap-3">
              <div className="min-w-0 flex-1">
                <div className="mb-1 flex flex-wrap items-center gap-x-4 gap-y-1">
                  <span className={c.role === "root" ? "font-semibold" : "text-ink-2"}>{t(`rca.role.${c.role}`)}</span>
                  <span className="flex text-ink-2">
                    <CauseKind of={c.kind} />
                  </span>
                </div>
                <Prose text={c.text} className="prose-width" />
                {/* Each answer one step further in than the one that it is the reason of. */}
                {(c.whys?.length ?? 0) > 0 && (
                  <ol className="mt-1.5 flex flex-col gap-1">
                    {c.whys!.map((w, i) => (
                      <li key={i} className="flex gap-2 text-ink-2" style={{ paddingLeft: Math.min(i, 5) * 16 }}>
                        <CornerDownRight size={14} aria-hidden="true" className="mt-[3px] flex-none text-ink-3" />
                        <span className="min-w-0 [overflow-wrap:anywhere]">{w}</span>
                      </li>
                    ))}
                  </ol>
                )}
              </div>
              {may && (
                <button type="button" className="btn btn-quiet btn-sm btn-icon -my-1 -mr-1.5" aria-label={`${t("rca.cause.edit")}: ${firstLine(c.text).slice(0, 80)}`} onClick={() => setCause(at)}>
                  <Pencil size={14} />
                </button>
              )}
            </li>
          ))}
        </ol>
      </PartBox>
      <Actions rca={r} me={me} may={may} now={todo === "actions"} />
      <TextPart key="lessons" rca={r} part="lessons" may={may} now={todo === "lessons"} />
      {cause !== null && <CauseSheet rca={r} at={cause === "new" ? undefined : cause} onClose={() => setCause(null)} />}
    </section>
  );
}

// PartBox is one of the parts: its name, what it says, or what it is to say while it is empty, with the button for that.
export function PartBox({ part, now, empty, action, children }: { part: Part; now: boolean; empty: boolean; action?: { label: string; icon: typeof Pencil; run: () => void } | false; children: ReactNode }) {
  const { t } = useT();
  const Icon = action ? action.icon : undefined;
  return (
    <section data-part-of={part} data-lit={now ? "now" : undefined} className="border-t border-line-soft px-4 pt-3.5 pb-5 first:border-t-0 sm:px-5" aria-label={t(`rca.${part}`)}>
      <div className="mb-1.5 flex min-h-7 items-center gap-3">
        <h2>{t(`rca.${part}`)}</h2>
        {action && !empty && Icon && (
          <button type="button" className={`btn btn-quiet btn-sm ml-auto -mr-1.5 ${Icon === Pencil ? "btn-icon" : ""}`} aria-label={action.label} title={Icon === Pencil ? action.label : undefined} onClick={action.run}>
            <Icon size={14} /> {Icon !== Pencil && action.label}
          </button>
        )}
      </div>
      {empty ? (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
          <p className="min-w-0 flex-1 basis-[240px] text-ink-3">{t(`rca.${part}.ask`)}</p>
          {action && Icon && (
            <button type="button" className={`btn btn-sm ${now ? "btn-primary" : ""}`} onClick={action.run}>
              <Icon size={14} /> {action.label}
            </button>
          )}
        </div>
      ) : (
        children
      )}
    </section>
  );
}

// TextPart is a part that is words alone. It is written where it is read.
function TextPart({ rca: r, part, may, now }: { rca: Rca; part: "summary" | "impact" | "lessons"; may: boolean; now: boolean }) {
  const { t } = useT();
  const [writing, setWriting] = useState(false);
  const text = r[part] ?? "";
  const tick = useTicks<Rca>(["rca", r.id], (now) => call(api.PUT("/rcas/{id}", { params: { path: { id: r.id } }, body: inputOf(now), headers: ifMatch(now.version) })), touched);
  if (writing) return <TextForm rca={r} part={part} onClose={() => setWriting(false)} />;
  return (
    <PartBox part={part} now={now} empty={isEmpty(r, part)} action={may && { label: t(text ? "rca.edit_what" : "rca.write", { what: t(`rca.${part}`) }), icon: Pencil, run: () => setWriting(true) }}>
      <Prose text={text} onChange={may ? (now) => tick({ [part]: now }) : undefined} className="prose-width" />
    </PartBox>
  );
}

function TextForm({ rca: r, part, onClose }: { rca: Rca; part: "summary" | "impact" | "lessons"; onClose: () => void }) {
  const { t } = useT();
  const qc = useQueryClient();
  const [start] = useState<In>(() => inputOf(r));
  const [f, setF] = useState<In>(start);
  const state = useSave<Rca, In>({
    version: r.version,
    form: { start, value: f, set: setF, from: inputOf as (r: never) => In },
    run: (version, v) => call(api.PUT("/rcas/{id}", { params: { path: { id: r.id } }, body: { ...v, [part]: (v[part] ?? "").trim() }, headers: ifMatch(version) })),
    done: (now) => {
      qc.setQueryData(["rca", r.id], now);
      for (const k of touched) void qc.invalidateQueries({ queryKey: [k] });
      onClose();
    },
  });
  const dirty = f[part] !== start[part];
  const { close, question } = useUnsaved(dirty, state.busy, onClose, () => state.ended.current);
  // With the stack of the layers: a question that opened while the key was on its way to the window was closed by the same key.
  useEscape(close);
  const name = t(`rca.${part}`);
  return (
    <form
      data-part-of={part}
      className="border-t border-line-soft px-4 pt-3.5 pb-5 first:border-t-0 sm:px-5"
      onSubmit={(e) => {
        e.preventDefault();
        void state.save();
      }}
    >
      <h2 className="mb-1.5 flex min-h-7 items-center">{name}</h2>
      <Write rows={6} autoFocus label={name} placeholder={t(`rca.${part}.ask`)} value={f[part] ?? ""} onChange={(v) => setF((x) => ({ ...x, [part]: v }))} />
      {state.err && state.err.code !== "version_conflict" && (
        <div className="mt-2.5">
          <ErrorNote bare error={state.err} />
        </div>
      )}
      <div className="mt-2.5 flex justify-end gap-2.5">
        <button type="button" className="btn btn-sm" onClick={close} disabled={state.busy}>
          {t("action.cancel")}
        </button>
        <button type="submit" className="btn btn-sm btn-primary" disabled={!dirty || state.busy}>
          {t(state.busy ? "action.saving" : "action.save")}
        </button>
      </div>
      {question}
      {state.conflict && (
        <Dialog
          title={t("conflict.title")}
          onClose={state.dropConflict}
          actions={
            <>
              <button type="button" className="btn" onClick={onClose}>
                {t("action.take_theirs")}
              </button>
              <button type="button" className="btn btn-primary" onClick={() => void state.keepMine()}>
                {t("action.keep_mine")}
              </button>
            </>
          }
        >
          {t("conflict.body")}
        </Dialog>
      )}
    </form>
  );
}

// Related are the other reports that have something in common with this one, and what went back to its maker since.
function Related({ rca: r }: { rca: Rca }) {
  const ctx = useT();
  const { t } = ctx;
  const alike = r.alike ?? [];
  const returns = r.returns ?? [];
  if (!alike.length && !returns.length) return null;
  return (
    <section className="panel pb-1" aria-label={t("rca.related")}>
      {alike.length > 0 && (
        <>
          <div className="pane-head">
            <h2>{t("rca.alike")}</h2>
          </div>
          <ul>
            {alike.map((a) => (
              <li key={a.id} className="flex flex-wrap items-baseline gap-x-4 gap-y-0.5 border-t border-line-soft px-4 py-2.5 sm:px-5">
                <Link to={`/rca/${a.id}`} className="min-w-0 flex-1 basis-[220px] font-medium hover:underline [overflow-wrap:anywhere]">
                  {a.name}
                </Link>
                <span className="text-ink-2">{a.why.map((w) => t(`rca.alike.${w}`)).join(", ")}</span>
                <span className="text-ink-3 tabular-nums">{formatTime(ctx, a.started_at)}</span>
              </li>
            ))}
          </ul>
        </>
      )}
      {returns.length > 0 && (
        <>
          <div className={`pane-head ${alike.length ? "border-t border-line-soft" : ""}`}>
            <h2>{t("rca.returns")}</h2>
          </div>
          <ul>
            {returns.map((x) => (
              <li key={x.id} className="flex flex-wrap items-baseline gap-x-4 border-t border-line-soft px-4 py-2.5 sm:px-5">
                <Link to={`/rma/${x.id}`} className="min-w-0 flex-1 hover:underline [overflow-wrap:anywhere]">
                  {x.name}
                </Link>
                <span className="text-ink-2">{t(x.state === "draft" ? "rma.stage.draft" : `rma.stage.${x.state}`)}</span>
              </li>
            ))}
          </ul>
        </>
      )}
    </section>
  );
}
