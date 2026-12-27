// Tabs are the parts of one page, as underlined words under its head: quieter than the block of
// ink the menu in the header bar marks its page with, as a part is of that page. Each tab is a
// link, so a part can be sent to someone and the back button works. A tab is as wide as its words, so that the
// first of them and its line start where the page's title and the pane under them do.
import type { ReactNode } from "react";
import { NavLink } from "react-router";

export type Tab = { to: string; label: ReactNode; badge?: ReactNode; end?: boolean };

export function Tabs({ items, label, pairs }: { items: Tab[]; label: string; pairs?: boolean }) {
  // pairs: on a phone the tabs stand two to a row, each row on a line of its own, as a device's
  // tabs do: four tabs of Drift did not fit in one row, and a row that scrolls hides tabs
  // without saying so.
  if (pairs)
    return (
      <nav aria-label={label} className="mb-4">
        <div className="grid grid-cols-[repeat(2,minmax(max-content,1fr))] sm:flex sm:items-center sm:gap-6 sm:border-b sm:border-line">
          {items.map((i) => (
            <NavLink
              key={i.to}
              to={i.to}
              end={i.end}
              className={({ isActive }) =>
                // On a phone each tab draws the line under its own row.
                `relative flex h-9 min-w-0 items-center justify-center gap-1 border-b border-line whitespace-nowrap transition-colors duration-150 sm:justify-start sm:gap-1.5 sm:border-b-0 ${
                  isActive ? "text-ink after:absolute after:inset-x-0 after:-bottom-px after:h-[2px] after:bg-[var(--accent)]" : "text-ink-2 hover:text-ink"
                }`
              }
            >
              {i.label}
              {i.badge}
            </NavLink>
          ))}
          {/* The line goes on under the place that the last of an odd number leaves. */}
          {items.length % 2 === 1 && <span className="border-b border-line sm:hidden" aria-hidden="true" />}
        </div>
      </nav>
    );
  return (
    // A narrow window scrolls the row sideways rather than wrapping it into two lines of tabs.
    // The nav reaches 4px past the page edges so a focus ring is not cut; the line under the
    // tabs is on the inner row, so it ends where the panels below end. On a phone a count stands
    // 4 px from its name: at 6 the three tabs of Drift were 3 px wider than the page.
    <nav aria-label={label} className="-mx-1 mb-[15px] overflow-x-auto px-1 pb-px">
      <div className="flex w-full min-w-max items-center gap-3 border-b border-line sm:gap-6">
        {items.map((i) => (
          <NavLink
            key={i.to}
            to={i.to}
            end={i.end}
            className={({ isActive }) =>
              `relative flex h-9 items-center gap-1 whitespace-nowrap sm:gap-1.5 transition-colors duration-150 ${
                isActive ? "text-ink after:absolute after:inset-x-0 after:-bottom-px after:h-[2px] after:bg-[var(--accent)]" : "text-ink-2 hover:text-ink"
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
