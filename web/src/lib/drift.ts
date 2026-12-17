// Disagreements between the record and collection, in words.
import type { S } from "../api/client";
import type { Translate } from "./facts";

export const driftKinds = ["identity", "hostname", "address", "cable", "neighbor"] as const;

// driftWhat names what disagrees: "Serial", "Hostname", "Cable at eth0".
export function driftWhat(t: Translate, x: { kind: string; field: string }): string {
  switch (x.kind) {
    case "identity": {
      const k = `drift.field.${x.field}`;
      const v = t(k);
      return v === k ? x.field : v;
    }
    case "cable":
      return t("drift.cable_at", { port: x.field });
    case "neighbor":
      return t("drift.neighbor_at", { port: x.field });
    default:
      return t(`drift.kind.${x.kind}`);
  }
}

// The facts each identity field is read from, so that a page of facts can mark the one that
// disagrees: the system's own first, then its BMC's, as the drift check reads them.
const fieldFacts: Record<string, string[]> = {
  serial: ["system.serial", "bmc.system.serial"],
  manufacturer: ["system.manufacturer", "bmc.system.manufacturer"],
  model: ["system.product", "bmc.system.model"],
  hostname: ["os.hostname", "os.fqdn"],
};

// driftByFact maps the facts that disagree with the record to their disagreement. Of the facts
// a field may be read from, the one whose value is what the drift check saw is marked.
export function driftByFact(items: S["DriftItem"][], facts: S["Fact"][]): Map<string, S["DriftItem"]> {
  const out = new Map<string, S["DriftItem"]>();
  for (const x of items) {
    if (x.kind !== "identity" && x.kind !== "hostname") continue;
    const keys = fieldFacts[x.field] ?? [];
    const hit = keys.find((k) => facts.some((f) => f.key === k && f.value === x.observed)) ?? keys.find((k) => facts.some((f) => f.key === k));
    if (hit) out.set(hit, x);
  }
  return out;
}
