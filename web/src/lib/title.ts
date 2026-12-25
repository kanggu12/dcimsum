// The browser's tab is named after the page that is open, and who hears the page instead of seeing it is told of another
// one: the address changed, and nothing said so.
import { useEffect, useRef } from "react";
import { useInfo } from "../api/queries";

// Where it is said (App.tsx).
export const SAID = "page-said";

// useTitled gives what is put on a page's heading.
export function useTitled<T extends HTMLElement>() {
  const head = useRef<T>(null);
  const name = useInfo().data?.name || "dcimsum";
  // With every change of the page, as the heading can be a name that is on its way.
  useEffect(() => {
    const title = head.current?.textContent?.trim();
    const whole = title ? `${title} - ${name}` : name;
    if (document.title === whole) return;
    document.title = whole;
    const said = document.getElementById(SAID);
    if (said && title) said.textContent = title;
  });
  return head;
}
