// Live updates: the server tells open pages what changed over server-sent events, and the
// queries of that kind of thing are fetched again.
//
// How often is set by what a fetch costs. Events are gathered for 250 ms, and then a kind of
// query is fetched again at most once per its gap: a second, or twenty times as long as its last
// fetch took if that is longer. A page left open while collection changes devices many times a
// second then costs the server a few percent of a core whatever it shows. Fetching everything
// again every 250 ms made one open drift page take 2.3 cores of the server and 393 MB in 20 s,
// at 30 changes a second; a large site's collection makes more than that. The way to the server and
// back is no cost: over a slow line what others change is seen as soon as over a quick one.
//
// Only a tab that can be seen listens. Over plain HTTP a browser holds six connections to a
// server at a time, for all of its tabs, and the events of each tab keep one: with six tabs of
// the app open, the seventh never loaded and the others could ask nothing more. A tab that is
// hidden lets go of its own after a moment, and catches up when it is looked at again.
import { useEffect } from "react";
import type { Query, QueryClient } from "@tanstack/react-query";
import { secondNeeded, signedOut as ended, type S } from "../api/client";
import { affects } from "../api/queries";
import { hasWork } from "../components/Leave";
import { at } from "./base";
import { onTheWay } from "./line";
import { linked, readNow } from "./reads";

type Event = { type: "changed" | "job" | "resync" | "ping"; entity?: string; id?: number; read?: boolean; same?: boolean; job?: unknown };

// The shortest wait between two fetches of a kind of query while events keep coming, and how
// many times its own cost it waits beyond that.
const MIN_GAP = 1000;
const COST_TIMES = 20;
const GATHER = 250;
// How often what shows many devices is fetched again while they are read and nothing but their readings changes. They are
// read one after another, a few a second, and an overview that was fetched after each of them asked twenty times as much
// as one of devices that were all read at once.
const READINGS = 15_000;
// How long a hidden tab goes on listening: long enough to look at another one and come back.
const LINGER = 5000;
// How long after a stream that worked broke the next one is asked for.
const SOON = 300;
// How long a stream has to have been open for that.
const STEADY = 3000;
// How long a stream may say nothing: the server says every 25 seconds that it is there.
const SILENT = 60_000;

export function useLive(qc: QueryClient, enabled: boolean, onConnection: (up: boolean) => void) {
  useEffect(() => (enabled ? startLive(qc, onConnection) : undefined), [qc, enabled, onConnection]);
}

// startLive listens to the server's events and fetches again what they name, until the function
// it gives back is called.
export function startLive(qc: QueryClient, onConnection: (up: boolean) => void): () => void {
  let es: EventSource | null = null;
  let timer: ReturnType<typeof setTimeout> | undefined;
  // When the timer goes off: an event that can be acted on sooner brings it forward.
  let timerAt = 0;
  let retry: ReturnType<typeof setTimeout> | undefined;
  let wait = 1000;
  // Whether a stream broke since the last time everything was fetched.
  let again = false;
  // Whether this tab has stopped listening for being hidden, and the timer until it does.
  let asleep = false;
  let nap: ReturnType<typeof setTimeout> | undefined;
  // Whether a stream is open now: an answer about the last one that failed may come after it.
  let open = false;
  // Since when the last stream works. Of several servers behind one address the others answer when one
  // stops, and the next stream is to one of them: that is not worth a word. A stream that breaks as soon
  // as it is open is.
  let works = 0;
  // Whether the page is being left, or was put aside.
  let left = false;
  // The query keys to fetch again, by their text.
  const pending = new Map<string, readonly unknown[]>();
  // Those of them that only readings asked for.
  const calm = new Set<string>();
  let all = false;
  // What the last fetch of each kind (the first part of a key) took, in ms, and when each
  // kind was last fetched again because of an event.
  const cost = new Map<string, number>();
  const last = new Map<string, number>();
  const started = new Map<string, number>();
  // What each query took the last time. One that takes long once was held up, as by a server that is
  // gone and that a load balancer still asked first, and says nothing of what it costs.
  const took = new Map<string, number>();
  const unwatch = qc.getQueryCache().subscribe((e) => {
    if (e.type === "removed") took.delete(e.query.queryHash);
    if (e.type !== "updated") return;
    const kind = String(e.query.queryKey[0]);
    if (e.action.type === "fetch") started.set(e.query.queryHash, performance.now());
    else if (e.action.type === "success" || e.action.type === "error") {
      const t0 = started.get(e.query.queryHash);
      if (t0 === undefined) return;
      started.delete(e.query.queryHash);
      const end = performance.now();
      const now = end - t0 - onTheWay(t0, end);
      const least = Math.min(now, took.get(e.query.queryHash) ?? now);
      took.set(e.query.queryHash, now);
      // The dearest query of a kind sets its pace; an old cost fades as cheaper fetches come.
      cost.set(kind, Math.max(least, 0.7 * (cost.get(kind) ?? 0)));
    }
  });
  const gap = (kind: string) => Math.max(MIN_GAP, COST_TIMES * (cost.get(kind) ?? 0));

  // What is being changed where it is read (components/ticks.ts) is read again once the last change of it is stored: in
  // between the server does not have them all.
  const still = (q: Query) => {
    const key = JSON.stringify(q.queryKey);
    return qc.isMutating({ predicate: (m) => m.options.scope?.id === key }) === 0;
  };
  const flush = () => {
    timer = undefined;
    const now = Date.now();
    if (all) {
      all = false;
      pending.clear();
      calm.clear();
      qc.invalidateQueries({ predicate: still });
      return;
    }
    let next = Infinity;
    for (const [text, key] of pending) {
      const kind = String(key[0]);
      // A key no query uses any more (its page was left) costs nothing and holds up no other.
      if (!qc.getQueryCache().find({ queryKey: key, exact: false })) {
        pending.delete(text);
        calm.delete(text);
        continue;
      }
      const due = (last.get(kind) ?? -Infinity) + (calm.has(text) ? Math.max(READINGS, gap(kind)) : gap(kind));
      // One still being fetched is left to finish, and fetched again after: cancelling it
      // would throw away the work the server is doing for it.
      if (due > now || qc.isFetching({ queryKey: key }) > 0) {
        next = Math.min(next, Math.max(due, now + GATHER));
        continue;
      }
      pending.delete(text);
      calm.delete(text);
      last.set(kind, now);
      qc.invalidateQueries({ queryKey: key, predicate: still }, { cancelRefetch: false });
    }
    if (next < Infinity) {
      timer = setTimeout(flush, next - now);
      timerAt = next;
    }
  };
  // The first fetches come GATHER after an event; a timer set further off for a kind that must
  // wait would otherwise hold back a kind that need not.
  const schedule = () => {
    const at = Date.now() + GATHER;
    if (timer !== undefined && timerAt <= at) return;
    clearTimeout(timer);
    timer = setTimeout(flush, GATHER);
    timerAt = at;
  };
  // Only keys some query uses are kept: collection changes devices all over the site, and a key
  // for each of those with no page open would make the open page's own wait its turn.
  const add = (key: readonly unknown[], readings = false) => {
    if (!qc.getQueryCache().find({ queryKey: key, exact: false })) return;
    const text = JSON.stringify(key);
    if (!readings) calm.delete(text);
    else if (!pending.has(text)) {
      calm.add(text);
      // The page has just been fetched, or it was before the first of them.
      if (!last.has(String(key[0]))) last.set(String(key[0]), Date.now());
    }
    pending.set(text, key);
  };
  // Set anew with every word of a stream whose server says that it is there.
  let silence: ReturnType<typeof setTimeout> | undefined;
  let pinged = false;
  // While work that is not saved holds back the sign-in page.
  let held: ReturnType<typeof setInterval> | undefined;
  const connect = () => {
    pinged = false;
    es = new EventSource(at("/api/v1/events"));
    es.onopen = () => {
      // After a gap, anything may have changed: fetch everything once.
      if (again || asleep) {
        // What was asked meanwhile took as long as the server was away.
        cost.clear();
        started.clear();
        took.clear();
        all = true;
        asleep = false;
        schedule();
      }
      again = false;
      wait = 1000;
      open = true;
      works = Date.now();
      linked(true);
      onConnection(true);
    };
    es.onmessage = (m) => {
      let e: Event;
      try {
        e = JSON.parse(m.data);
      } catch {
        return;
      }
      if (e.type === "ping") pinged = true;
      clearTimeout(silence);
      if (pinged) silence = setTimeout(() => es?.onerror?.(new Event("error")), SILENT);
      if (e.type === "ping") return;
      if (e.type === "resync") all = true;
      else if (e.type === "job") {
        if (e.id) qc.setQueryData(["job", e.id], e.job);
        // The bar's newest jobs (whether work runs) take the job from the event itself: asked
        // again, they would be asked of a server that is stopping as its jobs end.
        const job = e.job as { id: number; state: string; kind?: string } | undefined;
        if (job) qc.setQueryData<{ items: { id: number; state: string }[] }>(["busy-jobs"], (p) => (p ? { ...p, items: [job, ...p.items.filter((j) => j.id !== job.id)].slice(0, 5) } : p));
        add(["jobs"]);
        // Orders to devices are the job's own rows, and nothing else tells that they started.
        if (job?.kind === "power") add(["power"]);
        // A job that collected changes devices; their own events were before. Who had it read waits for what it brings.
        if (job && job.state !== "queued" && job.state !== "running") calm.clear();
      } else if (e.entity) {
        if (e.read && e.id) readNow(e.id);
        for (const k of affects[e.entity] ?? [e.entity + "s"]) {
          // A device's own page is fetched again for a change of that device only: collection
          // changes others all the time.
          if (k === "device" && e.entity === "device" && e.id) add([k, e.id]);
          else add([k], e.same);
        }
        // The audit log has an event of its own, sent once per entry written: collection
        // changes devices without writing one.
      }
      schedule();
    };
    es.onerror = () => {
      clearTimeout(silence);
      es?.close();
      open = false;
      // A page being left loses its stream as well, and has nothing to ask or say.
      if (left) return;
      again = true;
      const lasted = works > 0 && Date.now() - works >= STEADY;
      works = 0;
      if (lasted) {
        retry = setTimeout(connect, SOON);
        return;
      }
      // A stream fails the same way when the server is gone and when the person has signed out in
      // another tab. Asking who is signed in tells the two apart, and shows the sign-in page in
      // place of a notice about a server that is there.
      void whoNow().then((now) => {
        if (left || open) return;
        // The settings ask a second step of them since: the page for that takes this one's place, and says so.
        if (now === "second") window.dispatchEvent(new Event(secondNeeded));
        else if (now === "nobody") {
          // Not from under a form that somebody is filling in: that is asked about first (App.tsx).
          if (hasWork()) {
            window.dispatchEvent(new Event(ended));
            // Once that is saved, or given up, there is nothing to hold the sign-in page back.
            clearInterval(held);
            held = setInterval(() => {
              if (hasWork()) return;
              clearInterval(held);
              qc.invalidateQueries({ queryKey: ["me"] });
            }, 500);
          }
          else qc.invalidateQueries({ queryKey: ["me"] });
        }
        else {
          linked(false);
          onConnection(false);
        }
      });
      // Back off up to 30 s, so a stopped server is not asked every second.
      retry = setTimeout(connect, wait);
      wait = Math.min(30_000, wait * 2);
    };
  };
  const hidden = () => document.visibilityState === "hidden";
  const seen = () => {
    clearTimeout(nap);
    if (hidden()) {
      nap = setTimeout(() => {
        asleep = true;
        clearTimeout(silence);
        es?.close();
        es = null;
        clearTimeout(retry);
      }, LINGER);
    } else if (asleep && !es) connect();
  };
  document.addEventListener("visibilitychange", seen);
  const leave = () => {
    left = true;
    clearTimeout(silence);
    es?.close();
    es = null;
    clearTimeout(retry);
  };
  // Back on a page the browser had put aside whole: as a tab that was hidden.
  const back = () => {
    if (!left) return;
    left = false;
    asleep = true;
    seen();
  };
  window.addEventListener("pagehide", leave);
  window.addEventListener("pageshow", back);
  // A tab opened in the background loads its page, and listens once it is looked at.
  if (hidden()) asleep = true;
  else connect();
  return () => {
    document.removeEventListener("visibilitychange", seen);
    window.removeEventListener("pagehide", leave);
    window.removeEventListener("pageshow", back);
    clearTimeout(nap);
    leave();
    unwatch();
    clearInterval(held);
    clearTimeout(timer);
  };
}

// whoNow is whom the server knows by this browser's session: nobody, or somebody who has to set up a second step first. No
// answer in a moment is a server that is not there.
const whoNow = (): Promise<"nobody" | "second" | ""> =>
  fetch(at("/api/v1/auth/me"), { signal: AbortSignal.timeout(1500) })
    .then(async (r) => (r.status === 401 ? "nobody" : r.ok && ((await r.json()) as S["Me"]).second_step.needed ? "second" : ""))
    .catch(() => "");
