// A saved view is the filters, the search and the order of a list under a name: what stands after
// the ? in the address of its page. This is how one address is held against another, and how a view
// is opened.
import type { S } from "../api/client";

export type View = S["SavedView"];
export type ViewPage = View["page"];

// filtersOf writes the filters of an address in one form, so that two that show the same list are
// the same text: in the order of their names, without the page number, the view they were opened as
// and what says the usual order again.
export function filtersOf(search: string | URLSearchParams): string {
  const p = new URLSearchParams(search);
  for (const k of ["offset", "view", "add"]) p.delete(k);
  if (p.get("sort") === "name") p.delete("sort");
  for (const [k, v] of [...p]) if (!v) p.delete(k, v);
  p.sort();
  return p.toString();
}

// viewPath is the address a view opens at. It says which one it is, so that the page can tell when
// the filters were changed since; whoever has no such view still gets its list.
export const viewPath = (v: Pick<View, "page" | "query" | "id">) => `/${v.page}?${v.query}&view=${v.id}`;

// currentView is the view an address shows, and whether its filters were changed since it was
// opened. An address that says none shows the first with the same filters.
export function currentView(views: View[], search: string | URLSearchParams): { view?: View; changed: boolean; filters: string } {
  const filters = filtersOf(search);
  if (!filters) return { changed: false, filters };
  const opened = views.find((v) => v.id === Number(new URLSearchParams(search).get("view")));
  if (opened) return { view: opened, changed: filtersOf(opened.query) !== filters, filters };
  return { view: views.find((v) => filtersOf(v.query) === filters), changed: false, filters };
}
