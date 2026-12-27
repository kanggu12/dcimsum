// Leaving a page that has work not saved in it: a link, the back button or an address typed
// into the app takes the page away, and with it a form someone has typed into. The router holds
// such a navigation and the form asks first, with the same question its Cancel asks.
//
// A router keeps only one blocker (the last one made wins), so there is one, in the shell, and
// the forms and the plan register with it here. With several open (a form over a plan with moves
// not saved), each asks in turn, the top one first.
import { useCallback, useEffect, useRef } from "react";
import { useBlocker, useNavigate, type NavigateOptions, type To } from "react-router";

type Guard = {
  // blocks says whether leaving now would lose work.
  blocks: () => boolean;
  // ask shows the question; go leaves (to the next question, if another guard has one), stay
  // keeps the page.
  ask: (go: () => void, stay: () => void) => void;
  // saving says whether what was typed is on its way: the browser drops that with the page, and only it.
  saving: () => boolean;
  // kept is work that is there again after a new sign-in.
  kept: boolean;
};

// The guards of what is open now, in the order they opened.
const guards: Guard[] = [];

// useLeaveGuard registers a page or form with the shell's blocker for as long as it is open.
// blocks and ask are read when a navigation comes, so they may change every render.
export function useLeaveGuard(blocks: () => boolean, ask: (go: () => void, stay: () => void) => void, { saving, kept = false }: { saving?: () => boolean; kept?: boolean } = {}) {
  const latest = useRef({ blocks, ask, saving });
  latest.current = { blocks, ask, saving };
  useEffect(() => {
    const g: Guard = { blocks: () => latest.current.blocks(), ask: (go, stay) => latest.current.ask(go, stay), saving: () => !!latest.current.saving?.(), kept };
    guards.push(g);
    return () => {
      guards.splice(guards.indexOf(g), 1);
    };
  }, []);
}

// LeaveBlocker is the one blocker, in the shell. Only a move to another page is held: a change
// of the address's query (a filter, a picked rack) keeps the page and what is open on it.
export function LeaveBlocker() {
  const blocker = useBlocker(({ currentLocation, nextLocation }) => currentLocation.pathname !== nextLocation.pathname && guards.some((g) => g.blocks()));
  useEffect(() => {
    if (blocker.state !== "blocked") return;
    const asking = guards.filter((g) => g.blocks()).reverse();
    const next = (i: number) => {
      const g = asking[i];
      if (!g) blocker.proceed();
      else g.ask(() => next(i + 1), () => blocker.reset());
    };
    next(0);
  }, [blocker]);
  // The page read again, or its tab closed: that is the browser's to ask, in its own words, and it does when it is told.
  useEffect(() => {
    const stop = (e: BeforeUnloadEvent) => {
      if (guards.some((g) => g.blocks() || g.saving())) e.preventDefault();
    };
    window.addEventListener("beforeunload", stop);
    return () => window.removeEventListener("beforeunload", stop);
  }, []);
  return null;
}

// useStay is for a page that stays where it is when the session has ended, though nothing is open in it: a screen that nobody
// sits at would show a form to sign in, and nothing of how it was.
let stays = 0;
export function useStay() {
  useEffect(() => {
    stays++;
    return () => void stays--;
  }, []);
}

// hasWork is whether something that is not saved is open, or a page that stays.
export const hasWork = () => stays > 0 || guards.some((g) => g.blocks());

// askLeave asks the questions of what is open with work not saved, the top one first, as a
// navigation does, and says whether the person chose to leave. For what takes the pages away
// without a navigation the router could hold: signing out dropped a form someone had typed into
// without a word. A new sign-in where the last one ended asks of no work that is kept until then.
export function askLeave({ back = false } = {}): Promise<boolean> {
  const asking = guards.filter((g) => g.blocks() && !(back && g.kept)).reverse();
  return new Promise((done) => {
    const next = (i: number) => {
      const g = asking[i];
      if (!g) done(true);
      else g.ask(() => next(i + 1), () => done(false));
    };
    next(0);
  });
}

// useNavigateHere is useNavigate for where a page goes once an answer comes (a saved device's
// page, the list after a delete): if the person went elsewhere while it was on its way, the
// page is gone and the answer takes them nowhere. It pulled them back before.
export function useNavigateHere() {
  const nav = useNavigate();
  const here = useRef(true);
  useEffect(() => {
    here.current = true;
    return () => {
      here.current = false;
    };
  }, []);
  return useCallback(
    (to: To, opts?: NavigateOptions) => {
      if (here.current) void nav(to, opts);
    },
    [nav],
  );
}
