// Marking a step done, which makes its change in the records. A move, a connect and a note are
// done on one press, and the note that says so has an Undo for a while: the server takes them back
// while the records are as the step left them. A put-in, a take-out and a disconnect are not taken
// back, so they ask first, naming the change; a take-out that deletes the device has its name typed,
// as deleting a device does elsewhere. When the records changed since the step was planned the
// server says what changed, and the person reads that before doing it as planned or leaving it. So it
// is with a place that another device still has: of two that change places, the first goes over the other.
import { useQueryClient } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import { ApiError, api, call, ifMatch } from "../../api/client";
import { useProblemText } from "../../components/Bits";
import { Confirm, Dialog, useToast } from "../../components/Layer";
import { useT } from "../../i18n";
import { changeText, placeOf, type Order, type Step } from "../../lib/work";
import { OpenEnd, isOpen } from "./OpenEnd";
import { StepForm } from "./StepForm";

// What a done step can change, besides the work order: the device, its rack, its cables.
const touched = ["work-order", "work-orders", "devices", "device", "racks", "rack", "cables", "overview", "calendar"];

// asks is whether marking a step done asks first: the kinds whose change is not taken back.
const asks = (s: Step) => s.kind === "remove" || s.kind === "install" || s.kind === "disconnect";
// A port or a name that something else has is not taken from it: the step itself has to change.
const stuck = (s: Step) => s.changes.some((c) => c.code === "port_taken" || c.code === "name_taken");

export function useDoStep(
  order: Order,
  // after is told of a step just marked done, back of one just taken back, and settled of either
  // once the steps have been read again and the next can be pressed.
  after?: (s: Step) => void,
  back?: (s: Step) => void,
  settled?: (s: Step) => void,
): { run: (s: Step) => void; undo: (s: Step) => Promise<void>; busy: number | null; dialogs: ReactNode } {
  const { t } = useT();
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  const [busy, setBusy] = useState<number | null>(null);
  // The step asked about before it is done, and the one whose records changed.
  const [asking, setAsking] = useState<Step | null>(null);
  const [changed, setChanged] = useState<{ step: Step; current: Step } | null>(null);
  // over is a step into a place that others have, by their names, and editing one that is changed instead.
  const [over, setOver] = useState<{ step: Step; names: string; reserved?: boolean } | null>(null);
  const [editing, setEditing] = useState<Step | null>(null);
  // open is a power cable whose other end is asked for before it is done.
  const [open, setOpen] = useState<Step | null>(null);
  const refresh = () => Promise.all(touched.map((k) => qc.invalidateQueries({ queryKey: [k] })));

  // undo takes a done step back, from the version it was read at.
  const undo = async (s: Step) => {
    setBusy(s.id);
    let did = false;
    try {
      await call(api.POST("/work-orders/{id}/steps/{step}/undo", { params: { path: { id: order.id, step: s.id } }, headers: ifMatch(s.version) }));
      // A note only stops being done; any other step put the records back as well.
      toast(t(s.kind === "note" ? "work.undone" : "work.undone.back", { n: s.seq }));
      did = true;
      back?.(s);
    } catch (e) {
      toast(problem(e), "bad");
    } finally {
      await refresh();
      setBusy(null);
      if (did) settled?.(s);
    }
  };

  const send = async (s: Step, anyway: boolean) => {
    setBusy(s.id);
    let did = false;
    try {
      const done = await call(
        api.POST("/work-orders/{id}/steps/{step}/done", {
          params: { path: { id: order.id, step: s.id } },
          body: anyway ? { anyway: true } : undefined,
          headers: ifMatch(s.version),
        }),
      );
      // Said before the list is read again: the last step makes the whole order done. One the
      // server can take back has the way to, for as long as the note stays.
      const left = (order.steps ?? []).filter((x) => !x.done_at && x.id !== s.id).length;
      const text = left === 0 ? t("work.done.all") : t("work.done.toast", { n: s.seq });
      toast(text, "ok", done.undoable ? { action: { label: t("work.undo"), run: () => void undo(done) } } : undefined);
      setChanged(null);
      setOver(null);
      did = true;
      after?.(done);
    } catch (e) {
      if (e instanceof ApiError && e.code === "records_changed" && e.problem.current) {
        setChanged({ step: s, current: e.problem.current as Step });
      } else if (e instanceof ApiError && (e.code === "overlap" || e.code === "reserved") && !anyway) {
        // Units that somebody else reserved are asked about as units that a device is in are, with whose they are.
        setOver({ step: s, names: (e.problem.blockers ?? []).map((b) => (b.by ? `${b.name} (${b.by})` : b.name)).join(", "), reserved: e.code === "reserved" });
      } else if (e instanceof ApiError && e.code === "version_conflict") {
        // Done by somebody else, or only changed: said to be done, a step nobody had done was left.
        const cur = e.problem.current as Step | undefined;
        setChanged(null);
        setOver(null);
        toast(t(cur && !cur.done_at ? "work.done.changed" : "work.done.taken"), "warn");
      } else {
        setChanged(null);
        setOver(null);
        toast(problem(e), "bad");
      }
    } finally {
      // The buttons wait for the steps as they are now: let go before, the second tap of a double
      // one marked the step after, which had come under the same button.
      await refresh();
      setBusy(null);
      if (did) settled?.(s);
    }
  };

  const run = (s: Step) => {
    if (busy) return;
    if (asks(s)) setAsking(s);
    else if (isOpen(s)) setOpen(s);
    else void send(s, false);
  };

  const noRack = t("device.no_rack");
  // What the question says of each kind that asks: its change, by name and place.
  const question = (s: Step) => {
    switch (s.kind) {
      case "install": {
        const to = placeOf(s.to);
        return { title: to ? t("work.ask.install", { name: s.subject, place: to }) : t("work.ask.install_bare", { name: s.subject }), body: t("work.ask.install.body"), action: t("work.ask.install.go"), danger: false };
      }
      case "disconnect":
        return { title: t("work.ask.disconnect", { name: s.subject }), body: t("work.ask.disconnect.body"), action: t("work.ask.disconnect.go"), danger: true };
      default:
        return { title: t("work.remove.title", { name: s.subject }), body: t(s.delete_record ? "work.remove.body_delete" : "work.remove.body"), action: t("work.remove.go"), danger: true };
    }
  };
  const asked = asking && question(asking);
  const dialogs = (
    <>
      {asking && asked && (
        <Confirm
          title={asked.title}
          body={asked.body}
          action={asked.action}
          danger={asked.danger}
          // Deleting the device's record is typed for, as deleting a device is everywhere else.
          name={asking.kind === "remove" && asking.delete_record ? asking.subject : undefined}
          onClose={() => setAsking(null)}
          onConfirm={() => {
            const s = asking;
            setAsking(null);
            return send(s, false);
          }}
        />
      )}
      {changed && (
        <Dialog
          title={t("work.changed.title")}
          onClose={() => setChanged(null)}
          hold={() => busy !== null}
          actions={
            <>
              <button className="btn" onClick={() => setChanged(null)} disabled={busy !== null}>
                {t("action.cancel")}
              </button>
              {stuck(changed.current) ? (
                <button className="btn btn-primary" onClick={() => (setEditing(changed.current), setChanged(null))}>
                  {t("work.changed.edit")}
                </button>
              ) : (
                <button className="btn btn-primary" onClick={() => void send(changed.current, true)} disabled={busy !== null}>
                  {t("work.changed.anyway")}
                </button>
              )}
            </>
          }
        >
          <p>{t(stuck(changed.current) ? "work.changed.body_stuck" : "work.changed.body")}</p>
          <ul className="mt-3 flex list-disc flex-col gap-1.5 pl-[18px] text-ink">
            {changed.current.changes.map((c, i) => (
              <li key={i}>{changeText(t, c, changed.current, noRack)}</li>
            ))}
          </ul>
        </Dialog>
      )}
      {over && (
        <Dialog
          title={t(over.reserved ? "work.over.title.reserved" : "work.over.title", { names: over.names, place: placeOf(over.step.to) })}
          onClose={() => setOver(null)}
          hold={() => busy !== null}
          actions={
            <>
              <button className="btn" onClick={() => setOver(null)} disabled={busy !== null}>
                {t("action.cancel")}
              </button>
              <button className="btn btn-primary" onClick={() => void send(over.step, true)} disabled={busy !== null}>
                {t("work.over.go")}
              </button>
            </>
          }
        >
          {t(over.reserved ? "work.over.body.reserved" : "work.over.body", { name: over.step.subject, place: placeOf(over.step.to) })}
        </Dialog>
      )}
      {open && (
        <OpenEnd
          order={order}
          step={open}
          onClose={() => setOpen(null)}
          onGo={(s) => {
            setOpen(null);
            void send(s, false);
          }}
        />
      )}
      {editing && <StepForm order={order} step={editing} onClose={() => setEditing(null)} />}
    </>
  );
  return { run, undo, busy, dialogs };
}
