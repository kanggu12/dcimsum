// Pulse says that the machines are being read this moment: the device that was read last, how many were in each step of
// the last minute, and how many that comes to. It stands in the head of a page, as high as a line of its words.
import { useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { Link } from "react-router";
import { ask } from "../api/ask";
import { formatNumber, useT } from "../i18n";
import { calm } from "../lib/motion";
import { minuteOf, recallReads, STEP, useReads } from "../lib/reads";

// A bar and the gap after it, in pixels.
const BAR = 3;
const GAP = 2;
const GLIDE = "cubic-bezier(0.22, 1, 0.36, 1)";

// useStep is the number of the step that is going on, for as long as it goes and somebody sees it.
function useStep(on: boolean): number {
  const [step, setStep] = useState(() => Math.floor(Date.now() / STEP));
  useEffect(() => {
    if (!on) return;
    let timer = 0;
    const next = () => {
      window.clearTimeout(timer);
      if (document.hidden) return;
      const now = Date.now();
      setStep(Math.floor(now / STEP));
      timer = window.setTimeout(next, STEP - (now % STEP) + 5);
    };
    next();
    document.addEventListener("visibilitychange", next);
    return () => (window.clearTimeout(timer), document.removeEventListener("visibilitychange", next));
  }, [on]);
  return step;
}

// nameOf is what the lists that this page has call a device: the live updates say its id alone.
function nameOf(qc: QueryClient, id: number): string | undefined {
  for (const key of [["devices", "wall"], ["monitoring"]])
    for (const [, list] of qc.getQueriesData<{ items?: { id: number; name: string }[] }>({ queryKey: key })) {
      const name = list?.items?.find((d) => d.id === id)?.name;
      if (name) return name;
    }
  return undefined;
}

export function Pulse() {
  const { t, locale } = useT();
  const q = useQuery(ask.reads());
  // Before the first frame of it, or the strip was empty in that one.
  useLayoutEffect(() => {
    if (q.data) recallReads(q.data, q.dataUpdatedAt);
  }, [q.data, q.dataUpdatedAt]);
  const { counts, last, up } = useReads();
  const step = useStep(up);
  const minute = minuteOf(counts, step);
  const all = minute.reduce((a, b) => a + b, 0);
  // One read in a quiet minute is no peak.
  const most = Math.max(4, ...minute);
  const row = useRef<HTMLSpanElement>(null);
  const was = useRef(step);
  // The strip goes on by a bar, sixty times a second as the lights (lib/lights.ts).
  useLayoutEffect(() => {
    if (was.current === step) return;
    was.current = step;
    if (!calm()) row.current?.animate([{ transform: `translateX(${BAR + GAP}px)` }, { transform: "none" }], { duration: 240, easing: "steps(14)" });
  }, [step]);
  return (
    <div className="flex h-5 items-center gap-3 text-ink-3">
      {up && <Newest last={last} />}
      {!up && <span className="hidden min-[1100px]:inline">{t("pulse.lost")}</span>}
      <span data-pulse={up ? "on" : "off"} role="img" aria-label={up ? t("pulse.minute", { n: all }) : t("pulse.lost")} title={up ? t("pulse.minute", { n: all }) : t("pulse.lost")} className="relative block h-5 flex-none overflow-hidden" style={{ width: minute.length * (BAR + GAP) - GAP }}>
        <span ref={row} data-drawing className={`flex h-full items-end ${up ? "" : "opacity-40"}`} style={{ gap: GAP }}>
          {/* The same bars as long as it stands there, each in its turn the newest: the one that was the oldest. One put
              in and one taken out each time had the styles of the whole page looked through (lib/lights.ts). */}
          {minute.map((_, k) => (step - k) % minute.length).map((back, k) => ({ k, i: minute.length - 1 - back, n: minute[minute.length - 1 - back]! })).map(({ k, i, n }) => (
            <span
              key={k}
              className="block h-full flex-none origin-bottom [transition:transform_240ms_steps(14)]"
              style={{ order: i, width: BAR, transform: `scaleY(${n ? Math.max(0.2, n / most) : 0.1})`, background: !n ? "var(--track)" : i === minute.length - 1 && up ? "var(--accent)" : "var(--load)" }}
            />
          ))}
        </span>
      </span>
      {up && <span className="hidden tabular-nums min-[1100px]:inline">{t("pulse.rate", { n: formatNumber(locale, all) })}</span>}
    </div>
  );
}

// Newest is the device that was read last, to go to. While the pointer or the keyboard is on it, it stays the one that it was:
// it would be another by the time of the press. It is there only while the server's word comes, and what held it goes with
// it, as one that is taken away tells nobody that the pointer has left it.
function Newest({ last }: { last: ReturnType<typeof useReads>["last"] }) {
  const qc = useQueryClient();
  const { t } = useT();
  const [pointed, setPointed] = useState(false);
  const [focused, setFocused] = useState(false);
  // One that no list here has the name of leaves the one before it there.
  const shown = useRef<{ id: number; name: string } | null>(null);
  const name = last && (last.name ?? nameOf(qc, last.id));
  if (!last) shown.current = null;
  else if (name && !pointed && !focused) shown.current = { id: last.id, name };
  if (!shown.current) return null;
  return (
    <Link
      to={`/devices/${shown.current.id}`}
      className="hidden items-baseline gap-1.5 hover:text-ink min-[1100px]:flex"
      onPointerEnter={() => setPointed(true)}
      onPointerLeave={() => setPointed(false)}
      onFocus={() => setFocused(true)}
      onBlur={() => setFocused(false)}
    >
      <Turned text={shown.current.name} />
      {t("pulse.read")}
    </Link>
  );
}

// Turned is a word that gives way to the next one upwards. Its right edge stands still.
function Turned({ text }: { text: string }) {
  const [now, old] = [useRef<HTMLSpanElement>(null), useRef<HTMLSpanElement>(null)];
  const was = useRef(text);
  useLayoutEffect(() => {
    if (was.current === text) return;
    old.current!.textContent = was.current;
    was.current = text;
    if (calm()) return;
    const how = { duration: 280, easing: GLIDE };
    now.current!.animate([{ transform: "translateY(70%)", opacity: 0 }, { transform: "none", opacity: 1 }], how);
    old.current!.animate([{ transform: "none", opacity: 1 }, { transform: "translateY(-70%)", opacity: 0 }], how);
  }, [text]);
  return (
    <span className="relative font-medium text-ink-2">
      <span ref={old} aria-hidden="true" className="absolute right-0 whitespace-nowrap opacity-0" />
      <span ref={now} className="block max-w-[200px] truncate">
        {text}
      </span>
    </span>
  );
}
