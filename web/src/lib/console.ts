// The stream of a console: what it prints, what is typed into it, and who has the keyboard. The
// console itself lives on the server, so a stream that is lost is made again and goes on where
// the console is.

export type Kind = "ssh" | "serial" | "bmc";

// Seen is how a console is at the moment, for the one who looks. waiting is a device that has stopped
// answering, for which the console waits: what is typed goes nowhere.
export type Seen = { typing: string; mine: boolean; watching: number; waiting: boolean; cols: number; rows: number };

// End is why a console is over: the server's words for it, "gone" for one that ended while nobody was
// told, and "server" for one whose server went with it.
export type End = { why: string; detail: string };

// There says whether a console is still in the server's list, and names the run of the server that
// holds the consoles; undefined is a server that does not answer.
export type There = { there: boolean; run: string } | undefined;

export type Hooks = {
  // said gives what was printed; done is called once it stands on the screen.
  said: (b: Uint8Array, done: () => void) => void;
  // anew comes before the first of what was printed, sent once more after a loss.
  anew: () => void;
  // live comes after the last of what was printed before this stream, also when that was nothing.
  live: () => void;
  seen: (s: Seen) => void;
  end: (e: End) => void;
  // lost says that the stream is away, or back.
  lost: (away: boolean) => void;
  // unsent is how many keys did not reach the server, since the page last heard from it.
  unsent: (keys: number) => void;
  told: (what: "missed" | "error", detail: string) => void;
};

// How much may wait to be drawn before the server is asked to hold back, and when it goes on.
const HIGH = 1 << 20;
const LOW = 1 << 18;
// The server takes 64 KiB in one message; a long paste goes in parts.
const PART = 32 << 10;
const FIRST_WAIT = 500;
const LAST_WAIT = 10_000;
// The server says every 5 seconds that the line is there. Twice without it, and a little for the way,
// and the line is taken for lost, whatever the browser believes of it.
const BEAT = 5000;
export const QUIET = 2 * BEAT + 2000;
const LOOK = 1000;
// How long the server may take to answer whether a console is there, and to open its stream: over a
// line that swallows what it is given, neither ever ends.
const ANSWER = 8000;
// The server of the demo is in the browser too: there is no line to it that can break, and while it works out the weeks
// before it is silent for longer than a server with a line may be (web/demo).
const inPage = () => "dcimsumDemo" in globalThis;

const utf8 = new TextEncoder();

// keysIn is how many keys were pressed for a piece of what is typed: a key that sends a whole sequence
// is one.
const keysIn = (text: string) => (text[0] === "\x1b" && text.length > 1 ? 1 : [...text].length);

// Wire holds the stream of one console. there asks the server whether the console is still there:
// a WebSocket that is refused does not say why. It answers undefined when nobody knows.
export class Wire {
  private ws: WebSocket | null = null;
  private over = false;
  private open = false;
  private before = false;
  private behind = 0;
  private held = false;
  private wait = FIRST_WAIT;
  private timer: ReturnType<typeof setTimeout> | undefined;
  // heard is when the server last said anything, looked when that was last looked at, and beats that
  // it is a server that says so when there is nothing else to say.
  private heard = 0;
  private looked = 0;
  private beats = false;
  private look: ReturnType<typeof setInterval> | undefined;
  // run names the server whose console it is.
  private run = "";
  // sent is how many bytes of what was typed went into this stream, and way what of it the server has
  // not said it took: how many had gone in with the last of each piece, and its keys.
  private sent = 0;
  private way: { end: number; keys: number }[] = [];
  private unsent = 0;

  constructor(
    private url: string,
    private there: () => Promise<There>,
    private hooks: Hooks,
    private make: (url: string) => WebSocket = (u) => new WebSocket(u),
  ) {
    this.dial();
  }

  private dial() {
    const ws = this.make(this.url);
    this.ws = ws;
    ws.binaryType = "arraybuffer";
    // One that does not open is given up, as it says nothing itself.
    clearTimeout(this.timer);
    if (!inPage()) this.timer = setTimeout(() => this.gone(ws), ANSWER);
    ws.onopen = () => {
      if (this.ws !== ws) return;
      clearTimeout(this.timer);
      this.open = true;
      this.beats = false;
      this.sent = 0;
      this.heard = this.looked = Date.now();
      this.look = setInterval(() => this.listen(ws), LOOK);
      this.wait = FIRST_WAIT;
      this.behind = 0;
      this.held = false;
      if (this.before) {
        this.hooks.anew();
        this.hooks.lost(false);
      }
      this.before = true;
    };
    ws.onmessage = (m) => {
      if (this.ws !== ws) return;
      this.heard = Date.now();
      this.hear(ws, m.data);
    };
    ws.onclose = () => this.gone(ws);
  }

  // listen gives up a line on which nothing was heard for too long. While a computer sleeps nothing is
  // looked at: one that has just woken gives the server the time of one word before it judges.
  private listen(ws: WebSocket) {
    const now = Date.now();
    if (now - this.looked > BEAT) this.heard = Math.max(this.heard, now - QUIET + BEAT + LOOK);
    this.looked = now;
    if (this.beats && now - this.heard > QUIET) {
      ws.close();
      this.gone(ws);
    }
  }

  // gone is the end of a stream that is made again.
  private gone(ws: WebSocket) {
    if (this.ws !== ws || this.over) return;
    this.ws = null;
    clearTimeout(this.timer);
    clearInterval(this.look);
    if (this.open || !this.before) this.hooks.lost(true);
    this.open = false;
    // What the server had not said it took before the line broke.
    this.miss(this.way.reduce((n, p) => n + p.keys, 0));
    this.way = [];
    this.later();
  }

  private miss(keys: number) {
    if (!keys) return;
    this.unsent += keys;
    this.hooks.unsent(this.unsent);
  }

  // forget is for a person who has read how much was not sent.
  forget() {
    this.unsent = 0;
    this.hooks.unsent(0);
  }

  private hear(ws: WebSocket, data: unknown) {
    if (data instanceof ArrayBuffer) {
      const b = new Uint8Array(data);
      this.behind += b.length;
      if (!this.held && this.behind > HIGH) {
        this.held = true;
        this.tell({ type: "pause" });
      }
      this.hooks.said(b, () => {
        // What an earlier stream printed is not counted against this one.
        if (this.ws !== ws) return;
        this.behind -= b.length;
        if (this.held && this.behind < LOW) {
          this.held = false;
          this.tell({ type: "resume" });
        }
      });
      return;
    }
    let m: { type?: string; why?: string; detail?: string; run?: string; typed?: number } & Partial<Seen>;
    try {
      m = JSON.parse(String(data));
    } catch {
      return;
    }
    if (m.type === "alive") {
      this.run = m.run ?? "";
      const took = m.typed ?? 0;
      this.way = this.way.filter((p) => p.end > took);
      // Not answered either, as the server drops what comes late from a page that answers.
      if (inPage()) return;
      this.beats = true;
      // Answered from here and not by a timer, which a browser slows down in a page behind others. The
      // server drops what comes after a silence: this page has said of it that it was not sent.
      this.tell({ type: "alive" });
    } else if (m.type === "state") this.hooks.seen({ typing: m.typing ?? "", mine: !!m.mine, watching: m.watching ?? 1, waiting: !!m.waiting, cols: m.cols ?? 80, rows: m.rows ?? 24 });
    else if (m.type === "live") this.hooks.live();
    else if (m.type === "end") this.finish({ why: m.why ?? "device", detail: m.detail ?? "" });
    else if (m.type === "missed" || m.type === "error") this.hooks.told(m.type, m.detail ?? "");
  }

  private finish(e: End) {
    if (this.over) return;
    this.stop();
    this.hooks.end(e);
  }

  // later asks whether the console is still there before it is looked at again.
  private later() {
    this.timer = setTimeout(async () => {
      const at = await Promise.race([this.there(), new Promise<undefined>((r) => setTimeout(r, ANSWER))]);
      // Made again meanwhile, as when the network came back.
      if (this.over || this.ws) return;
      if (!at) this.later();
      else if (at.there) this.dial();
      else this.finish({ why: this.run && at.run && at.run !== this.run ? "server" : "gone", detail: "" });
    }, this.wait);
    this.wait = Math.min(LAST_WAIT, this.wait * 2);
  }

  // now tries again at once, as when the network is back.
  now() {
    if (this.over || this.ws) return;
    clearTimeout(this.timer);
    this.wait = FIRST_WAIT;
    this.dial();
  }

  private tell(m: object) {
    if (this.open) this.ws?.send(JSON.stringify(m));
  }

  // type sends what was typed; raw is text whose characters are bytes (a mouse report), and own says
  // that it is the terminal's own answer to a program, which nobody misses.
  type(text: string, raw = false, own = false) {
    const keys = own ? 0 : keysIn(text);
    if (!this.open) return this.miss(keys);
    const b = raw ? Uint8Array.from(text, (c) => c.charCodeAt(0)) : utf8.encode(text);
    for (let i = 0; i < b.length; i += PART) this.ws?.send(b.subarray(i, i + PART));
    this.sent += b.length;
    if (keys) this.way.push({ end: this.sent, keys });
  }

  size(cols: number, rows: number) {
    this.tell({ type: "resize", cols, rows });
  }

  take() {
    this.tell({ type: "take" });
  }

  brk() {
    this.tell({ type: "break" });
  }

  // stop lets go of the stream. The console itself goes on.
  stop() {
    this.over = true;
    clearTimeout(this.timer);
    clearInterval(this.look);
    this.ws?.close();
    this.ws = null;
    this.open = false;
  }
}

// control is what a key sends while Ctrl is held: Ctrl-C is 3, Ctrl-[ is Escape.
export function control(key: string): string {
  if (key.length !== 1) return key;
  const c = key.toUpperCase().charCodeAt(0);
  if (c === 0x20) return "\x00";
  if (c === 0x3f) return "\x7f";
  return c >= 0x40 && c <= 0x5f ? String.fromCharCode(c & 0x1f) : key;
}

// Named are the keys that a console has buttons for, as neither a phone's keyboard has them nor a
// browser lets a page have them all.
export type Named = "esc" | "tab" | "up" | "down" | "left" | "right" | "del" | "ins" | "home" | "end" | "pgup" | "pgdn" | `f${1 | 2 | 3 | 4 | 5 | 6 | 7 | 8 | 9 | 10 | 11 | 12}`;

// What the keys send as xterm has them, which is what a shell and most firmware read.
const sends: Partial<Record<Named, string>> = {
  esc: "\x1b",
  tab: "\t",
  ins: "\x1b[2~",
  del: "\x1b[3~",
  pgup: "\x1b[5~",
  pgdn: "\x1b[6~",
  f1: "\x1bOP",
  f2: "\x1bOQ",
  f3: "\x1bOR",
  f4: "\x1bOS",
  f5: "\x1b[15~",
  f6: "\x1b[17~",
  f7: "\x1b[18~",
  f8: "\x1b[19~",
  f9: "\x1b[20~",
  f10: "\x1b[21~",
  f11: "\x1b[23~",
  f12: "\x1b[24~",
};
// What firmware set to VT100+ or VT-UTF8 reads instead: Escape and one more key.
const firmware: Partial<Record<Named, string>> = {
  f1: "1",
  f2: "2",
  f3: "3",
  f4: "4",
  f5: "5",
  f6: "6",
  f7: "7",
  f8: "8",
  f9: "9",
  f10: "0",
  f11: "!",
  f12: "@",
  home: "h",
  end: "k",
  ins: "+",
  del: "-",
  pgup: "?",
  pgdn: "/",
};

// keySends is what a key sends. application is the form that a program asked for, and esc the one of
// firmware set to VT100+.
export function keySends(k: Named, application: boolean, esc = false): string {
  if (esc && firmware[k]) return `\x1b${firmware[k]}`;
  const way = ({ up: "A", down: "B", right: "C", left: "D", home: "H", end: "F" } as const)[k as "up"];
  return way ? `\x1b${application ? "O" : "["}${way}` : (sends[k] ?? "");
}

// The sizes a serial console stands in. The port does not know how large a window is, and firmware
// draws for 80 characters by 25 lines, or for 100 by 31 where it is set so: in a smaller window its
// lines run into one another. "fit" is as large as the window, and no smaller than the first.
export const grids = ["80x25", "100x31", "fit"] as const;
export type Grid = (typeof grids)[number];
export const LEAST_GRID = { cols: 80, rows: 25 };
export const gridSize = (g: Grid) => (g === "100x31" ? { cols: 100, rows: 31 } : LEAST_GRID);

// logName is the name of the file a console's text is saved as.
export function logName(device: string, kind: Kind, at: Date): string {
  const two = (n: number) => String(n).padStart(2, "0");
  const day = `${at.getFullYear()}-${two(at.getMonth() + 1)}-${two(at.getDate())}`;
  return `${device.replace(/[^\p{L}\p{N}._-]+/gu, "_") || "console"}-${kind}-${day}-${two(at.getHours())}${two(at.getMinutes())}${two(at.getSeconds())}.txt`;
}

// The colours of the terminal in each theme. Their steps are those of the page's status colours;
// what a program draws in a colour that does not read on this ground is made to
// (minimumContrastRatio).
export const looks = {
  dark: {
    background: "#0e0e0f",
    foreground: "#e4e4e4",
    cursor: "#a9d8ee",
    cursorAccent: "#0e0e0f",
    selectionBackground: "#3b5564",
    black: "#2c2c2e",
    red: "#f58a80",
    green: "#83d497",
    yellow: "#eed36a",
    // Deep, for the ground that firmware and installers draw on. As letters on black it is made
    // lighter, like whatever does not read there.
    blue: "#1d4f91",
    magenta: "#e7a2c4",
    cyan: "#8fd6e4",
    white: "#d4d4d4",
    brightBlack: "#858587",
    brightRed: "#ffaca4",
    brightGreen: "#a8e8b6",
    brightYellow: "#ffe68f",
    brightBlue: "#aecfff",
    brightMagenta: "#f6bfd8",
    brightCyan: "#b4ecf5",
    brightWhite: "#ffffff",
  },
  light: {
    background: "#fcfcfd",
    foreground: "#1a1a1a",
    cursor: "#2a6f92",
    cursorAccent: "#fcfcfd",
    selectionBackground: "#bfdcea",
    black: "#1a1a1a",
    red: "#b3261e",
    green: "#1c753a",
    yellow: "#7d5a00",
    blue: "#1f5fae",
    magenta: "#a0376d",
    cyan: "#0f6d80",
    white: "#c9c9ca",
    brightBlack: "#636364",
    brightRed: "#cb3a31",
    brightGreen: "#22884a",
    brightYellow: "#946c00",
    brightBlue: "#2c72c8",
    brightMagenta: "#bb4883",
    brightCyan: "#12809a",
    brightWhite: "#f4f4f5",
  },
} as const;
