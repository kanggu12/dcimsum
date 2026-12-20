import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { arrow, control, logName, Wire, type End, type Seen } from "./console";

// Fake is a WebSocket that a test opens, speaks through and closes.
class Fake {
  static all: Fake[] = [];
  binaryType = "";
  sent: unknown[] = [];
  closed = false;
  onopen?: () => void;
  onmessage?: (m: { data: unknown }) => void;
  onclose?: () => void;
  constructor(public url: string) {
    Fake.all.push(this);
  }
  send(b: unknown) {
    this.sent.push(typeof b === "string" ? JSON.parse(b) : b);
  }
  close() {
    this.closed = true;
  }
  prints(n: number) {
    this.onmessage?.({ data: new ArrayBuffer(n) });
  }
  tells(m: object) {
    this.onmessage?.({ data: JSON.stringify(m) });
  }
}

function wire(there: () => Promise<boolean | undefined> = async () => true) {
  const log: string[] = [];
  const done: (() => void)[] = [];
  const seen: Seen[] = [];
  const ends: End[] = [];
  const w = new Wire(
    "ws://x/stream",
    there,
    {
      said: (b, shown) => (log.push(`said ${b.length}`), done.push(shown)),
      anew: () => log.push("anew"),
      live: () => log.push("live"),
      seen: (s) => seen.push(s),
      end: (e) => ends.push(e),
      lost: (away) => log.push(away ? "away" : "back"),
      told: (what, detail) => log.push(`${what} ${detail}`),
    },
    (u) => new Fake(u) as unknown as WebSocket,
  );
  return { w, log, done, seen, ends, ws: () => Fake.all.at(-1)! };
}

beforeEach(() => {
  Fake.all = [];
  vi.useFakeTimers();
});
afterEach(() => vi.useRealTimers());

describe("a console's stream", () => {
  test("what is typed goes as bytes, a long paste in parts, and nothing before it is open", () => {
    const { w, ws } = wire();
    w.type("early");
    expect(ws().sent).toEqual([]);
    ws().onopen!();
    w.type("한\r");
    expect(ws().sent[0]).toEqual(new TextEncoder().encode("한\r"));
    w.type("\x1b[M\xff", true);
    expect([...(ws().sent[1] as Uint8Array)]).toEqual([0x1b, 0x5b, 0x4d, 0xff]);
    w.type("a".repeat(70_000));
    expect(ws().sent.slice(2).map((b) => (b as Uint8Array).length)).toEqual([32768, 32768, 4464]);
  });

  test("the server is asked to hold back while the page is behind", () => {
    const { ws, done } = wire();
    ws().onopen!();
    for (let i = 0; i < 20; i++) ws().prints(65536);
    expect(ws().sent).toEqual([{ type: "pause" }]);
    done.slice(0, 10).forEach((f) => f());
    expect(ws().sent.length).toBe(1);
    done.slice(10).forEach((f) => f());
    expect(ws().sent).toEqual([{ type: "pause" }, { type: "resume" }]);
  });

  test("a lost stream is made again, and what was behind is not counted twice", async () => {
    const { w, ws, log, done, seen } = wire();
    ws().onopen!();
    ws().tells({ type: "state", typing: "lee", mine: true, watching: 1, cols: 100, rows: 30 });
    expect(seen).toEqual([{ typing: "lee", mine: true, watching: 1, cols: 100, rows: 30 }]);
    ws().prints(10);
    ws().onclose!();
    expect(log).toEqual(["said 10", "away"]);
    await vi.advanceTimersByTimeAsync(600);
    expect(Fake.all.length).toBe(2);
    ws().onopen!();
    done[0]!();
    ws().prints(5);
    ws().tells({ type: "live" });
    expect(log).toEqual(["said 10", "away", "anew", "back", "said 5", "live"]);
    w.size(90, 20);
    expect(ws().sent).toEqual([{ type: "resize", cols: 90, rows: 20 }]);
  });

  test("a server that does not answer is asked again and again, and the network's return is used at once", async () => {
    let up: boolean | undefined;
    const { w, ws, log } = wire(async () => up);
    ws().onopen!();
    ws().onclose!();
    await vi.advanceTimersByTimeAsync(60_000);
    expect(Fake.all.length).toBe(1);
    w.now();
    expect(Fake.all.length).toBe(2);
    ws().onclose!();
    // It never came back in between, so it is not lost once more.
    expect(log).toEqual(["away"]);
    up = true;
    await vi.advanceTimersByTimeAsync(600);
    expect(Fake.all.length).toBe(3);
  });

  test("a console that ended meanwhile is over", async () => {
    const { ws, ends } = wire(async () => false);
    ws().onopen!();
    ws().onclose!();
    await vi.advanceTimersByTimeAsync(600);
    expect(ends).toEqual([{ why: "gone", detail: "" }]);
    expect(Fake.all.length).toBe(1);
  });

  test("the end is told once, and nothing is tried after it", async () => {
    const { w, ws, ends, log } = wire();
    ws().onopen!();
    ws().tells({ type: "error", detail: "no" });
    ws().tells({ type: "end", why: "person", detail: "kim" });
    ws().onclose!();
    await vi.advanceTimersByTimeAsync(60_000);
    expect(ends).toEqual([{ why: "person", detail: "kim" }]);
    expect(log).toEqual(["error no"]);
    w.type("x");
    w.now();
    expect(Fake.all.length).toBe(1);
  });

  test("leaving closes the stream without a word", async () => {
    const { w, ws, ends, log } = wire();
    ws().onopen!();
    w.stop();
    expect(ws().closed).toBe(true);
    ws().onclose!();
    await vi.advanceTimersByTimeAsync(60_000);
    expect([ends, log]).toEqual([[], []]);
  });
});

test("keys of the row for a phone", () => {
  expect([control("c"), control("C"), control("["), control(" "), control("?"), control("1"), control("ab")]).toEqual(["\x03", "\x03", "\x1b", "\x00", "\x7f", "1", "ab"]);
  expect([arrow("A", false), arrow("D", true)]).toEqual(["\x1b[A", "\x1bOD"]);
});

test("a saved log is named after the device and the moment", () => {
  expect(logName("gpu 01/a", "serial", new Date(2026, 4, 7, 9, 5, 3))).toBe("gpu_01_a-serial-2026-05-07-090503.txt");
});
