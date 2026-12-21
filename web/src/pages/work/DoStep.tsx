// Marking a step done, which makes its change in the records. A take-out asks first, as it deletes
// cables. When the records changed since the step was planned the server says what changed, and
// the person reads that before doing it as planned or leaving it.
import { useQueryClient } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import { ApiError, api, call, ifMatch } from "../../api/client";
import { useProblemText } from "../../components/Bits";
import { Confirm, Dialog, useToast } from "../../components/Layer";
import { useT } from "../../i18n";
import { changeText, type Order, type Step } from "../../lib/work";

// What a done step can change, besides the work order: the device, its rack, its cables.
const touched = ["work-order", "work-orders", "devices", "device", "racks", "rack", "cables", "overview", "calendar"];

export function useDoStep(order: Order, after?: (s: Step) => void): { run: (s: Step) => void; busy: number | null; dialogs: ReactNode } {
  const { t } = useT();
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  const [busy, setBusy] = useState<number | null>(null);
  // The step a take-out is asked about, and the one whose records changed.
  const [asking, setAsking] = useState<Step | null>(null);
  const [changed, setChanged] = useState<{ step: Step; current: Step } | null>(null);
  const refresh = () => Promise.all(touched.map((k) => qc.invalidateQueries({ queryKey: [k] })));

  const send = async (s: Step, anyway: boolean) => {
    setBusy(s.id);
    try {
      const done = await call(
        api.POST("/work-orders/{id}/steps/{step}/done", {
          params: { path: { id: order.id, step: s.id } },
          body: anyway ? { anyway: true } : undefined,
          headers: ifMatch(s.version),
        }),
      );
      // Said before the list is read again: the last step makes the whole order done.
      const left = (order.steps ?? []).filter((x) => !x.done_at && x.id !== s.id).length;
      toast(left === 0 ? t("work.done.all") : t("work.done.toast", { n: s.seq }));
      setChanged(null);
      after?.(done);
    } catch (e) {
      if (e instanceof ApiError && e.code === "records_changed" && e.problem.current) {
        setChanged({ step: s, current: e.problem.current as Step });
      } else if (e instanceof ApiError && e.code === "version_conflict") {
        setChanged(null);
        toast(t("work.done.taken"), "warn");
      } else {
        setChanged(null);
        toast(problem(e), "bad");
      }
    } finally {
      setBusy(null);
      await refresh();
    }
  };

  const run = (s: Step) => {
    if (busy) return;
    if (s.kind === "remove") setAsking(s);
    else void send(s, false);
  };

  const noRack = t("device.no_rack");
  const dialogs = (
    <>
      {asking && (
        <Confirm
          title={t("work.remove.title", { name: asking.subject })}
          body={t(asking.delete_record ? "work.remove.body_delete" : "work.remove.body")}
          action={t("work.remove.go")}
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
              <button className="btn btn-primary" onClick={() => void send(changed.current, true)} disabled={busy !== null}>
                {t("work.changed.anyway")}
              </button>
            </>
          }
        >
          <p>{t("work.changed.body")}</p>
          <ul className="mt-3 flex list-disc flex-col gap-1.5 pl-[18px] text-ink">
            {changed.current.changes.map((c, i) => (
              <li key={i}>{changeText(t, c, changed.current, noRack)}</li>
            ))}
          </ul>
        </Dialog>
      )}
    </>
  );
  return { run, busy, dialogs };
}
