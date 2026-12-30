// The firmware versions of a model as one strip, the oldest at the left: a piece is as long as many devices have the version,
// and those are named under it. What is wanted has the line of what is chosen, and what differs from it is amber. A piece and
// its name are pressed alike, for the devices that have it.
import { useState } from "react";
import { useT } from "../i18n";
import { numberText } from "../lib/facts";
import { colourOf, namedOf, piecesOf, SLAT, type FirmwareRow } from "../lib/firmware";
import { useWidth } from "./Chart";

// most is how many versions are named; chosen is the one that is open; onAll is what brings the rest of the names.
export function VersionStrip({ row, onPick, most = Infinity, chosen, onAll }: { row: FirmwareRow; onPick: (version: string) => void; most?: number; chosen?: string; onAll?: () => void }) {
  const { t, locale } = useT();
  const [box, width] = useWidth<HTMLDivElement>();
  // The name of the piece under the pointer is underlined, and the piece of the name.
  const [over, setOver] = useState<string | null>(null);
  const named = namedOf(row.versions, most);
  const say = (v: (typeof row.versions)[number]) => t("firmware.piece", { version: v.version, n: v.devices });
  // Of the one that is open the piece stands out. The names stay as they are, or they could not be read.
  const faint = (version: string) => (chosen !== undefined && chosen !== version ? "opacity-35" : "");
  return (
    <div className="min-w-0">
      {/* For the pointer alone: the names under it are the same buttons, with words. */}
      <div ref={box} data-drawing aria-hidden="true" className="relative h-[18px]">
        {piecesOf(row.versions, width).map(({ version: v, at, slats }) => {
          const colour = colourOf(row, v);
          return (
            <span
              key={v.version}
              title={say(v)}
              onClick={(e) => (e.stopPropagation(), onPick(v.version))}
              onPointerEnter={() => setOver(v.version)}
              onPointerLeave={() => setOver(null)}
              className={`absolute top-0 block h-full cursor-pointer transition-opacity duration-150 ${faint(v.version)}`}
              style={{ left: at * SLAT, width: slats * SLAT - 2 }}
            >
              {/* One that no device has yet is an outline. */}
              <span className={`in-wipe block h-3 ${v.devices ? "track" : "border"}`} style={v.devices ? { background: colour } : { borderColor: colour }} />
              <span className={`mt-[3px] block h-0.5 transition-colors duration-150 ${v.wanted ? "bg-[var(--accent)]" : over === v.version ? "bg-ink-3" : ""}`} />
            </span>
          );
        })}
      </div>
      <ul className="mt-1 flex flex-wrap gap-x-4 gap-y-0.5 text-xs">
        {named.map((v) => (
          <li key={v.version} className="max-w-full">
            <button
              type="button"
              aria-label={say(v)}
              aria-pressed={chosen === undefined ? undefined : chosen === v.version}
              onClick={(e) => (e.stopPropagation(), onPick(v.version))}
              onPointerEnter={() => setOver(v.version)}
              onPointerLeave={() => setOver(null)}
              className="flex max-w-full items-center gap-1.5 py-0.5"
            >
              <span aria-hidden="true" className={`h-2 w-2 flex-none transition-opacity duration-150 ${v.devices ? "" : "border"} ${faint(v.version)}`} style={v.devices ? { background: colourOf(row, v) } : { borderColor: colourOf(row, v) }} />
              <span className={`mono truncate underline-offset-3 ${over === v.version || chosen === v.version ? "underline" : ""} ${v.wanted ? "font-semibold text-ink" : chosen === v.version ? "text-ink" : "text-ink-2"}`}>{v.version}</span>
              <span className="text-ink-3 tabular-nums">{numberText(locale, v.devices)}</span>
            </button>
          </li>
        ))}
        {named.length < row.versions.length && (
          <li>
            <button type="button" onClick={(e) => (e.stopPropagation(), onAll?.())} className="py-0.5 text-ink-3 hover:text-ink hover:underline">
              {t("firmware.more", { n: row.versions.length - named.length })}
            </button>
          </li>
        )}
      </ul>
    </div>
  );
}
