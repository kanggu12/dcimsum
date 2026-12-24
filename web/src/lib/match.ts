import { useEffect, useState } from "react";

// useMatch is whether the window answers a media query now.
export function useMatch(query: string) {
  const [yes, setYes] = useState(() => window.matchMedia(query).matches);
  useEffect(() => {
    const m = window.matchMedia(query);
    const on = () => setYes(m.matches);
    // Of another query than the first, as nothing changed for it yet.
    on();
    m.addEventListener("change", on);
    return () => m.removeEventListener("change", on);
  }, [query]);
  return yes;
}
