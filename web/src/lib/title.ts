// The browser's tab is named after the page that is open, and who hears the page instead of seeing it is told of another
// one: the address changed, and nothing said so.
import { useEffect, useRef, useSyncExternalStore } from "react";
import { useInfo } from "../api/queries";

// Where it is said (App.tsx).
export const SAID = "page-said";

// wordsOf is what a heading says: its parts with a space between, as they stand, and after them what the page is under
// (data-up), which comes first on the page.
export function wordsOf(head: Element): string {
  const [own, up]: [string[], string[]] = [[], []];
  const walk = (at: Node, over: boolean) => {
    if (at.nodeType === Node.TEXT_NODE) (over ? up : own).push(at.textContent!.trim());
    else at.childNodes.forEach((c) => walk(c, over || (c instanceof Element && c.hasAttribute("data-up"))));
  };
  walk(head, false);
  return [own, up].map((l) => l.filter(Boolean).join(" ")).filter(Boolean).join(" - ");
}

// useTitle names the tab.
export function useTitle(title: string | undefined) {
  const name = useInfo().data?.name || "dcimsum";
  useEffect(() => tell(title, name), [title, name]);
}

function tell(title: string | undefined, name: string) {
  const whole = title ? `${title} - ${name}` : name;
  if (document.title === whole) return;
  document.title = whole;
  const said = document.getElementById(SAID);
  if (said && title) said.textContent = title;
}

// What the heading says while it is over the top of the window: a link to a part of a page leads past it, and on a phone, whose bar
// has no menu, nothing said which device one was looking at. mark is how it is, as the light before its name.
type Past = { words: string; mark: string };
let past: Past | null = null;
const told = new Set<() => void>();
const tellPast = (next: Past | null) => {
  if (next?.words === past?.words && next?.mark === past?.mark) return;
  past = next;
  told.forEach((f) => f());
};
const listen = (f: () => void) => {
  told.add(f);
  return () => void told.delete(f);
};
export const usePast = () => useSyncExternalStore(listen, () => past);

// useTitled gives what is put on a page's heading, whose words the tab is named by.
export function useTitled<T extends HTMLElement>() {
  const head = useRef<T>(null);
  const name = useInfo().data?.name || "dcimsum";
  // With every change of the page, as the heading can be a name that is on its way.
  const over = useRef(false);
  const say = () => {
    const el = head.current;
    tellPast(el && over.current ? { words: wordsOf(el), mark: el.querySelector(".dot")?.className ?? "" } : null);
  };
  useEffect(() => {
    tell(head.current ? wordsOf(head.current) : undefined, name);
    say();
  });
  useEffect(() => {
    const el = head.current;
    if (!el) return;
    // Under the bar, which lies over the page's first 48 px.
    const see = new IntersectionObserver(
      ([e]) => {
        over.current = !!e && !e.isIntersecting && e.boundingClientRect.top < 48;
        say();
      },
      { rootMargin: "-48px 0px 0px" },
    );
    see.observe(el);
    return () => {
      see.disconnect();
      over.current = false;
      tellPast(null);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- it reads what is there
  }, []);
  return head;
}
