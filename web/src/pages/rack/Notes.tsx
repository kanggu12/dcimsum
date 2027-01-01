// What people wrote about a rack, as it is read: in the form alone nobody would find it.
import { api, call, ifMatch, type S } from "../../api/client";
import { Prose } from "../../components/Prose";
import { useTicks } from "../../components/ticks";
import { useT } from "../../i18n";
import { rackInput } from "../../lib/draft";

export function RackNotes({ rack: r, may }: { rack: S["Rack"]; may: boolean }) {
  const { t } = useT();
  const tick = useTicks<S["Rack"]>(["rack", r.id], (now) => call(api.PUT("/racks/{id}", { params: { path: { id: r.id } }, body: rackInput(now), headers: ifMatch(now.version) })), ["racks"]);
  if (!r.description) return null;
  return (
    <section className="panel" aria-label={t("plan.notes")}>
      <div className="pane-head">
        <h2>{t("plan.notes")}</h2>
      </div>
      <div className="border-t border-line px-4 py-4 sm:px-5">
        <Prose text={r.description} onChange={may ? (description) => tick({ description }) : undefined} />
      </div>
    </section>
  );
}
