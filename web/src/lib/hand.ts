// The light that follows the hand: the edge of the pane under the pointer is brighter near it, and a line at the left of
// a table goes along to the row under it. Both are one thing each for the whole page, laid over it where they are wanted,
// so that no pane listens for itself; a pointer that rests costs nothing, and one that moves is looked at once a frame.
// A finger has none of it, nor has who wants nothing to move (motion.ts).
import { calm } from "./motion";

// How far the light goes from the pointer, in pixels.
const FAR = 240;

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
  const glow = rim.appendChild(document.createElement("i"));
  let last: { x: number; y: number; on: Element | null } | null = null;
  let frame = 0;
  let row: Element | null = null;
  let rest = 0;
  let scrolled = false;

  const put = (el: HTMLElement, x: number, y: number, w: number, h: number) => {
    el.style.width = `${w}px`;
    el.style.height = `${h}px`;
    el.style.transform = `translate(${x + window.scrollX}px, ${y + window.scrollY}px)`;
  };
  const look = () => {
    frame = 0;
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
      glow.style.transform = `translate(${last.x - b.left - FAR}px, ${last.y - b.top - FAR}px)`;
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
  // What is under a pointer that rests is another thing once the page has moved.
  const onScroll = () => {
    if (!last) return;
    scrolled = true;
    soon();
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
    cancelAnimationFrame(frame);
    rim.remove();
    line.remove();
  };
}
