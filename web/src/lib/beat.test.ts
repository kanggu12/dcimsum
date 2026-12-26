import { afterEach, beforeEach, expect, test, vi } from "vitest";

// A page that takes so many milliseconds to draw a frame.
let frame = 10;
beforeEach(() => {
  vi.resetModules();
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval", "setTimeout", "clearTimeout", "performance"] });
  vi.stubGlobal("document", Object.assign(new EventTarget(), { hidden: false, documentElement: { dataset: {}, hasAttribute: () => false } }));
  vi.stubGlobal("window", { matchMedia: () => ({ matches: false, addEventListener: () => {} }) });
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener: () => {} }));
  vi.stubGlobal("localStorage", { getItem: () => null });
  vi.stubGlobal("MutationObserver", class { observe() {} });
  vi.stubGlobal("requestAnimationFrame", (f: () => void) => setTimeout(f, frame));
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const beats = async (ms: number) => {
  const { onBeat } = await import("./beat");
  let n = 0;
  const off = onBeat((b) => void (b !== null && n++));
  await vi.advanceTimersByTimeAsync(10_000);
  const first = n;
  await vi.advanceTimersByTimeAsync(ms);
  off();
  return (n - first) / (ms / 1000);
};

test("eight a second where a frame is drawn in no time", async () => {
  frame = 10;
  expect(await beats(10_000)).toBeCloseTo(8, 0);
});

test("fewer where a frame takes long, and still some", async () => {
  frame = 400;
  const n = await beats(20_000);
  expect(n).toBeLessThan(1);
  expect(n).toBeGreaterThan(0.3);
});
