// Jump is the parts of a long page in one line at its top, which stays under the header as the page scrolls: what is further
// down is seen from the first look, with a mark where something is wrong, and is a press away. Where the words do not fit in one
// line, as on a phone, they are the choices of a field. On a page that would be many windows long the parts are looked at one at
// a time, and all of them where that is asked for.
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";
import { useSearchParams } from "react-router";
import { useT } from "../i18n";
import { forget, keep, recall } from "../lib/keep";
import { calm } from "../lib/motion";
import { onReveal, partAt, partsIn, samePart, setAside, type PagePart } from "../lib/parts";
import { useWidth } from "./Chart";
import { Combo } from "./Fields";

// How tall it is with the room under it: what goes along under the header stops below it (app.css, .jump).
const HIGH = 40;

// The part that was looked at last on each kind of page: the next machine of a rack is looked at for the same. Who would have
// all of them has them on every page, until one is picked again.
const last = new Map<string, string>();
const ALL = "all";

// least is how many parts it takes to be worth it; of is what they are looked for in. While blocks stand in for some of them, it
// keeps its place. alone is a page whose parts are looked at one at a time, by its name.
export function Jump({ of, least = 3, alone }: { of: RefObject<HTMLElement | null>; least?: number; alone?: string }) {
  const { t } = useT();
  const [parts, setParts] = useState<PagePart[]>([]);
  // Which it is stands in the address, so that a link leads to it and it is there when the page is read again.
  const [params, setParams] = useSearchParams();
  const wished = alone ? (params.get("part") ?? (recall("parts") === ALL ? ALL : (last.get(alone) ?? ""))) : "";
  const whole = !alone || wished === ALL;
  // One that this page has not is not looked for: its first is shown.
  const one = whole ? undefined : (parts.find((p) => p.key === wished) ?? parts[0]);
  const many = parts.length >= least;
  // Before the browser paints, and again with every part that comes.
  useLayoutEffect(() => {
    setAside(parts, many ? one : undefined);
    return () => setAside(parts, undefined);
  }, [parts, one, many]);
  const wish = (key: string) => {
    if (key === ALL) keep("parts", ALL);
    else {
      forget("parts");
      last.set(alone!, key);
    }
    setParams(
      (p) => {
        const n = new URLSearchParams(p);
        n.set("part", key);
        return n;
      },
      { replace: true, preventScrollReset: true },
    );
  };
  const latest = useRef({ wished, wish });
  latest.current = { wished, wish };
  // What an address points at is in a part that may be out of sight.
  useEffect(() => {
    if (!alone || !of.current) return;
    const box = of.current;
    return onReveal(box, (el) => {
      const p = partsIn(box).find((x) => x.box.contains(el));
      if (p && latest.current.wished !== ALL) latest.current.wish(p.key);
    });
  }, [alone, of]);
  const [waits, setWaits] = useState(true);
  const [at, setAt] = useState(0);
  const [stuck, setStuck] = useState(false);
  const [box, width] = useWidth<HTMLElement>();
  const words = useRef<HTMLDivElement>(null);
  const [wide, setWide] = useState(0);
  const waiting = useRef(true);
  const read = useCallback(() => {
    if (!of.current) return;
    const now = partsIn(of.current);
    waiting.current = !!of.current.querySelector(".skeleton");
    setWaits(waiting.current);
    setParts((was) => (was.length === now.length && was.every((p, i) => samePart(p, now[i]!)) ? was : now));
  }, [of]);
  // Read with the page as it is drawn, and again as it changes: at most twice a second, as the pages live; but at once while it
  // waits, or where there are too few parts it went away a moment after the page had come, and all of that moved up.
  useLayoutEffect(read, [read]);
  useEffect(() => {
    if (!of.current) return;
    let due = 0;
    const seen = new MutationObserver((what) => {
      // A part that comes late is put aside before it is seen.
      if (waiting.current || (alone && what.some((m) => [...m.addedNodes].some((n) => n instanceof Element && (n.matches("section, [data-view]") || n.querySelector("h2")))))) return read();
      due ||= window.setTimeout(() => ((due = 0), read()), 500);
    });
    seen.observe(of.current, { childList: true, subtree: true });
    return () => (seen.disconnect(), window.clearTimeout(due));
  }, [of, read, alone]);
  const line = () => (document.querySelector("header")?.getBoundingClientRect().bottom ?? 48) + HIGH + 24;
  useEffect(() => {
    let due = 0;
    const look = () => {
      due = 0;
      const root = document.documentElement;
      // A little further down than where a press puts a heading: what comes in meanwhile moves it.
      setAt(partAt(parts.map((p) => p.el.getBoundingClientRect().top), line() + 32, root.scrollTop > 0 && root.scrollTop + root.clientHeight >= root.scrollHeight - 2));
      setStuck((box.current?.getBoundingClientRect().top ?? 99) <= line() - HIGH - 23);
    };
    const on = () => (due ||= requestAnimationFrame(look));
    look();
    window.addEventListener("scroll", on, { passive: true });
    window.addEventListener("resize", on);
    return () => (window.removeEventListener("scroll", on), window.removeEventListener("resize", on), cancelAnimationFrame(due));
  }, [parts, box]);
  useLayoutEffect(() => setWide(words.current?.scrollWidth ?? 0), [parts]);
  const go = (i: number) => {
    if (alone) {
      wish(i < 0 ? ALL : (parts[i]?.key ?? ""));
      // From the top of it, where the page was gone down.
      const box = of.current;
      if (box) window.scrollTo({ top: Math.min(window.scrollY, Math.max(0, box.getBoundingClientRect().top + window.scrollY - line() + 24)) });
      return;
    }
    const p = parts[i];
    if (!p) return;
    window.scrollTo({ top: Math.max(0, p.el.getBoundingClientRect().top + window.scrollY - line() + 4), behavior: calm() ? "auto" : "smooth" });
    // The keyboard goes on from there.
    p.el.tabIndex = -1;
    p.el.focus({ preventScroll: true });
  };
  const said = (p: PagePart) => (
    <>
      {p.name}
      {p.mark && <span className={`dot dot-${p.mark}`} role="img" aria-label={t(p.mark === "bad" ? "health.critical" : "health.warning")} />}
    </>
  );
  const fits = width === 0 || wide <= width;
  const now = alone ? (whole ? -1 : Math.max(0, parts.indexOf(one!))) : at;
  return (
    <nav ref={box} aria-label={t("page.parts")} className="jump" data-stuck={stuck || undefined} hidden={!waits && !many} data-alone={alone ? "" : undefined}>
      <div ref={words} className={`flex w-max items-center gap-1 ${fits ? "" : "invisible absolute"}`} aria-hidden={!fits || undefined}>
        {parts.map((p, i) => (
          <button key={i} type="button" tabIndex={fits ? undefined : -1} className="jump-word" aria-current={i === now || undefined} onClick={() => go(i)}>
            {said(p)}
          </button>
        ))}
        {alone && parts.length > 1 && (
          <button type="button" tabIndex={fits ? undefined : -1} className="jump-word" aria-current={whole || undefined} onClick={() => go(-1)}>
            {t("page.parts.all")}
          </button>
        )}
      </div>
      {!fits && (
        <Combo<number>
          label={t("page.parts")}
          value={now}
          onChange={go}
          options={[...parts.map((p, i) => ({ value: i, label: <span className="flex items-center gap-2">{said(p)}</span>, text: p.name })), ...(alone && parts.length > 1 ? [{ value: -1, label: <span>{t("page.parts.all")}</span>, text: t("page.parts.all") }] : [])]}
        />
      )}
    </nav>
  );
}
