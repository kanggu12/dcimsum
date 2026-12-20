// The terminal of a console: xterm.js, and the stream that feeds it. Its code comes when the
// first console is opened (Screen.tsx).
import { FitAddon } from "@xterm/addon-fit";
import { SearchAddon } from "@xterm/addon-search";
import { WebLinksAddon } from "@xterm/addon-web-links";
import { Terminal } from "@xterm/xterm";
import "@xterm/xterm/css/xterm.css";
import { copyText } from "../../lib/copy";
import { arrow, control, looks, Wire, type End, type Seen } from "../../lib/console";

export type TermOptions = {
  url: string;
  there: () => Promise<boolean | undefined>;
  font: number;
  onSeen: (s: Seen) => void;
  onEnd: (e: End) => void;
  onAway: (away: boolean) => void;
  onTold: (what: "missed" | "error", detail: string) => void;
  // onRefused: something was typed while another person has the keyboard.
  onRefused: () => void;
  onFind: () => void;
  onFound: (at: number, of: number) => void;
};

// Key is one of the row that a phone has no keys for.
export type Key = "esc" | "tab" | "up" | "down" | "left" | "right";

export type TermHandle = {
  focus: () => void;
  fit: () => void;
  font: (px: number) => void;
  // find goes to the next place with the text (the one before, when back).
  find: (text: string, back?: boolean, typing?: boolean) => void;
  findEnd: () => void;
  // text is everything the terminal still holds.
  text: () => string;
  take: () => void;
  brk: () => void;
  key: (k: Key) => void;
  // ctrl holds Ctrl for the next key; it says what it was told, and again when the key has come.
  ctrl: (on: boolean, let_go?: () => void) => void;
  again: () => void;
  close: () => void;
};

const look = () => looks[document.documentElement.dataset.theme === "dark" ? "dark" : "light"];

export function openTerm(host: HTMLElement, o: TermOptions): TermHandle {
  const term = new Terminal({
    fontFamily: '"JetBrains Mono", "Pretendard Variable", ui-monospace, monospace',
    fontSize: o.font,
    fontWeight: 400,
    fontWeightBold: 500,
    cursorBlink: true,
    scrollback: 10_000,
    theme: look(),
    // A program picks its colours for a black ground; on a white one they are drawn so they read.
    minimumContrastRatio: 4.5,
    // Its marks of what was found.
    allowProposedApi: true,
    // Links that a program makes with words of its own. The address shows before it is followed.
    linkHandler: {
      activate: (_, to) => follow(to),
      hover: (_, to) => void (host.title = to),
      leave: () => host.removeAttribute("title"),
    },
  });
  const fitter = new FitAddon();
  const search = new SearchAddon();
  term.loadAddon(fitter);
  term.loadAddon(search);
  term.loadAddon(new WebLinksAddon((_, to) => follow(to)));
  term.open(host);

  let seen: Seen | undefined;
  // What was last sent as the window's size.
  let sent = "";
  // The last of what a console printed is sent to whoever comes. What its programs asked the
  // terminal then has been answered, and an answer now would be typed into the shell. The server
  // says when it is over; for the first who looks that is before anything was printed.
  let replay = true;
  let pressed = 0;
  // The keyboard was asked for and the answer has not come. What is typed until then goes after the
  // question, and the server takes them in that order.
  let taking = false;
  let held = false;
  let letGo: (() => void) | undefined;

  const fit = () => {
    if (!host.isConnected || !host.offsetWidth || !seen?.mine) return;
    const p = fitter.proposeDimensions();
    if (!p || !p.cols || !p.rows) return;
    const cols = Math.max(10, Math.min(500, p.cols));
    const rows = Math.max(2, Math.min(300, p.rows));
    if (cols !== term.cols || rows !== term.rows) term.resize(cols, rows);
    const size = `${cols}x${rows}`;
    if (size !== sent) {
      sent = size;
      wire.size(cols, rows);
    }
  };

  const wire = new Wire(o.url, o.there, {
    said: (b, done) => term.write(b, done),
    // Once what came before it has been drawn, as that is when the terminal answers.
    live: () => term.write("", () => (replay = false)),
    anew: () => {
      // Written and not called, so that it comes after what still waits to be drawn.
      term.write("\x1bc");
      replay = true;
      sent = "";
    },
    seen: (s) => {
      const had = seen?.mine;
      seen = s;
      taking = false;
      if (s.mine) {
        if (!had) sent = "";
        fit();
      } else if (s.cols !== term.cols || s.rows !== term.rows) term.resize(s.cols, s.rows);
      o.onSeen(s);
    },
    end: (e) => {
      term.options.cursorBlink = false;
      o.onEnd(e);
    },
    lost: o.onAway,
    told: o.onTold,
  });

  const typed = (text: string, raw = false) => {
    if (replay) return;
    if (held && text.length === 1) {
      text = control(text);
      held = false;
      letGo?.();
    }
    if (seen?.mine || taking || seen?.typing === "") wire.type(text, raw);
    // The terminal's own answers to a program are not a person's keys.
    else if (performance.now() - pressed < 150) o.onRefused();
  };
  term.onData((s) => typed(s));
  term.onBinary((s) => typed(s, true));
  host.addEventListener("paste", () => (pressed = performance.now()), true);
  search.onDidChangeResults((r) => o.onFound(r.resultIndex + 1, r.resultCount));

  term.attachCustomKeyEventHandler((e) => {
    if (e.type !== "keydown") return true;
    pressed = performance.now();
    const ctrl = e.ctrlKey && !e.altKey && !e.metaKey;
    // With something marked Ctrl-C copies it, as in other terminals of today; without it goes to
    // the device. Ctrl-V is the browser's, which then pastes.
    if (ctrl && e.code === "KeyC" && term.hasSelection()) {
      e.preventDefault();
      void copyText(term.getSelection());
      term.clearSelection();
      return false;
    }
    if ((ctrl && e.code === "KeyV") || (e.shiftKey && e.code === "Insert")) return false;
    if (ctrl && e.shiftKey && e.code === "KeyF") {
      e.preventDefault();
      o.onFind();
      return false;
    }
    return true;
  });

  let soon = 0;
  const resized = new ResizeObserver(() => {
    window.clearTimeout(soon);
    soon = window.setTimeout(fit, 60);
  });
  resized.observe(host);
  const themed = new MutationObserver(() => (term.options.theme = look()));
  themed.observe(document.documentElement, { attributeFilter: ["data-theme"] });
  const back = () => wire.now();
  window.addEventListener("online", back);
  // Ctrl-W closes the browser's tab and not a word; asked first, while the keyboard is in here.
  const leaving = (e: BeforeUnloadEvent) => {
    if (host.contains(document.activeElement)) e.preventDefault();
  };
  window.addEventListener("beforeunload", leaving);

  const marks = () => {
    const dark = look() === looks.dark;
    return { matchBackground: dark ? "#4a4526" : "#f1e3a8", activeMatchBackground: dark ? "#eed36a" : "#d9a400", matchOverviewRuler: "#888888", activeMatchColorOverviewRuler: "#888888" };
  };
  const send = (s: string) => {
    pressed = performance.now();
    typed(s);
    term.focus();
  };
  return {
    focus: () => term.focus(),
    fit,
    font: (px) => {
      term.options.fontSize = px;
      fit();
    },
    find: (text, back, typing) => {
      if (!text) return search.clearDecorations();
      const how = { decorations: marks(), incremental: typing };
      if (back) search.findPrevious(text, how);
      else search.findNext(text, how);
    },
    findEnd: () => {
      search.clearDecorations();
      term.clearSelection();
      term.focus();
    },
    text: () => textOf(term),
    take: () => {
      taking = true;
      wire.take();
      term.focus();
    },
    brk: () => {
      wire.brk();
      term.focus();
    },
    key: (k) => {
      const app = term.modes.applicationCursorKeysMode;
      send(k === "esc" ? "\x1b" : k === "tab" ? "\t" : arrow(({ up: "A", down: "B", right: "C", left: "D" } as const)[k], app));
    },
    ctrl: (on, done) => {
      held = on;
      letGo = done;
      term.focus();
    },
    again: back,
    close: () => {
      window.removeEventListener("online", back);
      window.removeEventListener("beforeunload", leaving);
      window.clearTimeout(soon);
      resized.disconnect();
      themed.disconnect();
      wire.stop();
      term.dispose();
    },
  };
}

// follow opens an address that a console printed, on its own: the page it leads to learns nothing
// of this one.
function follow(to: string) {
  if (/^https?:\/\//i.test(to)) window.open(to, "_blank", "noopener,noreferrer");
}

// textOf is what a terminal holds, with the lines it broke for its width made whole.
function textOf(term: Terminal): string {
  const out: string[] = [];
  const b = term.buffer.active;
  for (let i = 0; i < b.length; i++) {
    const line = b.getLine(i);
    if (!line) continue;
    // A line that goes on keeps the blanks at its end.
    const s = line.translateToString(!b.getLine(i + 1)?.isWrapped);
    if (line.isWrapped && out.length) out[out.length - 1] += s;
    else out.push(s);
  }
  while (out.length && !out[out.length - 1]) out.pop();
  return out.join("\n") + "\n";
}
