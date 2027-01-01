// The header bar: frosted glass from side to side, 48px. The mark and the installation's name with
// the version beside it, the menu as plain words with the current page as a block of ink, device
// search, and the account menu. Its menus are sheets of the same glass that hang from its foot,
// and toasts show in it (Layer.tsx), in the room it leaves free. That the live updates come is
// not said, as it is how things are; that they do not is.
import { useIsFetching, useQuery } from "@tanstack/react-query";
import { ChevronDown, Ellipsis, Keyboard, KeyRound, LogOut, Menu, Play, RectangleEllipsis, Search, UserRound, WifiOff, type LucideIcon } from "lucide-react";
import { Fragment, useEffect, useLayoutEffect, useRef, useState, type CSSProperties, type ReactNode, type RefObject } from "react";
import { createPortal, flushSync } from "react-dom";
import { NavLink, useLocation, useNavigate, useNavigation } from "react-router";
import { ApiError, api, call, type S } from "../api/client";
import { forgetAll, queryClient, savePrefs, useInfo } from "../api/queries";
import { useT } from "../i18n";
import { inside } from "../lib/base";
import { fitting } from "../lib/menu";
import { calm, pickMotion, usePickedMotion } from "../lib/motion";
import { more as fades } from "../lib/more";
import { project } from "../lib/project";
import { everywhere } from "../lib/where";
import { CodeBlock } from "./Code";
import { useComing } from "./DemoWait";
import { useProblemText } from "./Bits";
import { useEscape, useFocusLayer, useToast, useToastSlot } from "./Layer";
import { askLeave } from "./Leave";
import { Called, Logo } from "./Logo";
import { About, GitHubMark, Out } from "./Project";
import { usePast } from "../lib/title";
import { icons } from "./pageIcons";
import { Plate } from "./People";

// needs is a right of its own beside the role, which the settings give.
// all is a page of what is no place's: the role is asked everywhere, and not in some places alone.
type Item = { to: string; key: string; role?: "operator" | "admin"; needs?: "can_console"; all?: boolean };
export const main: Item[] = [
  { to: "/", key: "nav.overview" },
  { to: "/plan", key: "nav.plan" },
  { to: "/racks", key: "nav.racks" },
  { to: "/power", key: "nav.power" },
  { to: "/devices", key: "nav.devices" },
  { to: "/monitor", key: "nav.monitor" },
  { to: "/issues", key: "nav.issues" },
  { to: "/cables", key: "nav.cables" },
  { to: "/ip", key: "nav.ip" },
  { to: "/drift", key: "nav.drift" },
  { to: "/work", key: "nav.work" },
];
// The rest, in parts with a line between them: what the devices are made of, how the server reaches what is outside it,
// what was done, and who works here and how it is set up. Fourteen in one row were read from the first to the last.
const parts: Item[][] = [
  [
    { to: "/reliability", key: "nav.reliability" },
    { to: "/rca", key: "nav.rca" },
  ],
  [
    { to: "/models", key: "nav.models" },
    { to: "/spares", key: "nav.spares" },
    { to: "/rma", key: "nav.rma" },
    { to: "/disposals", key: "nav.disposals" },
    { to: "/labels", key: "nav.labels" },
    { to: "/clusters", key: "nav.clusters" },
  ],
  [
    { to: "/access", key: "nav.access", role: "operator", all: true },
    { to: "/alerts", key: "nav.alerts", role: "operator", all: true },
    { to: "/import", key: "nav.transfer", role: "operator", all: true },
  ],
  [
    // What the server did (collections, power orders, scans), beside what people changed. In the bar as
    // "Jobs" it was where whoever came to plan work at a rack went, and the work orders were in here.
    { to: "/jobs", key: "nav.jobs" },
    { to: "/consoles", key: "nav.consoles", needs: "can_console" },
    { to: "/audit", key: "nav.audit", role: "operator" },
  ],
  [
    { to: "/teams", key: "nav.teams" },
    { to: "/users", key: "nav.users", role: "admin" },
    { to: "/fields", key: "nav.fields", role: "admin" },
    { to: "/settings", key: "nav.settings", role: "admin" },
  ],
];
export const more: Item[] = parts.flat();

const rank = { viewer: 0, operator: 1, admin: 2 };
// can is by the highest role of a person, wherever they have it: whether a page of the kind has buttons at all. What may be
// done with one thing is asked of the thing (lib/where.ts).
export const can = (me: S["Me"] | null | undefined, role: "viewer" | "operator" | "admin") => !!me && rank[me.role] >= rank[role];

// mayGo tells whether a page of the menu is there for a person.
export const mayGo = (me: S["Me"], i: Item) => (!i.role || (i.all ? everywhere(me, i.role) : can(me, i.role))) && (!i.needs || me[i.needs]);

// MenuSheet is a menu of the bar: a sheet that hangs from the bar's foot, under its button, as
// tall as what it holds; on a phone it spans the page's width. The page under it is dimmed a
// little, so its edges do not lie across the edges of the panes as if part of them, and a click
// there closes it. It hangs in the bar, which is over all that floats on the page while one is open (.bar in app.css).
function MenuSheet({
  label,
  button,
  children,
  width = 264,
}: {
  label: string;
  button: (open: boolean, toggle: (e?: { currentTarget: EventTarget }) => void) => ReactNode;
  children: (close: () => void) => ReactNode;
  width?: number;
}) {
  const [open, setOpen] = useState(false);
  // Closing plays the card's way out first; then it goes.
  const [leaving, setLeaving] = useState(false);
  // Where it hangs: in the bar itself, under its foot, so that the two are never apart, wherever the page is scrolled to.
  const [at, setAt] = useState<{ bar: HTMLElement; left: number | null } | null>(null);
  const close = () => {
    if (!open || leaving) return;
    setLeaving(true);
    window.setTimeout(() => {
      setOpen(false);
      setLeaving(false);
    }, 140);
  };
  useEscape(close, open);
  // One menu at a time, and none once something else is pressed: the veil is under the bar, and with one open another
  // button of the bar opened a second beside it.
  const by = useRef<Element | null>(null);
  const latest = useRef(close);
  latest.current = close;
  useEffect(() => {
    if (!open) return;
    const press = (e: PointerEvent) => {
      const on = e.target as Element;
      if (!by.current?.contains(on) && !on.closest(".drop-card")) latest.current();
    };
    window.addEventListener("pointerdown", press, true);
    return () => window.removeEventListener("pointerdown", press, true);
  }, [open]);
  // Going to another page closes it: the person went where they chose.
  const { pathname } = useLocation();
  useEffect(() => setOpen(false), [pathname]);
  // So does a window of another width, at once: the button it hangs from is elsewhere then or gone into the list, and
  // the menu hung beside the window over a page out of focus. The keys of a phone change the height alone.
  useEffect(() => {
    if (!open) return;
    const wide = window.innerWidth;
    const see = () => {
      if (window.innerWidth === wide) return;
      flushSync(() => (setOpen(false), setLeaving(false)));
      requestAnimationFrame(() => document.activeElement === document.body && toBar());
    };
    window.addEventListener("resize", see);
    return () => window.removeEventListener("resize", see);
  }, [open]);
  const toggle = (e?: { currentTarget: EventTarget }) => {
    if (open) return close();
    // Under the button, from its left edge; from its right where it would run out of the window.
    const el = (e?.currentTarget ?? document.activeElement) as HTMLElement | null;
    const bar = el?.closest<HTMLElement>("header");
    if (!el || !bar) return;
    by.current = el;
    const r = el.getBoundingClientRect();
    const vw = window.innerWidth;
    setAt({ bar, left: vw < 640 ? null : r.left + width <= vw - 12 ? r.left : Math.max(16, Math.min(r.right, vw - 12) - width) });
    setOpen(true);
  };
  return (
    <>
      {button(open && !leaving, toggle)}
      {open &&
        at &&
        createPortal(
          <>
            <div
              data-menu-veil=""
              className={`fixed inset-x-0 top-12 bottom-0 -z-20 veil-soft ${leaving ? "[animation:fade-out_140ms_ease-in_forwards]" : "[animation:fade-in_200ms]"}`}
            />
            <MenuCard
              label={label}
              leaving={leaving}
              className="drop-card absolute top-[calc(100%+10px)] -z-10 flex max-h-[calc(100dvh-70px)] origin-top flex-col overflow-hidden rounded-[var(--r-xl)]"
              style={{
                ...(at.left !== null ? { left: at.left, width } : { left: 12, right: 12 }),
                animation: leaving ? "menu-out 140ms ease-in forwards" : "drop-in 240ms var(--glide)",
              }}
            >
              {children(close)}
            </MenuCard>
          </>,
          at.bar,
        )}
    </>
  );
}

// toBar gives the keyboard to what the bar has of its menu: the page that is open, or the one button of a phone.
function toBar() {
  const seen = (el: HTMLElement) => el.getClientRects().length > 0 && getComputedStyle(el).visibility === "visible";
  [...document.querySelectorAll<HTMLElement>("header [data-menu], header nav [data-current], header nav [data-word]")].find(seen)?.focus({ preventScroll: true });
}

// MenuCard is the open menu's card. The keyboard starts on the row of the page that is open, or else on its first, goes
// round inside it with Tab, and goes back to the button after. It is modal: the plan's keys (Delete, the arrows)
// wait while a menu is open over it, as they do for any sheet. Longer than the window it scrolls, with that row in sight,
// and fades out at its foot where it goes on.
function MenuCard({ label, leaving, className, style, children }: { label: string; leaving: boolean; className: string; style: CSSProperties; children: ReactNode }) {
  const card = useRef<HTMLDivElement>(null);
  const onKeyDown = useFocusLayer(card, leaving);
  const list = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const box = list.current;
    if (!box) return;
    const row = box.querySelector<HTMLElement>('[aria-current="page"]');
    if (row) box.scrollTop = row.offsetTop - (box.clientHeight - row.offsetHeight) / 2;
    return fades(box);
  }, []);
  useEffect(() => (card.current?.querySelector<HTMLElement>('[aria-current="page"]') ?? card.current?.querySelector<HTMLElement>("button, a"))?.focus({ preventScroll: true }), []);
  return (
    <div ref={card} tabIndex={-1} role="dialog" aria-modal="true" aria-label={label} onKeyDown={onKeyDown} className={`${className} outline-none`} style={style}>
      <div ref={list} className="more relative min-h-0 overflow-y-auto p-2.5">
        {children}
      </div>
    </div>
  );
}

// A row of a menu: lit under the pointer; the current page's is the block of ink the bar has.
function MenuRow({ icon: Icon, children, onClick, to, current }: { icon: LucideIcon; children: ReactNode; onClick?: () => void; to?: string; current?: boolean }) {
  const nav = useNavigate();
  return (
    <button
      className={`flex h-9 w-full flex-none items-center gap-2.5 rounded-[var(--r-md)] px-3 text-left text-[14px] transition-colors duration-150 pointer-coarse:h-12 pointer-coarse:text-[16px] ${current ? "bg-[var(--primary)] font-semibold text-[var(--on-primary)]" : "font-medium hover:bg-[var(--hover)]"}`}
      aria-current={current ? "page" : undefined}
      // What opens it soon gets it together (lib/ahead.ts).
      data-to={to}
      onClick={() => {
        onClick?.();
        if (to) nav(to);
      }}
    >
      <Icon size={16} aria-hidden="true" className={`flex-none ${current ? "" : "text-ink-3"}`} />
      <span className="flex-1">{children}</span>
    </button>
  );
}

const MenuLine = () => <div className="my-2 flex-none border-t border-line" />;

// The choices of a menu, a row each: the names in one column and what there is to choose in three of one width, so that
// the rows are columns too. Each row was as wide as its own words before, and no choice stood under another.
const MenuChoices = ({ children }: { children: ReactNode }) => <div className="grid flex-none grid-cols-[minmax(0,1fr)_auto] gap-x-3 px-3">{children}</div>;

// A choice of three in one row of a menu: its name, and the choices side by side, the one in
// force a block of ink.
function MenuChoice<V extends string>({ label, value, options, onPick }: { label: string; value: V; options: { value: V; label: string }[]; onPick: (v: V) => void }) {
  return (
    <div className="col-span-2 grid h-10 grid-cols-subgrid items-center pointer-coarse:h-12" role="radiogroup" aria-label={label}>
      <span className="text-ink-2">{label}</span>
      <div className="grid grid-cols-3">
        {options.map((o) => (
          <button
            key={o.value}
            role="radio"
            aria-checked={value === o.value}
            className={`h-6 rounded-xs px-2 text-xs whitespace-nowrap transition-colors duration-150 pointer-coarse:h-9 ${value === o.value ? "bg-[var(--primary)] font-semibold text-[var(--on-primary)]" : "font-medium text-ink-2 hover:bg-[var(--hover)] hover:text-ink"}`}
            onClick={() => onPick(o.value)}
          >
            {o.label}
          </button>
        ))}
      </div>
    </div>
  );
}

// MotionChoice is whether anything moves on the pages in this browser (lib/motion.ts).
function MotionChoice() {
  const { t } = useT();
  return (
    <MenuChoice
      label={t("menu.motion")}
      value={usePickedMotion()}
      options={(["", "on", "off"] as const).map((m) => ({ value: m, label: t(`menu.motion.${m || "system"}`) }))}
      onPick={pickMotion}
    />
  );
}

// The block of ink behind the current page of the menu, as tall as a button. It slides from page
// to page. It finds the menu as its own parent: the menu's ref is not set yet when this first
// measures. at is which words are in the bar: where they change the page's own word can move, and the
// block goes with it at once, as the word is not to be read without it.
function NavBlock({ pathname, at }: { pathname: string; at: string }) {
  const pill = useRef<HTMLSpanElement>(null);
  const was = useRef(pathname);
  const [box, setBox] = useState<{ left: number; width: number; moved: boolean } | null>(null);
  useLayoutEffect(() => {
    const nav = pill.current?.parentElement;
    if (!nav) return;
    const measure = (moved: boolean) => {
      const a = nav.querySelector<HTMLElement>("[data-current]");
      setBox((b) => (a ? { left: a.offsetLeft, width: a.offsetWidth, moved: moved && !!b } : null));
    };
    measure(was.current !== pathname);
    was.current = pathname;
    const ro = new ResizeObserver(() => measure(false));
    ro.observe(nav);
    return () => ro.disconnect();
  }, [pathname, at]);
  return (
    <span
      ref={pill}
      aria-hidden="true"
      className="pointer-events-none absolute top-[10px] h-7 rounded-xs bg-[var(--primary)]"
      style={box ? { left: box.left, width: box.width, transition: box.moved ? "left 260ms var(--glide), width 260ms var(--glide)" : "none" } : { display: "none" }}
    />
  );
}

// useRoom is which words of the menu the bar has room for, whether the account's name stands beside them, and whether the
// search is a field or its sign alone. As the window gets narrower the search gives its room first, and goes for its sign
// where its word does not fit; then the name goes for its sign, and then the words go into the list one at a time, the
// last first; the page that is open stays. All of them are in the bar at any time, those that do not fit out of sight,
// so that each is as wide as it is when it is asked.
// said is what stands in the bar: with another name or language all of it is measured before it is seen.
type Fits = { shown: number[]; named: boolean; field: boolean };
// The least a search has its word in, in the longer of the languages.
const WORD = 112;
function useRoom(mid: RefObject<HTMLElement | null>, search: RefObject<HTMLElement | null>, who: RefObject<HTMLElement | null>, count: number, here: number, said: string) {
  const [fits, setFits] = useState<Fits>(() => ({ shown: Array.from({ length: count }, (_, i) => i), named: true, field: true }));
  const now = useRef(fits);
  useLayoutEffect(() => {
    const [box, find, name] = [mid.current, search.current, who.current];
    const nav = box?.querySelector("nav");
    if (!box || !nav || !find || !name) return;
    const wide = (el: Element | null | undefined) => el?.getBoundingClientRect().width ?? 0;
    const read = (): Fits | null => {
      // A phone has one button for all of it.
      if (!nav.getClientRects().length) {
        box.style.flexBasis = "";
        return null;
      }
      const gap = parseFloat(getComputedStyle(nav).columnGap) || 0;
      const widths = [...nav.querySelectorAll("[data-word]")].map(wide);
      const last = nav.querySelector("[data-manage]");
      const tail = last ? wide(last) + gap : 0;
      const whole = Math.ceil(widths.reduce((a, w) => a + w + gap, 0) - gap + tail);
      box.style.flexBasis = `${whole}px`;
      // What there is for the words, the search and the name together, however they share it now.
      const all = wide(box) + wide(find) + (now.current.named ? wide(name) : 0);
      const room = all - (parseFloat(getComputedStyle(find).minWidth) || 0);
      const named = room - wide(name) >= whole;
      const beside = named ? wide(name) : 0;
      return { named, field: all - beside - whole >= WORD, shown: fitting(widths, room - beside, { gap, tail, list: wide(nav.querySelector("[data-list]")), here }) };
    };
    const same = (a: Fits, b: Fits) => a.named === b.named && a.field === b.field && a.shown.join() === b.shown.join();
    // moved are the words after the last one of the menu, which stand further left or right when it goes or comes.
    const moved = () => [...nav.querySelectorAll<HTMLElement>("[data-list], [data-manage]")].map((el) => ({ el, left: el.offsetLeft, out: !!el.dataset.out }));
    const fit = (first?: boolean) => {
      const next = read();
      const on = document.activeElement;
      // A window as narrow as a phone's has none of the words, and the keyboard goes on in the button that has them all.
      if (!next) return void (nav.contains(on) && toBar());
      if (same(next, now.current)) return;
      const [had, was] = [new Set(now.current.shown), moved()];
      now.current = next;
      if (first) return setFits(next);
      // Before the frame is drawn, or it had words lying over the search for that frame.
      flushSync(() => setFits(next));
      // A word that has the keyboard and goes into the list leaves it to the list's button, and that one to the word that
      // came out of it last.
      if (on instanceof HTMLElement && nav.contains(on) && getComputedStyle(on).visibility === "hidden") nav.querySelector<HTMLElement>(on.matches("[data-list]") ? `[data-word]:nth-child(${2 + (next.shown.at(-1) ?? 0)})` : "[data-list]")?.focus({ preventScroll: true });
      if (calm()) return;
      const how = { duration: 200, easing: "cubic-bezier(0.22, 1, 0.36, 1)" };
      nav.querySelectorAll("[data-word]").forEach((el, i) => next.shown.includes(i) && !had.has(i) && el.animate({ opacity: [0, 1] }, how));
      moved().forEach(({ el, left, out }, i) => {
        if (out) return;
        el.animate(was[i]!.out ? { opacity: [0, 1] } : { transform: [`translateX(${was[i]!.left - left}px)`, "none"] }, how);
      });
    };
    fit(true);
    // The window and the typeface of the words, which comes after they do, are heard of themselves: at once, and so before the
    // frame is drawn.
    let gone = false;
    const again = () => void (gone || fit());
    window.addEventListener("resize", again);
    document.fonts?.forEach((f) => f.status !== "loaded" && f.loaded.then(again, () => {}));
    // Whatever else makes a part wider has to wait for the next frame. What is drawn at once takes all with it that waits to be
    // drawn, and while the browser tells of sizes the page may not get another one by that.
    let due = 0;
    const ro = new ResizeObserver(() => (due ||= requestAnimationFrame(() => ((due = 0), fit()))));
    [box, find, name, ...nav.querySelectorAll("[data-word], [data-manage]")].forEach((el) => ro.observe(el));
    return () => ((gone = true), ro.disconnect(), cancelAnimationFrame(due), window.removeEventListener("resize", again));
  }, [mid, search, who, count, here, said]);
  return fits;
}

// DemoMark says that this is the demo, in the one colour that the bar has, and leads to an installation of one's own.
// While the demo's server is on its way the mark fills with it, as a change waits for it.
function DemoMark() {
  const { t } = useT();
  const server = useComing();
  const version = useInfo().data?.version ?? "";
  const tag = /^v\d+\.\d+\.\d+$/.test(version) ? version.slice(1) : "latest";
  const said = server.here ? t("demo.running") : server.at === "failed" ? t("demo.failed") : server.at === "starting" ? t("demo.starting") : t("demo.coming", { n: server.share });
  return (
    <MenuSheet
      label={t("demo.mark")}
      width={400}
      button={(open, toggle) => (
        <button className="demo-mark" data-open={open || undefined} data-here={server.here || undefined} style={{ "--share": (server.here || server.at === "failed" ? 100 : server.share) / 100 } as CSSProperties} onClick={toggle} aria-expanded={open}>
          <span className="demo-mark-sign">
            <Play size={12} fill="currentColor" strokeWidth={0} />
          </span>
          <span className="px-2.5">{t("demo.mark")}</span>
        </button>
      )}
    >
      {() => (
        <div className="flex flex-col gap-4 px-3 pt-2 pb-2">
          <div className="flex items-start gap-3.5">
            <Logo size={40} busy={!server.here && server.at !== "failed"} />
            <div className="min-w-0 leading-5">
              <div className="text-[15px] font-semibold tracking-tight">{t("demo.title")}</div>
              <div className="flex items-start gap-2 text-ink-2">
                <span className={`dot mt-[7px] flex-none ${server.here ? "dot-ok" : server.at === "failed" ? "dot-warn" : "dot-info"}`} />
                <span>{said}</span>
              </div>
            </div>
          </div>
          <p className="text-ink-2">{t("demo.about")}</p>
          <div>
            <div className="mb-1.5 text-xs text-ink-3">{t("demo.own")}</div>
            <CodeBlock lines text={`docker run -d -p 8740:8740 \\\n  -v dcimsum-data:/data \\\n  ghcr.io/kanggu12/dcimsum:${tag}`} />
          </div>
          <div className="flex gap-3">
            <Out to={project.repo} className="btn flex-1 justify-center">
              <GitHubMark size={14} /> GitHub
            </Out>
            <Out to={project.install} className="btn btn-primary flex-1 justify-center">
              {t("demo.install")}
            </Out>
          </div>
        </div>
      )}
    </MenuSheet>
  );
}

export function Header({ me, online, onSearch, onKeys }: { me: S["Me"]; online: boolean; onSearch: () => void; onKeys: () => void }) {
  const { t } = useT();
  const info = useInfo().data;
  // The page that was asked for, from the press on: it may be a moment until it takes the place of this one.
  const here = useLocation().pathname;
  const next = useNavigation().location?.pathname;
  const pathname = next === undefined ? here : inside(next);
  // Whether work is running (a collection, an import): the mark's lid hops while it does. The
  // newest few jobs are enough, as the list is newest first. Asked once; after that the live
  // updates put each job into it (lib/live.ts), and a reconnection asks again.
  const jobs = useQuery({ queryKey: ["busy-jobs"], queryFn: () => call(api.GET("/jobs", { params: { query: { limit: 5 } } })), retry: false, staleTime: Infinity });
  const busy = !!jobs.data?.items.some((j) => j.state === "queued" || j.state === "running");
  const items = more.filter((i) => mayGo(me, i));
  const under = (to: string) => pathname === to || pathname.startsWith(to + "/");
  // The photos have no word of their own in the menu: they are reached from the racks.
  const isCurrent = (i: Item) => (i.to === "/" ? pathname === "/" : under(i.to) || (i.to === "/racks" && under("/photos")));

  // Where toasts may go: the bar's free room, between the name and the account button.
  const bar = useRef<HTMLElement>(null);
  const mid = useRef<HTMLDivElement>(null);
  const find = useRef<HTMLButtonElement>(null);
  const who = useRef<HTMLSpanElement>(null);
  const free = useRef<HTMLDivElement>(null);
  const first = useRef<HTMLAnchorElement>(null);
  const last = useRef<HTMLDivElement>(null);
  const setSlot = useToastSlot();
  const toast = useToast();
  const problem = useProblemText();
  useLayoutEffect(() => {
    if (bar.current && free.current && first.current && last.current) setSlot({ bar: bar.current, free: free.current, first: first.current, last: last.current });
    return () => setSlot(null);
  }, [setSlot]);

  // Shown at once; the server keeps it for the next sign-in (api/queries.ts).
  const prefs = (p: Partial<S["PrefsInputBody"]>) => void savePrefs(p);
  const signOut = async () => {
    // Work not saved on the page is asked about first, as a link asks.
    if (!(await askLeave())) return;
    // Where the server did not hear of it the session goes on, and whoever read the page again at this screen was in it.
    // One that had ended before is over all the same.
    try {
      await call(api.POST("/auth/logout"));
    } catch (e) {
      if (!(e instanceof ApiError && e.status === 401)) return void toast(`${t("menu.signout.failed")} ${problem(e)}`, "bad");
    }
    // Nobody is signed in first: the app shows the sign-in page, and the pages go with their
    // queries. Emptying the cache first left the app watching a "me" that was no longer in it,
    // and the signed-out pages stayed until another page was opened.
    queryClient.setQueryData(["me"], null);
    forgetAll();
  };

  // One page alone beside the menu, as a viewer has it, needs no list to be found in: it is a word of the menu.
  const words = items.length === 1 ? [...main, items[0]!] : main;
  const gone = usePast();
  const { shown, named, field } = useRoom(mid, find, who, words.length, words.findIndex(isCurrent), [info?.name, me.user.display_name, ...words.map((w) => t(w.key))].join("\n"));
  const folded = words.filter((_, i) => !shown.includes(i));
  // Out of the bar, and as wide as it is in it.
  const out = "invisible !absolute left-0";
  // A page of the menu, as tall as a button; the current one in the page's own tone on its block
  // of ink (NavBlock). The weight is the same for both, so that no word moves when another page
  // is opened. From 1440 px down to 1280 its sides get 2 px narrower, for one or two more of them: little by little, or
  // the room that gave would put back what had just gone. A finger has all of the bar's height for each. A word turns as
  // the block comes to it or leaves: more slowly, both were for a while of the colour of what they stood on.
  const link = ({ isActive }: { isActive: boolean }) =>
    `relative flex h-7 flex-none pointer-coarse:h-12 items-center rounded-xs px-[clamp(6px,calc(6px+(100vw-1280px)/80),8px)] text-[14px] font-medium whitespace-nowrap ${isActive ? "text-[var(--on-primary)] [transition:background-color_200ms,opacity_200ms,color_80ms_50ms]" : "hover:bg-[var(--hover)] [transition:background-color_200ms,opacity_200ms,color_60ms]"}`;
  // Its shade is as high under a finger as under a mouse, though more of it takes the press: as high as that, it ended
  // 4 px from the edges of the bar.
  const barButton = (open: boolean) =>
    `relative isolate flex h-7 flex-none items-center before:absolute before:inset-0 before:-z-10 before:rounded-xs before:transition-colors before:duration-150 hover:before:bg-[var(--hover)] pointer-coarse:h-10 pointer-coarse:before:inset-y-1.5 ${open ? "before:bg-[var(--hover)]" : ""}`;
  // What the page waits for, and not what is asked for ahead of a press.
  const fetching = useIsFetching({ predicate: (q) => q.isActive() }) > 0;
  const pages = (list: Item[], close: () => void) =>
    list.map((i) => (
      <MenuRow key={i.to} icon={icons[i.to]!} to={i.to} onClick={close} current={isCurrent(i)}>
        {t(i.key)}
      </MenuRow>
    ));
  // The parts that have a page for this person, a line before each but the first.
  const rest = (close: () => void) =>
    parts
      .map((part) => part.filter((i) => mayGo(me, i)))
      .filter((part) => part.length > 0)
      .map((part, n) => (
        <Fragment key={part[0]!.to}>
          {n > 0 && <MenuLine />}
          {pages(part, close)}
        </Fragment>
      ));

  return (
    <header ref={bar} className="bar sticky top-0 z-30 h-12">
      <div className="fetching" data-on={fetching} aria-hidden="true" />
      {/* 12 px between the parts, and up to 20 on a wide screen: at 20 a phone cut the installation's
          name to a few letters with room to spare at the right. */}
      <div className="frame flex h-full items-center gap-[clamp(12px,calc(12px+(100vw-1280px)/20),20px)]">
        <NavLink ref={first} to="/" className="flex min-w-0 items-center gap-2 text-ink sm:flex-none" title={info?.name} aria-label={gone ? `${info?.name || "dcimsum"}, ${t("nav.overview")}` : undefined}>
          {/* The mark is drawn 2 units into its box: pulled back by as much, its baskets stand on the
              page's left edge, over the title. */}
          <span className="-ml-[2px] flex-none">
            <Logo size={24} busy={busy} />
          </span>
          {/* Beside the menu it takes a share of the window at the most; on a phone what the bar has. */}
          {/* A pixel lower than the middle of its line: with the menu's words, a step larger, on one
              baseline. The search's word and the account's name likewise. */}
          <span className={`truncate pt-px font-semibold tracking-tight sm:max-w-[clamp(88px,14vw,280px)] ${gone ? "max-sm:hidden" : ""}`}><Called name={info?.name} /></span>
          {/* On a phone what is looked at has the name's place once its own heading is over the window. */}
          {gone && (
            <span key={gone.words} className="flex min-w-0 items-center gap-2 font-semibold tracking-tight [animation:fade-in_150ms_ease-out] sm:hidden">
              {gone.mark && <span className={gone.mark} />}
              <span className="truncate pt-px">{gone.words}</span>
            </span>
          )}
        </NavLink>
        <div ref={mid} className="flex min-w-0 flex-[1_1_0px] items-center self-stretch">
          {/* 10 px between the pages: a page under the pointer beside the current one were two
              blocks 2 px apart. */}
          <nav className="relative hidden h-12 flex-none items-center gap-2.5 sm:flex">
            <NavBlock pathname={pathname} at={shown.join()} />
            {words.map((i, n) => (
              <NavLink key={i.to} to={i.to} end={i.to === "/"} data-word className={`${link({ isActive: isCurrent(i) })} ${shown.includes(n) ? "" : out}`} data-current={isCurrent(i) || undefined}>
                {t(i.key)}
              </NavLink>
            ))}
            {/* The pages the bar has no room for. */}
            <MenuSheet
              label={t("nav.others")}
              width={208}
              button={(open, toggle) => (
                <button
                  data-list
                  data-out={folded.length ? undefined : true}
                  className={`${link({ isActive: false })} w-8 justify-center !px-0 pointer-coarse:w-10 ${open ? "bg-[var(--hover)]" : ""} ${folded.length ? "" : out}`}
                  onClick={toggle}
                  aria-expanded={open}
                  aria-label={t("nav.others")}
                >
                  <Ellipsis size={16} />
                </button>
              )}
            >
              {(close) => <div className="flex flex-col">{pages(folded, close)}</div>}
            </MenuSheet>
            {items.length > 1 && (
              <MenuSheet
                label={t("nav.manage")}
                width={208}
                button={(open, toggle) => (
                  // On one of its pages it is the menu's current word, as a page's own link is.
                  <button
                    data-manage
                    className={`${link({ isActive: items.some(isCurrent) })} gap-1 ${open ? "bg-[var(--hover)]" : ""}`}
                    data-current={items.some(isCurrent) || undefined}
                    onClick={toggle}
                    aria-expanded={open}
                  >
                    {t("nav.manage")} <ChevronDown size={14} />
                  </button>
                )}
              >
                {(close) => <div className="flex flex-col">{rest(close)}</div>}
              </MenuSheet>
            )}
          </nav>
          <div ref={free} className="min-w-0 flex-1 self-stretch" />
        </div>

        {info?.demo && <DemoMark />}

        {/* On a phone all of the menu is one button, at the right beside the search: after the name it
            stood alone in the middle of the bar. */}
        <div className="sm:hidden">
          <MenuSheet
            label={t("nav.menu")}
            button={(open, toggle) => (
              <button data-menu className={`${barButton(open)} w-10 justify-center`} onClick={toggle} aria-expanded={open} aria-label={t("nav.menu")}>
                <Menu size={16} />
              </button>
            )}
          >
            {(close) => (
              <div className="flex flex-col">
                {pages(main, close)}
                {items.length > 0 && <MenuLine />}
                {rest(close)}
              </div>
            )}
          </MenuSheet>
        </div>

        {!online && (
          <span className="flex items-center gap-1.5 text-warn" title={t("toast.offline")}>
            <WifiOff size={14} />
          </span>
        )}

        {/* Search looks as the field it opens: cut into the glass. It gives its room up before any word of the menu
            does; where its own word does not fit it is a button with its sign, and no field with nothing in it. */}
        <button
          ref={find}
          className={`field @container/search !hidden !h-7 min-w-9 items-center text-left text-ink-3 sm:!flex pointer-coarse:!h-10 pointer-coarse:min-w-10 ${field ? "!w-auto flex-[0_99999_200px] gap-2 !px-2.5" : "!w-9 flex-none justify-center !px-0 pointer-coarse:!w-10"}`}
          onClick={onSearch}
          aria-label={t("nav.search")}
        >
          <Search size={14} className="flex-none" />
          {field && (
            <>
              <span className="flex-1 truncate pt-px @max-[164px]/search:hidden">{t("nav.search")}</span>
              <span className="hidden flex-1 truncate pt-px @max-[164px]/search:inline">{t("nav.search.short")}</span>
              {/* The key in plain type: a keycap here was a box 3 px inside the field's own. */}
              <span className="mono ml-auto pt-px pointer-coarse:hidden" aria-hidden="true">
                /
              </span>
            </>
          )}
        </button>
        <button className={`${barButton(false)} w-10 justify-center sm:hidden`} onClick={onSearch} aria-label={t("nav.search")}>
          <Search size={16} />
        </button>

        {/* The sign at the name's end stands on the page's right edge: the button's own padding, and the
            3 px the sign keeps in its box, hang over; on a phone only as far as leaves 10 px to the
            window's edge. */}
        <div ref={last} className={`-mr-1.5 flex-none ${named ? "sm:-mr-[13px]" : "lg:-mr-3"}`}>
          <MenuSheet
            label={t("menu.account")}
            width={320}
            button={(open, toggle) => (
              <button className={`${barButton(open)} gap-1 px-2.5 font-medium`} onClick={toggle} aria-expanded={open} aria-label={t("menu.account")}>
                <UserRound size={16} className={named ? "sm:hidden" : ""} />
                <span ref={who} className={`flex items-center gap-1 max-sm:hidden ${named ? "" : "invisible absolute right-0"}`}>
                  <span className="max-w-[140px] truncate pt-px">{me.user.display_name || me.user.username}</span>
                  <ChevronDown size={14} className="flex-none" />
                </span>
              </button>
            )}
          >
            {(close) => (
              <div className="flex flex-col">
                <div className="flex items-center gap-3 px-3 pt-2 pb-1">
                  <Plate large name={me.user.display_name || me.user.username} role={me.role ?? "viewer"} />
                  <div className="min-w-0 flex-1">
                    <div className="truncate font-semibold">{me.user.display_name || me.user.username}</div>
                    <div className="mono truncate text-ink-3">{me.user.username}</div>
                  </div>
                  <span className="tag">{t(`role.${me.role}`)}</span>
                </div>
                <MenuLine />
                <MenuChoices>
                  <MenuChoice
                    label={t("menu.theme")}
                    value={me.user.theme as "" | "light" | "dark"}
                    options={(["", "light", "dark"] as const).map((th) => ({ value: th, label: t(`menu.theme.${th || "system"}`) }))}
                    onPick={(theme) => prefs({ theme })}
                  />
                  <MotionChoice />
                  <MenuChoice
                    label={t("menu.language")}
                    value={(me.user.locale || "") as "" | "en" | "ko"}
                    options={[
                      { value: "", label: t("menu.language.system") },
                      { value: "en", label: "English" },
                      { value: "ko", label: "한국어" },
                    ]}
                    onPick={(l) => prefs({ locale: l })}
                  />
                </MenuChoices>
                <MenuLine />
                {me.via === "session" && (
                  <>
                    <MenuRow icon={KeyRound} to="/account" onClick={close}>
                      {t("menu.password")}
                    </MenuRow>
                    <MenuRow icon={RectangleEllipsis} to="/account/tokens" onClick={close}>
                      {t("menu.tokens")}
                    </MenuRow>
                    <MenuLine />
                  </>
                )}
                {/* Not on a screen that is touched: there is no keyboard to use them with. */}
                <div className="flex flex-col pointer-coarse:hidden">
                  <MenuRow
                    icon={Keyboard}
                    onClick={() => {
                      close();
                      onKeys();
                    }}
                  >
                    <span className="flex items-center justify-between gap-2">
                      {t("menu.shortcuts")} <kbd>?</kbd>
                    </span>
                  </MenuRow>
                </div>
                {/* The menu closes first, so that a question about work not saved is not under
                    it, and staying goes back to that work. */}
                <MenuRow
                  icon={LogOut}
                  onClick={() => {
                    close();
                    void signOut();
                  }}
                >
                  {t("menu.signout")}
                </MenuRow>
                {/* The version stands here and not beside the name: there it took the room of the
                    menu's words on a 1280 px screen, and of the name on a phone. */}
                <About />
              </div>
            )}
          </MenuSheet>
        </div>
      </div>
    </header>
  );
}
