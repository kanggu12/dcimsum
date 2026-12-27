// How a node of a cluster is, as a light and in words, wherever one is shown.
import type { S } from "../api/client";
import { ago, useT } from "../i18n";
import { nodeLight, nodeState, nodeWhy, type NodeState } from "../lib/cluster";

export function NodeDot({ state }: { state: NodeState }) {
  const { t } = useT();
  return <span className={`dot ${nodeLight[state]}`} role="img" aria-label={t(`node.state.${state}`)} />;
}

export function NodeWord({ state, title, className = "" }: { state: NodeState; title?: string; className?: string }) {
  const { t } = useT();
  return (
    <span className={`inline-flex items-center gap-2 whitespace-nowrap ${className}`} title={title}>
      <span className={`dot ${nodeLight[state]}`} aria-hidden="true" />
      {t(`node.state.${state}`)}
    </span>
  );
}

// NodeReason is why a node is as it is, and who said so.
export function NodeReason({ node, className = "" }: { node: Pick<S["ClusterNode"], "state" | "says" | "reason" | "set_by">; className?: string }) {
  const { t } = useT();
  const why = nodeWhy(node);
  if (!why) return null;
  return (
    <span className={className} title={[node.says, node.reason].filter(Boolean).join("\n")}>
      <span className={why.data ? "mono" : ""}>{why.text}</span>
      {node.set_by && <span className="ml-1.5 text-ink-3">{t("clusters.by", { who: node.set_by })}</span>}
    </span>
  );
}

// DeviceNodes is what the clusters say of a device in one word, with each of them on the light: for a
// list, where there is room for no more, and on a narrower window only for the light.
export function DeviceNodes({ nodes }: { nodes: S["DeviceNode"][] }) {
  const ctx = useT();
  const { t } = ctx;
  const state = nodeState(nodes);
  if (!state) return null;
  const title = nodes
    .map((n) => [n.cluster, t(`node.state.${n.stale ? "unknown" : n.state}`), n.reason || n.says, n.stale && t("detail.node.stale", { at: ago(ctx, n.answered_at) })].filter(Boolean).join(", "))
    .join("\n");
  return (
    // A line high also where only the light is: it stood over the middle of its row.
    <span title={title} className={`flex h-5 w-fit items-center gap-2 whitespace-nowrap ${state === "down" ? "text-bad" : state === "firing" ? "text-warn" : state === "ready" ? "text-ink-3" : "text-ink"}`}>
      <NodeDot state={state} />
      <span className="hidden min-[1480px]:inline" aria-hidden="true">
        {t(`node.state.${state}`)}
      </span>
    </span>
  );
}
