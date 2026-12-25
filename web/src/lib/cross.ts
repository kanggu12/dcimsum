// Going from one look of the page to the next: the old one stays as a picture and the new one comes in over it, where
// the browser can (a view transition). A page that was taken away at once left the bare desk for a moment, and a fade of
// the new one alone left the glass in it without what it blurs until it had ended.
//
// While that lasts the browser draws two pictures, and a press on them is one on nothing: Chromium and WebKit say that
// the document itself was pressed, and Firefox what the bar is in. The first press ends it, and goes to what is there.

// Of a page that takes the place of another, and of the light theme and the dark one.
type How = "page" | "theme";

let going: ViewTransition | undefined;
// What the press under way is on, where the browser said that it was on something else.
let under: Element | null = null;
let listens = false;

// How the parts of a page come that stands there already: a graph is drawn from its first reading on, a bar grows. In a page
// that comes in whole they are whole as well: one motion at a time, and each of forty bars was a layer of its own to draw.
const entrances = new Set(["wipe", "stand", "grow"]);

// cross makes a change, softly.
export function cross(change: () => void, how: How) {
  const root = document.documentElement;
  if (!("startViewTransition" in document) || document.hidden || window.matchMedia("(prefers-reduced-motion: reduce)").matches) return change();
  listen();
  // A mark on the whole page has every element of it styled anew, and the theme has them all anyway.
  if (how === "theme") root.dataset.cross = how;
  // The bar stands still over both, with a note that is in it, but for one that has something over it: that goes with the
  // page. An open menu hangs under the bar.
  const bar = how === "page" && !document.querySelector("[aria-modal=true]:not(.drop-card)");
  if (bar) document.querySelectorAll(".bar, .toast").forEach((e) => e.setAttribute("data-still", ""));
  const t = document.startViewTransition(() => {
    change();
    if (how === "page") for (const a of document.getAnimations()) if (entrances.has((a as CSSAnimation).animationName)) a.finish();
  });
  going = t;
  // One that another change or a press ended early is no failure.
  t.ready.catch(() => {});
  const over = () => {
    if (going !== t) return;
    going = undefined;
    delete root.dataset.cross;
    document.querySelectorAll("[data-still]").forEach((e) => e.removeAttribute("data-still"));
  };
  t.finished.then(over, over);
}

function listen() {
  if (listens) return;
  listens = true;
  for (const type of ["pointerdown", "mousedown", "click"] as const) window.addEventListener(type, pass, true);
  // The click comes right after; one that comes later, as of a key, is another press.
  window.addEventListener("pointerup", () => void window.setTimeout(() => (under = null)), true);
}

function pass(e: MouseEvent) {
  // The copy made below.
  if (!e.isTrusted) return;
  if (e.type === "pointerdown") {
    under = null;
    if (!going) return;
    going.skipTransition();
    const at = document.elementFromPoint(e.clientX, e.clientY);
    // One that asks for another tab is the browser's own, and nothing that a page can make.
    if (e.button === 0 && !e.ctrlKey && !e.metaKey && at && at !== e.target) under = at;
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
