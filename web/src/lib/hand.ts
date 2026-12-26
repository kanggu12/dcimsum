// The light that follows the hand: the edge of the pane under the pointer is brighter near it, and a line at the left of
// a table goes along to the row under it. Both are one thing each for the whole page, laid over it where they are wanted,
// so that no pane listens for itself; a pointer that rests costs nothing, and one that moves is looked at once a frame.
// While the page scrolls there is none, and the rows that pass under the pointer turn at once and not softly (.table in
// app.css): what passes there is nobody's choice, and to look for it and to draw it anew took frames from the scrolling. A
// finger has none of it, nor has who wants nothing to move (motion.ts).
import { calm } from "./motion";

// How far the light goes from the pointer, in pixels.
const FAR = 240;
// How long the page has to stand still until there is one again, in milliseconds.
const STILL = 140;

export function followHand(page: HTMLElement): () => void {
  const make = (name: string) => {
    const el = document.createElement("div");
    el.className = name;
    el.setAttribute("aria-hidden", "true");
    el.setAttribute("data-drawing", "");
    document.body.append(el);
    return el;
  };
  const [rim, line] = [make("hand-rim"), make("hand-line")];
  // Its four sides, each as far as the light goes. One mask over the whole pane had the edge of a list as long as its rows
  // drawn whole for every step of the pointer.
  const sides = [0, 1, 2, 3].map(() => rim.appendChild(document.createElement("i")));
  let last: { x: number; y: number; on: Element | null } | null = null;
  let frame = 0;
  let row: Element | null = null;
  let rest = 0;
  let scrolled = false;
  // Set while the page scrolls.
  let scrolls: number | undefined;

  const put = (el: HTMLElement, x: number, y: number, w: number, h: number) => {
    el.style.width = `${w}px`;
    el.style.height = `${h}px`;
    el.style.transform = `translate(${x + window.scrollX}px, ${y + window.scrollY}px)`;
  };
  // light puts it on the edge of a pane so large, for a pointer there in it.
  const light = (w: number, h: number, x: number, y: number) => {
    const [x0, x1, y0, y1] = [Math.max(0, x - FAR), Math.min(w, x + FAR), Math.max(1, y - FAR), Math.min(h - 1, y + FAR)];
    const at = [
      [x0, 0, x1 - x0, y < FAR ? 1 : 0],
      [x0, h - 1, x1 - x0, h - y < FAR ? 1 : 0],
      [0, y0, x < FAR ? 1 : 0, y1 - y0],
      [w - 1, y0, w - x < FAR ? 1 : 0, y1 - y0],
    ] as const;
    at.forEach(([left, top, wide, high], i) => {
      const s = sides[i]!.style;
      s.transform = `translate(${left}px, ${top}px)`;
      s.width = `${Math.max(0, wide)}px`;
      s.height = `${Math.max(0, high)}px`;
      s.backgroundImage = wide > 0 && high > 0 ? `radial-gradient(${FAR}px circle at ${x - left}px ${y - top}px, var(--near), transparent)` : "none";
    });
  };
  const look = () => {
    frame = 0;
    if (scrolls !== undefined) return;
    if (scrolled && last) {
      const under = document.elementFromPoint(last.x, last.y);
      last.on = under && page.contains(under) ? under : null;
    }
    scrolled = false;
    const on = last?.on?.isConnected && !calm() ? last.on : null;
    const pane = on?.closest(".panel:not(.fixed, .absolute)") ?? null;
    const now = on?.closest(".table tbody tr:not(:has(.skeleton))") ?? null;
    rim.toggleAttribute("data-on", !!pane);
    line.toggleAttribute("data-on", !!now);
    // One that is not seen takes no place either: left where it was, it made a shorter page as long as the one before.
    const away = () => {
      if (!rim.hasAttribute("data-on")) put(rim, 0, 0, 0, 0);
      if (!line.hasAttribute("data-on")) put(line, 0, 0, 0, 0);
    };
    window.clearTimeout(rest);
    if (last?.on && !last.on.isConnected) away();
    else if (!pane || !now) rest = window.setTimeout(away, 260);
    if (pane && last) {
      const b = pane.getBoundingClientRect();
      put(rim, b.left, b.top, b.width, b.height);
      light(b.width, b.height, last.x - b.left, last.y - b.top);
    }
    if (now) {
      const b = now.getBoundingClientRect();
      // Under the head that stays, and in the pane where the table is wider than it.
      const head = now.closest("table")!.tHead?.getBoundingClientRect().bottom ?? b.top;
      const left = Math.max(b.left, now.closest(".panel")?.getBoundingClientRect().left ?? b.left);
      const top = Math.max(b.top, head);
      // From one row to the next it glides, and to another table it does not.
      line.toggleAttribute("data-glides", !!row?.isConnected && row !== now && row.closest("table") === now.closest("table"));
      put(line, left, top, 2, Math.max(0, b.bottom - top));
    }
    row = now;
  };
  const soon = () => void (frame ||= requestAnimationFrame(look));
  const onMove = (e: PointerEvent) => {
    if (e.pointerType !== "mouse") return;
    last = { x: e.clientX, y: e.clientY, on: e.target instanceof Element && page.contains(e.target) ? e.target : null };
    soon();
  };
  // The tables have the mark, and not the page: whatever is told by one of the page's is asked of all that is on it.
  let rolling: Element[] = [];
  const roll = (on: boolean) => {
    if (on) rolling = [...page.querySelectorAll(".table")];
    for (const e of rolling) e.toggleAttribute("data-rolling", on);
    if (!on) rolling = [];
  };
  // What is under a pointer that rests is another thing once the page has moved, or a box in it.
  const onScroll = (e: Event) => {
    scrolled = true;
    if (e.target !== document) {
      if (last) soon();
      return;
    }
    if (scrolls === undefined) {
      rim.removeAttribute("data-on");
      line.removeAttribute("data-on");
      row = null;
      roll(true);
    }
    window.clearTimeout(scrolls);
    scrolls = window.setTimeout(() => {
      scrolls = undefined;
      roll(false);
      if (last) soon();
    }, STILL);
  };
  const onLeave = () => {
    last = null;
    soon();
  };
  const grows = new ResizeObserver(soon);
  grows.observe(page);
  document.addEventListener("pointermove", onMove, { passive: true });
  document.addEventListener("scroll", onScroll, { passive: true, capture: true });
  document.documentElement.addEventListener("pointerleave", onLeave);
  window.addEventListener("blur", onLeave);
  return () => {
    document.removeEventListener("pointermove", onMove);
    document.removeEventListener("scroll", onScroll, { capture: true });
    document.documentElement.removeEventListener("pointerleave", onLeave);
    window.removeEventListener("blur", onLeave);
    grows.disconnect();
    window.clearTimeout(rest);
    window.clearTimeout(scrolls);
    roll(false);
    cancelAnimationFrame(frame);
    rim.remove();
    line.remove();
  };
}
