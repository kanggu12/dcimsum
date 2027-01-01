// Editing one thing in a side sheet: saving it with the version the form was opened at, the two
// questions that come with that (someone else saved first; leave without saving), and the
// server's words for a field under that field. The device form does the same by hand; the
// smaller forms share this.
import { useEffect, useRef, useState, type ReactNode } from "react";
import { ApiError, type S } from "../api/client";
import { useT } from "../i18n";
import { clash, mergeMine } from "../lib/merge";
import { useSending } from "../lib/sending";
import { ProblemLine } from "./Bits";
import { withCode } from "./Code";
import { Typing, useTyping } from "./Fields";
import { Dialog, Sheet, useToast } from "./Layer";
import { useUnsaved } from "./Unsaved";

export type Save = {
  busy: boolean;
  err: ApiError | null;
  // conflict is set when someone else saved a newer version while the form was open.
  conflict: boolean;
  save: () => Promise<void>;
  keepMine: () => Promise<void>;
  dropConflict: () => void;
  // fe is the words to show under a field the server found wrong, or nothing.
  fe: (field: string) => string | undefined;
  // stray is the problems of fields the form does not show (useFieldText).
  stray: () => { field: string; text: string }[];
  // ended is set once the save went through: the page may then move on without asking.
  ended: { current: boolean };
};

// useFieldText gives the words for the fields a save was refused for. fe is those of one field,
// for under it: a page's own words (words), the common words of a code that has them, or else a
// plain "not right", since the server's detail is English only. stray is the problems of fields
// the form never asked fe about: a 422 for a field the form does not show (or one the server
// named no field for) was said nowhere, and the form looked as if nothing had happened.
export function useFieldText(err: ApiError | null, words?: (field: string, code: string) => string | undefined) {
  const { t } = useT();
  // Every field the form has shown an error place for, over all its renders: by the time a save
  // is refused the form has drawn each of its fields at least once.
  const asked = useRef(new Set<string>());
  const text = (p: S["FieldProblem"]) => {
    const own = words?.(p.field, p.code);
    if (own) return own;
    const key = `error.${p.code}`;
    const common = t(key);
    return p.code !== "invalid" && common !== key ? common : t("admin.field.invalid");
  };
  const fe = (field: string) => {
    asked.current.add(field);
    const p = err?.field(field);
    return p ? text(p) : undefined;
  };
  // by is the device that has what was typed, when the server names one: an address or a name in use is looked at there.
  const by = (field: string) => (err?.code === "taken" && err.field(field) ? err.problem.blockers?.find((b) => b.entity === "device" && !b.unseen && b.id > 0) : undefined);
  const stray = () => (err?.problem.fields ?? []).filter((p) => !asked.current.has(p.field)).map((p) => ({ field: p.field, text: text(p) }));
  return { fe, by, stray };
}

// FieldsNote says a refusal at the top of a form: the problem, and under it the fields the form
// has no place for, by their API names, each with its words.
export function FieldsNote({ error, stray }: { error: ApiError; stray: { field: string; text: string }[] }) {
  return (
    <div className="mb-4">
      <ProblemLine error={error} />
      {stray.length > 0 && (
        <ul className="mt-1 pl-[18px] text-ink-2">
          {stray.map((x, i) => (
            <li key={i}>
              {x.field && <span className="mono">{x.field}: </span>}
              {withCode(x.text)}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

// useSave runs a save. run gets the version to name in If-Match: the one the form was opened
// at, or after "keep my changes", the newest one; and the values to save, which are the form's
// own but after "keep my changes". words gives a page's own words for a field's problem;
// without them a known code has the common words, and anything else a plain "not right", since
// the server's detail is English only.
export function useSave<T, F = undefined>({
  version = 0,
  run,
  done,
  words,
  form,
}: {
  version?: number;
  run: (version: number, value: F) => Promise<T>;
  done: (v: T) => void;
  words?: (field: string, code: string) => string | undefined;
  // form is what the sheet edits, for "keep my changes": what it started from, what it holds
  // now and how to set it, and how the thing the server sent with a conflict reads as the form.
  // With it only the fields changed here go over the newer version (lib/merge.ts).
  // merge is for a form with a list that is changed by its lines, in the place of mergeMine.
  // of are its fields that say one thing in several, as a place does (lib/merge.ts). asks has it asked always whose version
  // stays, as where there is a secret: nobody is sent what somebody else entered, so nothing tells that they changed it.
  form?: { start: F; value: F; set: (v: F) => void; from: (current: never) => F; merge?: (start: F, mine: F, theirs: F) => F; of?: readonly (keyof F & string)[][]; asks?: boolean };
}): Save {
  const { t } = useT();
  const toast = useToast();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<ApiError | null>(null);
  const [conflict, setConflict] = useState(false);
  const [base, setBase] = useState(version);
  // What the person's changes are counted from: the form's start, and after "keep my changes"
  // the version their changes were put on.
  const [origin, setOrigin] = useState(form?.start);
  const ended = useRef(false);
  const go = async (from: number, value = form?.value as F, together = false): Promise<void> => {
    setBusy(true);
    setErr(null);
    try {
      const out = await run(from, value);
      ended.current = true;
      done(out);
      if (together) toast(t("conflict.merged"));
    } catch (e) {
      const ae = e instanceof ApiError ? e : new ApiError(0, { status: 0, title: "", code: "internal", detail: String(e) });
      const cur = ae.problem.current as { version?: number } | undefined;
      // Somebody saved something else of it meanwhile: the two go together, and nobody is asked. Once in a save, as the next
      // refusal of it would come of somebody who saves on and on.
      if (ae.code === "version_conflict" && form && !form.asks && !together && cur?.version !== undefined) {
        const theirs = form.from(cur as never);
        if (!clash(origin as F & object, value as F & object, theirs as F & object, form.of)) {
          const merged = form.merge ? form.merge(origin as F, value, theirs) : mergeMine(origin as F & object, value as F & object, theirs as F & object);
          setBase(cur.version);
          form.set(merged);
          setOrigin(theirs);
          return await go(cur.version, merged, true);
        }
      }
      if (ae.code === "version_conflict") setConflict(true);
      setErr(ae);
    } finally {
      setBusy(false);
    }
  };
  const { fe, stray } = useFieldText(err, words);
  return {
    busy,
    err,
    conflict,
    save: () => go(base),
    keepMine: async () => {
      // Keep what was changed here, on top of the newest version the server sent with the
      // conflict; the form then shows what is being saved.
      const cur = err?.problem.current as { version?: number } | undefined;
      setConflict(false);
      if (cur?.version === undefined) return;
      setBase(cur.version);
      if (!form) return go(cur.version);
      const theirs = form.from(cur as never);
      const merged = form.merge ? form.merge(origin as F, form.value, theirs) : mergeMine(origin as F & object, form.value as F & object, theirs as F & object);
      form.set(merged);
      setOrigin(theirs);
      await go(cur.version, merged);
    },
    dropConflict: () => setConflict(false),
    fe,
    stray,
    ended,
  };
}

export function EditSheet({
  title,
  subtitle,
  onClose,
  dirty,
  state,
  canSave = true,
  creating,
  saveLabel,
  primary,
  reads,
  problem,
  step,
  footerStart,
  onAnother,
  width = 520,
  still,
  head,
  children,
}: {
  title: ReactNode;
  subtitle?: ReactNode;
  onClose: () => void;
  dirty: boolean;
  state: Save;
  canSave?: boolean;
  // creating is whether what the form is of is made by it. False, it changes a thing that is there, and with nothing
  // changed yet there is nothing to save; left out, the form says itself when it can be.
  creating?: boolean;
  saveLabel?: string;
  // primary stands where the button that saves is, while there is a step before saving.
  primary?: ReactNode;
  // reads is for somebody who may only look at it: there is nothing to save, and one way out.
  reads?: boolean;
  // problem is what something other than the save was refused for, such as a look ahead with the form as
  // it stands; step is which of its steps the form is at.
  problem?: unknown;
  step?: number;
  footerStart?: ReactNode;
  // onAnother saves and leaves the form open for the next one.
  onAnother?: () => void;
  width?: number;
  // still opens it with no glide in, over the sheet that waited for its data (Sheet).
  still?: boolean;
  // head is what stands over the form: the choice of another one in its place. It is given a way to leave
  // this one that asks first when something was typed.
  head?: (leave: (go: () => void) => void) => ReactNode;
  children: ReactNode;
}) {
  const { t } = useT();
  // The question before leaving with changes.
  // What is typed and not among the tags yet counts as a change too.
  const [typing, told] = useTyping();
  // So does a picture that is on its way into a text of it, and until it is there nothing is saved.
  const sending = useSending();
  const changed = dirty || typing || sending;
  const { hold, close, swap, question } = useUnsaved(changed, state.busy, onClose, () => state.ended.current);
  // A conflict has its own question; every other problem is said once. One of fields the form
  // shows is said under them only, and the first of them is brought into sight: said at the top
  // as well, "Already in use." stood over "This user name is already in use.".
  const general = state.err && state.err.code !== "version_conflict" ? state.err : null;
  const stray = general ? state.stray() : [];
  const atFields = !!general && (general.problem.fields?.length ?? 0) > 0 && stray.length === 0;
  const body = useRef<HTMLDivElement>(null);
  const ready = canSave && !sending && (creating !== false || changed);
  useEffect(() => {
    if (!atFields) return;
    const first = body.current?.parentElement?.querySelector<HTMLElement>("[aria-invalid=true]");
    first?.scrollIntoView({ block: "nearest" });
    first?.focus({ preventScroll: true });
  }, [general, atFields]);
  return (
    <Sheet
      title={title}
      subtitle={subtitle}
      onClose={onClose}
      hold={hold}
      problem={state.err ?? problem}
      step={step}
      width={width}
      still={still}
      footer={
        <>
          {footerStart}
          <span className="flex-1" />
          <button className="btn" onClick={close} disabled={state.busy}>
            {t(reads ? "action.close" : "action.cancel")}
          </button>
          {onAnother && (
            <button className="btn" disabled={state.busy || !ready} onClick={onAnother}>
              {t("device.save_another")}
            </button>
          )}
          {!reads && (primary ?? (
            <button className="btn btn-primary" disabled={state.busy || !ready} onClick={() => state.save()}>
              {state.busy ? t("action.saving") : saveLabel || (creating ? t("action.create") : t("action.save"))}
            </button>
          ))}
        </>
      }
    >
      <div ref={body} hidden />
      {general && !atFields && <FieldsNote error={general} stray={stray} />}
      {head?.(swap)}
      <Typing value={told}>{children}</Typing>
      {question}
      {state.conflict && <Conflict onClose={state.dropConflict} onTheirs={onClose} onMine={() => void state.keepMine()} />}
    </Sheet>
  );
}

// Conflict asks whose change stays where two people made one of the same thing.
export function Conflict({ onClose, onTheirs, onMine }: { onClose: () => void; onTheirs: () => void; onMine: () => void }) {
  const { t } = useT();
  return (
    <Dialog
      title={t("conflict.title")}
      onClose={onClose}
      actions={
        <>
          <button type="button" className="btn" onClick={onTheirs}>
            {t("action.take_theirs")}
          </button>
          <button type="button" className="btn btn-primary" onClick={onMine}>
            {t("action.keep_mine")}
          </button>
        </>
      }
    >
      {t("conflict.body")}
    </Dialog>
  );
}

// FormSection is a titled group of fields in a sheet, on a two-column grid; a line parts it
// from the next one. The last has none under it, and ends where the sheet's own padding starts.
// 20 px over the line, where a field ends, and 16 under it, as a heading's line has 5 over its capitals.
export function FormSection({ title, children }: { title?: ReactNode; children: ReactNode }) {
  return (
    <section className="border-b border-line pb-5 last:border-b-0 last:pb-0 [&+&]:pt-4">
      {title && <h2 className="mb-3 last:mb-0">{title}</h2>}
      {children && <div className="grid grid-cols-2 gap-x-4 gap-y-4">{children}</div>}
    </section>
  );
}
