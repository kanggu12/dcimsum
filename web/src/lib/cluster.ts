// What the clusters say of their nodes, as the pages show it: the states with their lights and
// colours, and the one state that many of them come to.
import type { S } from "../api/client";

// The states of a node, the worst first (model.NodeStates).
export const nodeStates = ["down", "firing", "drained", "unknown", "ready"] as const;
export type NodeState = (typeof nodeStates)[number];

// The light of each state (styles/app.css). One that was set aside is no fault: it has the empty ring
// that a device out of use has.
export const nodeLight: Record<NodeState, string> = {
  down: "hp-critical",
  firing: "hp-warning",
  drained: "led-offline",
  unknown: "",
  ready: "dot-ok",
};

// The colour of each in a strip of them, where what is well is quiet and what is not known hollow.
export const nodePaint: Record<NodeState, { colour: string; hollow?: boolean }> = {
  down: { colour: "var(--bad-dot)" },
  firing: { colour: "var(--warn-dot)" },
  drained: { colour: "var(--ink-2)" },
  unknown: { colour: "var(--ink-3)", hollow: true },
  ready: { colour: "var(--fine)" },
};

// nodeState is what the clusters say of a device together: the worst of it. What a cluster said
// before it stopped answering is not known to be so now. Nothing is a device that is a node of none.
export function nodeState(nodes: Pick<S["DeviceNode"], "state" | "stale">[] | undefined): NodeState | undefined {
  const all = (nodes ?? []).map((n) => (n.stale ? "unknown" : n.state));
  return nodeStates.find((s) => all.includes(s));
}

// nodeWhy is why a node is as it is: the reason the cluster has for it, or else its own words for the
// state, which say more than "Down". One that is ready needs none.
export function nodeWhy(n: Pick<S["ClusterNode"], "state" | "says" | "reason">): { text: string; data: boolean } | undefined {
  if (n.reason) return { text: n.reason, data: false };
  return n.state !== "ready" && n.says ? { text: n.says, data: true } : undefined;
}

// splitFilter reads the one filter of the list of devices for clusters: a state, a cluster ("#3"), or
// a state in a cluster ("#3:down").
export function splitFilter(v: string): { cluster: string | null; node: string | null } {
  const m = /^#(\d+)(?::(\w+))?$/.exec(v);
  return m ? { cluster: m[1]!, node: m[2] ?? null } : { cluster: null, node: v || null };
}
export const joinFilter = (cluster: string, node: string) => (cluster ? `#${cluster}${node ? `:${node}` : ""}` : node);
