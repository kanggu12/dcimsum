// besideAt makes the ref of a pane that stays in sight beside a longer one while the window is scrolled. It stands under the
// bar; one that is higher than the window goes on until its foot is there, so that all of it is reached without a scroll of
// its own. The style itself, position: sticky, is given where the two stand beside each other.
import { BAR } from "./bar";

// apart is how far it keeps from the bar, and from the window's foot.
const besideAt = (apart: number) => (el: HTMLElement | null) => {
  if (!el) return;
  const place = () => void (el.style.top = `${Math.min(BAR + apart, window.innerHeight - el.offsetHeight - apart)}px`);
  place();
  const size = new ResizeObserver(place);
  size.observe(el);
  window.addEventListener("resize", place);
  return () => {
    size.disconnect();
    window.removeEventListener("resize", place);
  };
};

// beside is for a pane of its own, and within for a part of one, which has the room about its words itself.
export const beside = besideAt(16);
export const within = besideAt(0);
