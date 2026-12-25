import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { control, keySends, logName, QUIET, Wire, type End, type Seen, type There } from "./console";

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

const here: There = { there: true, run: "a" };

function wire(there: () => Promise<There> = async () => here) {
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
      unsent: (n) => log.push(`unsent ${n}`),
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
    expect(seen).toEqual([{ typing: "lee", mine: true, watching: 1, waiting: false, cols: 100, rows: 30 }]);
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
    ws().tells({ type: "alive", run: "a", typed: 0 });
    expect(ws().sent).toEqual([{ type: "resize", cols: 90, rows: 20 }, { type: "alive" }]);
  });

  test("a server that does not answer is asked again and again, and the network's return is used at once", async () => {
    let up: There;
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
    up = here;
    await vi.advanceTimersByTimeAsync(600);
    expect(Fake.all.length).toBe(3);
  });

  test("a console that ended meanwhile is over", async () => {
    const { ws, ends } = wire(async () => ({ there: false, run: "a" }));
    ws().onopen!();
    ws().onclose!();
    await vi.advanceTimersByTimeAsync(600);
    expect(ends).toEqual([{ why: "gone", detail: "" }]);
    expect(Fake.all.length).toBe(1);
  });

  test("a console that went with its server says so", async () => {
    const { ws, ends } = wire(async () => ({ there: false, run: "b" }));
    ws().onopen!();
    ws().tells({ type: "alive", run: "a", typed: 0 });
    ws().onclose!();
    await vi.advanceTimersByTimeAsync(600);
    expect(ends).toEqual([{ why: "server", detail: "" }]);
  });

  test("a line on which nothing is heard is taken for lost and made again", async () => {
    const { ws, log } = wire();
    const first = ws();
    first.onopen!();
    // Of a server that does not say that it is there, silence says nothing.
    await vi.advanceTimersByTimeAsync(3 * QUIET);
    expect(first.closed).toBe(false);
    first.tells({ type: "alive", run: "a", typed: 0 });
    // Any word will do.
    await vi.advanceTimersByTimeAsync(QUIET - 2000);
    first.prints(3);
    await vi.advanceTimersByTimeAsync(QUIET - 2000);
    expect(first.closed).toBe(false);
    await vi.advanceTimersByTimeAsync(3000);
    expect(first.closed).toBe(true);
    expect(log).toEqual(["said 3", "away"]);
    await vi.advanceTimersByTimeAsync(600);
    expect(Fake.all.length).toBe(2);
    // The browser gives the first one up at last: that is no news.
    first.onclose!();
    ws().onopen!();
    expect(log).toEqual(["said 3", "away", "anew", "back"]);
  });

  test("a computer that slept gives the server time for one word", async () => {
    const { ws } = wire();
    ws().onopen!();
    ws().tells({ type: "alive", run: "a", typed: 0 });
    await vi.advanceTimersByTimeAsync(2000);
    // An hour on which no timer ran.
    vi.setSystemTime(Date.now() + 3_600_000);
    await vi.advanceTimersByTimeAsync(4000);
    expect(ws().closed).toBe(false);
    ws().tells({ type: "alive", run: "a", typed: 0 });
    await vi.advanceTimersByTimeAsync(QUIET - 2000);
    expect(ws().closed).toBe(false);
    vi.setSystemTime(Date.now() + 3_600_000);
    await vi.advanceTimersByTimeAsync(9000);
    expect(Fake.all[0]!.closed).toBe(true);
  });

  test("the server of the demo, which is in the page, is waited for however long it is silent", async () => {
    vi.stubGlobal("dcimsumDemo", {});
    const { w, ws, log } = wire();
    ws().onopen!();
    ws().tells({ type: "alive", run: "a", typed: 0 });
    await vi.advanceTimersByTimeAsync(120_000);
    w.type("ls");
    expect([Fake.all.length, log]).toEqual([1, []]);
    // Its word is not answered: what comes late from a page that answers is dropped.
    expect(ws().sent.filter((m) => (m as { type?: string }).type === "alive")).toEqual([]);
    vi.unstubAllGlobals();
  });

  test("a stream that does not open, and a question that is not answered, are given up", async () => {
    let answers = 0;
    const { ws } = wire(() => (answers++ ? Promise.resolve(here) : new Promise(() => {})));
    ws().onopen!();
    ws().onclose!();
    // The first question hangs for eight seconds; the second is answered.
    await vi.advanceTimersByTimeAsync(10_000);
    expect(answers).toBe(2);
    expect(Fake.all.length).toBe(2);
    await vi.advanceTimersByTimeAsync(12_000);
    expect(Fake.all.length).toBe(3);
  });

  test("keys that did not reach the server are counted, and only those", async () => {
    const { w, ws, log } = wire();
    ws().onopen!();
    w.type("ls\r");
    ws().tells({ type: "alive", run: "a", typed: 3 });
    w.type("한글");
    w.type("\x1b[A");
    // The terminal's own answer to a program is nobody's key.
    w.type("\x1b[?1;2c", false, true);
    expect(log).toEqual([]);
    ws().onclose!();
    expect(log).toEqual(["away", "unsent 3"]);
    w.type("rm");
    w.type("\x1b[?1;2c", false, true);
    expect(log.slice(2)).toEqual(["unsent 5"]);
    await vi.advanceTimersByTimeAsync(600);
    ws().onopen!();
    // The next stream counts from the beginning again.
    w.type("x");
    ws().tells({ type: "alive", run: "a", typed: 1 });
    w.forget();
    ws().onclose!();
    expect(log.slice(3)).toEqual(["anew", "back", "unsent 0", "away"]);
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
  expect([keySends("up", false), keySends("left", true), keySends("home", false), keySends("end", true)]).toEqual(["\x1b[A", "\x1bOD", "\x1b[H", "\x1bOF"]);
  expect([keySends("esc", false), keySends("f1", true), keySends("f5", false), keySends("f12", false), keySends("del", false)]).toEqual(["\x1b", "\x1bOP", "\x1b[15~", "\x1b[24~", "\x1b[3~"]);
  // As firmware set to VT100+ or VT-UTF8 reads them (TerminalDxe of EDK II); the arrows are the same.
  expect([keySends("f2", false, true), keySends("f10", false, true), keySends("f12", false, true), keySends("del", false, true), keySends("up", false, true), keySends("tab", false, true)]).toEqual(["\x1b2", "\x1b0", "\x1b@", "\x1b-", "\x1b[A", "\t"]);
});

test("a saved log is named after the device and the moment", () => {
  expect(logName("gpu 01/a", "serial", new Date(2026, 4, 7, 9, 5, 3))).toBe("gpu_01_a-serial-2026-05-07-090503.txt");
});
