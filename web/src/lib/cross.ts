// Going from one look of the page to the next: the old one stays as a picture and the new one comes in over it, where
// the browser can (a view transition). A page that was taken away at once left the bare desk for a moment, and a fade of
// the new one alone left the glass in it without what it blurs until it had ended.
//
// While that lasts the browser draws two pictures, and a press on them is one on nothing: Chromium and WebKit say that
// the document itself was pressed. The first press ends it, and goes to what is there.

// Of a page that takes the place of another, and of the light theme and the dark one.
type How = "page" | "theme";

let going: ViewTransition | undefined;
// What the press under way is on, where the browser said that it was on nothing.
let under: Element | null = null;
let listens = false;

// cross makes a change, softly.
export function cross(change: () => void, how: How) {
  const root = document.documentElement;
  if (!("startViewTransition" in document) || document.hidden || window.matchMedia("(prefers-reduced-motion: reduce)").matches) return change();
  listen();
  root.dataset.cross = how;
  // The bar stands still over both, but for one that has something over it: that goes with the page.
  root.toggleAttribute("data-bar", how === "page" && !document.querySelector("[aria-modal=true], .toast"));
  const t = document.startViewTransition(change);
  going = t;
  // One that another change or a press ended early is no failure.
  t.ready.catch(() => {});
  const over = () => {
    if (going !== t) return;
    going = undefined;
    delete root.dataset.cross;
    root.removeAttribute("data-bar");
  };
  t.finished.then(over, over);
}

function listen() {
  if (listens) return;
  listens = true;
  for (const type of ["pointerdown", "mousedown", "click"] as const) window.addEventListener(type, pass, true);
}

function pass(e: MouseEvent) {
  // The copy made below.
  if (!e.isTrusted) return;
  if (e.type === "pointerdown") {
    under = null;
    if (!going) return;
    going.skipTransition();
    const at = document.elementFromPoint(e.clientX, e.clientY);
    if (at && at !== e.target && (e.target === document.documentElement || e.target === document.body)) under = at;
  }
  if (!under) return;
  const on = under;
  if (e.type === "click") {
    under = null;
    // Let go somewhere else, it is no press on it.
    const now = document.elementFromPoint(e.clientX, e.clientY);
    if (!now || !(on.contains(now) || now.contains(on))) return;
  }
  e.stopImmediatePropagation();
  const copy = e instanceof PointerEvent ? new PointerEvent(e.type, e) : new MouseEvent(e.type, e);
  const goes = on.dispatchEvent(copy);
  // One that is held back here has no press of the mouse after it.
  if (e.type !== "pointerdown" || !goes) e.preventDefault();
  // The browser gives the keyboard to what was pressed only by itself.
  if (goes && e.type === "mousedown") on.closest<HTMLElement>("a[href], button, input, textarea, [tabindex]")?.focus({ preventScroll: true });
}
