// The header bar: frosted glass over the page, 48px. The mark and the installation's name with
// the version beside it, the menu as underlined words, device search, and the account menu.
// The bar holds words and icons only. Its two menus open as sheets under it, and toasts show in
// it (Layer.tsx), in the room it leaves free.
import { useQuery } from "@tanstack/react-query";
import { Check, ChevronDown, LogOut, Menu, Search, WifiOff } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { NavLink, useLocation, useNavigate } from "react-router";
import { api, call, type S } from "../api/client";
import { queryClient, savePrefs, useInfo } from "../api/queries";
import { useT } from "../i18n";
import { useEscape, useToastSlot } from "./Layer";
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

// MenuSheet is a menu of the bar. It opens as a sheet from under the bar to the foot of the
// window, a column at the right edge (across the whole window on a phone), over a shade. A
// drop-down under the button would lie across the edges of the panes below it; a sheet has
// nothing of the page across its edges. Both menus open at the same edge, so a menu is always
// found in one place. It is put at the end of <body>: inside the sticky bar it would be drawn
// under the shade, whatever its own z-index.
function MenuSheet({
  label,
  button,
  children,
}: {
  label: string;
  button: (open: boolean, toggle: () => void) => ReactNode;
  children: (close: () => void) => ReactNode;
}) {
  const [open, setOpen] = useState(false);
  const sheet = useRef<HTMLDivElement>(null);
  const close = () => setOpen(false);
  useEscape(close, open);
  // Going to another page closes it: the person went where they chose.
  const { pathname } = useLocation();
  useEffect(() => setOpen(false), [pathname]);
  useEffect(() => {
    if (!open) return;
    // The keyboard starts in the menu, and goes back to the button after.
    const opener = document.activeElement as HTMLElement | null;
    sheet.current?.querySelector<HTMLElement>("button, a")?.focus({ preventScroll: true });
    return () => opener?.focus?.({ preventScroll: true });
  }, [open]);
  return (
    <>
      {button(open, () => setOpen((o) => !o))}
      {open &&
        createPortal(
          <>
            <div className="fixed inset-x-0 top-12 bottom-0 z-40 bg-[var(--scrim)] [animation:fade-in_150ms]" onMouseDown={close} />
            <div
              ref={sheet}
              role="dialog"
              // Modal, as its shade makes it: the plan's keys (Delete, the arrows) wait while a
              // menu is open over it, as they do for any sheet.
              aria-modal="true"
              aria-label={label}
              className="fixed top-12 right-0 bottom-0 z-50 flex w-full flex-col overflow-y-auto border-line bg-panel [animation:menu-in_160ms_ease-out] sm:w-[320px] sm:border-l"
              style={{ boxShadow: "var(--shadow)" }}
            >
              {children(close)}
            </div>
          </>,
          document.body,
        )}
    </>
  );
}

// A row of a menu: as wide as the sheet, so its wash meets the sheet's edges.
function MenuRow({ children, onClick, checked, to, current }: { children: ReactNode; onClick?: () => void; checked?: boolean; to?: string; current?: boolean }) {
  const nav = useNavigate();
  return (
    <button
      className={`flex h-9 w-full flex-none items-center gap-2.5 px-5 text-left transition-colors duration-150 hover:bg-[var(--hover)] ${current ? "bg-[var(--hover)] font-semibold text-ink" : ""}`}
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

const MenuTitle = ({ children }: { children: ReactNode }) => <div className="px-5 pt-3 pb-1 text-xs text-ink-3">{children}</div>;
const MenuLine = () => <div className="my-2 flex-none border-t border-line" />;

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

  const link = ({ isActive }: { isActive: boolean }) =>
    `relative flex h-12 items-center px-0.5 transition-colors duration-150 ${
      isActive ? "text-ink after:absolute after:inset-x-0 after:bottom-0 after:h-[2px] after:bg-[var(--brand-ink)]" : "text-ink-2 hover:text-ink"
    }`;
  // A button of the bar is as tall as the bar: its wash, when lit, meets the bar's edges.
  const barButton = (open: boolean) => `flex h-12 flex-none items-center transition-colors duration-150 hover:bg-[var(--hover)] ${open ? "bg-[var(--hover)] text-ink" : ""}`;
  const pages = (list: Item[], close: () => void) =>
    list.map((i) => (
      <MenuRow key={i.to} to={i.to} onClick={close} current={isCurrent(i.to)}>
        {t(i.key)}
      </MenuRow>
    ));

  return (
    <header ref={bar} className="glass sticky top-0 z-30 h-12 border-x-0 border-t-0">
      {/* 12 px between the parts below a wide screen: at 20 a phone cut the installation's
          name to a few letters with room to spare at the right. */}
      <div className="mx-auto flex h-full max-w-[1680px] items-center gap-3 px-4 lg:px-6 xl:gap-5">
        <NavLink ref={first} to="/" className="flex min-w-0 items-center gap-2 text-ink" title={info?.name} data-toast-hide="full">
          <Logo size={24} busy={busy} />
          {/* Capped only beside the full menu: below it the name takes what the bar has. */}
          <span className="truncate font-semibold tracking-tight xl:max-w-[180px]">{info?.name || "dcimsum"}</span>
          <span className="mono text-xs text-ink-3">{info?.version}</span>
        </NavLink>

        <nav className="hidden items-center gap-4 xl:flex" data-toast-hide="wide">
          {main.map((i) => (
            <NavLink key={i.to} to={i.to} end={i.to === "/"} className={link}>
              {t(i.key)}
            </NavLink>
          ))}
          {items.length > 0 && (
            <MenuSheet
              label={t("nav.more")}
              button={(open, toggle) => (
                <button className={`flex h-12 items-center gap-1 ${open ? "text-ink" : "text-ink-2 hover:text-ink"}`} onClick={toggle} aria-expanded={open}>
                  {t("nav.more")} <ChevronDown size={14} />
                </button>
              )}
            >
              {(close) => <div className="flex flex-col py-2">{pages(items, close)}</div>}
            </MenuSheet>
          )}
        </nav>

        <div ref={free} className="min-w-0 flex-1 self-stretch" />

        {/* Below a wide screen the menu folds into one button, at the right beside the search:
            after the name it stood alone in the middle of the bar. */}
        <div className="xl:hidden" data-toast-hide="wide">
          <MenuSheet
            label={t("nav.more")}
            button={(open, toggle) => (
              <button className={`${barButton(open)} w-10 justify-center`} onClick={toggle} aria-expanded={open} aria-label={t("nav.more")}>
                <Menu size={16} />
              </button>
            )}
          >
            {(close) => (
              <div className="flex flex-col py-2">
                {pages(main, close)}
                {items.length > 0 && <MenuLine />}
                {pages(items, close)}
              </div>
            )}
          </MenuSheet>
        </div>

        {!online && (
          <span className="flex items-center gap-1.5 text-warn" title={t("toast.offline")} data-toast-hide="wide">
            <WifiOff size={14} />
          </span>
        )}

        {/* Search is words and an icon in the bar, as everything in it is. */}
        <button className={`${barButton(false)} hidden gap-2 px-2 text-ink-3 hover:text-ink md:flex`} onClick={onSearch} aria-label={t("nav.search")} data-toast-hide="wide">
          <Search size={14} />
          <span>{t("nav.search")}</span>
          <kbd>/</kbd>
        </button>
        <button className={`${barButton(false)} w-10 justify-center md:hidden`} onClick={onSearch} aria-label={t("nav.search")} data-toast-hide="wide">
          <Search size={16} />
        </button>

        {/* The account button's wash runs to the end of the bar's row, so its edge is the
            bar's own: 8 px short of it would read as a second edge beside the first. */}
        <div ref={last} className="-mr-4 flex-none lg:-mr-6">
          <MenuSheet
            label={t("menu.account")}
            button={(open, toggle) => (
              <button className={`${barButton(open)} gap-2 px-4 lg:px-6`} onClick={toggle} aria-expanded={open} aria-label={t("menu.account")}>
                <span className="grid h-6 w-6 place-items-center rounded-full bg-[var(--ink)] text-xs font-semibold text-[var(--panel)]">
                  {(me.user.display_name || me.user.username).slice(0, 1).toUpperCase()}
                </span>
                <span className="hidden max-w-[140px] truncate lg:inline">{me.user.display_name || me.user.username}</span>
              </button>
            )}
          >
            {(close) => (
              <div className="flex flex-col pb-2">
                <div className="px-5 pt-4 pb-2">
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
