// A list that is read a page at a time, each as long as the window has room for (lib/fit.ts). The server is asked for more
// than a page, in the same pieces whatever the window: the next page is most often there already, and a window made higher
// asks for nothing.
import { keepPreviousData, useQuery, useQueryClient, type QueryKey, type UseQueryOptions } from "@tanstack/react-query";
import { useEffect, useMemo, useRef, useState, type RefObject } from "react";
import { useT } from "../i18n";
import { lengthOf, LENGTHS, useLength, useRoom, type Length } from "../lib/fit";
import { pastEnd } from "../lib/route";
import { ErrorNote } from "./Bits";
import { Combo } from "./Fields";
import { ListFoot } from "./ListBox";
import { Pager } from "./Pager";

export type Turned = {
  // The ref of the body of the table, or of the grid of tiles.
  body: (el: HTMLElement | null) => void;
  // What it is the ref of.
  rows: RefObject<HTMLElement | null>;
  // Which the first is, and how many a page has.
  start: number;
  size: number;
  total: number;
  fits: boolean;
};

type Listed = { items: readonly unknown[]; total: number };
type Asked = { limit: number; offset: number };

// pieceOf is the pieces of the list that hold a page of it: where the first begins, and whether the next is of it as well.
export function pieceOf(start: number, size: number, piece: number, total: number): { from: number; piece: number; two: boolean } {
  const each = Math.max(piece, size);
  const from = Math.floor(start / each) * each;
  return { from, piece: each, two: start + size > from + each && total > from + each };
}

// ofPage is so many of the items from the one at from; or, where by says what each is of, all that are of so many such.
export function ofPage<T>(items: readonly T[], from: number, size: number, by?: (item: T) => unknown): readonly T[] {
  if (!by) return items.slice(from, from + size);
  const at = new Map<unknown, number>();
  for (const item of items) if (!at.has(by(item))) at.set(by(item), at.size);
  return items.filter((item) => at.get(by(item))! >= from && at.get(by(item))! < from + size);
}

// usePaged asks for the page at offset. of is the question of a piece, which is as large as the page asks for first (first.ts).
// by is for a list that the server counts by what its items are of: the devices, of the differences of each.
export function usePaged<D extends Listed, K extends QueryKey>(of: (asked: Asked) => UseQueryOptions<D, Error, D, K>, offset: number, { piece, enabled = true, beside, by }: { piece: number; enabled?: boolean; beside?: number; by?: (item: D["items"][number]) => unknown }) {
  const qc = useQueryClient();
  const { body, rows, room } = useRoom(beside);
  const [length] = useLength();
  // How long a page is goes by how many there are, which the answer before said.
  const [known, setKnown] = useState(0);
  const size = lengthOf(length, room, known || Infinity);
  // Where the address says, and not where a page of this length would begin: the page before may have been longer, and what ended
  // it was here once more.
  const start = offset;
  const p = pieceOf(start, size, piece, known);
  const one = useQuery({ ...of({ limit: p.piece, offset: p.from }), enabled, placeholderData: keepPreviousData } as UseQueryOptions<D, Error, D, K>);
  const two = useQuery({ ...of({ limit: p.piece, offset: p.from + p.piece }), enabled: enabled && p.two, placeholderData: keepPreviousData } as UseQueryOptions<D, Error, D, K>);
  const total = one.data?.total ?? 0;
  if (total !== known && one.data) setKnown(total);
  const error = one.error ?? (p.two ? two.error : null);
  const whole = !!one.data && !one.isPlaceholderData && (!p.two || (!!two.data && !two.isPlaceholderData));
  const now = useMemo<D | undefined>(() => {
    if (!one.data) return undefined;
    const items = ofPage([...one.data.items, ...(p.two && two.data ? two.data.items : [])] as D["items"][number][], start - p.from, size, by);
    return { ...one.data, items };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [one.data, two.data, p.two, p.from, start, size]);
  // The rows of the page before stay, dimmed, until all of the next have come.
  const last = useRef<D | undefined>(undefined);
  if (whole) last.current = now;
  // One that did not come is said in their place.
  const failed = (!!one.error && !one.data) || (p.two && !!two.error && !two.data);
  const data = whole ? now : failed ? undefined : (last.current ?? (p.two && !two.data ? undefined : now));
  // The next page is there before it is asked for.
  const next = start + size;
  const ahead = whole && next < total && next + size > p.from + p.piece * (p.two ? 2 : 1);
  useEffect(() => {
    if (ahead) void qc.prefetchQuery({ ...of({ limit: p.piece, offset: p.from + p.piece * (p.two ? 2 : 1) }) } as Parameters<typeof qc.prefetchQuery>[0]);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [ahead, p.from, p.piece]);
  const page: Turned = { body, rows, start, size, total, fits: length === "fit" };
  return {
    data,
    error,
    isPlaceholderData: !!data && !whole,
    refetch: () => Promise.all([one.refetch(), ...(p.two ? [two.refetch()] : [])]),
    page,
    past: whole ? pastEnd(start, size, total) : null,
  };
}

// useTurned is the same of a list that is here already.
export function useTurned<T>(all: readonly T[], offset: number): { items: readonly T[]; page: Turned } {
  const { body, rows, room } = useRoom();
  const [length] = useLength();
  const size = lengthOf(length, room, all.length);
  const start = pastEnd(offset, size, all.length) ?? offset;
  const items = useMemo(() => all.slice(start, start + size), [all, start, size]);
  return { items, page: { body, rows, start, size, total: all.length, fits: length === "fit" } };
}

// PageFoot is the foot of such a list, right under its ListBox: which rows these are, how many a page has, and the pages. It is
// there while there is more than a page as the window has it, or somebody picked how long a page is.
export function PageFoot({ page, onChange }: { page: Turned; onChange: (offset: number) => void }) {
  if (page.total <= page.size && (page.fits || page.total <= LENGTHS[0])) return null;
  return (
    <ListFoot>
      <Pager offset={page.start} limit={page.size} total={page.total} onChange={onChange} always>
        <Longer />
      </Pager>
    </ListFoot>
  );
}

// Longer is how long a page is, of every list.
function Longer() {
  const { t } = useT();
  const [length, setLength] = useLength();
  return (
    <Combo<Length>
      className="pager-length max-sm:hidden"
      label={t("pager.length")}
      value={length}
      onChange={setLength}
      options={[{ value: "fit" as Length, label: t("pager.length.fit") }, ...LENGTHS.map((n) => ({ value: n as Length, label: t("pager.length.n", { n }) }))]}
    />
  );
}

// useLog is a page of a list that goes back in time and is read by "older than the last": how long it is nobody says. of is
// what the list is by; another one begins at its newest.
export function useLog<T>(items: readonly T[], log: { hasNextPage: boolean; isFetchingNextPage: boolean; isFetchNextPageError: boolean; error: unknown; fetchNextPage: () => unknown }, of = "") {
  const { body, rows, room } = useRoom();
  const [length] = useLength();
  const [at, setAt] = useState({ of, offset: 0 });
  const size = lengthOf(length, room, log.hasNextPage ? Infinity : items.length);
  const asked = at.of === of ? at.offset : 0;
  const failed = log.isFetchNextPageError;
  const there = asked < items.length || asked === 0;
  const waits = !there && log.hasNextPage && !failed;
  // While older ones are on their way the page before stays.
  const start = there ? asked : Math.max(0, Math.min(asked - size, items.length - 1));
  const page = useMemo(() => items.slice(start, start + size), [items, start, size]);
  // The next page is there before it is asked for.
  const short = log.hasNextPage && !log.isFetchingNextPage && !failed && items.length > 0 && items.length < asked + 2 * size;
  const { fetchNextPage } = log;
  useEffect(() => {
    if (short) void fetchNextPage();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [short, items.length]);
  const turned = { body, rows, start, size, total: items.length, fits: length === "fit" };
  const turn = (offset: number) => {
    setAt({ of, offset });
    if (failed && offset > start) void fetchNextPage();
  };
  // What could not be asked for is said once somebody wants to see it.
  return { items: page, waits, page: turned, more: log.hasNextPage, error: failed && !there ? log.error : null, retry: () => void fetchNextPage(), turn };
}

// LogFoot is the foot of such a list: which rows these are, and the way to the newer and to the older ones.
export function LogFoot({ log }: { log: ReturnType<typeof useLog> }) {
  const { start, size, total, fits } = log.page;
  if (total <= size && !log.more && (fits || total <= LENGTHS[0])) return null;
  return (
    <ListFoot>
      <div className="min-w-0 flex-1">
        {log.error != null && (
          <div className="-mx-4 mb-2 border-b border-line-soft sm:-mx-5">
            <ErrorNote error={log.error} retry={log.retry} bare />
          </div>
        )}
        <Pager offset={start} limit={size} total={total} onChange={log.turn} always open={log.more}>
          <Longer />
        </Pager>
      </div>
    </ListFoot>
  );
}
