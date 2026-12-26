// A long list in a pane among others shows its first few, and the line at its foot brings the rest: the window is all that
// scrolls, and what stands under the list is not pushed away by it.
import { useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { useT } from "../i18n";

// One that is longer by no more than so many is shown whole: a press for two more is not worth it.
const NEAR = 3;
// More than this are not drawn at once: a source of a large installation feeds thousands of devices.
export const STEP = 200;

// useFew gives what of a list is shown, and the line at its foot, null where all of it is.
export function useFew<T>(items: readonly T[], few: number): { shown: readonly T[]; more: ReactNode } {
  const [most, setMost] = useState(few);
  if (items.length <= few + NEAR) return { shown: items, more: null };
  const left = items.length - most;
  return { shown: items.slice(0, most), more: <MoreRows all={items.length} left={left} onMore={() => setMost(left <= STEP ? Infinity : most === few ? STEP : most + STEP)} onFewer={() => setMost(few)} /> };
}

// MoreRows is that line: what brings the rest, or the next of very many; and, with all of them there and onFewer given, what
// folds them again. left is how many are not shown.
export function MoreRows({ all, left, onMore, onFewer }: { all: number; left: number; onMore: () => void; onFewer?: () => void }) {
  const { t } = useT();
  const line = useRef<HTMLDivElement>(null);
  // The button stays under the pointer as the rows over it go: they were what the window was scrolled to.
  const stood = useRef<number | null>(null);
  useLayoutEffect(() => {
    if (stood.current === null || !line.current) return;
    window.scrollBy(0, line.current.getBoundingClientRect().top - stood.current);
    stood.current = null;
  });
  if (left <= 0 && !onFewer) return null;
  const fold = () => {
    stood.current = line.current!.getBoundingClientRect().top;
    onFewer!();
  };
  return (
    <div ref={line} className="-mt-px flex justify-center border-t border-line py-2.5">
      <button className="btn btn-quiet btn-sm" onClick={left > 0 ? onMore : fold}>
        {left <= 0 ? t("detail.rows.fewer") : left <= STEP ? t("detail.rows.all", { n: all }) : t("chain.more_rows", { n: STEP })}
      </button>
    </div>
  );
}
