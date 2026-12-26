// What a list asks its server for, kept in the address bar: the search text, the filters and the
// page, so that a list can be reloaded, linked to and come back to as it was.
import { useEffect, useState } from "react";
import { useSearchParams } from "react-router";
import { useDebounced } from "../components/Fields";
import { offsetOf } from "./route";

type Changes = Record<string, string | number | null>;

// useSought is the search field of a list and the address bar, each of which follows the other. What is typed goes to the
// address once the typing pauses (send), and the list asks with what is there. An address that changes by other means (a
// link, the menu, Back) puts its own text in the field: the field kept the old words, and the list went on asking with them.
export function useSought(q: string, send: (q: string) => void, wait = 250): [text: string, setText: (text: string) => void] {
  const [text, setText] = useState(q);
  const typed = useDebounced(text.trim(), wait);
  useEffect(() => {
    if (q !== typed) setText(q);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [q]);
  useEffect(() => {
    if (typed !== q) send(typed);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [typed]);
  return [text, setText];
}

export function useListQuery() {
  const [params, setParams] = useSearchParams();
  const q = params.get("q") ?? "";
  const update = (changes: Changes, keepPage = false) => {
    const next = new URLSearchParams(params);
    for (const [k, v] of Object.entries(changes)) {
      if (v === null || v === "" || v === 0) next.delete(k);
      else next.set(k, String(v));
    }
    // Another filter starts at its first page.
    if (!keepPage) next.delete("offset");
    setParams(next, { replace: true });
  };
  const [text, setText] = useSought(q, (typed) => update({ q: typed }));
  return {
    params,
    q,
    text,
    setText,
    offset: offsetOf(params),
    update,
    clear: () => {
      setText("");
      setParams(new URLSearchParams(), { replace: true });
    },
  };
}
