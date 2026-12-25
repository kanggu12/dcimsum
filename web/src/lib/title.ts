// The browser's tab is named after the page that is open, and who hears the page instead of seeing it is told of another
// one: the address changed, and nothing said so.
import { useEffect, useRef } from "react";
import { useInfo } from "../api/queries";

// Where it is said (App.tsx).
export const SAID = "page-said";

// wordsOf is what a heading says: its parts with a space between, as they stand, and after them what the page is under
// (data-up), which comes first on the page.
export function wordsOf(head: Element): string {
  const [own, up]: [string[], string[]] = [[], []];
  const walk = (at: Node, over: boolean) => {
    if (at.nodeType === Node.TEXT_NODE) (over ? up : own).push(at.textContent!.trim());
    else at.childNodes.forEach((c) => walk(c, over || (c instanceof Element && c.hasAttribute("data-up"))));
  };
  walk(head, false);
  return [own, up].map((l) => l.filter(Boolean).join(" ")).filter(Boolean).join(" - ");
}

// useTitle names the tab.
export function useTitle(title: string | undefined) {
  const name = useInfo().data?.name || "dcimsum";
  useEffect(() => tell(title, name), [title, name]);
}

function tell(title: string | undefined, name: string) {
  const whole = title ? `${title} - ${name}` : name;
  if (document.title === whole) return;
  document.title = whole;
  const said = document.getElementById(SAID);
  if (said && title) said.textContent = title;
}

// useTitled gives what is put on a page's heading, whose words the tab is named by.
export function useTitled<T extends HTMLElement>() {
  const head = useRef<T>(null);
  const name = useInfo().data?.name || "dcimsum";
  // With every change of the page, as the heading can be a name that is on its way.
  useEffect(() => tell(head.current ? wordsOf(head.current) : undefined, name));
  return head;
}
