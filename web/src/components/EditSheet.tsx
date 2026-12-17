// Editing one thing in a side sheet: saving it with the version the form was opened at, the two
// questions that come with that (someone else saved first; leave without saving), and the
// server's words for a field under that field. The device form does the same by hand; the
// smaller forms share this.
import { useState, type ReactNode } from "react";
import { ApiError } from "../api/client";
import { useT } from "../i18n";
import { ProblemLine } from "./Bits";
import { Dialog, Sheet } from "./Layer";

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
};

// useSave runs a save. run gets the version to name in If-Match: the one the form was opened
// at, or after "keep my changes", the newest one. words gives a page's own words for a field's
// problem; without them a known code has the common words, and anything else a plain "not
// right", since the server's detail is English only.
export function useSave<T>({
  version = 0,
  run,
  done,
  words,
}: {
  version?: number;
  run: (version: number) => Promise<T>;
  done: (v: T) => void;
  words?: (field: string, code: string) => string | undefined;
}): Save {
  const { t } = useT();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<ApiError | null>(null);
  const [conflict, setConflict] = useState(false);
  const [base, setBase] = useState(version);
  const go = async (from: number) => {
    setBusy(true);
    setErr(null);
    try {
      done(await run(from));
    } catch (e) {
      const ae = e instanceof ApiError ? e : new ApiError(0, { status: 0, title: "", code: "internal", detail: String(e) });
      if (ae.code === "version_conflict") setConflict(true);
      setErr(ae);
    } finally {
      setBusy(false);
    }
  };
  const fe = (field: string) => {
    const p = err?.field(field);
    if (!p) return undefined;
    const own = words?.(field, p.code);
    if (own) return own;
    const key = `error.${p.code}`;
    const common = t(key);
    return p.code !== "invalid" && common !== key ? common : t("admin.field.invalid");
  };
  return {
    busy,
    err,
    conflict,
    save: () => go(base),
    keepMine: async () => {
      // Keep what was typed, on top of the newest version the server sent with the conflict.
      const cur = err?.problem.current as { version?: number } | undefined;
      setConflict(false);
      if (cur?.version) {
        setBase(cur.version);
        await go(cur.version);
      }
    },
    dropConflict: () => setConflict(false),
    fe,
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
  footerStart,
  width = 520,
  children,
}: {
  title: ReactNode;
  subtitle?: ReactNode;
  onClose: () => void;
  dirty: boolean;
  state: Save;
  canSave?: boolean;
  creating?: boolean;
  saveLabel?: string;
  footerStart?: ReactNode;
  width?: number;
  children: ReactNode;
}) {
  const { t } = useT();
  const [leaving, setLeaving] = useState(false);
  const close = () => (dirty ? setLeaving(true) : onClose());
  // A conflict has its own question; every other problem is said once at the top, with the
  // fields' own words under the fields.
  const general = state.err && state.err.code !== "version_conflict" ? state.err : null;
  return (
    <Sheet
      title={title}
      subtitle={subtitle}
      onClose={close}
      width={width}
      footer={
        <>
          {footerStart}
          <span className="flex-1" />
          <button className="btn" onClick={close}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" disabled={state.busy || !canSave} onClick={() => state.save()}>
            {state.busy ? t("action.saving") : saveLabel || (creating ? t("action.create") : t("action.save"))}
          </button>
        </>
      }
    >
      {general && (
        <div className="mb-4">
          <ProblemLine error={general} />
        </div>
      )}
      {children}
      {leaving && (
        <Dialog
          title={t("unsaved.title")}
          onClose={() => setLeaving(false)}
          actions={
            <>
              <button className="btn" onClick={() => setLeaving(false)} autoFocus>
                {t("unsaved.stay")}
              </button>
              <button className="btn btn-primary btn-danger" onClick={onClose}>
                {t("unsaved.leave")}
              </button>
            </>
          }
        >
          {t("unsaved.body")}
        </Dialog>
      )}
      {state.conflict && (
        <Dialog
          title={t("conflict.title")}
          onClose={state.dropConflict}
          actions={
            <>
              <button className="btn" onClick={onClose}>
                {t("action.take_theirs")}
              </button>
              <button className="btn btn-primary" onClick={() => state.keepMine()}>
                {t("action.keep_mine")}
              </button>
            </>
          }
        >
          {t("conflict.body")}
        </Dialog>
      )}
    </Sheet>
  );
}

// FormSection is a titled group of fields in a sheet, on a two-column grid; a line parts it
// from the next one.
export function FormSection({ title, children }: { title?: ReactNode; children: ReactNode }) {
  return (
    <section className="border-b border-line pb-5 last:border-b-0 [&+&]:pt-5">
      {title && <h2 className="mb-3">{title}</h2>}
      <div className="grid grid-cols-2 gap-x-4 gap-y-4">{children}</div>
    </section>
  );
}
