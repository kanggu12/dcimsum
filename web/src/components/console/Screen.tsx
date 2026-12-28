// The terminal of one console on the page. The code of the terminal itself comes with the first.
import { useEffect, useRef } from "react";
import { ApiError, api, call } from "../../api/client";
import { at as path } from "../../lib/base";
import type { There } from "../../lib/console";
import type { TermHandle, TermOptions } from "./term";

// loadTerm brings the code, also ahead of time: the menu asks for it as it opens.
export const loadTerm = () => import("./term");

const url = (id: string) => `${window.location.protocol === "https:" ? "wss" : "ws"}://${window.location.host}${path(`/api/v1/consoles/${encodeURIComponent(id)}/stream`)}`;

// stillThere asks whether a console goes on, and which server has it; undefined is a server that does
// not answer.
const stillThere = async (id: string): Promise<There> => {
  try {
    const r = await call(api.GET("/consoles"));
    return { there: r.items.some((c) => c.id === id), run: r.run };
  } catch (e) {
    return e instanceof ApiError && e.status >= 400 && e.status < 500 ? { there: false, run: "" } : undefined;
  }
};

type ScreenProps = {
  // id is the console shown, and undefined while another one is opened in its place. The terminal stays
  // from the first one on: what a machine printed last is what one opens the next one for.
  id: string | undefined;
  label: string;
  shown: boolean;
  restored?: boolean;
  // line stands between the two.
  line: string;
  onTerm: (t: TermHandle | undefined) => void;
} & Omit<TermOptions, "url" | "there">;

export function Screen({ id, label, shown, restored, line, onTerm, ...on }: ScreenProps) {
  const host = useRef<HTMLDivElement>(null);
  const term = useRef<TermHandle | undefined>(undefined);
  // What is called is always the newest, though the terminal is made once.
  const now = useRef({ ...on, id, line, onTerm });
  now.current = { ...on, id, line, onTerm };
  // at is the console the terminal shows, and need what it says it needs to be whole.
  const at = useRef("");
  const need = useRef({ px: 0, wish: 0 });
  // tall is how high the pane has to be: the terminal, and what stands over and under it now.
  const tall = () => {
    const el = host.current;
    const pane = el?.closest<HTMLElement>("[data-pane]");
    if (!el || !pane || !pane.offsetHeight) return;
    const { px, wish } = need.current;
    const round = pane.offsetHeight - el.offsetHeight;
    now.current.onNeed(px && px + round, wish && wish + round);
  };
  useEffect(() => {
    let gone = false;
    // The keyboard waits here for the terminal, which takes a moment to come.
    if (!restored && shown) host.current?.focus({ preventScroll: true });
    // With its typeface there before it measures a character.
    const faces = Promise.all(["400 13px", "500 13px"].map((f) => document.fonts.load(`${f} "JetBrains Mono"`, "A\u2502"))).catch(() => {});
    void Promise.all([loadTerm(), faces]).then(([m]) => {
      if (gone || !host.current || !now.current.id) return;
      at.current = now.current.id;
      const t = m.openTerm(host.current, {
        ...now.current,
        url: url(at.current),
        there: () => stillThere(at.current),
        onSeen: (s) => now.current.onSeen(s),
        onNeed: (px, wish) => ((need.current = { px, wish }), tall()),
        onFont: (px) => now.current.onFont(px),
        onQuiet: (q) => now.current.onQuiet(q),
        onUnsent: (n) => now.current.onUnsent(n),
        onEnd: (e) => now.current.onEnd(e),
        onAway: (a) => now.current.onAway(a),
        onTold: (w, d) => now.current.onTold(w, d),
        onRefused: () => now.current.onRefused(),
        onFind: () => now.current.onFind(),
        onFound: (a, n) => now.current.onFound(a, n),
      });
      term.current = t;
      now.current.onTerm(t);
      // One that somebody opened just now takes the keyboard. Those that come back as the page is read again leave it to
      // the page: a / that was meant for the search went to the shell of a machine.
      if (!restored) t.focus();
    }, (e) => !gone && now.current.onTold("error", String(e)));
    // A line that comes over the terminal takes its height from it.
    const sized = new ResizeObserver(tall);
    if (host.current) sized.observe(host.current);
    return () => {
      gone = true;
      sized.disconnect();
      term.current?.close();
      term.current = undefined;
    };
  }, []);
  useEffect(() => {
    if (!term.current || id === at.current) return;
    // While the next one is opened there is none, and it may be the same again: a port has one.
    at.current = id ?? "";
    if (!id) return;
    term.current.go(url(id), () => stillThere(id), line);
  }, [id, line]);
  useEffect(() => void term.current?.font(on.font), [on.font]);
  useEffect(() => void term.current?.grid(on.grid), [on.grid]);
  useEffect(() => void term.current?.esc(on.esc), [on.esc]);
  // Brought to the front it takes the keyboard, and the size it has now.
  useEffect(() => {
    if (!shown) return;
    term.current?.fit();
    term.current?.focus();
  }, [shown]);
  return <div ref={host} role="region" aria-label={label} tabIndex={-1} className="term min-h-0 min-w-0 flex-1 overflow-auto outline-none" onFocus={(e) => e.target === e.currentTarget && term.current?.focus()} />;
}
