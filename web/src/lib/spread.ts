// How the machines of an installation are spread over a measure: how many of them there are in each of its steps.
// One average of a hundred machines hides that half of them rest and half are at their limit; this is what shows it.

export type Spread = { from: number; to: number; step: number; counts: number[]; median: number | null; most: number | null; n: number };

// spreadOf counts values into steps from one number to another. What is outside is counted into the outermost.
export function spreadOf(values: readonly (number | null | undefined)[], from: number, to: number, steps: number): Spread {
  const v = values.filter((x): x is number => x != null && Number.isFinite(x)).sort((a, b) => a - b);
  const step = (to - from) / steps;
  const counts = Array.from({ length: steps }, () => 0);
  for (const x of v) counts[Math.min(steps - 1, Math.max(0, Math.floor((x - from) / step)))]!++;
  return { from, to, step, counts, n: v.length, median: v.length ? v[Math.floor((v.length - 1) / 2)]! : null, most: v.length ? v[v.length - 1]! : null };
}

// versions is how many machines have each version of something, the newest first: with numbers in them compared as
// numbers, so that 1.20 comes before 1.9.
export function versions<T>(list: readonly T[], of: (x: T) => string): { version: string; items: T[] }[] {
  const by = new Map<string, T[]>();
  for (const x of list) {
    const v = of(x);
    if (!v) continue;
    // Thousands of machines have the same one: a new list for each of them took most of a second.
    const same = by.get(v);
    if (same) same.push(x);
    else by.set(v, [x]);
  }
  return [...by].map(([version, items]) => ({ version, items })).sort((a, b) => newer(a.version, b.version));
}

function newer(a: string, b: string): number {
  const cut = (s: string) => s.split(/(\d+)/).map((p, i) => (i % 2 ? Number(p) : p));
  const [x, y] = [cut(a), cut(b)];
  for (let i = 0; i < Math.max(x.length, y.length); i++) {
    const [p, q] = [x[i] ?? "", y[i] ?? ""];
    if (p === q) continue;
    if (typeof p === "number" && typeof q === "number") return q - p;
    return String(q).localeCompare(String(p));
  }
  return 0;
}
