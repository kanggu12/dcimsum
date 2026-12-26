// What lies over the foot of the window, such as the bar of what is picked, tells the page how high it is (--foot, beside
// the consoles' --dock): the page ends above it (.shell in app.css), and what else stands at the foot stands on it.
const bars = new Map<HTMLElement, number>();

const tell = () => {
  const high = Math.max(0, ...bars.values());
  if (high) document.documentElement.style.setProperty("--foot", `${high}px`);
  else document.documentElement.style.removeProperty("--foot");
};

// atFoot is the ref of such a bar. A button that comes or a word that breaks makes it higher: on a phone it is three rows.
export function atFoot(bar: HTMLElement): () => void {
  const measure = () => {
    if (bars.get(bar) === bar.offsetHeight) return;
    bars.set(bar, bar.offsetHeight);
    tell();
  };
  measure();
  const size = new ResizeObserver(measure);
  size.observe(bar);
  return () => {
    size.disconnect();
    bars.delete(bar);
    tell();
  };
}
