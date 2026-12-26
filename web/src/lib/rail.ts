// The scroll bar of a list of rows that are lit from side to side. The browser's own takes its room from the rows, and what
// lit one ended before it. Here the rows go to the edge, and the bar stands over them: it is that of an empty box beside the
// list (components/Railed.tsx) which is as long as the list, and each goes where the other does. So it is still the
// browser's bar, to be dragged and pressed as every other.
export function rail(bar: HTMLElement): () => void {
  const list = bar.previousElementSibling as HTMLElement;
  const long = bar.firstElementChild as HTMLElement;
  const follow = (a: HTMLElement, b: HTMLElement) => () => {
    if (Math.abs(a.scrollTop - b.scrollTop) > 0.5) b.scrollTop = a.scrollTop;
  };
  const [down, back] = [follow(list, bar), follow(bar, list)];
  const measure = () => {
    long.style.height = `${list.scrollHeight}px`;
    bar.parentElement!.toggleAttribute("data-scrolls", list.scrollHeight > list.clientHeight + 1);
    down();
  };
  measure();
  // Fewer rows are found as one types, and a window made lower has room for fewer.
  const size = new ResizeObserver(measure);
  size.observe(list);
  const rows = new MutationObserver(measure);
  rows.observe(list, { childList: true, subtree: true, characterData: true });
  list.addEventListener("scroll", down, { passive: true });
  bar.addEventListener("scroll", back, { passive: true });
  return () => {
    size.disconnect();
    rows.disconnect();
    list.removeEventListener("scroll", down);
    bar.removeEventListener("scroll", back);
  };
}
