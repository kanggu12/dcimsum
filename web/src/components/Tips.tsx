// What a thing under the pointer says of itself: the words of its title, in a small pane of the app and not in the one of the
// browser, which came late, stood where the pointer happened to be and looked like another program. Every title of the pages
// is shown by this one listener; nothing has to be written for it where the title is. A finger has none, as before.
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";

// How long the pointer rests before the first is shown, and how long after one the next comes at once: along a row of signs
// each is read without a wait.
const WAIT = 420;
const WARM = 500;
// How far it stands from what it is of, and from the edges of the window.
const APART = 7;
const EDGE = 8;

type Tip = { of: Element; words: string; x: number; y: number };

// said is whether the words are on the screen already: a title that says what is written there is for where that is cut.
function said(el: Element, words: string): boolean {
  const plain = (s: string | null | undefined) => (s ?? "").replace(/\s+/g, " ").trim();
  const want = plain(words);
  const cut = (x: Element) => x.scrollWidth > x.clientWidth + 1 && getComputedStyle(x).overflowX !== "visible";
  const all = [el, ...el.querySelectorAll("*")];
  // By one part of it, as the name on a device in its rack; or by all of it together, with none of it cut.
  if (all.some((x) => plain(x.textContent) === want && !cut(x) && x.getClientRects().length > 0)) return !cut(el);
  return el instanceof HTMLElement && plain(el.innerText).includes(want) && !all.some(cut);
}

export function Tips() {
  const [tip, setTip] = useState<Tip | null>(null);
  const box = useRef<HTMLDivElement>(null);
  const [place, setPlace] = useState<{ left: number; top: number } | null>(null);

  useEffect(() => {
    let on: Element | null = null;
    let timer = 0;
    let shownAt = -WARM;
    let shown = false;
    // The title is off its element while the pointer is on it, or the browser would show its own as well. Drawn anew
    // meanwhile, the element has it again, and it is taken once more.
    const again = new MutationObserver(() => {
      const words = on?.getAttribute("title");
      if (!on || !words) return;
      take(on, words);
      setTip((t) => t && { ...t, words });
    });
    const take = (el: Element, words: string) => {
      el.setAttribute("data-tip", words);
      el.removeAttribute("title");
    };
    const leave = () => {
      window.clearTimeout(timer);
      again.disconnect();
      const words = on?.getAttribute("data-tip");
      if (on && words != null) {
        if (!on.hasAttribute("title")) on.setAttribute("title", words);
        on.removeAttribute("data-tip");
      }
      on = null;
      if (shown) shownAt = performance.now();
      shown = false;
      setTip(null);
    };
    // Where the pointer was last. What comes up under one at rest, as the cross of a sheet that opened there, is not
    // pointed at.
    let [px, py] = [-1, -1];
    const over = (e: PointerEvent) => {
      if (e.pointerType !== "mouse" || !(e.target instanceof Element)) return;
      if (e.clientX === px && e.clientY === py) {
        if (on && e.target.closest("[title], [data-tip]") !== on) leave();
        return;
      }
      [px, py] = [e.clientX, e.clientY];
      const el = e.target.closest("[title], [data-tip]");
      if (el === on) return;
      leave();
      const words = el?.getAttribute("title");
      if (!el || !words) return;
      on = el;
      take(el, words);
      again.observe(el, { attributes: true, attributeFilter: ["title"] });
      const [x, y] = [e.clientX, e.clientY];
      timer = window.setTimeout(
        () => {
          if (!el.isConnected || said(el, el.getAttribute("data-tip") ?? words)) return;
          shown = true;
          setTip({ of: el, words: el.getAttribute("data-tip") ?? words, x, y });
        },
        performance.now() - shownAt < WARM ? 0 : WAIT,
      );
    };
    // A press is an answer to it: it goes, and stays away until the pointer comes back.
    const press = () => {
      window.clearTimeout(timer);
      shown = false;
      setTip(null);
    };
    const gone = window.setInterval(() => on && !on.isConnected && leave(), 250);
    document.addEventListener("pointerover", over);
    document.addEventListener("pointermove", over);
    document.documentElement.addEventListener("pointerleave", leave);
    document.addEventListener("pointerdown", press, true);
    document.addEventListener("keydown", press, true);
    document.addEventListener("scroll", press, true);
    return () => {
      leave();
      window.clearInterval(gone);
      document.removeEventListener("pointerover", over);
      document.removeEventListener("pointermove", over);
      document.documentElement.removeEventListener("pointerleave", leave);
      document.removeEventListener("pointerdown", press, true);
      document.removeEventListener("keydown", press, true);
      document.removeEventListener("scroll", press, true);
    };
  }, []);

  // Under the middle of what it is of, over it where there is no room, and within the window. Of something wide, such as a
  // row of a list, it stands where the pointer is.
  useLayoutEffect(() => {
    if (!tip || !box.current) return setPlace(null);
    const r = tip.of.getBoundingClientRect();
    const b = box.current.getBoundingClientRect();
    const middle = r.width > 320 ? tip.x : r.left + r.width / 2;
    const under = r.height > 160 ? tip.y + 18 : r.bottom + APART;
    const top = under + b.height > window.innerHeight - EDGE ? (r.height > 160 ? tip.y : r.top) - APART - b.height : under;
    setPlace({ left: Math.round(Math.max(EDGE, Math.min(window.innerWidth - EDGE - b.width, middle - b.width / 2))), top: Math.round(Math.max(EDGE, top)) });
  }, [tip]);

  if (!tip) return null;
  return createPortal(
    <div ref={box} className="tip" aria-hidden="true" style={place ?? { left: 0, top: 0, visibility: "hidden" }}>
      {tip.words}
    </div>,
    document.body,
  );
}
