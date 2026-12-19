// Collections started by hand are followed until they end, wherever the person goes meanwhile.
// One that ends while they look at something else is told in a toast with a button back to it.
// The page a job is about tells its own end, so there nothing more is said.
import { useQuery } from "@tanstack/react-query";
import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from "react";
import { useLocation, useNavigate } from "react-router";
import { api, call } from "../api/client";
import { useT } from "../i18n";
import { useJobEnd } from "./Job";
import { useToast } from "./Layer";

// A job to follow: to is the page it is about (a device's, or the job's own for many devices);
// name is the device's name when there is one device, n how many there are. always has its end told
// on that page too, when the page does not tell it itself.
export type Watched = { job: number; to: string; name?: string; n: number; always?: boolean };
const WatchCtx = createContext<(w: Watched) => void>(() => {});
export const useWatchJob = () => useContext(WatchCtx);

// The states in which a job has stopped working.
const ended = new Set(["done", "failed", "canceled", "interrupted"]);

export function JobWatch({ children }: { children: ReactNode }) {
  const [list, setList] = useState<Watched[]>([]);
  const watch = useCallback((w: Watched) => setList((l) => (l.some((x) => x.job === w.job) ? l : [...l, w])), []);
  const forget = useCallback((job: number) => setList((l) => l.filter((x) => x.job !== job)), []);
  return (
    <WatchCtx.Provider value={watch}>
      {children}
      {list.map((w) => (
        <Follow key={w.job} w={w} forget={forget} />
      ))}
    </WatchCtx.Provider>
  );
}

function Follow({ w, forget }: { w: Watched; forget: (job: number) => void }) {
  const { t } = useT();
  const toast = useToast();
  const nav = useNavigate();
  const { pathname } = useLocation();
  // The job's state comes with the server's events; asking every few seconds as well covers a
  // connection that lost some.
  const job = useQuery({
    queryKey: ["job", w.job],
    queryFn: () => call(api.GET("/jobs/{id}", { params: { path: { id: w.job } } })),
    refetchInterval: (q) => (q.state.data && ended.has(q.state.data.state) ? false : 3000),
  });
  const state = job.data?.state;
  const jobEnd = useJobEnd();
  useEffect(() => {
    if (!state || !ended.has(state) || !job.data) return;
    forget(w.job);
    const there = pathname === w.to || pathname.startsWith(w.to + "/");
    if ((there && !w.always) || pathname === `/jobs/${w.job}`) return;
    // A look around the network is no collection: its end is what was found.
    if (job.data.kind === "scan") {
      const n = (job.data.summary as { machines?: number } | null)?.machines ?? 0;
      // Stopped by someone's own press says nothing more than that press did.
      if (state === "canceled") return;
      toast(t(state === "done" ? "find.watch.done" : "find.watch.failed", { n }), state === "done" ? "ok" : "bad", { action: { label: t("watch.open"), run: () => nav(w.to) } });
      return;
    }
    // Done is not all well: the note says how many failed, or why when they all did.
    jobEnd(job.data, { name: w.name, n: w.n }).then((e) =>
      // On the page it is about there is nowhere to go to.
      toast(e.text, e.tone, there ? undefined : { action: { label: t("watch.open"), run: () => nav(w.to) } }),
    );
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [state]);
  return null;
}
