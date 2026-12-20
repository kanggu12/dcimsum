// more is the ref of a list that scrolls in itself. While there is more of it under its foot it has
// the mark data-more, and fades out there (app.css): a list whose last row in sight ended just at
// the edge looked as if it were all of it.
export function more(el: HTMLElement | null): (() => void) | undefined {
  if (!el) return undefined;
  const see = () => void el.toggleAttribute("data-more", el.scrollHeight - el.scrollTop - el.clientHeight > 6);
  see();
  const size = new ResizeObserver(see);
  size.observe(el);
  const rows = new MutationObserver(see);
  rows.observe(el, { childList: true });
  el.addEventListener("scroll", see, { passive: true });
  return () => {
    size.disconnect();
    rows.disconnect();
    el.removeEventListener("scroll", see);
  };
}
