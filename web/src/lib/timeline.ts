// The states of a device over the steps of its timeline.
import type { S } from "../api/client";

export const stateCodes = ["none", "ok", "part", "failed", "off", "warning", "critical"] as const;
export type StateCode = (typeof stateCodes)[number];

// faultsAt is the worst issue open in each step: a warning, a critical one, or none.
export function faultsAt(g: Pick<S["Timeline"], "from" | "step" | "count" | "issues">): StateCode[] {
  const from = new Date(g.from).getTime();
  const out: StateCode[] = Array.from({ length: g.count }, () => "none");
  for (const i of g.issues) {
    const a = Math.max(0, Math.floor((Date.parse(i.opened_at) - from) / g.step));
    const b = i.closed_at ? Math.floor((Date.parse(i.closed_at) - from) / g.step) : g.count - 1;
    for (let k = a; k <= Math.min(b, g.count - 1); k++) if (out[k] !== "critical") out[k] = i.level === "critical" ? "critical" : "warning";
  }
  return out;
}
