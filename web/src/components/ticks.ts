// Boxes of a text that are ticked where it is read.
import { useMutation, useQueryClient, type QueryKey } from "@tanstack/react-query";
import { useProblemText } from "./Bits";
import { useToast } from "./Layer";

// useTicks stores a text that has a box ticked. It is shown at once, and what is ticked while the first is on its way goes
// after it, one at a time: each is saved on what the one before it made. key is the query that holds the record, put stores
// it as it is there, and touched are the lists that show it too.
export function useTicks<T extends { version: number }>(key: QueryKey, put: (now: T) => Promise<T>, touched: string[]) {
  const qc = useQueryClient();
  const toast = useToast();
  const problem = useProblemText();
  const m = useMutation({
    scope: { id: JSON.stringify(key) },
    onMutate: async (change: Partial<T>) => {
      // An answer that was asked for before would put back what is being changed.
      await qc.cancelQueries({ queryKey: key, exact: true });
      qc.setQueryData<T>(key, (was) => was && { ...was, ...change });
    },
    mutationFn: () => put(qc.getQueryData<T>(key)!),
    // Only its version: what was ticked meanwhile is in the record already, and not yet in the answer.
    onSuccess: (now) => void qc.setQueryData<T>(key, (was) => was && { ...was, version: now.version }),
    onError: (e) => toast(problem(e), "bad"),
    onSettled: () => {
      // The last of them reads the record anew, and after one that failed shows what is stored.
      if (qc.isMutating({ predicate: (x) => x.options.scope?.id === JSON.stringify(key) }) > 1) return;
      return Promise.all([key, ...touched.map((k) => [k])].map((queryKey) => qc.invalidateQueries({ queryKey })));
    },
  });
  return m.mutate;
}
