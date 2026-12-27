// The chain of power as rows of a tree: which part stands under which, what is folded away in a large
// installation, and what a folded part has under it that needs a look.
import type { S } from "../../api/client";

export type Node = S["PowerNode"];
export type Level = Node["level"];

// The level of the part above each level.
const above: Record<Level, Level | null> = { source: null, panel: "source", circuit: "panel", pdu: "circuit" };

// keyOf names a part across levels: a panel and a circuit may have one id.
export const keyOf = (level: string, id: number) => `${level}:${id}`;

// Hidden is what a folded part has under it: how many of each, and how many carry more than they may,
// now or when another part fails.
export type Hidden = { panel: number; circuit: number; pdu: number; over: number; would: number };

// Row is a part with how deep it stands in the tree. foldable is one with parts under it, in a tree that
// folds, and hidden is there while it is folded. pdu is the one PDU of a circuit that says nothing else than the circuit does:
// the two are a row, and a rack fed by twelve circuits half as many.
export type Row = { node: Node; key: string; depth: number; foldable: boolean; hidden?: Hidden; pdu?: Node };

export type Tree = { rows: Row[]; loosePanels: Row[]; loosePDUs: Row[]; folds: boolean };

// WHOLE is how many parts are drawn without folding any. 1,600 circuits with a PDU each were 340,000
// elements, and the page stood still for more than a second.
export const WHOLE = 150;

// troubleOf is over for a part that carries more than its rating, and would for one that would when
// another part fails.
export const troubleOf = (n: Node): "over" | "would" | null => (!n.rated_w ? null : n.load_w > n.rated_w ? "over" : n.worst_w != null && n.worst_w > n.rated_w ? "would" : null);

const levels = ["source", "panel", "circuit", "pdu"] as const;

// treeRows puts the parts in the order of the tree: each source, then each panel it feeds with its
// circuits and their PDUs under it. Panels that no source is recorded for come after the sources, and
// PDUs on no circuit last, each with the word for what they lack. In a tree that folds, folds is what
// the person opened or folded, and reach the parts that are to be in sight, whatever stands over them.
// With only the parts in trouble it is those and what is above them, all in sight.
export function treeRows(nodes: Node[], { folds = new Map(), reach = [], only = false }: { folds?: ReadonlyMap<string, boolean>; reach?: string[]; only?: boolean } = {}): Tree {
  const kids = new Map<string, Node[]>();
  const byKey = new Map(nodes.map((n) => [keyOf(n.level, n.id), n]));
  const upOf = (n: Node): string | null => {
    const up = above[n.level];
    if (!up || n.parent_id == null) return null;
    const k = keyOf(up, n.parent_id);
    // A parent left out of a narrowed chain makes its part a top one.
    return byKey.has(k) ? k : null;
  };
  const count = { source: 0, panel: 0, circuit: 0, pdu: 0 };
  for (const n of nodes) {
    count[n.level]++;
    const k = upOf(n);
    if (!k) continue;
    const list = kids.get(k);
    if (list) list.push(n);
    else kids.set(k, [n]);
  }
  // What is under each part, from the bottom up.
  const under = new Map<string, Hidden>();
  for (const l of [...levels].reverse())
    for (const n of nodes) {
      if (n.level !== l) continue;
      const sum: Hidden = { panel: 0, circuit: 0, pdu: 0, over: 0, would: 0 };
      for (const k of kids.get(keyOf(n.level, n.id)) ?? []) {
        const below = under.get(keyOf(k.level, k.id))!;
        for (const f of ["panel", "circuit", "pdu", "over", "would"] as const) sum[f] += below[f];
        if (k.level !== "source") sum[k.level]++;
        const trouble = troubleOf(k);
        if (trouble) sum[trouble]++;
      }
      under.set(keyOf(n.level, n.id), sum);
    }
  const folded = nodes.length > WHOLE && !only;
  // The levels that open by themselves: from the top down, while what is drawn stays few.
  const opens = { source: count.source + count.panel <= WHOLE, panel: false, circuit: true, pdu: true };
  const held = new Set<string>();
  for (const key of reach) {
    for (let n = byKey.get(key); n; ) {
      const up = upOf(n);
      if (!up) break;
      held.add(up);
      n = byKey.get(up);
    }
  }
  const walk = (n: Node, depth: number, out: Row[]) => {
    const key = keyOf(n.level, n.id);
    const mine = under.get(key)!;
    if (only && !troubleOf(n) && !mine.over && !mine.would) return;
    const list = kids.get(key) ?? [];
    // A circuit has a PDU or two, and is never worth folding.
    const foldable = folded && list.length > 0 && n.level !== "circuit";
    const open = !foldable || (folds.get(key) ?? (held.has(key) || opens[n.level]));
    const own = n.level === "circuit" && list.length === 1 && list[0]!.level === "pdu" && troubleOf(list[0]!) === troubleOf(n) ? list[0] : undefined;
    out.push({ node: n, key, depth, foldable, hidden: open ? undefined : mine, ...(own && { pdu: own }) });
    if (open && !own) for (const k of list) walk(k, depth + 1, out);
  };
  const tree: Tree = { rows: [], loosePanels: [], loosePDUs: [], folds: folded };
  for (const n of nodes) {
    if (upOf(n)) continue;
    if (n.level === "source") walk(n, 0, tree.rows);
    else if (n.level === "pdu") walk(n, 1, tree.loosePDUs);
    else walk(n, 1, n.level === "panel" ? tree.loosePanels : tree.rows);
  }
  return tree;
}

// Wires are the lines of the tree beside a row: through are the levels whose line goes on past it, and on whether the line that
// it hangs from goes on to another part under the same one. One that nothing stands over hangs from nothing.
export type Wires = { through: number[]; on: boolean } | null;

export function wiresOf(rows: readonly Pick<Row, "depth">[]): Wires[] {
  const out: Wires[] = [];
  // From the last row up: whether another part of each level follows before one that stands higher.
  const follows: boolean[] = [];
  for (let i = rows.length - 1; i >= 0; i--) {
    const { depth } = rows[i]!;
    out[i] = depth === 0 ? null : { through: follows.flatMap((f, l) => (f && l > 0 && l < depth ? [l] : [])), on: !!follows[depth] };
    follows.length = depth;
    follows[depth] = true;
  }
  // What stands over nothing: the first rows of a list that begins under the top.
  const top = rows[0]?.depth ?? 0;
  return top === 0 ? out : out.map((w, i) => (rows[i]!.depth === top ? null : w && { ...w, through: w.through.filter((l) => l > top) }));
}

// isOf is whether a row is of the part with a key: its own, or the PDU that stands in it.
export const isOf = (r: Row, key: string) => r.key === key || (!!r.pdu && keyOf("pdu", r.pdu.id) === key);

// below is every part under one, itself included: what goes when it fails.
export function below(nodes: Node[], level: Level, id: number): Set<string> {
  const out = new Set([keyOf(level, id)]);
  // The levels come from the top down, so one pass per level finds every part under it.
  for (const l of ["panel", "circuit", "pdu"] as const) {
    for (const n of nodes) if (n.level === l && n.parent_id != null && out.has(keyOf(above[l]!, n.parent_id))) out.add(keyOf(l, n.id));
  }
  return out;
}
