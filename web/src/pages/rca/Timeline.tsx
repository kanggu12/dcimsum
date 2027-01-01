// The timeline of a report: what the histories have of its devices around that time, filled in by the server, with what
// people wrote between. A line is marked as one that tells the story, or hidden as one that has nothing to do with it; what
// was recorded keeps its words.
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Eye, EyeOff, Pencil, Pin, PinOff, Plus, RefreshCw, Trash2 } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { Link } from "react-router";
import { ApiError, api, call } from "../../api/client";
import { useProblemText } from "../../components/Bits";
import { By } from "../../components/By";
import { MomentField, useThisDay } from "../../components/Calendar";
import { Conflict } from "../../components/EditSheet";
import { Field, Segmented } from "../../components/Fields";
import { useToast } from "../../components/Layer";
import { MoreMenu, type Action } from "../../components/MoreMenu";
import { MoreRow } from "../../components/Pager";
import { Sign } from "../../components/Signs";
import { Write } from "../../components/Write";
import { Prose } from "../../components/Prose";
import { useTicks } from "../../components/ticks";
import { useUnsaved } from "../../components/Unsaved";
import { formatTime, useT } from "../../i18n";
import { dayOf } from "../../lib/bydays";
import { useCatalog } from "../../lib/facts";
import { readTime, wallOf } from "../../lib/quiet";
import { isKey, lineOf, sayEntry, type Entry, type Rca } from "../../lib/rca";
import { timeWriter } from "../../lib/writers";
import { firstLine } from "../../lib/markdown";
import { useSending } from "../../lib/sending";
import { touched } from "./bits";

// How many lines are there before more are asked for: about as many as the report beside them is high.
const FEW = 18;

// was is what the words were that a change of them is made from.
type Change = { pinned?: boolean; hidden?: boolean; text?: string; was?: string; at?: string };

export function Timeline({ rca: r, may, mark, onAt, onMark }: { rca: Rca; may: boolean; mark: number | null; onAt: (ms: number | null) => void; onMark: (id: number | null) => void }) {
  const ctx = useT();
  const { t, locale, tz } = ctx;
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  const catalog = useCatalog().data;
  const today = useThisDay();
  const [show, setShow] = useState<"all" | "key">("all");
  const [hidden, setHidden] = useState(false);
  const [most, setMost] = useState(FEW);
  // Which line is being written: a new one, or one of the notes.
  const [writing, setWriting] = useState<"new" | number | null>(null);
  const all = useMemo(() => r.entries ?? [], [r.entries]);
  const away = all.filter((e) => e.hidden).length;
  const list = all.filter((e) => (hidden || !e.hidden) && (show === "all" || isKey(e)));

  // What is typed in the form, and not saved: leaving it asks first, by whatever way.
  const [typed, setTyped] = useState(false);
  // A note that somebody else changed while it was being written here: what it says now, and what was to be saved.
  const [theirs, setTheirs] = useState<{ now: Entry; id: number; body: Change } | null>(null);

  const settle = {
    onError: (e: unknown) => toast(problem(e), "bad"),
    onSettled: () => Promise.all(touched.map((k) => qc.invalidateQueries({ queryKey: [k] }))),
  };
  const take = (now: Rca) => qc.setQueryData(["rca", r.id], now);
  const change = useMutation({
    mutationFn: ({ id, body }: { id: number; body: Change }) => call(api.POST("/rcas/{id}/entries/{entry}", { params: { path: { id: r.id, entry: id } }, body })),
    onSuccess: (now, { body }) => (take(now), body.text !== undefined && setWriting(null)),
    onError: (e, { id, body }) => {
      const now = e instanceof ApiError && e.code === "version_conflict" ? (e.problem.current as Entry | undefined) : undefined;
      if (now?.text === undefined) return settle.onError(e);
      setTheirs({ now, id, body });
    },
    onSettled: settle.onSettled,
  });
  const tick = useTicks<Rca, { id: number; text: string; was: string }>(
    ["rca", r.id],
    (_, { id, text, was }) => call(api.POST("/rcas/{id}/entries/{entry}", { params: { path: { id: r.id, entry: id } }, body: { text, was } })),
    touched,
    (x, { id, text }) => ({ ...x, entries: x.entries?.map((e) => (e.id === id ? { ...e, text } : e)) }),
  );
  const add = useMutation({
    mutationFn: (body: { at: string; text: string }) => call(api.POST("/rcas/{id}/entries", { params: { path: { id: r.id } }, body })),
    onSuccess: (now) => {
      const had = new Set(all.map((e) => e.id));
      take(now);
      setWriting(null);
      // It is somewhere among the others: the page shows where.
      onMark(now.entries?.find((e) => !had.has(e.id))?.id ?? null);
    },
    ...settle,
  });
  const drop = useMutation({ mutationFn: (id: number) => call(api.DELETE("/rcas/{id}/entries/{entry}", { params: { path: { id: r.id, entry: id } } })), onSuccess: take, ...settle });
  const gather = useMutation({
    mutationFn: () => call(api.POST("/rcas/{id}/gather", { params: { path: { id: r.id } } })),
    onSuccess: (now) => (take(now), toast(t("rca.timeline.gathered"))),
    ...settle,
  });

  const form = useUnsaved(typed, add.isPending || change.isPending, () => setWriting(null));
  const write = (what: "new" | number) => form.swap(() => setWriting(what));

  // The line that a bar of the picture led to: brought into sight, whatever was filtered.
  const box = useRef<HTMLUListElement>(null);
  const at = mark === null ? -1 : list.findIndex((e) => e.id === mark);
  useEffect(() => {
    if (mark === null) return;
    if (at < 0) {
      const e = all.find((x) => x.id === mark);
      if (!e) return;
      if (e.hidden) setHidden(true);
      setShow("all");
      return;
    }
    if (at >= most) return setMost(at + 10);
    box.current?.querySelector(`[data-entry="${mark}"]`)?.scrollIntoView({ block: "nearest" });
  }, [mark, at, most, all]);

  const time = (iso: string) => formatTime(ctx, iso);
  const fact = (key: string) => catalog?.find((f) => f.key === key);
  const dayText = (day: string) => timeWriter(locale === "ko" ? "ko-KR" : "en-GB", { weekday: "long", day: "numeric", month: "long", ...(day.slice(0, 4) !== today.slice(0, 4) && { year: "numeric" }), timeZone: "UTC" }).format(new Date(`${day}T12:00:00Z`));
  const shown = list.slice(0, most);
  const began = wallOf(new Date(r.started_at ?? Date.now()), tz);

  return (
    <section className="panel flex min-w-0 flex-col" aria-label={t("rca.timeline")}>
      <div className="pane-head flex-wrap gap-y-2">
        <h2>{t("rca.timeline")}</h2>
        <span className="mr-auto text-ink-3 tabular-nums">{list.length}</span>
        {all.length > 0 && (
          <Segmented
            label={t("rca.timeline")}
            value={show}
            onChange={(v) => (setShow(v), onMark(null))}
            options={[
              { value: "all", label: t("rca.timeline.all") },
              { value: "key", label: t("rca.timeline.key") },
            ]}
          />
        )}
        {may && (
          <button type="button" className="btn btn-sm" onClick={() => write("new")} disabled={writing === "new"}>
            <Plus size={14} /> {t("rca.timeline.add")}
          </button>
        )}
        {(may || away > 0) && (
          <MoreMenu
            label={t("rca.entry.more", { what: t("rca.timeline") })}
            bare
            className="btn-sm btn-quiet btn-icon"
            actions={[
              ...(away > 0 ? [{ label: t("rca.timeline.hidden", { n: away }), icon: Eye, run: () => setHidden(!hidden), on: hidden }] : []),
              ...(may ? [{ label: t("rca.timeline.gather"), icon: RefreshCw, run: () => gather.mutate(), disabled: gather.isPending }] : []),
            ]}
          />
        )}
      </div>
      {writing === "new" && <EntryForm at={began} text="" busy={add.isPending} onTyped={setTyped} onClose={form.close} onSave={(at, text) => add.mutate({ at, text })} />}
      <ul ref={box} className="@container flex flex-col" onPointerLeave={() => onAt(null)}>
        {shown.map((e, i) => {
          const day = dayOf(e.at, tz);
          const first = i === 0 || dayOf(shown[i - 1]!.at, tz) !== day;
          return (
            <li key={e.id} data-entry={e.id} className="scroll-my-20">
              {first && <h3 className="rca-day">{dayText(day)}</h3>}
              {writing === e.id ? (
                <EntryForm at={wallOf(new Date(e.at), tz)} text={e.text} busy={change.isPending} onTyped={setTyped} onClose={form.close} onSave={(at, text, was) => change.mutate({ id: e.id, body: { text, was, ...(at !== e.at && { at }) } })} />
              ) : (
                <Line
                  entry={e}
                  marked={e.id === mark}
                  onAt={onAt}
                  actions={
                    may
                      ? [
                          { label: t(e.pinned ? "rca.entry.unpin" : "rca.entry.pin"), icon: e.pinned ? PinOff : Pin, run: () => change.mutate({ id: e.id, body: { pinned: !e.pinned } }) },
                          { label: t(e.hidden ? "rca.entry.show" : "rca.entry.hide"), icon: e.hidden ? Eye : EyeOff, run: () => change.mutate({ id: e.id, body: { hidden: !e.hidden } }) },
                          ...(e.kind === "note"
                            ? [
                                { label: t("rca.entry.edit"), icon: Pencil, run: () => write(e.id), rule: true },
                                { label: t("action.delete"), icon: Trash2, run: () => drop.mutate(e.id), danger: true },
                              ]
                            : []),
                        ]
                      : []
                  }
                  said={sayEntry(t, locale, e, time, fact)}
                  onTick={may ? (text) => tick({ id: e.id, text, was: e.text }) : undefined}
                />
              )}
            </li>
          );
        })}
      </ul>
      {list.length === 0 && <p className="border-t border-line-soft px-4 py-6 text-center text-ink-2 sm:px-5">{t("rca.timeline.none")}</p>}
      {list.length > most && (
        <div className="border-t border-line-soft">
          <MoreRow busy={false} onClick={() => setMost(most + 100)}>
            {t("rca.timeline.more", { n: Math.min(100, list.length - most) })}
          </MoreRow>
        </div>
      )}
      {form.question}
      {theirs && (
        <Conflict
          onClose={() => setTheirs(null)}
          onTheirs={() => (setTheirs(null), setWriting(null))}
          onMine={() => {
            setTheirs(null);
            change.mutate({ id: theirs.id, body: { ...theirs.body, was: theirs.now.text } });
          }}
        />
      )}
      {r.left_out > 0 && <p className="border-t border-line-soft px-4 py-2.5 text-ink-3 sm:px-5">{t("rca.timeline.left_out", { n: r.left_out })}</p>}
    </section>
  );
}

const tone: Record<string, string> = { critical: "!text-[var(--bad)]", warning: "!text-[var(--warn)]" };

// Line is one of them: when, what kind of thing, of which device, and what it says.
function Line({ entry: e, said, marked, actions, onAt, onTick }: { entry: Entry; said: ReturnType<typeof sayEntry>; marked: boolean; actions: Action[]; onAt: (ms: number | null) => void; onTick?: (text: string) => void }) {
  const ctx = useT();
  const { t } = ctx;
  return (
    <div className={`rca-line group ${e.hidden ? "opacity-50" : ""}`} data-marked={marked || undefined} data-pinned={e.pinned || undefined} onPointerEnter={() => onAt(Date.parse(e.at))}>
      <time dateTime={e.at} title={formatTime(ctx, e.at, "long")} className="text-ink-3 tabular-nums">
        {formatTime(ctx, e.at, "minute")}
      </time>
      <Sign of="entry" kind={e.kind} className={`mt-[3px] ${e.kind === "issue_opened" || e.kind === "log" ? (tone[e.level] ?? "") : ""}`} />
      <div className="min-w-0">
        {e.kind === "note" ? <Prose text={e.text} onChange={onTick} /> : (
        <p className="[overflow-wrap:anywhere] whitespace-pre-line">
          <span className="mr-2 text-ink-3">{said.kind}</span>
          {e.device_name &&
            (e.device_id ? (
              <Link to={`/devices/${e.device_id}`} className="mr-2 font-medium hover:underline">
                {e.device_name}
              </Link>
            ) : (
              <span className="mr-2 font-medium">{e.device_name}</span>
            ))}
          {said.text}
          {said.more && <span className="ml-2 text-ink-2">{said.more}</span>}
        </p>
        )}
        {e.actor && (
          <p className="text-xs text-ink-3">
            <By of={e.actor} />
          </p>
        )}
      </div>
      {e.pinned && <Pin size={14} aria-label={t("rca.timeline.key")} className="mt-[3px] text-[var(--accent)]" fill="currentColor" />}
      {actions.length > 0 && <MoreMenu label={t("rca.entry.more", { what: `${formatTime(ctx, e.at, "minute")} ${e.kind === "note" ? firstLine(e.text).slice(0, 80) : lineOf(said)}` })} bare className="btn-sm btn-quiet btn-icon rca-line-more" actions={actions} />}
    </div>
  );
}

// EntryForm is the form of a line that somebody writes: when it was, and what. onTyped is told whether there is something in it
// that is not saved, and onSave also what the words were that it began with.
function EntryForm({ at, text, busy, onTyped, onClose, onSave }: { at: string; text: string; busy: boolean; onTyped: (typed: boolean) => void; onClose: () => void; onSave: (at: string, text: string, was: string) => void }) {
  const { t, tz } = useT();
  const [when, setWhen] = useState(at);
  const [what, setWhat] = useState(text);
  const moment = readTime(when, tz, new Date(Date.now() - 86_400_000));
  const wrong = when.trim() !== "" && !moment;
  const sending = useSending();
  const ready = !!moment && what.trim() !== "" && !busy && !sending;
  // The line may be another by now, as others write in it too: what it was stays what this began with.
  const [began] = useState({ at, text });
  const typed = when !== began.at || what !== began.text || sending;
  useEffect(() => onTyped(typed), [typed, onTyped]);
  useEffect(() => () => onTyped(false), [onTyped]);
  return (
    <form
      className="flex flex-wrap items-end gap-3 border-t border-line-soft px-4 pt-3 pb-4 sm:px-5"
      onSubmit={(e) => {
        e.preventDefault();
        if (ready) onSave(moment.toISOString(), what.trim(), began.text);
      }}
    >
      <Field label={t("rca.timeline.when")} error={wrong ? t("rca.field.when.bad") : undefined} className="w-[190px] max-sm:w-full">
        {(id) => <MomentField id={id} value={when} onChange={setWhen} invalid={wrong} placeholder={t("rca.field.when")} />}
      </Field>
      <Field label={t("rca.timeline.what")} className="w-full">
        {(id) => <Write id={id} rows={2} autoFocus value={what} onChange={setWhat} />}
      </Field>
      <span className="ml-auto flex gap-2.5">
        <button type="button" className="btn btn-sm" onClick={onClose}>
          {t("action.cancel")}
        </button>
        <button type="submit" className="btn btn-sm btn-primary" disabled={!ready}>
          {t("action.save")}
        </button>
      </span>
    </form>
  );
}
