// Jump is the parts of a long page in one line at its top, which stays under the header as the page scrolls: what is further
// down is seen from the first look, with a mark where something is wrong, and is a press away. Where the words do not fit in one
// line, as on a phone, they are the choices of a field. On a page that would be many windows long the parts are looked at one at
// a time with those after it that the window has room for, and all of them where that is asked for.
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";
import { Rows3 } from "lucide-react";
import { useNavigate, useSearchParams } from "react-router";
import { useT } from "../i18n";
import { forget, keep, recall } from "../lib/keep";
import { calm } from "../lib/motion";
import { highOf, inSight, onReveal, partAt, partsIn, samePart, setAside, type PagePart, type Sight } from "../lib/parts";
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
  const [params] = useSearchParams();
  const lead = useNavigate();
  const wished = alone ? (params.get("part") ?? (recall("parts") === ALL ? ALL : (last.get(alone) ?? ""))) : "";
  const whole = !alone || wished === ALL;
  // One that this page has not is not looked for: its first is shown.
  const first = whole ? -1 : Math.max(0, parts.findIndex((p) => p.key === wished));
  const one = parts[first];
  const many = parts.length >= least;
  // Before the browser paints, and again with every part that comes: as many of them from that one on as the window has room for.
  const [sight, setSight] = useState<Sight>({ all: false, last: -1 });
  const seen = useRef(sight);
  // Whether somebody has done something in the parts that are there, since this one was picked.
  const hold = useRef(false);
  useLayoutEffect(() => void (hold.current = false), [first, whole]);
  useEffect(() => {
    const page = of.current;
    if (!page) return;
    const used = () => void (hold.current = true);
    const on = ["pointerdown", "keydown", "input"] as const;
    for (const k of on) page.addEventListener(k, used, { passive: true });
    return () => on.forEach((k) => page.removeEventListener(k, used));
  }, [of]);
  useLayoutEffect(() => {
    const page = of.current;
    if (whole || !many || !page) return setAside(parts);
    const look = () => {
      // With all of them there for a moment the page may not be scrolled by it.
      const y = window.scrollY;
      setAside(parts);
      const { high, else_ } = highOf(parts, page);
      const now = inSight(high, else_, first, window.innerHeight, seen.current, hold.current);
      setAside(parts, now.all ? 0 : first, now.last);
      if (window.scrollY !== y) window.scrollTo({ top: y, behavior: "instant" });
      seen.current = now;
      setSight((was) => (was.all === now.all && was.last === now.last ? was : now));
    };
    look();
    // Once more where something in it takes more room, or the window another size.
    let due = 0;
    const soon = () => (due ||= requestAnimationFrame(() => ((due = 0), look())));
    const size = new ResizeObserver(soon);
    size.observe(page);
    // Another window has other parts, but for one that somebody is typing in.
    const other = () => {
      hold.current = !!page.querySelector(":focus");
      soon();
    };
    window.addEventListener("resize", other);
    return () => (size.disconnect(), window.removeEventListener("resize", other), cancelAnimationFrame(due), setAside(parts));
  }, [parts, first, whole, many, of]);
  const wish = (key: string) => {
    if (key === ALL) keep("parts", ALL);
    else {
      forget("parts");
      last.set(alone!, key);
    }
    // As the address is by now: what else was asked for in the same moment may not have been drawn yet.
    const here = window.location;
    const n = new URLSearchParams(here.search);
    n.set("part", key);
    // What an address points at stands behind the #, and stays marked.
    void lead({ search: n.toString(), hash: here.hash }, { replace: true, preventScrollReset: true });
  };
  const latest = useRef({ wished, wish, one });
  latest.current = { wished, wish, one };
  // What an address points at is in a part that may be out of sight.
  useEffect(() => {
    if (!alone || !of.current) return;
    const box = of.current;
    return onReveal(box, (el) => {
      const p = partsIn(box).find((x) => x.box.contains(el));
      if (p && latest.current.wished !== ALL && latest.current.one?.key !== p.key) latest.current.wish(p.key);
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
  // The one that is looked at stands on a block that goes from one to the other, as that of the menu does.
  const [block, setBlock] = useState<{ left: number; width: number; moved: boolean } | null>(null);
  const stood = useRef<string>(undefined);
  const go = (i: number) => {
    if (alone) {
      wish(i < 0 ? ALL : (parts[i]?.key ?? ""));
      // From the top of it, where the page was gone down.
      const box = of.current;
      if (sight.all && !whole && i >= 0) window.scrollTo({ top: Math.max(0, parts[i]!.box.getBoundingClientRect().top + window.scrollY - line()), behavior: calm() ? "auto" : "smooth" });
      else if (box) window.scrollTo({ top: Math.min(window.scrollY, Math.max(0, box.getBoundingClientRect().top + window.scrollY - line() + 24)) });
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
  const now = alone ? (whole && parts.length > 1 ? -1 : Math.max(0, first)) : at;
  // With all of them there is nothing more to show.
  const more = !!alone && parts.length > 1 && (whole || !sight.all);
  const on = now < 0 ? ALL : parts[now]?.key;
  useLayoutEffect(() => {
    const row = words.current;
    if (!row) return;
    const measure = (moved: boolean) => {
      setWide(row.offsetWidth);
      const el = row.querySelector<HTMLElement>("[aria-current]");
      // The same block where it stands as it did: one on its way is not put down at its end.
      setBlock((b) => (!el ? null : b && b.left === el.offsetLeft && b.width === el.offsetWidth ? b : { left: el.offsetLeft, width: el.offsetWidth, moved: moved && !!b }));
    };
    measure(stood.current !== undefined && stood.current !== on);
    stood.current = on;
    // A part that gets a mark, or a font that comes late, makes its word another width. Not drawn before the browser is done
    // telling of sizes: with it the parts may be put aside, which changes the page that others were just told the size of.
    let due = 0;
    const size = new ResizeObserver(() => (due ||= requestAnimationFrame(() => ((due = 0), measure(false)))));
    size.observe(row);
    return () => (size.disconnect(), cancelAnimationFrame(due));
  }, [parts, on, more]);
  return (
    <nav ref={box} aria-label={t("page.parts")} className="jump" data-stuck={stuck || undefined} hidden={!waits && !many}>
      <div ref={words} className={`jump-words ${fits ? "" : "invisible absolute"}`} hidden={!parts.length} aria-hidden={!fits || undefined}>
        {block && <span aria-hidden="true" className="jump-block" style={{ left: block.left, width: block.width, transition: block.moved ? undefined : "none" }} />}
        {parts.map((p, i) => (
          <button key={i} type="button" tabIndex={fits ? undefined : -1} className="jump-word" aria-current={i === now || undefined} data-seen={(alone && (whole || sight.all || (i > first && i <= sight.last))) || undefined} onClick={() => go(i)}>
            {said(p)}
          </button>
        ))}
        {more && (
          <>
            {/* Not one more part but all of them: past a line, with a sign of its own. */}
            <span aria-hidden="true" className="jump-line" />
            <button type="button" tabIndex={fits ? undefined : -1} className="jump-word" aria-current={whole || undefined} onClick={() => go(-1)}>
              <Rows3 size={14} aria-hidden="true" />
              {t("page.parts.all")}
            </button>
          </>
        )}
      </div>
      {!fits && (
        <Combo<number>
          label={t("page.parts")}
          value={now}
          onChange={go}
          options={[...parts.map((p, i) => ({ value: i, label: <span className="flex items-center gap-2">{said(p)}</span>, text: p.name })), ...(more ? [{ value: -1, label: <span>{t("page.parts.all")}</span>, text: t("page.parts.all") }] : [])]}
        />
      )}
    </nav>
  );
}
