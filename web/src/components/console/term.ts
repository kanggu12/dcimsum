// The terminal of a console: xterm.js, and the stream that feeds it. Its code comes when the
// first console is opened (Screen.tsx).
import { FitAddon } from "@xterm/addon-fit";
import { SearchAddon } from "@xterm/addon-search";
import { Unicode11Addon } from "@xterm/addon-unicode11";
import { WebLinksAddon } from "@xterm/addon-web-links";
import { Terminal } from "@xterm/xterm";
import "@xterm/xterm/css/xterm.css";
import { copyText } from "../../lib/copy";
import { control, gridSize, keySends, LEAST_GRID, looks, Wire, type End, type Grid, type Named, type Seen, type There } from "../../lib/console";

export type TermOptions = {
  url: string;
  there: () => Promise<There>;
  font: number;
  // serial is a serial port, which stands in a size of its own (grid); esc has its keys sent as
  // firmware set to VT100+ reads them.
  serial: boolean;
  grid: Grid;
  esc: boolean;
  onSeen: (s: Seen) => void;
  // onNeed is how high the pane has to be for the whole of the terminal to show, in pixels.
  // wish is the same for letters of the size that was asked for.
  onNeed: (px: number, wish: number) => void;
  // onFont is the size the letters have.
  onFont: (px: number) => void;
  // onQuiet says whether the console is open and nothing was printed on it yet.
  onQuiet: (quiet: boolean) => void;
  // onUnsent is how many keys did not reach the server.
  onUnsent: (keys: number) => void;
  onEnd: (e: End) => void;
  onAway: (away: boolean) => void;
  onTold: (what: "missed" | "error", detail: string) => void;
  // onRefused: something was typed while another person has the keyboard, or while the device does
  // not answer.
  onRefused: () => void;
  onFind: () => void;
  onFound: (at: number, of: number) => void;
};

export type TermHandle = {
  focus: () => void;
  fit: () => void;
  font: (px: number) => void;
  // zoom makes the letters of this terminal alone larger or smaller by a step from what they are now,
  // which may be smaller than font. grid gives that up again.
  zoom: (by: number) => void;
  grid: (g: Grid) => void;
  esc: (on: boolean) => void;
  // go shows another console in the same terminal, under what is there and a line that says so.
  go: (url: string, there: () => Promise<There>, line: string) => void;
  // forget is for a person who has read how much was not sent.
  forget: () => void;
  // find goes to the next place with the text (the one before, when back).
  find: (text: string, back?: boolean, typing?: boolean) => void;
  findEnd: () => void;
  // text is everything the terminal still holds.
  text: () => string;
  take: () => void;
  brk: () => void;
  key: (k: Named) => void;
  // ctrl holds Ctrl for the next key; it says what it was told, and again when the key has come.
  ctrl: (on: boolean, let_go?: () => void) => void;
  again: () => void;
  close: () => void;
};

// The smallest letters a terminal is given by itself so that all of it shows: smaller ones nobody
// reads at a desk. A phone is held closer, and a window is as wide as it is.
const SMALLEST = 10;
const SMALLEST_HELD = 6;
export const FONT = { least: 6, most: 24 };
// A letter is about this wide and a line this high, for a letter of one pixel (JetBrains Mono).
const WIDE = 0.6;
const HIGH = 1.32;
// xterm keeps this much at the right for its scrollbar.
const BAR = 14;
// calm puts the terminal back in order after a console that ended in the middle of something: out of
// the second screen, no pointer reported, the cursor seen, the whole height scrolling.
const calm = "\x1b[?1049l\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1006l\x1b[!p\x1b[0m";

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
  // How wide a character is, as the programs of today count it: an emoji is two.
  term.loadAddon(new Unicode11Addon());
  term.unicode.activeVersion = "11";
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
  // asked is the size of the letters in every terminal, and own the one picked for this one, in which
  // it stands also when not all of it shows.
  let asked = o.font;
  let own: number | undefined;
  let grid = o.grid;
  let esc = o.esc;
  let need = -1;
  let wish = -1;
  // past is what stood in the terminal before the console it shows now, for when that is sent anew.
  let past = "";
  let quiet = false;
  const setQuiet = (on: boolean) => {
    if (quiet !== on) o.onQuiet((quiet = on));
  };

  // room is what the letters have, in pixels, and cell what one takes.
  const room = () => {
    const pad = getComputedStyle(term.element!);
    return {
      wide: host.clientWidth - parseFloat(pad.paddingLeft) - parseFloat(pad.paddingRight) - BAR,
      high: host.clientHeight - parseFloat(pad.paddingTop) - parseFloat(pad.paddingBottom),
      pad: parseFloat(pad.paddingTop) + parseFloat(pad.paddingBottom),
    };
  };
  const cell = () => {
    const at = term.element!.querySelector(".xterm-screen")!.getBoundingClientRect();
    return { wide: at.width / term.cols, high: at.height / term.rows };
  };
  const size = (cols: number, rows: number) => {
    if (cols !== term.cols || rows !== term.rows) term.resize(cols, rows);
  };
  // show gives the letters the size at which cols by rows show whole, no larger than was asked for. The
  // letters of a serial port give way first, and then the page above it: the pane is told how high it
  // has to be for them.
  const show = (cols: number, rows: number) => {
    size(cols, rows);
    const has = room();
    const least = Math.min(asked, window.matchMedia("(pointer: coarse), (max-width: 639px)").matches ? SMALLEST_HELD : SMALLEST);
    let px = own ?? Math.max(least, Math.min(asked, Math.ceil(2 * Math.min(has.wide / (cols * WIDE), has.high / (rows * HIGH))) / 2));
    term.options.fontSize = px;
    // Whole pixels make a letter a little more or less than reckoned.
    for (let one = cell(); !own && px > least && (one.wide * cols > has.wide || one.high * rows > has.high); one = cell()) term.options.fontSize = px = Math.max(least, px - 0.5);
    tellNeed((own ? cell().high : Math.ceil(least * HIGH)) * rows + has.pad, rows);
  };
  const tellNeed = (px: number, rows: number) => {
    px = o.serial ? Math.ceil(px) : 0;
    const good = px && Math.max(px, Math.ceil(asked * HIGH) * rows + Math.ceil(room().pad));
    if (px !== need || good !== wish) o.onNeed((need = px), (wish = good));
  };

  // fill has as many letters of the size picked as the window holds, and no fewer than some.
  const fill = (least?: { cols: number; rows: number }) => {
    term.options.fontSize = own ?? asked;
    const p = fitter.proposeDimensions();
    if (!p || !p.cols || !p.rows) return;
    if (least && (p.cols < least.cols || p.rows < least.rows)) {
      // Smaller ones, until those show, and as many of them as there is room for.
      show(least.cols, least.rows);
      const q = fitter.proposeDimensions();
      size(Math.max(least.cols, q?.cols || 0), Math.max(least.rows, q?.rows || 0));
      return;
    }
    size(Math.max(10, Math.min(500, p.cols)), Math.max(2, Math.min(300, p.rows)));
    tellNeed(least ? Math.ceil(SMALLEST * HIGH) * least.rows + room().pad : 0, least?.rows ?? 0);
  };
  const fit = () => {
    if (!host.isConnected || !host.offsetWidth || !seen) return;
    if (!seen.mine) return show(seen.cols, seen.rows);
    if (!o.serial) fill();
    else if (grid === "fit") fill(LEAST_GRID);
    else show(gridSize(grid).cols, gridSize(grid).rows);
    o.onFont(term.options.fontSize!);
    const now = `${term.cols}x${term.rows}`;
    if (now !== sent) {
      sent = now;
      wire.size(term.cols, term.rows);
    }
  };

  const begin = (url: string, there: () => Promise<There>) => {
    // Whether anything was printed on this console yet.
    let said = false;
    return new Wire(url, there, {
      said: (b, done) => {
        said = true;
        setQuiet(false);
        term.write(b, done);
      },
      live: () => {
        if (!said) setQuiet(true);
        // Once what came before it has been drawn, as that is when the terminal answers.
        term.write("", () => (replay = false));
      },
      anew: () => {
        // Written and not called, so that it comes after what still waits to be drawn.
        term.write("\x1bc" + past);
        replay = true;
        sent = "";
      },
      seen: (s) => {
        const had = seen?.mine;
        seen = s;
        taking = false;
        if (s.mine && !had) sent = "";
        fit();
        o.onSeen(s);
      },
      end: (e) => {
        term.options.cursorBlink = false;
        setQuiet(false);
        o.onEnd(e);
      },
      lost: o.onAway,
      unsent: o.onUnsent,
      told: o.onTold,
    });
  };
  let wire = begin(o.url, o.there);

  const typed = (text: string, raw = false) => {
    if (replay) return;
    // The terminal's own answers to a program are not a person's keys.
    const own = performance.now() - pressed >= 150;
    if (seen?.waiting) {
      // Not kept for later either: nobody expects an order to be carried out minutes after it.
      if (!own) o.onRefused();
      return;
    }
    if (held && text.length === 1) {
      text = control(text);
      held = false;
      letGo?.();
    }
    if (seen?.mine || taking || seen?.typing === "") wire.type(text, raw, own);
    else if (!own) o.onRefused();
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
    if (o.serial && esc && !e.ctrlKey && !e.altKey && !e.metaKey && !e.shiftKey) {
      const k = pressedAs[e.key] ?? (/^F([1-9]|1[0-2])$/.test(e.key) ? (e.key.toLowerCase() as Named) : undefined);
      if (k) {
        e.preventDefault();
        typed(keySends(k, false, true));
        return false;
      }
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
    return { matchBackground: dark ? "#463d24" : "#efdfae", activeMatchBackground: dark ? "#e8c56a" : "#ca9400", matchOverviewRuler: "#888888", activeMatchColorOverviewRuler: "#888888" };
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
      asked = px;
      // One that nobody has said a size of yet is fitted once it is.
      if (seen) fit();
      else term.options.fontSize = px;
    },
    zoom: (by) => {
      own = Math.max(FONT.least, Math.min(FONT.most, Math.round(term.options.fontSize!) + by));
      fit();
      term.focus();
    },
    grid: (g) => {
      grid = g;
      own = undefined;
      fit();
      term.focus();
    },
    esc: (on) => {
      esc = on;
    },
    go: (url, there, line) => {
      wire.stop();
      seen = undefined;
      replay = true;
      sent = "";
      term.options.cursorBlink = true;
      const between = `\r\n\x1b[2m${line}\x1b[0m\r\n`;
      // Once all that the one before printed has been drawn.
      term.write(calm, () => {
        past = textOf(term).trimEnd().replaceAll("\n", "\r\n") + between;
        // Under the last line there is: the cursor may have been left in the middle of a page.
        const b = term.buffer.active;
        let last = term.rows;
        while (last > 1 && !b.getLine(b.baseY + last - 1)?.translateToString(true)) last--;
        term.write(`\x1b[${last};1H${between}`);
        wire = begin(url, there);
      });
      term.focus();
    },
    forget: () => wire.forget(),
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
    key: (k) => send(keySends(k, term.modes.applicationCursorKeysMode, o.serial && esc)),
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

// pressedAs are the keys of a keyboard that firmware set to VT100+ reads in a way of its own.
const pressedAs: Partial<Record<string, Named>> = { Home: "home", End: "end", Insert: "ins", Delete: "del", PageUp: "pgup", PageDown: "pgdn" };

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
