import { QueryClient, QueryObserver } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { startLive } from "./live";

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
});
