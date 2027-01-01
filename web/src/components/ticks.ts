// Boxes of a text that are ticked where it is read.
import { useMutation, useQueryClient, type QueryKey } from "@tanstack/react-query";
import { useProblemText } from "./Bits";
import { useToast } from "./Layer";

// useTicks stores a text that has a box ticked. It is shown at once, and what is ticked while the first is on its way goes
// after it, one at a time: each is saved on what the one before it made. key is the query that holds the record, put stores
// it as it is there, and touched are the lists that show it too. While one is on its way nothing else reads the record
// (lib/live.ts).
//
// A change that is not some fields of the record says itself how it goes into it (into), and what of an answer the next one
// needs (stored), which is the version of the record else.
export function useTicks<T extends object, C = Partial<T>>(
  key: QueryKey,
  put: (now: T, change: C) => Promise<T>,
  touched: string[],
  into: (was: T, change: C) => T = (was, change) => ({ ...was, ...(change as Partial<T>) }),
  stored: (was: T, now: T) => T = (was, now) => ({ ...was, version: (now as { version?: number }).version }),
) {
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  const m = useMutation({
    scope: { id: JSON.stringify(key) },
    onMutate: async (change: C) => {
      // An answer that was asked for before would put back what is being changed.
      await qc.cancelQueries({ queryKey: key, exact: true });
      qc.setQueryData<T>(key, (was) => was && into(was, change));
    },
    // With the change once more, whatever was read since it was made: a box that was ticked is never lost without a word.
    mutationFn: (change) => put(into(qc.getQueryData<T>(key)!, change), change),
    // Only its version: what was ticked meanwhile is in the record already, and not yet in the answer.
    onSuccess: (now) => void qc.setQueryData<T>(key, (was) => was && stored(was, now)),
    onError: (e) => toast(problem(e), "bad"),
    onSettled: () => {
      // The last of them reads the record anew, and after one that failed shows what is stored.
      if (qc.isMutating({ predicate: (x) => x.options.scope?.id === JSON.stringify(key) }) > 1) return;
      return Promise.all([key, ...touched.map((k) => [k])].map((queryKey) => qc.invalidateQueries({ queryKey })));
    },
  });
  return m.mutate;
}
