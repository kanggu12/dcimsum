// The terminal of one console on the page. The code of the terminal itself comes with the first.
import { useEffect, useRef } from "react";
import { ApiError, api, call } from "../../api/client";
import { at } from "../../lib/base";
import type { TermHandle, TermOptions } from "./term";

// loadTerm brings the code, also ahead of time: the menu asks for it as it opens.
export const loadTerm = () => import("./term");

const url = (id: string) => `${window.location.protocol === "https:" ? "wss" : "ws"}://${window.location.host}${at(`/api/v1/consoles/${encodeURIComponent(id)}/stream`)}`;

// stillThere asks whether a console goes on; undefined is a server that does not answer.
const stillThere = async (id: string): Promise<boolean | undefined> => {
  try {
    return (await call(api.GET("/consoles"))).items.some((c) => c.id === id);
  } catch (e) {
    return e instanceof ApiError && e.status >= 400 && e.status < 500 ? false : undefined;
  }
};

export function Screen({ id, label, shown, onTerm, ...on }: { id: string; label: string; shown: boolean; onTerm: (t: TermHandle | undefined) => void } & Omit<TermOptions, "url" | "there">) {
  const host = useRef<HTMLDivElement>(null);
  const term = useRef<TermHandle | undefined>(undefined);
  // What is called is always the newest, though the terminal is made once.
  const now = useRef({ ...on, onTerm });
  now.current = { ...on, onTerm };
  useEffect(() => {
    let gone = false;
    // With its typeface there before it measures a character.
    const faces = Promise.all(["400 13px", "500 13px"].map((f) => document.fonts.load(`${f} "JetBrains Mono"`))).catch(() => {});
    void Promise.all([loadTerm(), faces]).then(([m]) => {
      if (gone || !host.current) return;
      const t = m.openTerm(host.current, {
        url: url(id),
        there: () => stillThere(id),
        fresh: now.current.fresh,
        font: now.current.font,
        onSeen: (s) => now.current.onSeen(s),
        onEnd: (e) => now.current.onEnd(e),
        onAway: (a) => now.current.onAway(a),
        onTold: (w, d) => now.current.onTold(w, d),
        onRefused: () => now.current.onRefused(),
        onFind: () => now.current.onFind(),
        onFound: (a, n) => now.current.onFound(a, n),
      });
      term.current = t;
      now.current.onTerm(t);
      t.focus();
    }, (e) => !gone && now.current.onTold("error", String(e)));
    return () => {
      gone = true;
      term.current?.close();
      term.current = undefined;
    };
  }, [id]);
  useEffect(() => term.current?.font(on.font), [on.font]);
  // Brought to the front it takes the keyboard, and the size it has now.
  useEffect(() => {
    if (!shown) return;
    term.current?.fit();
    term.current?.focus();
  }, [shown]);
  return <div ref={host} role="region" aria-label={label} className="term min-h-0 min-w-0 flex-1 overflow-auto" />;
}
