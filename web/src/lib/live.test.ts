import { MutationObserver, QueryClient, QueryObserver } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { secondNeeded } from "../api/client";
import { startLive } from "./live";
import { noteAnswer } from "./line";
import { onRead } from "./reads";

// A stand-in for the browser's EventSource: the test sends the server's events through it.
class FakeSource {
  static last: FakeSource | null = null;
  onopen: (() => void) | null = null;
  onmessage: ((m: { data: string }) => void) | null = null;
  onerror: (() => void) | null = null;
  constructor() {
    FakeSource.last = this;
  }
  closed = false;
  close() {
    this.closed = true;
  }
  send(e: object) {
    this.onmessage?.({ data: JSON.stringify(e) });
  }
}

// watch keeps a query open, as a page on screen does, and counts its fetches; each takes cost ms.
function watch(qc: QueryClient, key: unknown[], cost: number) {
  const n = { fetches: 0 };
  const o = new QueryObserver(qc, {
    queryKey: key,
    queryFn: () => {
      n.fetches++;
      return new Promise((resolve) => setTimeout(() => resolve(n.fetches), cost));
    },
    staleTime: Infinity,
  });
  o.subscribe(() => {});
  return n;
}

describe("live updates", () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "Date", "performance"] });
    vi.stubGlobal("EventSource", FakeSource);
    vi.stubGlobal("document", Object.assign(new EventTarget(), { visibilityState: "visible" }));
    vi.stubGlobal("window", new EventTarget());
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  // Collection changing 30 devices a second for 20 s: a drift page that takes 300 ms to answer
  // was fetched again every 250 ms, each fetch throwing the last away, and the audit log with it.
  it("fetches an open page again at a pace set by its cost", async () => {
    const qc = new QueryClient();
    const drift = watch(qc, ["drift", { limit: 40 }], 300);
    const audit = watch(qc, ["audit", {}], 50);
    const device = watch(qc, ["device", 7], 20);
    await vi.advanceTimersByTimeAsync(1000);
    const stop = startLive(qc, () => {});
    const first = { drift: drift.fetches, audit: audit.fetches, device: device.fetches };
    let id = 100;
    for (let t = 0; t < 20_000; t += 100) {
      for (let i = 0; i < 3; i++) FakeSource.last!.send({ type: "changed", entity: "device", id: id++ });
      await vi.advanceTimersByTimeAsync(100);
    }
    // The device on screen changes once, among the others.
    FakeSource.last!.send({ type: "changed", entity: "device", id: 7 });
    await vi.advanceTimersByTimeAsync(3000);
    const fetched = drift.fetches - first.drift;
    // 300 ms twenty times over is 6 s between fetches: three or four in 20 s, not 80.
    expect(fetched).toBeGreaterThanOrEqual(2);
    expect(fetched).toBeLessThanOrEqual(5);
    // Collection writes no audit entry; the log stays as it is.
    expect(audit.fetches - first.audit).toBe(0);
    // The device's own page follows its own change, not everyone else's.
    expect(device.fetches - first.device).toBe(1);
    // An entry written to the log is fetched.
    FakeSource.last!.send({ type: "changed", entity: "audit", id: 0 });
    await vi.advanceTimersByTimeAsync(1000);
    expect(audit.fetches - first.audit).toBe(1);
    stop();
  });

  // A box that was ticked is shown at once and stored after: what the record was before must not be read over it meanwhile.
  it("leaves a record alone while a tick of it is on its way", async () => {
    const qc = new QueryClient();
    const [mine, other] = [watch(qc, ["work-order", 3], 20), watch(qc, ["work-order", 4], 20)];
    await vi.advanceTimersByTimeAsync(1000);
    const stop = startLive(qc, () => {});
    const m = new MutationObserver(qc, { scope: { id: JSON.stringify(["work-order", 3]) }, mutationFn: () => new Promise((ok) => setTimeout(ok, 5000)) });
    void m.mutate();
    for (const id of [3, 4]) FakeSource.last!.send({ type: "changed", entity: "work_order", id });
    await vi.advanceTimersByTimeAsync(3000);
    expect([mine.fetches, other.fetches]).toEqual([1, 2]);
    await vi.advanceTimersByTimeAsync(3000);
    // Once it is stored the record is read as any other.
    FakeSource.last!.send({ type: "changed", entity: "work_order", id: 3 });
    await vi.advanceTimersByTimeAsync(3000);
    expect(mine.fetches).toBe(2);
    stop();
  });

  // Read one after another, a hundred devices are a few a second, and nothing but their load and heat is another.
  it("fetches what shows many devices now and then while they are only read", async () => {
    const qc = new QueryClient();
    const overview = watch(qc, ["overview"], 20);
    const device = watch(qc, ["device", 7], 20);
    await vi.advanceTimersByTimeAsync(1000);
    const stop = startLive(qc, () => {});
    const first = { overview: overview.fetches, device: device.fetches };
    const read = async (seconds: number) => {
      for (let t = 0; t < seconds; t++) {
        FakeSource.last!.send({ type: "changed", entity: "device", id: 100 + t, read: true, same: true });
        await vi.advanceTimersByTimeAsync(1000);
      }
    };
    await read(60);
    expect(overview.fetches - first.overview).toBeGreaterThanOrEqual(3);
    expect(overview.fetches - first.overview).toBeLessThanOrEqual(4);
    // The page of a device shows it at once.
    FakeSource.last!.send({ type: "changed", entity: "device", id: 7, read: true, same: true });
    await vi.advanceTimersByTimeAsync(1500);
    expect(device.fetches - first.device).toBe(1);
    // What is more than a reading does not wait, and neither does what somebody had read.
    let before = overview.fetches;
    FakeSource.last!.send({ type: "changed", entity: "device", id: 9, read: true });
    await vi.advanceTimersByTimeAsync(1500);
    expect(overview.fetches).toBe(before + 1);
    before = overview.fetches;
    await read(2);
    expect(overview.fetches).toBe(before);
    FakeSource.last!.send({ type: "job", id: 1, job: { id: 1, state: "done", kind: "collect" } });
    await vi.advanceTimersByTimeAsync(1500);
    expect(overview.fetches).toBe(before + 1);
    stop();
  });

  // Over a line that takes 600 ms, an answer the server made in 20 is as cheap as over a quick one.
  it("tells of the devices that were read, and not of those that were changed otherwise", () => {
    const read: number[] = [];
    const off = onRead((id) => read.push(id));
    const stop = startLive(new QueryClient(), () => {});
    FakeSource.last!.send({ type: "changed", entity: "device", id: 7, read: true });
    FakeSource.last!.send({ type: "changed", entity: "device", id: 8 });
    stop();
    off();
    expect(read).toEqual([7]);
  });

  it("does not take a slow line for a dear page", async () => {
    const qc = new QueryClient();
    let fetches = 0;
    const queryFn = async () => {
      const from = performance.now();
      fetches++;
      await new Promise((r) => setTimeout(r, 620));
      noteAnswer(from, performance.now(), "app;dur=20.0");
      return fetches;
    };
    new QueryObserver(qc, { queryKey: ["devices", {}], queryFn, staleTime: Infinity }).subscribe(() => {});
    const stop = startLive(qc, () => {});
    FakeSource.last!.onopen!();
    await vi.advanceTimersByTimeAsync(2000);
    const before = fetches;
    for (let i = 0; i < 5; i++) {
      FakeSource.last!.send({ type: "changed", entity: "device", id: 1 });
      await vi.advanceTimersByTimeAsync(2000);
    }
    expect(fetches - before).toBe(5);
    stop();
  });

  // Behind a load balancer the server that was asked first may be gone, and the answer then comes from
  // another one after seconds. That is not what the page costs.
  it("does not wait long after one fetch that was held up", async () => {
    const qc = new QueryClient();
    let cost = 50;
    let fetches = 0;
    const o = new QueryObserver(qc, { queryKey: ["devices", {}], queryFn: () => (fetches++, new Promise((resolve) => setTimeout(() => resolve(fetches), cost))), staleTime: Infinity });
    o.subscribe(() => {});
    const stop = startLive(qc, () => {});
    FakeSource.last!.onopen!();
    await vi.advanceTimersByTimeAsync(2000);
    const change = async (ms: number) => {
      FakeSource.last!.send({ type: "changed", entity: "device", id: 1 });
      await vi.advanceTimersByTimeAsync(ms);
    };
    await change(2000);
    cost = 3000;
    await change(5000);
    cost = 50;
    const before = fetches;
    await change(2000);
    await change(2000);
    expect(fetches - before).toBe(2);
    // Twice as slow is what it costs.
    cost = 3000;
    await change(5000);
    await change(5000);
    const slow = fetches;
    await change(5000);
    expect(fetches).toBe(slow);
    stop();
  });

  it("lets go of its events while the tab is hidden, and fetches all once it is seen again", async () => {
    const qc = new QueryClient();
    const racks = watch(qc, ["racks"], 10);
    const stop = startLive(qc, () => {});
    const first = FakeSource.last!;
    first.onopen!();
    await vi.advanceTimersByTimeAsync(1000);
    const look = (how: string) => {
      (document as { visibilityState: string }).visibilityState = how;
      document.dispatchEvent(new Event("visibilitychange"));
    };
    // A look at another tab and back keeps the connection.
    look("hidden");
    await vi.advanceTimersByTimeAsync(2000);
    look("visible");
    await vi.advanceTimersByTimeAsync(10_000);
    expect(first.closed).toBe(false);
    const before = racks.fetches;
    look("hidden");
    await vi.advanceTimersByTimeAsync(10_000);
    expect(first.closed).toBe(true);
    expect(FakeSource.last).toBe(first);
    look("visible");
    expect(FakeSource.last).not.toBe(first);
    FakeSource.last!.onopen!();
    await vi.advanceTimersByTimeAsync(1000);
    expect(racks.fetches).toBe(before + 1);
    stop();
  });

  // What changed while the stream was away was told to nobody here.
  it("fetches all once a stream that broke is there again", async () => {
    const qc = new QueryClient();
    const racks = watch(qc, ["racks", {}], 10);
    const stop = startLive(qc, () => {});
    FakeSource.last!.onopen!();
    await vi.advanceTimersByTimeAsync(4000);
    const before = racks.fetches;
    FakeSource.last!.onerror!();
    await vi.advanceTimersByTimeAsync(400);
    FakeSource.last!.onopen!();
    await vi.advanceTimersByTimeAsync(1000);
    expect(racks.fetches).toBe(before + 1);
    stop();
  });

  // A server that stands still, or one behind a connection that nobody closed, says nothing more.
  it("takes up again a stream that has gone silent", async () => {
    const stop = startLive(new QueryClient(), () => {});
    const first = FakeSource.last!;
    first.onopen!();
    // One that never said that it is there is left alone.
    await vi.advanceTimersByTimeAsync(300_000);
    expect(FakeSource.last).toBe(first);
    for (let i = 0; i < 4; i++) {
      first.send({ type: "ping" });
      await vi.advanceTimersByTimeAsync(25_000);
    }
    expect(FakeSource.last).toBe(first);
    await vi.advanceTimersByTimeAsync(36_000);
    expect([FakeSource.last === first, first.closed]).toEqual([false, true]);
    stop();
  });

  it("tells a server that is gone from a person who signed out", async () => {
    const qc = new QueryClient();
    const me = watch(qc, ["me"], 10);
    const says: boolean[] = [];
    const stop = startLive(qc, (up) => says.push(up));
    FakeSource.last!.onopen!();
    await vi.advanceTimersByTimeAsync(5000);
    const asked = me.fetches;
    vi.stubGlobal("fetch", () => Promise.reject(new TypeError("no server")));
    // A stream that breaks once is taken up again without a word: another server may have it.
    const broken = FakeSource.last!;
    broken.onerror!();
    await vi.advanceTimersByTimeAsync(400);
    expect([says, me.fetches, FakeSource.last === broken]).toEqual([[true], asked, false]);
    FakeSource.last!.onerror!();
    await vi.advanceTimersByTimeAsync(100);
    expect([says, me.fetches]).toEqual([[true, false], asked]);
    // It tries again after a second, and is refused.
    await vi.advanceTimersByTimeAsync(1000);
    vi.stubGlobal("fetch", () => Promise.resolve({ status: 401 }));
    FakeSource.last!.onerror!();
    await vi.advanceTimersByTimeAsync(100);
    expect([says, me.fetches]).toEqual([[true, false], asked + 1]);
    // The stream comes back while the question about its end is still out: the late answer to that
    // one says nothing about the new one.
    vi.stubGlobal("fetch", () => new Promise((_, no) => setTimeout(() => no(new Error("timed out")), 1500)));
    await vi.advanceTimersByTimeAsync(2000);
    // It breaks as soon as it is open, which is not another server's taking over.
    FakeSource.last!.onopen!();
    FakeSource.last!.onerror!();
    await vi.advanceTimersByTimeAsync(1100);
    FakeSource.last!.onopen!();
    await vi.advanceTimersByTimeAsync(5000);
    expect(says).toEqual([true, false, true, true]);
    // A page being left says nothing, and listens again when it is come back to.
    const last = FakeSource.last!;
    window.dispatchEvent(new Event("pagehide"));
    last.onerror!();
    await vi.advanceTimersByTimeAsync(10_000);
    expect([FakeSource.last, says.length]).toEqual([last, 4]);
    window.dispatchEvent(new Event("pageshow"));
    expect(FakeSource.last).not.toBe(last);
    stop();
  });

  it("goes to the second step when the settings ask it of who is signed in", async () => {
    const qc = new QueryClient();
    const says: boolean[] = [];
    const told = vi.fn();
    window.addEventListener(secondNeeded, told);
    const stop = startLive(qc, (up) => says.push(up));
    FakeSource.last!.onopen!();
    await vi.advanceTimersByTimeAsync(5000);
    // The stream is closed on them, and the next one refused, by a server that is well.
    for (const needed of [false, true]) {
      vi.stubGlobal("fetch", () => Promise.resolve({ status: 200, ok: true, json: () => Promise.resolve({ second_step: { needed } }) }));
      FakeSource.last!.onerror!();
      await vi.advanceTimersByTimeAsync(400);
      FakeSource.last!.onerror!();
      await vi.advanceTimersByTimeAsync(1100);
      expect(told.mock.calls.length > 0).toBe(needed);
    }
    expect(says).toEqual([true, false]);
    stop();
    window.removeEventListener(secondNeeded, told);
  });
});
