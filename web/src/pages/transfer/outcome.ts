// What an import comes to, in a number or two. With all of a sheet left out the page said that there were no errors, and
// then that the import was complete, with nothing in.
import type { S } from "../../api/client";

export type Came = { counts: Record<string, S["ImportCount"]>; applied: boolean; problems?: unknown[] | null };

// changesOf is how many things an import adds or changes.
export const changesOf = (r: Pick<Came, "counts">): number => Object.values(r.counts).reduce((a, c) => a + (c?.created ?? 0) + (c?.updated ?? 0), 0);

// comesTo is what to say of it: with problems how many, with nothing to add or change that, and else how many things go in
// and how many are left out. tone is the light beside the words.
export function comesTo(r: Came, left: number): { key: string; n: number; tone: "bad" | "warn" | "ok" } {
  const wrong = r.problems?.length ?? 0;
  if (wrong) return { key: "transfer.outcome.problems", n: wrong, tone: "bad" };
  const n = changesOf(r);
  if (n === 0) return { key: "transfer.outcome.nothing", n, tone: left ? "warn" : "ok" };
  if (left) return { key: r.applied ? "transfer.outcome.done_but" : "transfer.outcome.ready_but", n, tone: "ok" };
  return { key: r.applied ? "transfer.outcome.done" : "transfer.outcome.ready", n, tone: "ok" };
}
