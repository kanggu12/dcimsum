// The header bar: frosted glass over the page, 48px. The mark and the installation's name with
// the version beside it, the menu as underlined words, device search, and the account menu.
// Toasts show in it (Layer.tsx), in the room it leaves free.
import { Check, ChevronDown, LogOut, Menu, Search, WifiOff } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { NavLink, useNavigate } from "react-router";
import { api, call, type S } from "../api/client";
import { queryClient, useInfo } from "../api/queries";
import { useT, type Locale } from "../i18n";
import { useToastSlot } from "./Layer";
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

// Popover is a small opaque menu under a button; it closes on a click outside or Escape.
function Popover({ button, children, align = "right" }: { button: (open: boolean, toggle: () => void) => ReactNode; children: (close: () => void) => ReactNode; align?: "left" | "right" }) {
  const [open, setOpen] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const away = (e: MouseEvent) => !box.current?.contains(e.target as Node) && setOpen(false);
    const esc = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    window.addEventListener("mousedown", away);
    window.addEventListener("keydown", esc);
    return () => {
      window.removeEventListener("mousedown", away);
      window.removeEventListener("keydown", esc);
    };
  }, [open]);
  return (
    <div ref={box} className="relative">
      {button(open, () => setOpen((o) => !o))}
      {open && (
        <div
          className={`panel absolute top-[calc(100%+6px)] z-50 min-w-[220px] py-1 [animation:pop-in_120ms_ease-out] ${align === "right" ? "right-0" : "left-0"}`}
          style={{ boxShadow: "var(--shadow)" }}
        >
          {children(() => setOpen(false))}
        </div>
      )}
    </div>
  );
}

function MenuRow({ children, onClick, checked, to }: { children: ReactNode; onClick?: () => void; checked?: boolean; to?: string }) {
  const nav = useNavigate();
  return (
    <button
      className="flex h-8 w-full items-center gap-2 px-3 text-left hover:bg-[var(--hover)]"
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

const MenuTitle = ({ children }: { children: ReactNode }) => <div className="px-3 pt-2 pb-1 text-xs text-ink-3">{children}</div>;
const MenuLine = () => <div className="my-1 border-t border-line" />;

export function Header({ me, online, onSearch }: { me: S["Me"]; online: boolean; onSearch: () => void }) {
  const { t, locale } = useT();
  const info = useInfo().data;
  const items = more.filter((i) => !i.role || can(me, i.role));

  const prefs = async (p: Partial<S["PrefsInputBody"]>) => {
    const u = me.user;
    const body = { display_name: u.display_name, locale: (u.locale || "") as "" | Locale, theme: u.theme, ...p };
    // Shown at once; the server keeps it for the next sign-in.
    queryClient.setQueryData(["me"], { ...me, user: { ...u, ...body } });
    if (p.locale) localStorage.setItem("dcimsum.locale", p.locale);
    if (p.theme !== undefined) localStorage.setItem("dcimsum.theme", p.theme);
    try {
      await call(api.PUT("/auth/prefs", { body, headers: { "If-Match": `"${u.version}"` } }));
    } finally {
      queryClient.invalidateQueries({ queryKey: ["me"] });
    }
  };
  const signOut = async () => {
    await call(api.POST("/auth/logout")).catch(() => {});
    queryClient.clear();
    queryClient.setQueryData(["me"], null);
  };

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

  const link = ({ isActive }: { isActive: boolean }) =>
    `relative flex h-12 items-center px-0.5 transition-colors duration-150 ${
      isActive ? "text-ink after:absolute after:inset-x-0 after:bottom-0 after:h-[2px] after:bg-[var(--ink)]" : "text-ink-2 hover:text-ink"
    }`;

  return (
    <header ref={bar} className="glass sticky top-0 z-30 h-12 border-x-0 border-t-0">
      <div className="mx-auto flex h-full max-w-[1680px] items-center gap-5 px-4 lg:px-6">
        <NavLink ref={first} to="/" className="flex min-w-0 items-center gap-2 text-ink" title={info?.name} data-toast-hide="full">
          <Logo size={20} />
          <span className="max-w-[180px] truncate font-semibold tracking-tight">{info?.name || "dcimsum"}</span>
          <span className="mono text-xs text-ink-3">{info?.version}</span>
        </NavLink>

        <nav className="hidden items-center gap-4 xl:flex" data-toast-hide="wide">
          {main.map((i) => (
            <NavLink key={i.to} to={i.to} end={i.to === "/"} className={link}>
              {t(i.key)}
            </NavLink>
          ))}
          {items.length > 0 && (
            <Popover
              align="left"
              button={(open, toggle) => (
                <button className={`flex h-12 items-center gap-1 ${open ? "text-ink" : "text-ink-2 hover:text-ink"}`} onClick={toggle} aria-expanded={open}>
                  {t("nav.more")} <ChevronDown size={14} />
                </button>
              )}
            >
              {(close) => items.map((i) => <MenuRow key={i.to} to={i.to} onClick={close}>{t(i.key)}</MenuRow>)}
            </Popover>
          )}
        </nav>

        {/* Below a wide screen the menu folds into one button. */}
        <div className="xl:hidden" data-toast-hide="wide">
          <Popover
            align="left"
            button={(open, toggle) => (
              <button className="btn btn-quiet btn-icon" onClick={toggle} aria-expanded={open} aria-label={t("nav.more")}>
                <Menu size={16} />
              </button>
            )}
          >
            {(close) => [...main, ...items].map((i) => <MenuRow key={i.to} to={i.to} onClick={close}>{t(i.key)}</MenuRow>)}
          </Popover>
        </div>

        <div ref={free} className="min-w-0 flex-1 self-stretch" />

        {!online && (
          <span className="flex items-center gap-1.5 text-warn" title={t("toast.offline")} data-toast-hide="wide">
            <WifiOff size={14} />
          </span>
        )}

        <button
          className="field hidden h-8 w-[240px] items-center gap-2 text-left text-ink-3 md:flex"
          onClick={onSearch}
          aria-label={t("nav.search")}
          data-toast-hide="wide"
        >
          <Search size={14} />
          <span className="flex-1 truncate">{t("nav.search")}</span>
          <kbd>/</kbd>
        </button>
        <button className="btn btn-quiet btn-icon md:hidden" onClick={onSearch} aria-label={t("nav.search")} data-toast-hide="wide">
          <Search size={16} />
        </button>

        <div ref={last} className="flex-none">
        <Popover
          button={(open, toggle) => (
            <button className="flex h-8 items-center gap-2 rounded-xs px-1.5 hover:bg-[var(--hover)]" onClick={toggle} aria-expanded={open} aria-label={t("menu.account")}>
              <span className="grid h-6 w-6 place-items-center rounded-full bg-[var(--ink)] text-xs font-semibold text-[var(--panel)]">
                {(me.user.display_name || me.user.username).slice(0, 1).toUpperCase()}
              </span>
              <span className="hidden max-w-[140px] truncate lg:inline">{me.user.display_name || me.user.username}</span>
            </button>
          )}
        >
          {(close) => (
            <>
              <div className="px-3 py-2">
                <div className="font-semibold">{me.user.display_name || me.user.username}</div>
                <div className="mt-0.5 flex items-center gap-2 text-ink-3">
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
                  <MenuRow to="/account" onClick={close}>{t("menu.password")}</MenuRow>
                  <MenuRow to="/account/tokens" onClick={close}>{t("menu.tokens")}</MenuRow>
                  <MenuLine />
                </>
              )}
              <MenuRow onClick={signOut}>
                <span className="flex items-center gap-2">
                  <LogOut size={14} /> {t("menu.signout")}
                </span>
              </MenuRow>
            </>
          )}
        </Popover>
        </div>
      </div>
    </header>
  );
}
