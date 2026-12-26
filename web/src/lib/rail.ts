// The scroll bar of a list whose rows are lit from side to side. The browser's own takes its room from the rows, and what
// lit one ended before it. Here the rows go to the edge, and a bar is drawn over them (components/Railed.tsx): it shows
// where the list is and never tells the list, but for when it is dragged or pressed. One that was a list of its own beside
// this one, each going where the other did, brought the list back to where it had been a frame before: it never got far.
const LEAST = 36;

export function rail(bar: HTMLElement): () => void {
  const list = bar.previousElementSibling as HTMLElement;
  const thumb = bar.firstElementChild as HTMLElement;
  // How far the list and its thumb go, in pixels.
  const run = () => ({ far: list.scrollHeight - list.clientHeight, way: list.clientHeight - thumb.offsetHeight });
  const show = () => {
    const { far, way } = run();
    thumb.style.transform = `translateY(${far > 0 ? (way * list.scrollTop) / far : 0}px)`;
  };
  const measure = () => {
    bar.parentElement!.toggleAttribute("data-scrolls", list.scrollHeight > list.clientHeight + 1);
    thumb.style.height = `${Math.min(list.clientHeight, Math.max(LEAST, (list.clientHeight * list.clientHeight) / Math.max(1, list.scrollHeight)))}px`;
    show();
  };
  measure();
  // Fewer rows are found as one types, and a window made lower has room for fewer.
  const size = new ResizeObserver(measure);
  size.observe(list);
  const rows = new MutationObserver(measure);
  rows.observe(list, { childList: true, subtree: true, characterData: true });
  list.addEventListener("scroll", show, { passive: true });

  // Where on the thumb it is held. A press beside it brings its middle there.
  let held: number | null = null;
  const to = (y: number) => {
    const { far, way } = run();
    if (way > 0) list.scrollTop = ((y - bar.getBoundingClientRect().top - held!) / way) * far;
  };
  const press = (e: PointerEvent) => {
    if (e.button !== 0) return;
    // The keyboard stays with the list.
    e.preventDefault();
    const t = thumb.getBoundingClientRect();
    held = e.clientY >= t.top && e.clientY <= t.bottom ? e.clientY - t.top : t.height / 2;
    bar.setPointerCapture(e.pointerId);
    to(e.clientY);
  };
  const drop = () => void (held = null);
  // Let go outside of the window, it was not told.
  const move = (e: PointerEvent) => void (held !== null && (e.buttons ? to(e.clientY) : drop()));
  // The wheel over the bar is of the list, which is beside it and not under it: the page behind went on.
  const turn = (e: WheelEvent) => {
    if (e.ctrlKey) return;
    e.preventDefault();
    list.scrollTop += e.deltaY * (e.deltaMode === 1 ? 32 : e.deltaMode === 2 ? list.clientHeight : 1);
  };
  bar.addEventListener("pointerdown", press);
  bar.addEventListener("pointermove", move);
  bar.addEventListener("wheel", turn, { passive: false });
  for (const end of ["pointerup", "pointercancel"] as const) bar.addEventListener(end, drop);
  return () => {
    size.disconnect();
    rows.disconnect();
    list.removeEventListener("scroll", show);
    bar.removeEventListener("pointerdown", press);
    bar.removeEventListener("pointermove", move);
    bar.removeEventListener("wheel", turn);
    for (const end of ["pointerup", "pointercancel"] as const) bar.removeEventListener(end, drop);
  };
}
