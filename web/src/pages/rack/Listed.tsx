// The list of what is in a rack, beside its drawings: it ends where they do, with as many of its rows as there is room for,
// and the line at its foot brings the rest. Under them, in a narrower window, it is as long as it is.
import { useCallback, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { MoreRows } from "../../components/Few";

// of is what is listed, by which its rows are measured anew. A row that heads others has data-heads; n is how many there are
// besides those. open is said to the pane, which is no longer held to the drawings then.
export function Listed({ of, n, open, onOpen, className = "", children }: { of: string; n: number; open: boolean; onOpen: (open: boolean) => void; className?: string; children: ReactNode }) {
  const list = useRef<HTMLUListElement>(null);
  const foot = useRef<HTMLDivElement>(null);
  const [cut, setCut] = useState(false);
  const fit = useCallback(() => {
    const [ul, line] = [list.current, foot.current];
    if (!ul || !line) return;
    const rows = [...ul.children] as HTMLElement[];
    for (const r of rows) r.hidden = false;
    line.hidden = !open;
    const top = ul.getBoundingClientRect().top;
    const under = (r: HTMLElement) => r.getBoundingClientRect().bottom - top;
    // Held to the drawings it has only their height; not held, it is as high as its rows.
    const over = !open && rows.length > 0 && under(rows.at(-1)!) > ul.clientHeight + 1;
    if (over) {
      line.hidden = false;
      const room = ul.clientHeight;
      const ends = rows.map(under);
      let last = ends.findLastIndex((e) => e <= room);
      while (last > 0 && rows[last]!.hasAttribute("data-heads")) last--;
      rows.forEach((r, i) => (r.hidden = i > last));
    }
    setCut(over);
  }, [open]);
  useLayoutEffect(fit, [fit, of]);
  useLayoutEffect(() => {
    const pane = list.current!.parentElement!;
    const size = new ResizeObserver(fit);
    size.observe(pane);
    return () => size.disconnect();
  }, [fit]);
  return (
    <>
      <ul ref={list} className={`min-h-0 flex-1 overflow-clip ${cut ? "" : "pb-3"} ${className}`}>
        {children}
      </ul>
      <div ref={foot} hidden>
        <MoreRows all={n} left={open ? 0 : 1} onMore={() => onOpen(true)} onFewer={() => onOpen(false)} />
      </div>
    </>
  );
}
