// The header bar: frosted glass over the page, 48px. The mark and the installation's name with
// the version beside it, the menu as underlined words, device search, and the account menu.
// The bar holds words and icons only. Its two menus open as sheets under it, and toasts show in
// it (Layer.tsx), in the room it leaves free.
import { useIsFetching, useQuery } from "@tanstack/react-query";
import { Check, ChevronDown, LogOut, Menu, Search, WifiOff } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState, type CSSProperties, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { NavLink, useLocation, useNavigate } from "react-router";
import { api, call, type S } from "../api/client";
import { queryClient, savePrefs, useInfo } from "../api/queries";
import { useT } from "../i18n";
import { useEscape, useFocusLayer, useToastSlot } from "./Layer";
import { askLeave } from "./Leave";
import { Logo } from "./Logo";

type Item = { to: string; key: string; role?: "operator" | "admin" };
const main: Item[] = [
  { to: "/", key: "nav.overview" },
  { to: "/plan", key: "nav.plan" },
  { to: "/devices", key: "nav.devices" },
  { to: "/cables", key: "nav.cables" },
  { to: "/ip", key: "nav.ip" },
  { to: "/drift", key: "nav.drift" },
  { to: "/jobs", key: "nav.jobs" },
];
const more: Item[] = [
  { to: "/access", key: "nav.access", role: "operator" },
  { to: "/audit", key: "nav.audit", role: "operator" },
  { to: "/import", key: "nav.transfer", role: "operator" },
  { to: "/users", key: "nav.users", role: "admin" },
  { to: "/settings", key: "nav.settings", role: "admin" },
];

const rank = { viewer: 0, operator: 1, admin: 2 };
export const can = (me: S["Me"] | null | undefined, role: "viewer" | "operator" | "admin") => !!me && rank[me.role] >= rank[role];

// MenuSheet is a menu of the bar: a card that drops from under its button, as tall as what it
// holds, 10 px under the bar; on a phone it spans the page's width. The page under it is dimmed a
// little, so the card's edges do not lie across the edges of the panes as if part of them, and
// a click there closes it. It is put at the end of <body>: inside the sticky bar it would be
// drawn under what floats over the page, whatever its own z-index.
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
  const [at, setAt] = useState<{ left: number; top: number } | null>(null);
  const close = () => {
    if (!open || leaving) return;
    setLeaving(true);
    window.setTimeout(() => {
      setOpen(false);
      setLeaving(false);
    }, 140);
  };
  useEscape(close, open);
  // Going to another page closes it: the person went where they chose.
  const { pathname } = useLocation();
  useEffect(() => setOpen(false), [pathname]);
  const toggle = (e?: { currentTarget: EventTarget }) => {
    if (open) return close();
    // Under the button, from its left edge; from its right where it would run out of the window.
    const el = (e?.currentTarget ?? document.activeElement) as HTMLElement | null;
    const r = el?.getBoundingClientRect();
    const top = (el?.closest("header")?.getBoundingClientRect().bottom ?? 48) + 10;
    const vw = window.innerWidth;
    if (r && vw >= 640) setAt({ left: r.left + width <= vw - 16 ? r.left : Math.max(16, Math.min(r.right, vw - 16) - width), top });
    else setAt(null);
    setOpen(true);
  };
  return (
    <>
      {button(open && !leaving, toggle)}
      {open &&
        createPortal(
          <>
            <div
              className={`fixed inset-x-0 top-12 bottom-0 z-40 bg-[var(--scrim-soft)] ${leaving ? "[animation:fade-out_140ms_ease-in_forwards]" : "[animation:fade-in_200ms]"}`}
              onMouseDown={close}
            />
            <MenuCard
              label={label}
              leaving={leaving}
              className="glass-strong fixed z-50 flex max-h-[calc(100dvh-72px)] origin-top flex-col overflow-y-auto rounded-[var(--r-xl)] p-2.5"
              style={{
                ...(at ? { left: at.left, top: at.top, width } : { left: 16, right: 16, top: 58 }),
                animation: leaving ? "pop-out 140ms ease-in forwards" : "menu-in 260ms var(--spring)",
              }}
            >
              {children(close)}
            </MenuCard>
          </>,
          document.body,
        )}
    </>
  );
}

// MenuCard is the open menu's card. The keyboard starts on its first row, goes round inside it
// with Tab, and goes back to the button after. It is modal: the plan's keys (Delete, the arrows)
// wait while a menu is open over it, as they do for any sheet.
function MenuCard({ label, leaving, className, style, children }: { label: string; leaving: boolean; className: string; style: CSSProperties; children: ReactNode }) {
  const card = useRef<HTMLDivElement>(null);
  const onKeyDown = useFocusLayer(card, leaving);
  useEffect(() => card.current?.querySelector<HTMLElement>("button, a")?.focus({ preventScroll: true }), []);
  return (
    <div ref={card} tabIndex={-1} role="dialog" aria-modal="true" aria-label={label} onKeyDown={onKeyDown} className={`${className} outline-none`} style={style}>
      {children}
    </div>
  );
}

// A row of a menu: lit under the pointer; the current page's has the celadon wash of the bar's
// own tab.
function MenuRow({ children, onClick, checked, to, current }: { children: ReactNode; onClick?: () => void; checked?: boolean; to?: string; current?: boolean }) {
  const nav = useNavigate();
  return (
    <button
      className={`flex h-9 w-full flex-none items-center gap-2.5 rounded-[var(--r-md)] px-3.5 text-left pointer-coarse:h-11 transition-colors duration-150 hover:bg-[var(--hover)] ${current ? "bg-[var(--brand-soft)] font-semibold text-ink hover:bg-[var(--brand-soft)]" : ""}`}
      aria-current={current ? "page" : undefined}
      onClick={() => {
        onClick?.();
        if (to) nav(to);
      }}
    >
      {checked !== undefined && <Check size={14} className={checked ? "text-accent" : "invisible"} />}
      <span className="flex-1">{children}</span>
    </button>
  );
}

const MenuTitle = ({ children }: { children: ReactNode }) => <div className="px-3.5 pt-2.5 pb-1 text-xs text-ink-3">{children}</div>;
const MenuLine = () => <div className="mx-2 my-1.5 flex-none border-t border-line" />;

// The lit stretch of the bar over the current page of the menu: a faint white wash from the bar's
// top to its foot, with a white line on the foot over the bar's own edge. It slides from page to
// page. It finds the menu as its own parent: the menu's ref is not set yet when this first
// measures.
function NavPill({ pathname }: { pathname: string }) {
  const pill = useRef<HTMLSpanElement>(null);
  const [box, setBox] = useState<{ left: number; width: number; moved: boolean } | null>(null);
  useLayoutEffect(() => {
    const nav = pill.current?.parentElement;
    if (!nav) return;
    const measure = (moved: boolean) => {
      const a = nav.querySelector<HTMLElement>('a[aria-current="page"], [data-current]');
      setBox((b) => (a ? { left: a.offsetLeft, width: a.offsetWidth, moved: moved && !!b } : null));
    };
    measure(true);
    const ro = new ResizeObserver(() => measure(false));
    ro.observe(nav);
    return () => ro.disconnect();
  }, [pathname]);
  return (
    <span
      ref={pill}
      aria-hidden="true"
      className="pointer-events-none absolute top-0 -bottom-px border-b-2 border-[var(--brand)] bg-[var(--brand-soft)]"
      style={box ? { left: box.left, width: box.width, transition: box.moved ? "left 420ms var(--glide), width 420ms var(--glide)" : "none" } : { display: "none" }}
    />
  );
}

export function Header({ me, online, onSearch }: { me: S["Me"]; online: boolean; onSearch: () => void }) {
  const { t, locale } = useT();
  const info = useInfo().data;
  const { pathname } = useLocation();
  // Whether work is running (a collection, an import): the mark's steam rises while it does. The
  // newest few jobs are enough, as the list is newest first. Asked once; after that the live
  // updates put each job into it (lib/live.ts), and a reconnection asks again.
  const jobs = useQuery({ queryKey: ["busy-jobs"], queryFn: () => call(api.GET("/jobs", { params: { query: { limit: 5 } } })), retry: false, staleTime: Infinity });
  const busy = !!jobs.data?.items.some((j) => j.state === "queued" || j.state === "running");
  const items = more.filter((i) => !i.role || can(me, i.role));
  const isCurrent = (to: string) => (to === "/" ? pathname === "/" : pathname === to || pathname.startsWith(to + "/"));

  // Where toasts may go: the bar's free room, between the name and the account button.
  const bar = useRef<HTMLElement>(null);
  const free = useRef<HTMLDivElement>(null);
  const first = useRef<HTMLAnchorElement>(null);
  const last = useRef<HTMLDivElement>(null);
  const setSlot = useToastSlot();
  useLayoutEffect(() => {
    if (bar.current && free.current && first.current && last.current) setSlot({ bar: bar.current, free: free.current, first: first.current, last: last.current });
    return () => setSlot(null);
  }, [setSlot]);

  // Shown at once; the server keeps it for the next sign-in (api/queries.ts).
  const prefs = (p: Partial<S["PrefsInputBody"]>) => void savePrefs(p);
  const signOut = async () => {
    // Work not saved on the page is asked about first, as a link asks.
    if (!(await askLeave())) return;
    await call(api.POST("/auth/logout")).catch(() => {});
    // Nobody is signed in first: the app shows the sign-in page, and the pages go with their
    // queries. Emptying the cache first left the app watching a "me" that was no longer in it,
    // and the signed-out pages stayed until another page was opened.
    queryClient.setQueryData(["me"], null);
    // Then what the pages fetched goes, so that the next person to sign in here sees none of it.
    // What the app itself watches before anyone signs in stays: it is no one's data.
    queryClient.removeQueries({ predicate: (q) => !["me", "info", "setup"].includes(String(q.queryKey[0])) });
  };

  // A page of the menu, as tall as the bar, so its wash under the pointer meets the bar's edges;
  // the current one in white, with the white line under it (NavPill).
  const link = ({ isActive }: { isActive: boolean }) =>
    `relative flex h-12 items-center px-3 transition-colors duration-150 ${isActive ? "font-semibold text-[var(--brand-ink)]" : "text-ink-2 hover:bg-[var(--hover)] hover:text-ink"}`;
  // A button of the bar is as tall as the bar: its wash, when lit, meets the bar's edges.
  const barButton = (open: boolean) => `flex h-12 flex-none items-center transition-colors duration-150 hover:bg-[var(--hover)] ${open ? "bg-[var(--hover)] text-ink" : ""}`;
  const fetching = useIsFetching() > 0;
  const pages = (list: Item[], close: () => void) =>
    list.map((i) => (
      <MenuRow key={i.to} to={i.to} onClick={close} current={isCurrent(i.to)}>
        {t(i.key)}
      </MenuRow>
    ));

  return (
    // The lid: graphite in either theme (app.css, .lid).
    <header ref={bar} className="glass lid sticky top-0 z-30 h-12 border-x-0 border-t-0" style={{ boxShadow: "none" }}>
      <div className="fetching" data-on={fetching} aria-hidden="true" />
      {/* 12 px between the parts below a wide screen: at 20 a phone cut the installation's
          name to a few letters with room to spare at the right. */}
      <div className="mx-auto flex h-full max-w-[1680px] items-center gap-3 px-4 lg:px-6 xl:gap-5">
        <NavLink ref={first} to="/" className="flex min-w-0 items-center gap-2 text-ink" title={info?.name} data-toast-hide="full">
          <Logo size={24} busy={busy} />
          {/* Capped only beside the full menu: below it the name takes what the bar has. */}
          <span className="truncate font-semibold tracking-tight xl:max-w-[180px]">{info?.name || "dcimsum"}</span>
          <span className="mono text-xs text-ink-3">{info?.version}</span>
        </NavLink>
        {/* Live: the server's events reach the page. Lost, the bar says so below instead. */}
        {online && (
          <span className="hidden flex-none items-center gap-2 text-xs text-ink-2 sm:flex" title={t("nav.live.title")} data-toast-hide="full">
            <span className="live" />
            {t("nav.live")}
          </span>
        )}

        <nav className="relative hidden h-12 items-center xl:flex" data-toast-hide="full">
          <NavPill pathname={pathname} />
          {main.map((i) => (
            <NavLink key={i.to} to={i.to} end={i.to === "/"} className={link}>
              {t(i.key)}
            </NavLink>
          ))}
          {items.length > 0 && (
            <MenuSheet
              label={t("nav.more")}
              width={200}
              button={(open, toggle) => (
                // On one of its pages it is the menu's current word, as a page's own link is.
                <button
                  className={`${link({ isActive: items.some((i) => isCurrent(i.to)) })} gap-1 ${open ? "bg-[var(--hover)] text-ink" : ""}`}
                  data-current={items.some((i) => isCurrent(i.to)) || undefined}
                  onClick={toggle}
                  aria-expanded={open}
                >
                  {t("nav.more")} <ChevronDown size={14} />
                </button>
              )}
            >
              {(close) => <div className="flex flex-col">{pages(items, close)}</div>}
            </MenuSheet>
          )}
        </nav>

        <div ref={free} className="min-w-0 flex-1 self-stretch" />

        {/* Below a wide screen the menu folds into one button, at the right beside the search:
            after the name it stood alone in the middle of the bar. */}
        <div className="xl:hidden" data-toast-hide="beside">
          <MenuSheet
            label={t("nav.more")}
            button={(open, toggle) => (
              <button className={`${barButton(open)} w-10 justify-center`} onClick={toggle} aria-expanded={open} aria-label={t("nav.more")}>
                <Menu size={16} />
              </button>
            )}
          >
            {(close) => (
              <div className="flex flex-col">
                {pages(main, close)}
                {items.length > 0 && <MenuLine />}
                {pages(items, close)}
              </div>
            )}
          </MenuSheet>
        </div>

        {!online && (
          <span className="flex items-center gap-1.5 text-warn" title={t("toast.offline")} data-toast-hide="beside">
            <WifiOff size={14} />
          </span>
        )}

        {/* Search is words and an icon in the bar, as everything in it is. */}
        <button className={`${barButton(false)} hidden gap-2 px-3 text-ink-3 hover:text-ink md:flex`} onClick={onSearch} aria-label={t("nav.search")} data-toast-hide="beside">
          <Search size={14} />
          <span>{t("nav.search")}</span>
          <kbd>/</kbd>
        </button>
        <button className={`${barButton(false)} w-10 justify-center md:hidden`} onClick={onSearch} aria-label={t("nav.search")} data-toast-hide="beside">
          <Search size={16} />
        </button>

        {/* The account button's wash runs to the end of the bar's row, so its edge is the
            bar's own: 8 px short of it would read as a second edge beside the first. */}
        <div ref={last} className="-mr-4 flex-none lg:-mr-6">
          <MenuSheet
            label={t("menu.account")}
            button={(open, toggle) => (
              <button className={`${barButton(open)} gap-2 px-4 lg:px-6`} onClick={toggle} aria-expanded={open} aria-label={t("menu.account")}>
                <span className="grid h-7 w-7 place-items-center rounded-xs bg-[var(--brand-soft)] text-xs font-bold text-[var(--brand-ink)]">
                  {(me.user.display_name || me.user.username).slice(0, 1).toUpperCase()}
                </span>
                <span className="hidden max-w-[140px] truncate lg:inline">{me.user.display_name || me.user.username}</span>
              </button>
            )}
          >
            {(close) => (
              <div className="flex flex-col">
                <div className="px-3.5 pt-2.5 pb-2">
                  <div className="font-semibold">{me.user.display_name || me.user.username}</div>
                  <div className="mt-1 flex items-center gap-2 text-ink-3">
                    <span className="mono">{me.user.username}</span>
                    <span className="tag">{t(`role.${me.role}`)}</span>
                  </div>
                </div>
                <MenuLine />
                <MenuTitle>{t("menu.theme")}</MenuTitle>
                {(["", "light", "dark"] as const).map((th) => (
                  <MenuRow key={th} checked={me.user.theme === th} onClick={() => prefs({ theme: th })}>
                    {t(`menu.theme.${th || "system"}`)}
                  </MenuRow>
                ))}
                <MenuTitle>{t("menu.language")}</MenuTitle>
                {(["en", "ko"] as const).map((l) => (
                  <MenuRow key={l} checked={locale === l} onClick={() => prefs({ locale: l })}>
                    {l === "en" ? "English" : "한국어"}
                  </MenuRow>
                ))}
                <MenuLine />
                {me.via === "session" && (
                  <>
                    <MenuRow to="/account" onClick={close}>
                      {t("menu.password")}
                    </MenuRow>
                    <MenuRow to="/account/tokens" onClick={close}>
                      {t("menu.tokens")}
                    </MenuRow>
                    <MenuLine />
                  </>
                )}
                {/* The menu closes first, so that a question about work not saved is not under
                    it, and staying goes back to that work. */}
                <MenuRow
                  onClick={() => {
                    close();
                    void signOut();
                  }}
                >
                  <span className="flex items-center gap-2">
                    <LogOut size={14} /> {t("menu.signout")}
                  </span>
                </MenuRow>
              </div>
            )}
          </MenuSheet>
        </div>
      </div>
    </header>
  );
}
