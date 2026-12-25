// The router's changes of page, made softly (cross.ts), wherever they come from: a link, the menu, the search, what a page
// does by itself, the back button. A change of the address's query, as a filter makes, is drawn at once.
//
// Where the window was scrolled to is kept here as well, for each place in the history: the browser puts that back before
// the page is another one, and the page being left jumped.
import type { createBrowserRouter } from "react-router";
import { inside } from "./base";
import { cross } from "./cross";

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
  const places = new Map<string, number>();
  router.subscribe = (tell) => {
    // What the page shows, and the newest there is to show.
    let shown = router.state.location;
    let newest: Parameters<typeof tell> | undefined;
    const show = () => {
      const [state, opts] = newest!;
      newest = undefined;
      const from = shown;
      shown = state.location;
      if (shown.key !== from.key) places.set(from.key, window.scrollY);
      const back = state.historyAction === "POP" && shown.key !== from.key;
      const another = pageOf(inside(shown.pathname)) !== pageOf(inside(from.pathname));
      if (!back && !another) return tell(state, opts);
      // To the top before it is drawn: a page that was asked for a part of it goes there as it is.
      if (!back) window.scrollTo(0, 0);
      tell(state, { ...opts, flushSync: true });
      // And back to a place once the page is as long as it was.
      if (back && !shown.hash) window.scrollTo(0, places.get(shown.key) ?? 0);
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
  // Once the browser had its own turn: a page that is read again is put where it was.
  const own = () => window.setTimeout(() => (history.scrollRestoration = "manual"));
  if (document.readyState === "complete") own();
  else window.addEventListener("load", own);
  window.addEventListener("pagehide", () => (history.scrollRestoration = "auto"));
  window.addEventListener("pageshow", (e) => e.persisted && own());
  return router;
}
