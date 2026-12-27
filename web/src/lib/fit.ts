// How many rows of a list a page of it has: as many as the window has room for, so that all of the page is seen at once and its
// foot stands clear of the window's edge. Somebody who would have more on a page than that says how many.
import { useCallback, useLayoutEffect, useRef, useState, type RefObject } from "react";
import { keep, recall } from "./keep";
import { useMatch } from "./match";

// What can be picked for a page in place of what fits.
export const LENGTHS = [25, 50, 100] as const;
export type Length = "fit" | (typeof LENGTHS)[number];

// The fewest rows of a page, of tiles, and of things that have several rows each: in a window with room for fewer the page goes on below it.
const LEAST = 5;
const LEAST_TILES = 2;
const LEAST_GROUPS = 4;
// On a phone a list is flicked through, and its window changes its height as it is: a page is as long whatever that is.
const PHONE = 20;
// The foot with the pages (ListFoot), where it is not there to be measured.
const FOOT = 45;
// A row, and all that stands over and under them, before either was measured.
const ROW = 38;
const REST = 330;

export type Room = { whole: number; footed: number };

// roomOf is how many rows fit in so high a window: with nothing under them, and with the foot that turns the pages. over is
// what stands before the first row and after the last one, without that foot; side is how many stand beside each other.
export function roomOf(high: number, over: number, row: number, foot: number, side = 1, least = LEAST): Room {
  const fit = (left: number) => Math.max(least, Math.floor((left + 0.5) / Math.max(1, row))) * side;
  return { whole: fit(high - over), footed: fit(high - over - foot) };
}

// lengthOf is how many a page has of so many: all of them where they fit without a foot.
export function lengthOf(length: Length, room: Room, total: number): number {
  if (length !== "fit") return length;
  return total <= room.whole ? room.whole : room.footed;
}

// What was picked is of every list, in all that are open.
const told = new Set<(l: Length) => void>();
const read = (): Length => LENGTHS.find((l) => String(l) === recall("rows")) ?? "fit";
export function useLength(): [Length, (l: Length) => void] {
  const [length, set] = useState(read);
  useLayoutEffect(() => {
    told.add(set);
    return () => void told.delete(set);
  }, []);
  return [
    length,
    (l) => {
      keep("rows", String(l));
      told.forEach((f) => f(l));
    },
  ];
}

// useRoom is that room for the list whose rows are in body: the body of a table, or a grid of tiles. beside is how many of the
// list a row of the table has beside each other.
export function useRoom(beside = 1): { body: (el: HTMLElement | null) => void; rows: RefObject<HTMLElement | null>; room: Room } {
  const phone = useMatch("(max-width: 639px)");
  const [room, setRoom] = useState<Room>(() => roomOf(window.innerHeight, REST, ROW, FOOT));
  const at = useRef<HTMLElement | null>(null);
  const row = useRef({ wide: 0, high: 0, side: 0 });
  const foot = useRef(FOOT);
  const measure = useCallback(() => {
    const el = at.current;
    const pane = el?.closest<HTMLElement>(".panel");
    const main = el?.closest<HTMLElement>("main");
    if (!el || !pane || !main) return;
    const box = el.getBoundingClientRect();
    const lines = [...el.children].filter((c) => (c as HTMLElement).offsetHeight > 0);
    if (!box.width || !lines.length) return;
    const style = getComputedStyle(el);
    // Tiles stand in columns, or in lines as many as each has room for.
    const tiles = style.display === "grid" || style.display === "flex";
    const deep = tiles ? new Set(lines.map((l) => Math.round(l.getBoundingClientRect().top))).size : lines.length;
    // Of tiles of many widths the last line is most often not full, and is not counted. How many a line has holds while the list is
    // as wide, or two pages of other tiles would each make the other.
    const last = tiles ? lines.filter((l) => Math.abs(l.getBoundingClientRect().top - lines.at(-1)!.getBoundingClientRect().top) < 2).length : 0;
    const seen = deep > 1 ? Math.max(1, Math.floor((lines.length - last) / (deep - 1))) : lines.length;
    const same = row.current.wide === Math.round(box.width) && row.current.side > 0;
    const side = style.display === "grid" ? style.gridTemplateColumns.split(" ").length : tiles ? (same ? Math.min(row.current.side, deep > 1 ? seen : row.current.side) : seen) : beside;
    const gap = tiles ? parseFloat(style.rowGap) || 0 : 0;
    // The rows of a list are as high as each other but for one here and there: what they are in the middle. What was measured
    // holds while the list is as wide and nothing is over the window by it, or each page would begin elsewhere.
    // Where the things of the list stand in groups under a line of their own, each has its part of those lines (data-of).
    const high = tiles ? (box.height + gap) / deep : box.height / (Number(el.dataset.of) || lines.length);
    if (row.current.wide !== Math.round(box.width) || high > row.current.high + 2 / lines.length) row.current = { wide: Math.round(box.width), high, side: row.current.side };
    // Of a single line that is not full nothing is known.
    row.current.side = deep > 1 ? side : same ? row.current.side : 0;
    const under = pane.querySelector<HTMLElement>(":scope > .list-foot");
    if (under) foot.current = under.offsetHeight - 1;
    const end = document.querySelector<HTMLElement>(".shell > footer");
    const before = box.top + window.scrollY;
    const after = pane.getBoundingClientRect().bottom - box.bottom - (under ? foot.current : 0) + parseFloat(getComputedStyle(main).paddingBottom) + (end?.offsetHeight ?? 0);
    const now = roomOf(window.innerHeight, before + after - gap, row.current.high, foot.current, side, tiles ? LEAST_TILES : lines.length > 1.5 * (Number(el.dataset.of) || lines.length) ? LEAST_GROUPS : LEAST);
    setRoom((was) => (was.whole === now.whole && was.footed === now.footed ? was : now));
  }, [beside]);
  const size = useRef<ResizeObserver | null>(null);
  const body = useCallback(
    (el: HTMLElement | null) => {
      size.current?.disconnect();
      at.current = el;
      if (!el) return;
      size.current = new ResizeObserver(measure);
      size.current.observe(el);
      // What stands over the list may take another line.
      const page = el.closest(".page-in");
      if (page) size.current.observe(page);
      measure();
    },
    [measure],
  );
  useLayoutEffect(() => {
    window.addEventListener("resize", measure);
    return () => window.removeEventListener("resize", measure);
  }, [measure]);
  return { body, rows: at, room: phone ? { whole: PHONE, footed: PHONE } : room };
}
