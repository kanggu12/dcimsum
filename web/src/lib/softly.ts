// The router's changes of page, made softly (cross.ts), wherever they come from: a link, the menu, the search, what a page
// does by itself, the back button. A change of the address's query, as a filter makes, is drawn at once.
//
// Where the window was scrolled to is kept here as well, for each place in the history: the browser puts that back before
// the page is another one, and the page being left jumped.
import type { createBrowserRouter } from "react-router";
import { inside } from "./base";
import { cross } from "./cross";
import { placesOf, returnTo } from "./places";

type Router = ReturnType<typeof createBrowserRouter>;

// Whose second part names a tab of theirs, and not a page of its own.
const tabbed = new Set(["monitor", "drift", "cables", "access", "alerts", "users", "settings", "account"]);

// pageOf is what an address shows, whichever of its tabs is open: a tab leaves the window where it is.
export function pageOf(path: string) {
  const [, part = "", which = ""] = path.split("/");
  return tabbed.has(part) || !which ? part : `${part}/${which}`;
}

export function softly(router: Router): Router {
  const subscribe = router.subscribe.bind(router);
  // Where the window is as the page is read again, before the places are written down with it.
  window.addEventListener("pagehide", () => places.set(router.state.location.key, bound ?? window.scrollY));
  const places = placesOf("window");
  // Where the window is on its way back to, until it is there.
  let bound: number | undefined;
  let returning = () => {};
  router.subscribe = (tell) => {
    // What the page shows, and the newest there is to show.
    let shown = router.state.location;
    let newest: Parameters<typeof tell> | undefined;
    const show = () => {
      const [state, opts] = newest!;
      newest = undefined;
      const from = shown;
      shown = state.location;
      if (shown.key !== from.key) places.set(from.key, bound ?? window.scrollY);
      const back = state.historyAction === "POP" && shown.key !== from.key;
      returning();
      const another = pageOf(inside(shown.pathname)) !== pageOf(inside(from.pathname));
      if (!back && !another) return tell(state, opts);
      // To the top before it is drawn: a page that was asked for a part of it goes there as it is.
      if (!back) window.scrollTo(0, 0);
      tell(state, { ...opts, flushSync: true });
      // And back to a place once the page is as long as it was.
      if (back && !shown.hash) {
        bound = places.get(shown.key) ?? 0;
        returning = returnTo(document.scrollingElement!, bound, () => (bound = undefined));
      }
    };
    return subscribe((...args) => {
      const waits = !!newest;
      newest = args;
      // The change that is on its way takes the newest along.
      if (waits) return;
      if (args[0].location.pathname === shown.pathname) show();
      else cross(show, "page");
    });
  };
  // The second press of a double click on a word of the menu goes to the page that the first one goes to, and was one more
  // to go back through.
  window.addEventListener(
    "click",
    (e) => {
      const a = e.detail > 1 && !e.ctrlKey && !e.metaKey && !e.shiftKey && e.target instanceof Element ? e.target.closest<HTMLAnchorElement>("header a[href]") : null;
      const { pathname, search } = router.state.navigation.location ?? router.state.location;
      if (a && a.origin === location.origin && a.pathname + a.search === pathname + search) e.preventDefault();
    },
    true,
  );
  // A page that is read again goes back to its place as its rows come from the server, which the browser does not wait for.
  const at = places.get(router.state.location.key);
  if (at && !window.location.hash) {
    bound = at;
    returning = returnTo(document.scrollingElement!, at, () => (bound = undefined));
  }
  // Once the browser had its own turn: a page that is read again is put where it was.
  const own = () => window.setTimeout(() => (history.scrollRestoration = "manual"));
  if (document.readyState === "complete") own();
  else window.addEventListener("load", own);
  window.addEventListener("pagehide", () => (history.scrollRestoration = "auto"));
  window.addEventListener("pageshow", (e) => e.persisted && own());
  return router;
}
