// Live updates: the server tells open pages what changed over server-sent events, and the
// queries of that kind of thing are fetched again. Events are gathered for 250 ms, so a bulk
// edit of 500 devices refetches once, not 500 times.
import { useEffect } from "react";
import type { QueryClient } from "@tanstack/react-query";
import { affects } from "../api/queries";

type Event = { type: "changed" | "job" | "resync"; entity?: string; id?: number; job?: unknown };

export function useLive(qc: QueryClient, enabled: boolean, onConnection: (up: boolean) => void) {
  useEffect(() => {
    if (!enabled) return;
    let es: EventSource | null = null;
    let timer: number | undefined;
    let retry: number | undefined;
    let wait = 1000;
    const pending = new Set<string>();
    let all = false;
    const flush = () => {
      timer = undefined;
      if (all) {
        all = false;
        pending.clear();
        qc.invalidateQueries();
        return;
      }
      for (const key of pending) qc.invalidateQueries({ queryKey: [key] });
      pending.clear();
    };
    const schedule = () => {
      if (timer === undefined) timer = window.setTimeout(flush, 250);
    };
    const connect = () => {
      es = new EventSource("/api/v1/events");
      es.onopen = () => {
        // After a gap, anything may have changed: fetch everything once.
        if (wait > 1000) {
          all = true;
          schedule();
        }
        wait = 1000;
        onConnection(true);
      };
      es.onmessage = (m) => {
        let e: Event;
        try {
          e = JSON.parse(m.data);
        } catch {
          return;
        }
        if (e.type === "resync") all = true;
        else if (e.type === "job") {
          if (e.id) qc.setQueryData(["job", e.id], e.job);
          pending.add("jobs");
          // A job that collected changes devices; their own events follow.
        } else if (e.entity) {
          for (const k of affects[e.entity] ?? [e.entity + "s"]) pending.add(k);
          // Every change writes an audit entry, whatever it changed.
          pending.add("audit");
        }
        schedule();
      };
      es.onerror = () => {
        es?.close();
        onConnection(false);
        // Back off up to 30 s, so a stopped server is not asked every second.
        retry = window.setTimeout(connect, wait);
        wait = Math.min(30_000, wait * 2);
      };
    };
    connect();
    return () => {
      es?.close();
      window.clearTimeout(timer);
      window.clearTimeout(retry);
    };
  }, [qc, enabled, onConnection]);
}
