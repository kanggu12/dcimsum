// What a list has to know of where it stands in the window (components/ListBox.tsx): whether its head has come to a stand
// under the bar, and its foot at the foot of the window, which then have the look of the bar; and whether its table is
// wider than its pane. Such a table is pushed sideways in a box of its own, which holds its head as well: there the
// browser moves the head by how far the window is scrolled (list-head in app.css), from and to what is told here.
import { BAR } from "./bar";
import { atFootFrom } from "./foot";

export function seenAt(box: HTMLElement): { look: () => void; end: () => void } {
  let table: HTMLElement | null = null;
  // How far down the window the foot ends where it stands. The foot itself is not asked: as the window scrolls, WebKit says
  // where it was.
  let low = window.innerHeight;
  const footOf = () => (box.nextElementSibling?.classList.contains("list-foot") ? box.nextElementSibling : null);
  const mark = (el: Element | null | undefined, name: string, on: boolean) => el?.hasAttribute(name) !== on && el?.toggleAttribute(name, on);
  const stands = () => {
    const at = box.getBoundingClientRect();
    mark(box, "data-stuck", at.top < BAR && at.bottom > BAR);
    // At rest it ends where its pane does.
    const foot = footOf();
    if (foot) mark(foot, "data-stuck", foot.parentElement!.getBoundingClientRect().bottom > low + 0.5);
  };
  const measure = () => {
    const head = table?.querySelector("thead")?.offsetHeight ?? 0;
    box.style.setProperty("--head", `${head}px`);
    if (table) {
      const wide = table.offsetWidth > box.clientWidth + 1;
      mark(box, "data-wide", wide);
      if (!wide) box.style.removeProperty("--wide");
      else {
        // By where it is laid out, each box from inside the edge of the one that holds it: a pane that glides to its place is
        // drawn elsewhere for a moment.
        let top = table.offsetTop - BAR;
        for (let e = table.offsetParent as HTMLElement | null; e; e = e.offsetParent as HTMLElement | null) top += e.offsetTop + e.clientTop;
        const run = table.offsetHeight - head;
        for (const [name, v] of [["--from", top], ["--run", run], ["--to", top + run], ["--wide", table.offsetWidth]] as const) box.style.setProperty(name, `${v}px`);
      }
    }
    const foot = footOf();
    // As far over the window's foot as it stands there (app.css).
    low = foot ? window.innerHeight - (parseFloat(getComputedStyle(foot).bottom) || 0) : atFootFrom();
    stands();
  };
  // Looked at again a moment after the last of a movement: told of it, WebKit still says where the pane was before, and with
  // much to draw for some frames more.
  let later: ReturnType<typeof setTimeout> | undefined;
  const scrolled = () => {
    stands();
    clearTimeout(later);
    later = setTimeout(stands, 120);
  };
  const size = new ResizeObserver(measure);
  // What stands over the list moves it, and what is in it makes it longer or wider.
  size.observe(document.body);
  size.observe(box);
  const page = box.closest(".page-in");
  if (page) size.observe(page);
  window.addEventListener("scroll", scrolled, { passive: true });
  window.addEventListener("resize", measure);
  return {
    look: () => {
      const now = box.querySelector<HTMLElement>("table");
      if (now === table) return;
      if (table) size.unobserve(table);
      table = now;
      if (table) size.observe(table);
      measure();
    },
    end: () => {
      size.disconnect();
      clearTimeout(later);
      window.removeEventListener("scroll", scrolled);
      window.removeEventListener("resize", measure);
    },
  };
}
