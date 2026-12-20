// What is on a disk: its partitions, what RAID, LVM or encryption makes of them, and the file systems
// at the end. Collection tells each of them once, with the ones it stands on as its parents.
import { rowsOf } from "./facts";

export type Volume = { name: string; type: string; size: number | null; fstype: string; label: string; mount: string; depth: number };

const text = (v: unknown) => (typeof v === "string" ? v : "");

// volumesUnder is the tree under a disk from the top down, each with how deep it is. A volume over
// two partitions of one disk comes under both, with what is on it under the first alone. A disk with a
// file system straight on it has a row of its own name, which is then the first.
export function volumesUnder(value: unknown, disk: string): Volume[] {
  const rows = rowsOf(value);
  const on = new Map<string, typeof rows>();
  for (const r of rows) for (const p of Array.isArray(r.parents) ? r.parents : []) on.set(String(p), [...(on.get(String(p)) ?? []), r]);
  const out: Volume[] = [];
  const seen = new Set<string>();
  const add = (r: (typeof rows)[number], depth: number) => {
    out.push({ name: text(r.name), type: text(r.type), size: typeof r.size_bytes === "number" ? r.size_bytes : null, fstype: text(r.fstype), label: text(r.label), mount: text(r.mount), depth });
    if (!seen.has(text(r.name))) walk(text(r.name), depth + 1);
  };
  const walk = (name: string, depth: number) => {
    seen.add(name);
    for (const r of on.get(name) ?? []) add(r, depth);
  };
  const itself = rows.find((r) => r.name === disk);
  if (itself) add(itself, 0);
  else walk(disk, 0);
  return out;
}

// mounts is what a disk is used for in a few words: where its file systems are mounted or, when
// none is, what is written on it.
export function mounts(volumes: Volume[]): string[] {
  const at = volumes.map((v) => v.mount).filter(Boolean);
  const all = at.length ? at : volumes.filter((v, i) => (volumes[i + 1]?.depth ?? 0) <= v.depth).map((v) => v.fstype || v.type);
  return [...new Set(all.filter(Boolean))];
}
