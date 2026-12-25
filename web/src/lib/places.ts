// Where the window and the lists in it were scrolled to, for each place in the history. They stay with the tab, so that
// going back finds them after the page was read again as well.

// More than one goes back through.
const MOST = 60;

export function placesOf(name: string): Map<string, number> {
  const key = `dcimsum.places.${name}`;
  let places = new Map<string, number>();
  try {
    const kept: unknown = JSON.parse(sessionStorage.getItem(key) ?? "[]");
    if (Array.isArray(kept)) places = new Map(kept.filter((p): p is [string, number] => Array.isArray(p) && typeof p[0] === "string" && typeof p[1] === "number"));
  } catch {
    // Nothing was kept, or the browser keeps nothing: going back begins at the top then.
  }
  // The place that a tab begins at has one name for every address: typed anew, a page is not the one that was left.
  if (!["reload", "back_forward"].includes((performance.getEntriesByType?.("navigation")[0] as PerformanceNavigationTiming | undefined)?.type ?? "")) places.delete("default");
  globalThis.addEventListener?.("pagehide", () => {
    try {
      sessionStorage.setItem(key, JSON.stringify([...places].slice(-MOST)));
    } catch {
      // As above.
    }
  });
  return places;
}

// How long what is in a box may take to come, in ms.
const COMES = 5000;

// returnTo scrolls a box to where it was, at once or as soon as what is in it is long enough again: after a reload it comes
// from the server first. Whoever scrolls meanwhile goes where they want to. It gives a function back that ends it, and says
// when it is over.
export function returnTo(box: Element, top: number, over: () => void = () => {}): () => void {
  const there = () => {
    box.scrollTop = top;
    return Math.abs(box.scrollTop - top) < 2;
  };
  const own = ["wheel", "touchstart", "pointerdown", "keydown"] as const;
  let timer = 0;
  let grows: ResizeObserver | undefined;
  const end = () => {
    window.clearTimeout(timer);
    grows?.disconnect();
    for (const type of own) window.removeEventListener(type, end, true);
    over();
  };
  if (there()) {
    over();
    return () => {};
  }
  grows = new ResizeObserver(() => there() && end());
  grows.observe(box === document.scrollingElement ? document.body : (box.firstElementChild ?? box));
  for (const type of own) window.addEventListener(type, end, { capture: true, passive: true });
  timer = window.setTimeout(end, COMES);
  return end;
}
