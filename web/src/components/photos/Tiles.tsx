// Photos in rows: each as tall as the others and as wide as its shape asks, the rows filled from
// edge to edge, with what is on it and where it was taken under it.
import type { ReactNode } from "react";
import type { S } from "../../api/client";
import { ago, formatTime, useT } from "../../i18n";
import { at } from "../../lib/base";
import { Sk } from "../Skeleton";

// fileOf and thumbOf are the addresses of a photo's two files. With its hash a browser keeps them for
// good.
export const fileOf = (p: S["Photo"]) => at(`/api/v1/photos/${p.id}/file?v=${p.hash}`);
export const thumbOf = (p: S["Photo"]) => at(`/api/v1/photos/${p.id}/thumbnail?v=${p.hash}`);

// titleOf is what a photo is called: its caption, or else what it is of.
export const titleOf = (p: S["Photo"]) => p.caption || p.device_name || p.rack_name;

// PhotoRows is the list. tall is for the page that has nothing else on it.
export function PhotoRows({ children, className = "", tall = false, body }: { children: ReactNode; className?: string; tall?: boolean; body?: (el: HTMLElement | null) => void }) {
  return (
    <ul ref={body} className={`flex flex-wrap gap-x-3 gap-y-4 [--row:104px] ${tall ? "sm:[--row:184px]" : "sm:[--row:148px]"} sm:gap-x-4 sm:gap-y-5 ${className}`}>
      {children}
      {/* Takes what is left of the last row, whose photos would be drawn out over it. */}
      <li aria-hidden="true" className="h-0 flex-[1000_0_0px]" />
    </ul>
  );
}

// as wide as its shape asks at the height of the row; a panorama or a strip is cut to one that can
// stand beside others.
const shape = (wide: number): React.CSSProperties => ({ flexGrow: wide, flexBasis: `calc(var(--row) * ${wide.toFixed(3)})` });
const shapeOf = (p: S["Photo"]) => Math.min(2, Math.max(0.7, p.w_px / p.h_px));

// place is where it was taken as far as the page does not say so itself. A photo without a caption is
// called by what it is of, so that when it was taken stands on the second line of every one: moved up
// to the first, it was a line higher than in the photos beside it.
export function PhotoTile({ photo: p, place, onOpen }: { photo: S["Photo"]; place: string; onOpen: () => void }) {
  const ctx = useT();
  const first = p.caption || place || titleOf(p);
  const rest = [p.caption && place, ago(ctx, p.created_at)].filter(Boolean);
  return (
    <li className="min-w-0 max-w-full" style={shape(shapeOf(p))}>
      <button type="button" className="group block w-full rounded-xs text-left" onClick={onOpen} title={p.caption || undefined} aria-label={ctx.t("photos.open", { name: titleOf(p) })} data-photo={p.id}>
        <span data-drawing className="block h-[var(--row)] overflow-hidden rounded-xs bg-[var(--track)]">
          <img src={thumbOf(p)} alt="" loading="lazy" decoding="async" className="h-full w-full object-cover transition-[scale] duration-300 group-hover:scale-[1.03]" />
        </span>
        <span className="mt-1.5 block truncate">{first}</span>
        {/* As tall with nothing in it, so that the rows stand evenly. */}
        <span className="block h-4 truncate text-xs text-ink-3" title={formatTime(ctx, p.created_at, "long")}>
          {rest.join(", ")}
        </span>
      </button>
    </li>
  );
}

// PhotoWait stands where a photo will be: one on its way to the server, or one of a page that loads.
export function PhotoWait({ i = 0 }: { i?: number }) {
  return (
    <li className="min-w-0 max-w-full" style={shape([1.33, 0.75, 1.33, 1.5][i % 4]!)} aria-hidden="true">
      <Sk h="var(--row)" />
      <span className="mt-1.5 flex h-5 items-center">
        <Sk w="60%" h={10} />
      </span>
      <span className="flex h-4 items-center">
        <Sk w="40%" h={8} />
      </span>
    </li>
  );
}
