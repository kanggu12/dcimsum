// A page is got together before it is opened: its code and what it shows first. The menu's words say that they will be
// pressed by being rested on, for some 100 ms before the press; any other link once it is pressed, which is 70 ms before
// the page is asked for.
import { inside } from "./base";

// How long the pointer, or the keyboard, stays on a word that is meant, in ms: shorter is only on its way over it.
const RESTS = 65;

// ahead has get called with the address of a page that is about to be opened, until the function it gives back is called.
export function ahead(get: (path: string, search: string) => void): () => void {
  let timer = 0;
  let on: Element | null = null;
  const linkAt = (e: Event) => (e.target instanceof Element ? e.target.closest<HTMLElement>("a[href], [data-to]") : null);
  const ask = (el: HTMLElement) => {
    if (el.dataset.to) return get(el.dataset.to, "");
    const a = el as HTMLAnchorElement;
    // Not a file, another site or another window.
    if (a.origin !== location.origin || a.target || a.hasAttribute("download") || a.pathname.includes("/api/")) return;
    if (a.pathname !== location.pathname) get(inside(a.pathname), a.search);
  };
  const rest = (e: Event) => {
    const el = linkAt(e);
    if (el === on) return;
    window.clearTimeout(timer);
    on = el;
    if (el && (el.dataset.to || el.closest("header"))) timer = window.setTimeout(() => ask(el), RESTS);
  };
  const press = (e: PointerEvent) => {
    const el = linkAt(e);
    if (!el || e.button !== 0) return;
    window.clearTimeout(timer);
    ask(el);
  };
  document.addEventListener("pointerover", rest, { passive: true });
  document.addEventListener("focusin", rest);
  document.addEventListener("pointerdown", press, { passive: true });
  return () => {
    window.clearTimeout(timer);
    document.removeEventListener("pointerover", rest);
    document.removeEventListener("focusin", rest);
    document.removeEventListener("pointerdown", press);
  };
}
