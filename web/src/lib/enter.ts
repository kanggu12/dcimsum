// How the pictures of a page come in: a graph is drawn from its first reading on, a bar grows, the racks of the wall rise
// one after the other, and figures turn to what they are. Once, when it first stands on the page and can be seen: what
// is further down waits for the page to be scrolled to it. The page itself comes first (cross.ts): until it is there its
// pictures wait, so that there is one motion at a time.
//
// That is for a page that is opened for the first time here. Who comes back to one has work to do on it: its figures stand
// there at once, to be read (what became another meanwhile turns, as ever), and its pictures come all together with the
// page, in a quarter of a second.
//
// What comes in is found by its class as it is put on the page (kinds, below), and stands as the first moment of its
// motion has it (data-held in app.css) from before it is drawn until its turn. Where nothing is to move (motion.ts) and in
// a window nobody sees, everything stands there whole from the start.
import { calm } from "./motion";

const GLIDE = "cubic-bezier(0.22, 1, 0.36, 1)";

type Kind = { frames: Keyframe[]; ms: number };
const kinds: Record<string, Kind> = {
  // Past its other edges, for what is drawn over them.
  wipe: { frames: [{ clipPath: "inset(-20px 100% -20px 0)" }, { clipPath: "inset(-20px -20px -20px 0)" }], ms: 800 },
  stand: { frames: [{ clipPath: "inset(100% -10px 0 -10px)" }, { clipPath: "inset(0 -10px 0 -10px)" }], ms: 620 },
  grow: { frames: [{ transform: "scaleX(0)" }, { transform: "none" }], ms: 560 },
};
const SOME = Object.keys(kinds).map((k) => `.in-${k}`).join();
// What comes in by itself has this and is told when (turns).
const SELF = "[data-comes]";
// How long a picture takes on a page that somebody comes back to.
const SHORT = 240;
// A list of hundreds of bars is there at once: they are looked down and not at.
const MOST = 150;
// How far apart the panes of a page begin, and how long the last of them waits at the most.
const APART = 40;
const LAST = 320;

const turns = new WeakMap<Element, (delay: number) => void>();
// comes has f told when it is the turn of an element, which has data-comes.
export function comes(el: Element, f: (delay: number) => void): () => void {
  turns.set(el, f);
  return () => void turns.delete(el);
}

// Those that wait, by the box they are seen by: a part of a drawing by all of it, and a bar, which has no width while it
// waits, by what it is in.
const waiting = new Map<Element, Element[]>();
// Those that are in sight while a page is still coming in.
const ready = new Set<Element>();
let coming = false;
let sight: IntersectionObserver | undefined;

const boxOf = (el: Element) => el.closest("svg") ?? (el.matches(".in-grow") ? (el.parentElement ?? el) : el);

function hold(found: Iterable<Element>) {
  for (const el of found) {
    if (el.hasAttribute("data-held")) continue;
    el.setAttribute("data-held", "");
    const box = boxOf(el);
    const with_ = waiting.get(box);
    if (with_) with_.push(el);
    else {
      waiting.set(box, [el]);
      sight!.observe(box);
    }
  }
}

// begin has the pictures in these boxes come in, those of one pane together and the panes from the top down.
function begin(boxes: Iterable<Element>) {
  const all = [...boxes].filter((b) => waiting.has(b) && b.isConnected);
  if (!all.length) return;
  const at = new Map<Element, { x: number; y: number }>();
  for (const b of all) {
    const pane = b.closest(".panel") ?? b;
    const r = at.has(pane) ? undefined : pane.getBoundingClientRect();
    if (r) at.set(pane, { x: r.left, y: r.top });
  }
  const order = [...at].sort(([, a], [, b]) => a.y - b.y || a.x - b.x).map(([p]) => p);
  for (const b of all) {
    const late = Math.min(LAST, order.indexOf(b.closest(".panel") ?? b) * APART);
    for (const el of waiting.get(b) ?? []) play(el, late);
    waiting.delete(b);
  }
}

// Those that are on their way.
const going = new Set<Element>();
// stands is whether the picture that an element is in is there, whole.
export function stands(el: Element) {
  const all = el.closest(SOME);
  return !all || !(all.hasAttribute("data-held") || going.has(all));
}
function play(el: Element, late: number, short?: boolean) {
  el.removeAttribute("data-held");
  const own = turns.get(el);
  if (own) return own(late);
  for (const [name, { frames, ms }] of Object.entries(kinds)) {
    if (!el.classList.contains(`in-${name}`)) continue;
    // Several of a kind in one drawing come one after the other (data-late, in ms).
    const run = el.animate(frames, { duration: short ? SHORT : ms, easing: GLIDE, delay: short ? 0 : late + (Number((el as HTMLElement | SVGElement).dataset.late) || 0), fill: "backwards" });
    going.add(el);
    run.onfinish = run.oncancel = () => going.delete(el);
  }
}

// aside has the pictures wait while a page comes in, and here lets them.
export const aside = () => void (coming = true);
export function here() {
  coming = false;
  const boxes = [...ready];
  ready.clear();
  begin(boxes);
}

// letAll has everything there at once, as when nothing is to move from now on.
function letAll() {
  for (const [box, list] of waiting) {
    sight?.unobserve(box);
    for (const el of list) {
      el.removeAttribute("data-held");
      turns.get(el)?.(-1);
    }
  }
  waiting.clear();
  ready.clear();
}

// What came in place of the blocks that waited for it (.arrive, Skeleton.tsx) fades in, once. Glass stays, and what is on
// it comes: glass inside something that is not whole yet has nothing behind it to blur, and turned dull and clear again.
// The names of the page and of its panes stood there with the blocks, and went out and came again. It was a rule of the
// styles that asked what each of them has in it (:has), and whatever changed on a page had all of it styled anew for that:
// a tenth of a second in a hall of a thousand machines.
const arrived = new WeakSet<Element>();
function arrive(el: Element) {
  if (arrived.has(el)) return;
  arrived.add(el);
  const has = (e: Element, what: string) => e.matches(what) || !!e.querySelector(what);
  const parts = !el.querySelector(".panel")
    ? [el]
    : [
        ...el.querySelectorAll(".panel > :not(.pane-head), h1 ~ *"),
        ...[...el.querySelectorAll(".pane-head > *")].filter((e) => !has(e, "h2")),
        ...[...el.children].filter((e) => !has(e, ".panel, h1")),
      ];
  for (const e of new Set(parts)) e.animate({ opacity: [0, 1] }, { duration: 260, easing: GLIDE, fill: "backwards" });
}

// The panes of a page come up one after the other the first time that the page is opened here, whether what is in them has
// come yet or not: those that take the place of the blocks that waited for it stand there, and so do all of them when
// somebody comes back. What they show comes in then as ever. Those with blocks in them only fade in: what takes their place
// can come at any moment of it, and stands where they are to be.
const risen = new Set<string>();
const UP = 8;
function rise(panes: HTMLElement[]) {
  const high = window.innerHeight;
  panes
    .map((el) => ({ el, r: el.getBoundingClientRect() }))
    .filter(({ r }) => r.height > 0 && r.top < high && r.bottom > 0)
    .sort((a, b) => a.r.top - b.r.top || a.r.left - b.r.left)
    .forEach(({ el }, i) => el.animate([{ opacity: 0, transform: el.querySelector(".skeleton") ? "none" : `translateY(${UP}px)` }, { opacity: 1, transform: "none" }], { duration: 420, easing: GLIDE, delay: Math.min(LAST, i * APART), fill: "backwards" }));
}

// plain is an address without the stroke at its end: the overview has one or not, by how it was come to where the app is
// under a path.
const plain = (path: string) => path.replace(/\/+$/, "");
// The pages whose pictures came in before, by their address: a tab that is opened for the first time has none of them yet.
const seen = new Set<string>();
let visit = { path: "", again: false };
// comesBack is whether somebody comes back to the page at this address, for as long as they are on it.
export function comesBack(address: string) {
  const path = plain(address);
  if (visit.path !== path) visit = { path, again: seen.has(path) };
  return visit.again;
}

// watchEntrances follows what is put on a page, until the function that it gives is called. pageNow names the page.
export function watchEntrances(root: Element, pageNow: () => string): () => void {
  if (!("IntersectionObserver" in window)) return () => {};
  sight = new IntersectionObserver((list) => {
    const now = list.filter((e) => e.isIntersecting).map((e) => e.target);
    for (const b of now) sight!.unobserve(b);
    if (coming) now.forEach((b) => ready.add(b));
    else begin(now);
  });
  const of = (from: Element, what: string) => [...(from.matches(what) ? [from] : []), ...from.querySelectorAll(what)];
  const come = (els: Element[]) => {
    const again = comesBack(window.location.pathname);
    if (!els.length || els.length > MOST) return;
    seen.add(plain(window.location.pathname));
    if (again) els.forEach((el) => el.matches(SOME) && play(el, 0, true));
    else hold(els);
  };
  const look = (added: Element[]) => {
    if (calm() || document.hidden) return;
    const page = pageNow();
    if (!risen.has(page)) {
      const panes = added.flatMap((el) => of(el, ".panel") as HTMLElement[]).filter((el) => !el.matches(".fixed, .absolute") && !el.parentElement!.closest(".panel"));
      if (panes.length) {
        risen.add(page);
        rise(panes);
      }
    }
    added.flatMap((el) => of(el, ".arrive")).forEach(arrive);
    come(added.flatMap((el) => of(el, `${SOME},${SELF}`)));
  };
  // Heard before anything of it is drawn.
  const put = new MutationObserver((list) => {
    // Of a page that was left, what waited to be seen.
    for (const b of waiting.keys()) if (!b.isConnected) (sight!.unobserve(b), waiting.delete(b), ready.delete(b));
    // A table that stood there with rows of blocks is told that it has its own by its class.
    if (!calm() && !document.hidden) for (const { target: el } of list) if (el instanceof Element && el.matches(".arrive")) arrive(el);
    look(list.flatMap((m) => [...m.addedNodes].filter((n) => n instanceof Element && n.isConnected) as Element[]));
  });
  put.observe(root, { childList: true, subtree: true });
  look([root]);
  const stop = () => calm() && letAll();
  const turned = new MutationObserver(stop);
  turned.observe(document.documentElement, { attributeFilter: ["data-calm"] });
  // On paper all of it is there.
  window.addEventListener("beforeprint", letAll);
  return () => {
    put.disconnect();
    turned.disconnect();
    window.removeEventListener("beforeprint", letAll);
    letAll();
    sight?.disconnect();
  };
}
