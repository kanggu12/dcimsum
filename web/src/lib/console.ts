// The stream of a console: what it prints, what is typed into it, and who has the keyboard. The
// console itself lives on the server, so a stream that is lost is made again and goes on where
// the console is.

export type Kind = "ssh" | "serial" | "bmc";

// Seen is how a console is at the moment, for the one who looks.
export type Seen = { typing: string; mine: boolean; watching: number; cols: number; rows: number };

// End is why a console is over: the server's words for it, and "gone" for one that ended while
// nobody was told.
export type End = { why: string; detail: string };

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
  told: (what: "missed" | "error", detail: string) => void;
};

// How much may wait to be drawn before the server is asked to hold back, and when it goes on.
const HIGH = 1 << 20;
const LOW = 1 << 18;
// The server takes 64 KiB in one message; a long paste goes in parts.
const PART = 32 << 10;
const FIRST_WAIT = 500;
const LAST_WAIT = 10_000;

const utf8 = new TextEncoder();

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

  constructor(
    private url: string,
    private there: () => Promise<boolean | undefined>,
    private hooks: Hooks,
    private make: (url: string) => WebSocket = (u) => new WebSocket(u),
  ) {
    this.dial();
  }

  private dial() {
    const ws = this.make(this.url);
    this.ws = ws;
    ws.binaryType = "arraybuffer";
    ws.onopen = () => {
      if (this.ws !== ws) return;
      this.open = true;
      this.wait = FIRST_WAIT;
      this.behind = 0;
      this.held = false;
      if (this.before) {
        this.hooks.anew();
        this.hooks.lost(false);
      }
      this.before = true;
    };
    ws.onmessage = (m) => this.ws === ws && this.hear(ws, m.data);
    ws.onclose = () => {
      if (this.ws !== ws || this.over) return;
      this.ws = null;
      if (this.open || !this.before) this.hooks.lost(true);
      this.open = false;
      this.later();
    };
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
    let m: { type?: string; why?: string; detail?: string } & Partial<Seen>;
    try {
      m = JSON.parse(String(data));
    } catch {
      return;
    }
    if (m.type === "state") this.hooks.seen({ typing: m.typing ?? "", mine: !!m.mine, watching: m.watching ?? 1, cols: m.cols ?? 80, rows: m.rows ?? 24 });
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
      const there = await this.there();
      if (this.over) return;
      if (there === false) this.finish({ why: "gone", detail: "" });
      else if (there) this.dial();
      else this.later();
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

  // type sends what was typed; raw is text whose characters are bytes (a mouse report).
  type(text: string, raw = false) {
    if (!this.open) return;
    const b = raw ? Uint8Array.from(text, (c) => c.charCodeAt(0)) : utf8.encode(text);
    for (let i = 0; i < b.length; i += PART) this.ws?.send(b.subarray(i, i + PART));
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

// arrow is what an arrow key sends: programs that draw the whole screen ask for another form.
export const arrow = (way: "A" | "B" | "C" | "D", application: boolean) => `\x1b${application ? "O" : "["}${way}`;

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
    blue: "#86b6f2",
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
