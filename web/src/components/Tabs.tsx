// Tabs are the parts of one page, as underlined words under its head: quieter than the block of
// ink the menu in the header bar marks its page with, as a part is of that page. Each tab is a
// link, so a part can be sent to someone and the back button works.
import type { ReactNode } from "react";
import { NavLink } from "react-router";

export type Tab = { to: string; label: ReactNode; badge?: ReactNode; end?: boolean };

export function Tabs({ items, label }: { items: Tab[]; label: string }) {
  return (
    // A narrow window scrolls the row sideways rather than wrapping it into two lines of tabs.
    // The nav reaches 4px past the page edges so a focus ring is not cut; the line under the
    // tabs is on the inner row, so it ends where the panels below end. On a phone a count stands
    // 4 px from its name: at 6 the three tabs of Drift were 3 px wider than the page.
    <nav aria-label={label} className="-mx-1 mb-4 overflow-x-auto px-1">
      <div className="flex w-full min-w-max items-center gap-2 border-b border-line sm:gap-5">
        {items.map((i) => (
          <NavLink
            key={i.to}
            to={i.to}
            end={i.end}
            className={({ isActive }) =>
              `relative flex h-9 items-center gap-1 px-0.5 whitespace-nowrap sm:gap-1.5 transition-colors duration-150 ${
                isActive ? "text-ink after:absolute after:inset-x-0 after:-bottom-px after:h-[2px] after:bg-[var(--ink)]" : "text-ink-2 hover:text-ink"
              }`
            }
          >
            {i.label}
            {i.badge}
          </NavLink>
        ))}
      </div>
    </nav>
  );
}
