// "?add=1" on a list opens its form for a new one, so that the search can lead there from any page.
// The address loses it at once: a reload or the back button does not open the form again.
import { useEffect } from "react";
import { useSearchParams } from "react-router";

export function useAdding(open: () => void, may: boolean) {
  const [params, setParams] = useSearchParams();
  const asked = params.get("add") === "1";
  useEffect(() => {
    if (!asked) return;
    const next = new URLSearchParams(params);
    next.delete("add");
    setParams(next, { replace: true });
    if (may) open();
    // Once for each time it is asked for.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [asked]);
}
