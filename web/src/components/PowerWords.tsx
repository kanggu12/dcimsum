// The words and lights of orders to devices' BMCs: what was asked, what became of it and why not.
import { api, call, type S } from "../api/client";
import { useT } from "../i18n";
import { hasWay } from "../lib/ways";
import { useErrorText } from "../pages/device/parts";

type Order = S["PowerAction"];

// hasBMC tells whether there is a BMC to give orders to.
export const hasBMC = (d: S["Device"]) => hasWay(d, "bmc");

// The light of each end. What was sent and not seen to happen is amber: it may have worked.
const dots: Record<Order["state"], string> = {
  queued: "dot-info",
  running: "dot-info",
  already: "dot-ok",
  confirmed: "dot-ok",
  sent: "dot-warn",
  failed: "dot-bad",
  canceled: "",
  interrupted: "dot-bad",
};

// useOrderWords gives an order in words: what was asked, and why it did not work.
export function useOrderWords() {
  const { t } = useT();
  const errorText = useErrorText();
  // The classes that mean something else for an order than for a collection have words of their own.
  const why = (cls: string) => {
    if (!cls) return "";
    const k = `power.why.${cls}`;
    const w = t(k);
    return w === k ? errorText(cls) : w;
  };
  const what = (o: Pick<Order, "action" | "boot_device" | "boot_always"> & Partial<Pick<Order, "via" | "outlet">>) => {
    // One outlet of a PDU is named, and how it was switched; through the outlets of a device, the
    // order says so after its name.
    if (o.via === "outlet") return t(`outlets.what.${o.action}`, { outlet: o.outlet ?? "" });
    if (o.via === "outlets") return t("outlets.what.through", { what: t(`power.order.${o.action}`) });
    const name = t(`power.order.${o.action}`);
    if (o.action !== "boot") return name;
    const when = o.boot_device === "none" ? "" : `, ${t(o.boot_always ? "power.boot.always" : "power.boot.once")}`;
    return `${name}: ${t(`power.boot.${o.boot_device}`)}${when}`;
  };
  return { what, why };
}

// endKey is the words of an order's end: one through outlets is confirmed by reading the outlets
// back from their PDUs.
const endKey = (o: Pick<Order, "state" | "via">) => (o.state === "confirmed" && o.via !== "bmc" ? "outlets.end.confirmed" : `power.end.${o.state}`);

// OrderEnd is what became of an order, as a light and words. Why it was not seen to happen is told
// by those words already.
export function OrderEnd({ o }: { o: Order }) {
  const { t } = useT();
  const { why } = useOrderWords();
  const reason = o.state === "failed" || (o.state === "sent" && o.error_class !== "not_seen") ? why(o.error_class) : "";
  return (
    <span className="inline-flex items-center gap-2">
      <span className={`dot ${dots[o.state]}`} />
      <span>
        {t(endKey(o))}
        {reason && `: ${reason}`}
      </span>
    </span>
  );
}

// usePowerEnd tells how orders ended in a note: one device's by its name, many by how many ended
// which way.
export function usePowerEnd() {
  const { t } = useT();
  const { what, why } = useOrderWords();
  return async (job: S["Job"], who: { name?: string; n: number }): Promise<{ text: string; tone: "ok" | "bad" | "warn" }> => {
    const count = (k: string) => Number((job.summary as Record<string, unknown> | null)?.[k]) || 0;
    const bad = count("failed") + count("interrupted");
    const tone = bad > 0 ? "bad" : count("sent") + count("canceled") > 0 ? "warn" : "ok";
    if (who.n === 1) {
      const list = await call(api.GET("/power/actions", { params: { query: { job_id: job.id, limit: 1 } } })).catch(() => null);
      const o = list?.items[0];
      if (o) {
        const reason = o.state === "failed" || (o.state === "sent" && o.error_class !== "not_seen") ? why(o.error_class) : "";
        const end = `${what(o)}. ${t(endKey(o))}${reason ? `: ${reason}` : ""}`;
        const one = o.state === "failed" || o.state === "interrupted" ? "bad" : o.state === "sent" || o.state === "canceled" ? "warn" : "ok";
        return { text: who.name ? `${who.name}: ${end}` : end, tone: one };
      }
    }
    if (tone === "ok") return { text: t("power.all_done", { n: who.n }), tone };
    const parts = (["confirmed", "already", "sent", "failed", "canceled", "interrupted"] as const).filter((k) => count(k) > 0).map((k) => `${t(`power.end.${k}`)} ${count(k)}`);
    return { text: parts.length ? parts.join(", ") : t(`job.state.${job.state}`), tone: parts.length ? tone : "bad" };
  };
}
