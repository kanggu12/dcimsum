// How a device is doing, as a light and in words. Colour is not all that tells the states apart:
// healthy is round, a warning a triangle, critical a diamond, and not known an empty ring.
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Check, Undo2 } from "lucide-react";
import { useState, type CSSProperties, type ReactNode } from "react";
import { By } from "./By";
import { api, call, type S } from "../api/client";
import { formatTime, useT } from "../i18n";
import { faultDetail, faultName, type Fault, type Health } from "../lib/health";
import { StatusDot, useProblemText } from "./Bits";
import { Field } from "./Fields";
import { Dialog, useToast } from "./Layer";
import { Write } from "./Write";
import { breathes } from "../lib/breath";
import { useSending } from "../lib/sending";
import { plain } from "../lib/markdown";

// breathes is for what is critical and nobody has said they know of (lib/breath.ts).
export function HealthDot({ state, title, breathes: does }: { state: Health | string; title?: string; breathes?: boolean }) {
  const { t } = useT();
  const words = title ?? t(`health.${state}`);
  return <span ref={does ? breathes : undefined} className={`dot hp-${state} ${does ? "breathes" : ""}`} role="img" aria-label={words} title={words} />;
}

// RackDot is the light by a rack's name: what is wrong in it first, as on the plan, where a green
// light stood beside two critical faults; unlit when it is in use with nothing in it, as nothing
// there is known to be well, and when nothing was read of what is in it; and else the state people
// gave it.
export function RackDot({ trouble, rack }: { trouble: Health | null; rack: Pick<S["Rack"], "status" | "devices" | "worst_health" | "worst_status"> }) {
  const { t } = useT();
  if (trouble) return <HealthDot state={trouble} />;
  if (rack.status === "active") {
    if (rack.devices === 0) return <HealthDot state="unknown" title={t("plan.paint.empty")} />;
    // Planned devices, or those out of service, are not waited for: the rack has their state.
    if (rack.worst_health === "unknown") return ["", "active"].includes(rack.worst_status) ? <HealthDot state="unknown" /> : <StatusDot status={rack.worst_status} />;
  }
  return <StatusDot status={rack.status} />;
}

export function HealthWord({ state }: { state: Health | string }) {
  const { t } = useT();
  return (
    <span className="inline-flex items-center gap-2">
      <HealthDot state={state} />
      {t(`health.${state}`)}
    </span>
  );
}

// FaultText is a fault: what kind, the part it is of, and how bad.
export function FaultText({ fault }: { fault: Fault }) {
  const { t, locale } = useT();
  const d = faultDetail(t, locale, fault);
  return (
    // Where one line is too short the parts go to the next one whole: "88" and "°C" stay together.
    <span className="flex min-w-0 flex-wrap items-baseline gap-x-2">
      <span className="font-medium">{faultName(t, fault.code)}</span>
      {d.subject && <span className="mono [overflow-wrap:anywhere]">{d.subject}</span>}
      {d.text && <span className="text-ink-2">{d.text}</span>}
    </span>
  );
}

// FaultLine is FaultText on one line of a wide page. How bad it is gets the room the part leaves:
// the end of a sentence is cut there, and a value with no room for all of it goes to the second
// line, which is out of sight, since "8…" for 88 °C would be another value.
export function FaultLine({ fault }: { fault: Fault }) {
  const { t, locale } = useT();
  const d = faultDetail(t, locale, fault);
  return (
    <span className="flex min-w-0 flex-wrap items-baseline gap-x-2 lg:max-h-5 lg:overflow-hidden">
      <span className="flex min-w-0 max-w-full items-baseline gap-x-2 max-lg:contents">
        <span className="font-medium lg:max-w-full lg:flex-none lg:truncate">{faultName(t, fault.code)}</span>
        {d.subject && <span className="mono min-w-0 [overflow-wrap:anywhere] lg:truncate">{d.subject}</span>}
      </span>
      {d.text && (
        <span style={{ "--least": d.text.length > 10 ? "10ch" : "max-content" } as CSSProperties} className="text-ink-2 lg:min-w-[var(--least)] lg:flex-1 lg:basis-0 lg:truncate">
          {d.text}
        </span>
      )}
    </span>
  );
}

// useAck says for everyone that someone has seen faults, with a note on what is done about them,
// or takes that back.
function useAck(which: { ids: number[] } | { told: string }, done: () => void) {
  const { t } = useT();
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  return useMutation({
    mutationFn: (v: { acked: boolean; note: string }) => call(api.POST("/issues/ack", { body: { ...which, ...v } })),
    onSuccess: (_, v) => {
      toast(t(v.acked ? "issues.ack.done" : "issues.ack.undone"));
      done();
    },
    onError: (e) => toast(problem(e), "bad"),
    onSettled: () => {
      for (const k of ["issues", "device", "devices", "overview"]) qc.invalidateQueries({ queryKey: [k] });
    },
  });
}

// AckDialog asks for the note that goes with it.
export function AckDialog({ ids = [], told, what, onClose, onDone }: { ids?: number[]; told?: string; what: ReactNode; onClose: () => void; onDone?: () => void }) {
  const { t } = useT();
  const [note, setNote] = useState("");
  // With told, all that an alert told of and that is still open.
  const save = useAck(told ? { told } : { ids }, () => (onDone?.(), onClose()));
  const sending = useSending();
  return (
    <Dialog
      title={t("issues.ack")}
      onClose={onClose}
      hold={() => save.isPending}
      actions={
        <>
          <button className="btn" onClick={onClose} disabled={save.isPending}>
            {t("action.cancel")}
          </button>
          <button className="btn btn-primary" disabled={save.isPending || sending} onClick={() => save.mutate({ acked: true, note: note.trim() })}>
            {t("issues.ack")}
          </button>
        </>
      }
    >
      <p className="mb-4 text-ink">{what}</p>
      <Field label={t("issues.ack.note")} hint={t("issues.ack.note.hint")} optional>
        {(fid) => <Write id={fid} max={2000} autoFocus value={note} onChange={setNote} />}
      </Field>
    </Dialog>
  );
}

// AckButton is that for one fault, at the end of its line. In a table (small) it is a mark on a
// phone: with its word the row was wider than the window, and the button past the edge.
export function AckButton({ id, acked, what, small }: { id: number; acked: boolean; what: string; small?: boolean }) {
  const { t } = useT();
  const [asking, setAsking] = useState(false);
  const back = useAck({ ids: [id] }, () => {});
  if (acked)
    return (
      <button className={`btn btn-quiet btn-sm ${small ? "btn-icon-phone" : ""}`} disabled={back.isPending} aria-label={small ? t("issues.unack") : undefined} onClick={() => back.mutate({ acked: false, note: "" })}>
        {small && <Undo2 size={14} className="sm:hidden" />}
        <span className={small ? "max-sm:hidden" : ""}>{t("issues.unack")}</span>
      </button>
    );
  return (
    <>
      <button className={`btn btn-sm ${small ? "btn-icon-phone" : ""}`} aria-label={small ? t("issues.ack") : undefined} onClick={() => setAsking(true)}>
        {small && <Check size={14} className="sm:hidden" />}
        <span className={small ? "max-sm:hidden" : ""}>{t("issues.ack")}</span>
      </button>
      {asking && <AckDialog ids={[id]} what={what} onClose={() => setAsking(false)} />}
    </>
  );
}

// AckedBy is who has seen a fault, when, and their note.
export function AckedBy({ issue }: { issue: S["Issue"] }) {
  const ctx = useT();
  const { t } = ctx;
  if (!issue.acked_at) return <span className="text-ink-3">{t("issues.ack.unseen")}</span>;
  return (
    <span title={formatTime(ctx, issue.acked_at, "long")}>
      <By of={issue.acked_by} />
      {issue.ack_note && <span className="ml-2 text-ink-3">{plain(issue.ack_note)}</span>}
    </span>
  );
}
