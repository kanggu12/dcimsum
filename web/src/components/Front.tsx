// The front or the back of a device on its plate, and the meter that takes its place when the rack
// is looked at by a measure.
import { memo } from "react";
import { backOf, frontOf } from "../lib/front";
import { slat, slatFrom } from "../lib/slat";

// Front draws lib/front.ts's shapes over the plate's own colour. A machine that is off or not in
// service yet stands back.
// id is the device whose lights are lit over it (Lamps.tsx).
export const Front = memo(function Front({ id, kind, u, w, h, gpu, outlets, bays, behind, still }: { id?: number; kind: string; u: number; w: number; h: number; gpu?: boolean; outlets?: number | null; bays?: number; behind?: boolean; still?: boolean }) {
  const a = behind ? backOf(kind, u, w, h) : frontOf(kind, u, w, h, { gpu, outlets, bays });
  if (!a.cut) return null;
  return (
    <svg data-drawing data-front={id} aria-hidden="true" width={w} height={h} className="pointer-events-none block" opacity={still ? 0.45 : 1}>
      <path d={a.cut} style={{ fill: behind ? "var(--ghost)" : "var(--cut)" }} />
      <path d={a.rim} style={{ fill: behind ? "var(--ghost-2)" : "var(--rim)" }} />
    </svg>
  );
});

// Meter is a share of a measure's scale, in slats of the measure's colour. coming is the share after it of what is
// still to come, and ink what that is drawn with.
export function Meter({ share, colour, coming = 0, ink }: { share: number; colour: string; coming?: number; ink?: string }) {
  return (
    <span className="track flex h-2.5" aria-hidden="true">
      <span className="in-grow block h-full transition-[width] duration-300" style={{ width: slat(share * 100), background: colour }} />
      {coming > 0 && <span data-coming="" className="block h-full" style={{ width: slatFrom(share * 100, Math.min(1, share + coming) * 100).width, background: ink }} />}
    </span>
  );
}
