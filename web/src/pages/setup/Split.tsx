// The body of a step with a picture: the fields at the left, and the picture over the rest of the card from line to line.
// In a card too narrow for both the picture is a band over the fields.
import type { ReactNode } from "react";

export function Split({ picture, children }: { picture: ReactNode; children: ReactNode }) {
  return (
    <div className="-mx-6 grid border-y border-line @min-[620px]:grid-cols-[minmax(0,1fr)_minmax(0,1.08fr)]">
      <div className="order-2 min-w-0 px-6 py-5 @min-[620px]:order-1">{children}</div>
      <div className="order-1 flex h-[190px] min-w-0 border-b border-line bg-[var(--desk)] @min-[620px]:order-2 @min-[620px]:h-auto @min-[620px]:min-h-[384px] @min-[620px]:border-b-0 @min-[620px]:border-l">{picture}</div>
    </div>
  );
}
