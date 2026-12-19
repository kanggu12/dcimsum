// What a list asks its server for, kept in the address bar: the search text, the filters and the
// page, so that a list can be reloaded, linked to and come back to as it was.
import { useEffect, useState } from "react";
import { useSearchParams } from "react-router";
import { useDebounced } from "../components/Fields";

type Changes = Record<string, string | number | null>;

export function useListQuery() {
  const [params, setParams] = useSearchParams();
  const q = params.get("q") ?? "";
  const [text, setText] = useState(q);
  const typed = useDebounced(text.trim(), 250);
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
  // An address changed by other means (a link, the back button) puts its text in the field.
  useEffect(() => {
    if (q !== typed) setText(q);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [q]);
  // What is typed goes to the address bar once the typing pauses.
  useEffect(() => {
    if (typed !== q) update({ q: typed });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [typed]);
  return {
    params,
    q,
    text,
    setText,
    offset: Number(params.get("offset")) || 0,
    update,
    clear: () => {
      setText("");
      setParams(new URLSearchParams(), { replace: true });
    },
  };
}
