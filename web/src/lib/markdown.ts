// What people write at length, notes and reports, is stored as Markdown in the text it always was: whoever reads it over the
// API, in a spreadsheet or in a ticket reads the words, and a note from before looks as it did. Here it is read into a tree
// (read) and written from one (write). The pages show the tree, the editor turns it into its document and back, and nothing
// of it is ever taken as HTML.
//
// It is the Markdown of GitHub, with a few things its own way, each for notes that were written before without it in mind:
//   - a new line is a new line, and room at the beginning of one stays
//   - lines are code between ``` only, and not by standing four letters to the right
//   - a backslash is one, as in \\server\share, unless a sign that means something follows it, and so is one in C:\data\*.log
//   - one star begins nothing in a word or a path: "SSD*4, RAM*8" and "*.log, *.tmp" stay as they are
//   - a list is made of - and *, as a line with a + is a sum, and at the top one that stands right below words and to the right
//     of them is a part of these
//   - a year is no number of a list, and neither is one with a zero before it: "2027. 1. 3" and "01. Rack" stay as they are
//   - a line of ~~~ with more than one word after it is a line, as people draw one around a title
//   - a line of a table may have more cells than its head, which are then a column without a name

export type Mark = "strong" | "em" | "strike" | "code";
// Some words that look one way; "\n" is a new line in them.
export type Run = { text: string; marks: Mark[]; href?: string };
export const callouts = ["note", "tip", "important", "warning", "caution"] as const;
export type Callout = (typeof callouts)[number];
export type Align = "left" | "center" | "right" | null;
export type Item = { checked: boolean | null; blocks: Block[] };
export type Block =
  | { is: "text"; runs: Run[] }
  // Level 3 is the smallest drawn: those below it, from elsewhere, look like it and stay what they are.
  | { is: "heading"; level: 1 | 2 | 3 | 4 | 5 | 6; runs: Run[] }
  | { is: "quote"; blocks: Block[] }
  | { is: "callout"; kind: Callout; blocks: Block[] }
  | { is: "code"; lang: string; text: string }
  | { is: "list"; ordered: boolean; start: number; items: Item[] }
  | { is: "table"; align: Align[]; head: Run[][]; rows: Run[][][] }
  | { is: "picture"; src: string; alt: string; width: number | null }
  | { is: "rule" };

// Where a link may lead: another site, a mail, a number to call, or a page of this app. Anything else stays words.
export const safeHref = (href: string): boolean => /^(https?:\/\/[^\s<>]+|mailto:[^\s<>]+|tel:[+\d][\d ().-]*|\/(?![/\\])[^\s<>]*)$/i.test(href);

// The pictures that are kept with the app, by their keys, which say how large they are, so that a page leaves the room for one
// before it has come: /pictures/1280x720-k3v9…, and #w50 for one that is shown half as wide as the text. One from elsewhere is
// a link to it.
const picture = /^\/pictures\/((\d{1,5})x(\d{1,5})-[a-z0-9]{16,40})(?:#w(\d{1,2}))?$/;
export const pictureOf = (src: string): { key: string; w: number; h: number } | null => {
  const m = picture.exec(src);
  return m && { key: m[1]!, w: Number(m[2]), h: Number(m[3]) };
};
// mostWide is how many pixels wide one is drawn at the most: as it is, and no higher than most windows.
export const mostWide = ({ w, h }: { w: number; h: number }): number => Math.round(Math.min(w, (560 * w) / h));

// ---------------------------------------------------------------- words

// means tells whether the letter at a place is a sign there, which a backslash before it takes the meaning from: those of words
// anywhere, those of a heading, a list or a quote where a line begins, and the stop of a number there. before is where the
// backslashes begin. Anywhere else a backslash is one, as in C:\.config.
function means(text: string, at: number, before: number, inLink = false): boolean {
  const c = text[at];
  if (c === undefined) return false;
  if (c === "*" || c === "_") return !inName(text, at, before);
  if ("~`[]<".includes(c)) return true;
  if (c === "!") return text[at + 1] === "[";
  if (inLink || !"#>-|.)".includes(c)) return false;
  const line = text.slice(text.lastIndexOf("\n", before - 1) + 1, before);
  return c === "." || c === ")" ? /^ *\d{1,3}$/.test(line) : !line.trim();
}
// inName is whether a star or a line under the letters at a place is a part of a name there, as in rack\_a and in a path of
// Windows, with a letter before the backslashes: a backslash is then one. More than one of them are a sign in any place.
function inName(text: string, at: number, before: number): boolean {
  const c = text[at]!;
  if (!isLetter(text[before - 1]) || text[at + 1] === c || (text[at + 1] === "\\" && text[at + 2] === c)) return false;
  if (c === "_" && isLetter(text[at + 1])) return true;
  let from = before;
  while (from > 0 && from > before - 260 && !/[\s"'(]/.test(text[from - 1]!)) from--;
  return /^(?:[A-Za-z]:\\|\\\\[^\\])/.test(text.slice(from, before));
}
const isLetter = (c: string | undefined): boolean => c !== undefined && /[\p{L}\p{N}]/u.test(c);
const isRoom = (c: string | undefined): boolean => c === undefined || /\s/.test(c);

type Piece =
  | { kind: "text"; text: string }
  | { kind: "code"; text: string }
  | { kind: "link"; href: string; runs: Run[] }
  // A run of signs that may begin or end something.
  | { kind: "sign"; char: string; n: number; whole: number; opens: boolean; closes: boolean };

// The end of an address that stands in the words: no stop, comma or bracket that belongs to the sentence.
function address(text: string, from: number): string | null {
  const m = /^https?:\/\/[^\s<>`\\]+/i.exec(text.slice(from, from + 2000));
  if (!m) return null;
  let url = m[0];
  for (;;) {
    const last = url.at(-1)!;
    if (/[.,;:!?'"*_~\]}|]/.test(last)) url = url.slice(0, -1);
    else if (last === ")" && url.split(")").length > url.split("(").length) url = url.slice(0, -1);
    // Words in Korean go on right after an address, and are none of it.
    else break;
  }
  const korean = url.search(/[\u3131-\u318e\uac00-\ud7a3]/);
  if (korean > 0) url = url.slice(0, korean);
  return /^https?:\/\/[^/]/i.test(url) ? url : null;
}

// The ] that belongs to the [ at from, past what stands in code and past signs that a backslash took the meaning from.
function closing(text: string, from: number): number {
  let depth = 0;
  for (let i = from; i < text.length; i++) {
    const c = text[i];
    if (c === "\\" && "\\[]`".includes(text[i + 1] ?? " ")) i++;
    else if (c === "`") {
      const end = codeEnd(text, i);
      if (end) i = end.to - 1;
    } else if (c === "[") depth++;
    else if (c === "]" && --depth === 0) return i;
  }
  return -1;
}

// The code that begins with the backticks at from: as many of them end it, on the same line.
function codeEnd(text: string, from: number): { text: string; to: number } | null {
  const n = /^`+/.exec(text.slice(from))![0].length;
  const ticks = /`+|\n/g;
  ticks.lastIndex = from + n;
  for (let m = ticks.exec(text); m; m = ticks.exec(text)) {
    if (m[0] === "\n") return null;
    if (m[0].length !== n) continue;
    let inner = text.slice(from + n, m.index);
    // One room on each side is there to keep a backtick inside from those around it.
    if (inner.length > 2 && inner.startsWith(" ") && inner.endsWith(" ") && inner.trim()) inner = inner.slice(1, -1);
    return inner ? { text: inner, to: m.index + n } : null;
  }
  return null;
}

// The address in brackets after the words of a link, at from: (https://…) or (<…>), and what it is called, which goes.
function target(text: string, from: number): { href: string; to: number } | null {
  if (text[from] !== "(") return null;
  let i = from + 1;
  let href = "";
  if (text[i] === "<") {
    const end = text.indexOf(">", i);
    if (end < 0) return null;
    href = text.slice(i + 1, end);
    i = end + 1;
  } else {
    let depth = 0;
    for (; i < text.length && !/\s/.test(text[i]!); i++) {
      if (text[i] === "(") depth++;
      else if (text[i] === ")" && depth-- === 0) break;
      href += text[i];
    }
  }
  const rest = /^(?:[ \t]+(?:"[^"\n]*"|'[^'\n]*'))?[ \t]*\)/.exec(text.slice(i));
  return rest ? { href, to: i + rest[0].length } : null;
}

function pieces(text: string, inLink: boolean): Piece[] {
  const out: Piece[] = [];
  let words = "";
  // Where backslashes end that were written twice, for a sign behind them to have its meaning.
  let free = -1;
  const flush = () => {
    if (words) out.push({ kind: "text", text: words });
    words = "";
  };
  for (let i = 0; i < text.length; ) {
    const c = text[i]!;
    if (c === "\\") {
      // Backslashes are themselves. Right before a sign two of them are one, and one that is left takes its meaning.
      const n = /^\\+/.exec(text.slice(i))![0].length;
      if (!means(text, i + n, i, inLink)) {
        words += "\\".repeat(n);
        i += n;
        continue;
      }
      words += "\\".repeat(Math.floor(n / 2));
      i += n;
      if (n % 2) words += text[i++];
      else free = i;
      continue;
    }
    if (c === "`") {
      const code = codeEnd(text, i);
      if (code) {
        flush();
        out.push({ kind: "code", text: code.text });
        i = code.to;
      } else {
        const n = /^`+/.exec(text.slice(i))![0].length;
        words += text.slice(i, i + n);
        i += n;
      }
      continue;
    }
    if (!inLink && (c === "[" || (c === "!" && text[i + 1] === "["))) {
      const at = c === "!" ? i + 1 : i;
      const end = closing(text, at);
      const to = end < 0 ? null : target(text, end + 1);
      if (to && safeHref(to.href) && end > at + 1) {
        flush();
        // The ] is a sign for a backslash before it too.
        out.push({ kind: "link", href: to.href, runs: words_(text.slice(at + 1, end).replace(/\\+$/, (s) => s.slice(s.length / 2)), true) });
        i = to.to;
        continue;
      }
    }
    if (!inLink && c === "<") {
      const m = /^<((?:https?:\/\/|mailto:)[^\s<>]+)>/i.exec(text.slice(i));
      if (m) {
        flush();
        out.push({ kind: "link", href: m[1]!, runs: [{ text: m[1]!, marks: [] }] });
        i += m[0].length;
        continue;
      }
    }
    if (!inLink && (c === "h" || c === "H") && !isLetter(text[i - 1])) {
      const url = address(text, i);
      if (url) {
        flush();
        out.push({ kind: "link", href: url, runs: [{ text: url, marks: [] }] });
        i += url.length;
        continue;
      }
    }
    if (c === "*" || c === "_" || c === "~") {
      const n = new RegExp(`^\\${c}+`).exec(text.slice(i))![0].length;
      const [before, after] = [text[i - 1], text[i + n]];
      let opens = !isRoom(after);
      let closes = !isRoom(before);
      // Inside a name, as in rack_a_2, a line under the letters is a part of it.
      if (c === "_") [opens, closes] = [opens && !isLetter(before), closes && !isLetter(after)];
      // A single star in a word is one of a sum or a name, and so is one before or behind a part of a path.
      if (c === "*" && n === 1) opens = opens && !isLetter(before) && !"/.".includes(before ?? " ") && !"/.,".includes(after ?? " ");
      if (n === 1 && before === "\\" && free !== i) opens = false;
      if ((c === "~" && n !== 2) || (!opens && !closes)) {
        words += text.slice(i, i + n);
      } else {
        flush();
        out.push({ kind: "sign", char: c, n, whole: n, opens, closes });
      }
      i += n;
      continue;
    }
    words += c;
    i++;
  }
  flush();
  return out;
}

// pair finds which signs belong together, as CommonMark does it, and says of each piece what it is inside of.
function pair(list: Piece[]): { piece: Piece; marks: Mark[] }[] {
  type Node = { piece: Piece; marks: Mark[] };
  const nodes: Node[] = list.map((piece) => ({ piece, marks: [] }));
  for (let i = 0; i < nodes.length; i++) {
    const end = nodes[i]!.piece;
    if (end.kind !== "sign" || !end.closes) continue;
    for (let j = i - 1; j >= 0 && end.n > 0; j--) {
      const start = nodes[j]!.piece;
      if (start.kind !== "sign" || start.char !== end.char || !start.opens || start.n === 0) continue;
      // Where one could be both, a sum of three is two that only stand beside each other: **a*b**.
      if ((start.closes || end.opens) && (start.whole + end.whole) % 3 === 0 && (start.whole % 3 || end.whole % 3)) continue;
      const two = end.char === "~" || (start.n >= 2 && end.n >= 2);
      const mark: Mark = end.char === "~" ? "strike" : two ? "strong" : "em";
      for (let k = j + 1; k < i; k++) {
        const between = nodes[k]!;
        if (!between.marks.includes(mark)) between.marks.push(mark);
        // What was begun inside and did not end there does not end outside.
        if (between.piece.kind === "sign") between.piece = { kind: "text", text: between.piece.char.repeat(between.piece.n) };
      }
      start.n -= two ? 2 : 1;
      end.n -= two ? 2 : 1;
      // There may be more of both, as in ***both***: the same two are looked at again.
      if (start.n > 0) j++;
    }
  }
  return nodes;
}

const order: Mark[] = ["strong", "em", "strike", "code"];
const sorted = (marks: Mark[]): Mark[] => order.filter((m) => marks.includes(m));
const same = (a: Run, b: Run): boolean => a.href === b.href && a.marks.length === b.marks.length && a.marks.every((m) => b.marks.includes(m));

// joined puts together what looks the same, so that there is one way to say it.
export function joined(runs: Run[]): Run[] {
  const out: Run[] = [];
  for (const r of runs) {
    if (!r.text) continue;
    const last = out.at(-1);
    if (last && same(last, r)) last.text += r.text;
    else out.push({ text: r.text, marks: sorted(r.marks), ...(r.href !== undefined && { href: r.href }) });
  }
  return out;
}

function words_(text: string, inLink: boolean): Run[] {
  const out: Run[] = [];
  for (const { piece: p, marks } of pair(pieces(text, inLink))) {
    if (p.kind === "text") out.push({ text: p.text, marks });
    else if (p.kind === "code") out.push({ text: p.text, marks: [...marks, "code"] });
    else if (p.kind === "sign") out.push({ text: p.char.repeat(p.n), marks });
    else for (const r of p.runs) out.push({ text: r.text, marks: [...new Set([...marks, ...r.marks])], href: p.href });
  }
  return joined(out);
}

// readWords reads one piece of text without any blocks.
export const readWords = (text: string): Run[] => words_(text, false);

// ---------------------------------------------------------------- blocks

// What else stands after the language, as the name of a file, stays with it.
const fence = /^ {0,3}(?:(`{3,}) *([^`]*?)|(~{3,}) *([\w+#.-]*)) *$/;
const heading = /^ {0,3}(#{1,6}) +(\S.*)$/;
const rule = /^ {0,3}(?:-{3,}|\*{3,}|_{3,}) *$/;
const quote = /^ {0,3}>/;
// A number of up to three digits: a year before a date is none of a list.
const item = /^( *)([-*]|(\d|[1-9]\d{1,2})[.)])( +)(?=\S)/;
const between = /^ {0,3}\|? *:?-+:? *(?:\| *:?-+:? *)*\|? *$/;
const alone = /^ {0,3}!\[([^\]\n]*)\]\((\/pictures\/\d{1,5}x\d{1,5}-[a-z0-9]{16,40}(?:#w\d{1,2})?)\) *$/;
const callout = /^ *\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\] *$/i;
const box = /^\[([ xX])\](?: +|$)/;

// The cells of a line of a table: between its bars, which one with a backslash before it and one in code are not.
function cells(line: string): string[] {
  const text = line.trim().replace(/^\|/, "");
  const out: string[] = [];
  let cell = "";
  for (let i = 0; i < text.length; i++) {
    const c = text[i]!;
    if (c === "\\" && text[i + 1] === "|") (cell += "|"), i++;
    else if (c === "|") (out.push(cell.trim()), (cell = ""));
    else cell += c;
  }
  if (cell.trim()) out.push(cell.trim());
  return out;
}
const isTable = (lines: string[], i: number): boolean => {
  const [head, line] = [lines[i]!, lines[i + 1]];
  return line !== undefined && head.includes("|") && line.includes("-") && line.includes("|") && between.test(line) && cells(head).length === cells(line).length;
};
// A new line in a cell is written <br>, as GitHub reads it. One with a backslash before it is these letters.
const cellWords = (text: string): Run[] => readWords(text.replace(/(\\*)<br ?\/?>/gi, (all, s: string) => (s.length % 2 ? all : s.slice(s.length / 2) + "\n")));

// Whether a line begins something else, and so ends the words before it. At the top of a text a list does only from the edge:
// what people put to the right below a line of theirs is a part of it.
const begins = (lines: string[], i: number, top: boolean): boolean => {
  const line = lines[i]!;
  if (fence.test(line) || heading.test(line) || rule.test(line) || quote.test(line) || alone.test(line) || isTable(lines, i)) return true;
  const m = item.exec(line);
  return !!m && m[1]!.length < (top ? 1 : 4) && (m[3] === undefined || m[3] === "1");
};

const roomOf = (line: string): number => /^ */.exec(line)![0].length;

// Nobody writes lists in lists deeper than this: signs that go on beyond it are words.
const deepest = 8;

function blocksOf(lines: string[], deep: number): Block[] {
  const top = deep === 0;
  const out: Block[] = [];
  let empty = 0;
  let i = 0;
  const put = (b: Block) => {
    // One empty line stands between two blocks. More of them are room that somebody left there, and it stays.
    if (top && out.length > 0) for (let k = 1; k < empty; k++) out.push({ is: "text", runs: [] });
    empty = 0;
    out.push(b);
  };
  while (i < lines.length) {
    const line = lines[i]!;
    if (!line.trim()) {
      empty++;
      i++;
      continue;
    }
    let m = fence.exec(line);
    if (m) {
      const ticks = m[1] ?? m[3]!;
      const lang = m[2] ?? m[4]!;
      const room = roomOf(line);
      const end = new RegExp(`^ {0,3}\\${ticks[0]}{${ticks.length},} *$`);
      const text: string[] = [];
      for (i++; i < lines.length && !end.test(lines[i]!); i++) text.push(lines[i]!.slice(Math.min(room, roomOf(lines[i]!))));
      i++;
      put({ is: "code", lang: lang.includes(" ") ? lang : lang.toLowerCase(), text: text.join("\n") });
      continue;
    }
    m = heading.exec(line);
    if (m) {
      put({ is: "heading", level: m[1]!.length as 1 | 2 | 3 | 4 | 5 | 6, runs: readWords(m[2]!.trim()) });
      i++;
      continue;
    }
    if (rule.test(line)) {
      put({ is: "rule" });
      i++;
      continue;
    }
    m = alone.exec(line);
    if (m) {
      const width = Number(picture.exec(m[2]!)?.[4] ?? 0);
      put({ is: "picture", src: m[2]!.split("#")[0]!, alt: m[1]!, width: width >= 10 ? width : null });
      i++;
      continue;
    }
    if (quote.test(line) && deep < deepest) {
      const inner: string[] = [];
      for (; i < lines.length && quote.test(lines[i]!); i++) inner.push(lines[i]!.replace(/^ {0,3}> ?/, ""));
      const kind = callout.exec(inner[0]!)?.[1]?.toLowerCase() as Callout | undefined;
      const blocks = blocksOf(kind ? inner.slice(1) : inner, deep + 1);
      put(kind ? { is: "callout", kind, blocks } : { is: "quote", blocks });
      continue;
    }
    if (isTable(lines, i)) {
      const head = cells(line).map(cellWords);
      const align = cells(lines[i + 1]!).map((c): Align => (c.startsWith(":") ? (c.endsWith(":") ? "center" : "left") : c.endsWith(":") ? "right" : null));
      const rows: Run[][][] = [];
      for (i += 2; i < lines.length && lines[i]!.trim() && lines[i]!.includes("|"); i++) {
        rows.push(cells(lines[i]!).map(cellWords));
      }
      const wide = Math.max(head.length, ...rows.map((r) => r.length));
      for (const row of [head, ...rows]) while (row.length < wide) row.push([]);
      while (align.length < wide) align.push(null);
      put({ is: "table", align, head, rows });
      continue;
    }
    m = item.exec(line);
    if (m && m[1]!.length < 4 && deep < deepest) {
      const list: Block = { is: "list", ordered: m[3] !== undefined, start: Number(m[3] ?? 1), items: [] };
      put(list);
      const room = m[1]!.length;
      let number = list.start - 1;
      while (i < lines.length) {
        const n = item.exec(lines[i]!);
        if (!n || n[1]!.length !== room || (n[3] !== undefined) !== list.ordered || rule.test(lines[i]!)) break;
        // The next of a list has the next number, or each of them is a 1. Two days under each other are two of their own.
        if (list.ordered && list.items.length > 0 && Number(n[3]) !== number + 1 && !(number === 1 && n[3] === "1")) break;
        number = Number(n[3] ?? 1);
        // What belongs to an item stands below its words, or at least two to the right of its sign.
        const at = n[0].length - (n[4]!.length > 4 ? n[4]!.length - 1 : 0);
        const inner = [lines[i]!.slice(at)];
        i++;
        for (let gap = 0; i < lines.length; i++) {
          const l = lines[i]!;
          if (!l.trim()) {
            gap++;
            continue;
          }
          const r = roomOf(l);
          if (r < room + 2 || (gap === 0 && r < at && !item.test(l))) {
            i -= gap;
            break;
          }
          for (; gap > 0; gap--) inner.push("");
          inner.push(l.slice(Math.min(r, at)));
        }
        const mark = box.exec(inner[0]!);
        if (mark) inner[0] = inner[0]!.slice(mark[0].length);
        const blocks = blocksOf(inner, deep + 1);
        list.items.push({ checked: mark ? mark[1] !== " " : null, blocks: blocks.length ? blocks : [{ is: "text", runs: [] }] });
        // An empty line between two items says nothing; two of them end the list.
        let k = i;
        while (k < lines.length && !lines[k]!.trim()) k++;
        if (k - i === 1) i = k;
      }
      continue;
    }
    const text = [line.trimEnd()];
    for (i++; i < lines.length && lines[i]!.trim() && !begins(lines, i, top); i++) text.push(lines[i]!.trimEnd());
    put({ is: "text", runs: readWords(text.join("\n")) });
  }
  return out;
}

// read makes the tree of a text.
export function read(text: string): Block[] {
  return blocksOf(spaced(text.replace(/\r\n?/g, "\n").split("\n")), 0);
}

// spaced has each tab at the beginning of a line as the four letters that it is as wide as. Those of code are its own, but for
// what puts a whole piece of code to the right.
function spaced(lines: string[]): string[] {
  let code: { end: RegExp; room: number } | null = null;
  return lines.map((l) => {
    const line = l.replace(/^[ \t]+/, (room) => room.replaceAll("\t", "    "));
    if (code && !code.end.test(line) && !(code.room > 0 && line.trim() && roomOf(line) === 0 && !line.startsWith(">"))) {
      let out = l;
      for (let r = roomOf(out); r < code.room && out[r] === "\t"; r = roomOf(out)) out = " ".repeat(r + 4) + out.slice(r + 1);
      return out;
    }
    const begun = code ? null : /^((?:[ >]|[-*] |\d{1,3}[.)] )*)(`{3,}|~{3,}) *[^`]*$/.exec(line);
    code = begun && fence.test(line.slice(begun[1]!.length)) ? { end: new RegExp(`^[ >]*\\${begun[2]![0]}{${begun[2]!.length},} *$`), room: begun[1]!.length } : null;
    return line;
  });
}

// ---------------------------------------------------------------- writing

const all = /[*_~`[\]<]/;
const none = /[^\s\S]/;

// A backslash of the words right before a sign is written twice, or it would take its meaning away.
function doubled(out: string, next: string): string {
  const n = /\\*$/.exec(out)![0].length;
  return n && means(out + next, out.length, out.length - n) ? out + "\\".repeat(n) : out;
}

// literal puts words behind what is written already, with a backslash before those signs that are to mean nothing.
function literal(out: string, text: string, which: RegExp): string {
  // Only after a backslash does it matter what comes next: without one the words go in as they are.
  if (which === none && !text.includes("\\") && !out.endsWith("\\")) return out + text;
  for (let i = 0; i < text.length; i++) {
    const c = text[i]!;
    // What follows counts only as it will be written: a [ that gets its own backslash makes no picture of a ! before it.
    const next = text[i + 1] ?? "";
    const then = which.test(next) ? "\\" + next : text.slice(i + 1, i + 3);
    // A star in a name needs no backslash, and would show it.
    const back = /\\*$/.exec(out)![0].length;
    const sign = which.test(c) && ((c !== "*" && c !== "_") || !inName(out + c + then, out.length, out.length - back));
    if (c !== "\\") out = doubled(out, c + then);
    out += sign ? "\\" + c : c;
  }
  return out;
}

// linked makes a link of each address in plain words, as it is one once it is read.
function linked(runs: Run[]): Run[] {
  return runs.flatMap((r) => {
    if (r.href !== undefined || r.marks.includes("code") || !/https?:/i.test(r.text)) return [r];
    const out: Run[] = [];
    let from = 0;
    for (const m of r.text.matchAll(/https?:/gi)) {
      const url = m.index >= from && !isLetter(r.text[m.index - 1]) ? address(r.text, m.index) : null;
      if (!url) continue;
      out.push({ text: r.text.slice(from, m.index), marks: r.marks }, { text: url, marks: r.marks, href: url });
      from = m.index + url.length;
    }
    return [...out, { text: r.text.slice(from), marks: r.marks }];
  });
}

// Room at the edge of something bold is none of it: "** a**" would be stars.
function tidied(words: Run[]): Run[] {
  const runs = linked(joined(words));
  const out: Run[] = [];
  for (const r of runs) {
    if (r.marks.length === 0 || r.marks.includes("code")) {
      out.push(r);
      continue;
    }
    const [, before, text, after] = /^(\s*)([\s\S]*?)(\s*)$/.exec(r.text)!;
    const plain = { marks: [] as Mark[], ...(r.href !== undefined && { href: r.href }) };
    if (!text) {
      // Nothing but room between two that look the same belongs to both.
      out.push({ text: r.text, ...plain });
      continue;
    }
    out.push({ text: before!, ...plain }, { text, marks: r.marks, ...(r.href !== undefined && { href: r.href }) }, { text: after!, ...plain });
  }
  return joined(out);
}

const ends: Record<Exclude<Mark, "code">, string> = { strong: "**", em: "*", strike: "~~" };

function code(text: string): string {
  const longest = Math.max(0, ...[...text.matchAll(/`+/g)].map((m) => m[0].length));
  const ticks = "`".repeat(longest + 1);
  const room = text.startsWith("`") || text.endsWith("`") || (text.length > 2 && text.startsWith(" ") && text.endsWith(" ") && text.trim()) ? " " : "";
  return ticks + room + text + room + ticks;
}

// inline writes runs behind what is written already: what stays bold over several of them is written once around all, and around
// a link too. Inside of a link only what not all of it has is written.
function inline(runs: Run[], which: RegExp, under: boolean, out = "", inLink = false): string {
  // A link is one part, with the marks that all of its words have.
  const parts: { marks: Mark[]; runs: Run[] }[] = [];
  for (const r of runs) {
    const last = parts.at(-1);
    if (!inLink && r.href !== undefined && last?.runs[0]!.href === r.href) {
      last.runs.push(r);
      last.marks = last.marks.filter((m) => r.marks.includes(m));
    } else parts.push({ marks: r.marks.filter((m) => m !== "code"), runs: [r] });
  }
  const open: Mark[] = [];
  const sign = (m: Mark) => {
    const s = m === "em" && under ? "_" : ends[m as Exclude<Mark, "code">];
    out = doubled(out, s) + s;
  };
  const close = (to: number) => {
    while (open.length > to) sign(open.pop()!);
  };
  parts.forEach((p, i) => {
    const keep = open.findIndex((m) => !p.marks.includes(m));
    if (keep >= 0) close(keep);
    // What goes on longest is begun first, so that it ends last.
    const lasts = (m: Mark) => {
      let k = i;
      while (k < parts.length && parts[k]!.marks.includes(m)) k++;
      return k;
    };
    for (const m of p.marks.filter((x) => !open.includes(x)).sort((a, b) => lasts(b) - lasts(a))) {
      open.push(m);
      sign(m);
    }
    const r = p.runs[0]!;
    const href = inLink ? undefined : r.href;
    if (href === undefined) out = r.marks.includes("code") ? doubled(out, "`") + code(r.text) : literal(out, r.text, which);
    else if (p.runs.length === 1 && r.text === href && !r.marks.includes("code") && /^https?:/i.test(href)) out = which === none ? out + href : doubled(out, "<") + `<${href}>`;
    else {
      // A ! right before it would make a picture of it.
      if (out.endsWith("!")) out = doubled(out.slice(0, -1), "![") + "\\!";
      const own = p.runs.map((x) => ({ text: x.text, marks: x.marks.filter((m) => !p.marks.includes(m)) }));
      out = inline(own, which === none ? /[[\]]/ : which, under, doubled(out, "[") + "[", true);
      out = doubled(out, "]") + `](${/[()]/.test(href) ? `<${href}>` : href})`;
    }
  });
  close(0);
  return out;
}

const equal = (a: unknown, b: unknown): boolean => JSON.stringify(a) === JSON.stringify(b);

// plainer takes marks away one kind after the other, for words that no signs can say: an em that ends in the middle of a bold
// word beside another. The words themselves are never changed.
const plainer = (runs: Run[], without: Mark[]): Run[] => joined(runs.map((r) => ({ ...r, marks: r.marks.filter((m) => !without.includes(m)) })));

// whole has what leans from the middle of a word on lean from the beginning of it: a star in a word begins nothing.
function whole(runs: Run[]): Run[] {
  const out: Run[] = [];
  for (const r of runs) {
    const last = out.at(-1);
    const tail = last && r.marks.includes("em") && !last.marks.includes("em") && !last.marks.includes("code") && isLetter(r.text[0]) ? /[\p{L}\p{N}]+$/u.exec(last.text)?.[0] : undefined;
    if (last && tail) {
      last.text = last.text.slice(0, -tail.length);
      out.push({ ...last, text: tail, marks: [...last.marks, "em"] });
    }
    out.push({ ...r });
  }
  return joined(out);
}

// writeWords writes runs with as few signs as say the same: first as they are, then with a backslash before each that would
// mean something. reads tells what a text would be read as, which is not the same in a cell and in a paragraph.
function writeWords(runs: Run[], reads: (text: string) => Run[] | null = readWords): string {
  const tidy = tidied(joined(runs));
  const fewer = ([["em"], ["em", "strike"], ["em", "strike", "strong"], ["em", "strike", "strong", "code"]] as Mark[][]).map((without) => plainer(tidy, without));
  for (const runs of [tidy, whole(tidy), ...fewer]) {
    const want = tidied(runs);
    for (const which of [none, all])
      for (const under of [false, true]) {
        const text = inline(want, which, under);
        if (equal(reads(text), want)) return text;
      }
  }
  // What is left are words that stand where a block would begin; the callers put a backslash there.
  return inline(plainer(tidy, order), all, false);
}

// The sign at the beginning of a line that would make it something else, with a backslash before it.
const guarded = (line: string): string => {
  const m = /^( *)(\d{1,3}(?=[.)])|)(.*)$/s.exec(line)!;
  return m[3] && /^[*_~`[#>\-|.)!]/.test(m[3]) ? m[1]! + m[2]! + "\\" + m[3] : line;
};

// trimmed takes the room away from both ends, or only the empty lines before the first words. Code keeps its own.
function trimmed(runs: Run[], start = /^\s+/): Run[] {
  const out = joined(runs);
  for (let r = out[0]; r && !r.marks.includes("code"); r = out[0]) {
    r.text = r.text.replace(start, "");
    if (r.text) break;
    out.shift();
  }
  for (let r = out.at(-1); r && !r.marks.includes("code"); r = out.at(-1)) {
    r.text = r.text.trimEnd();
    if (r.text) break;
    out.pop();
  }
  return out;
}

// Words as a paragraph: read back they are one again, and not a list or a heading. first is at the beginning of an item or a
// quote; flush is where room before the first words would make them a part of the list above; top is for one that stands in
// nothing else.
function paragraph(runs: Run[], first: boolean, flush: boolean, top: boolean): string {
  const lines_ = joined(runs).map((r) => ({ ...r, text: r.text.replace(/[ \t]+(?=\n)/g, "").replace(/\n(?=\n)/g, "") }));
  const clean = trimmed(tidied(lines_), first || flush ? /^\s+/ : /^\n+/);
  if (clean.length === 0) return "";
  const text = writeWords(clean);
  const fine = (s: string) => {
    const [one, more] = blocksOf(s.split("\n"), top ? 0 : 1);
    const line = s.split("\n")[0]!;
    // At the beginning of an item or a quote a box or a name in brackets would be read as one.
    return !more && one?.is === "text" && equal(one.runs, readWords(text)) && !(first && (box.test(line) || callout.test(line)));
  };
  if (fine(text)) return text;
  const lines = text.split("\n");
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i]!;
    if (top && i > 0 && roomOf(line) > 0 && item.test(line)) continue;
    const one = blocksOf([line], 1)[0];
    if ((one && one.is !== "text") || (i === 0 && first && (box.test(line) || callout.test(line))) || (i > 0 && isTable(lines, i - 1))) lines[i] = guarded(line);
  }
  return lines.join("\n");
}

const indent = (text: string, by: string): string => text.split("\n").map((l, i) => (i > 0 && l ? by + l : l)).join("\n");

function cell(runs: Run[]): string {
  const back = (s: string) => {
    const c = cells(`| ${s} | x |`);
    return c.length === 2 ? cellWords(c[0]!) : null;
  };
  // A bar inside gets its backslash before anything else is looked at, as the line is cut at the bars first.
  const say = (s: string) => s.replaceAll("|", "\\|").replace(/(\\*)\n/g, "$1$1<br>");
  return say(writeWords(trimmed(runs), (s) => back(say(s))));
}

function blockText(b: Block, first: boolean, flush: boolean, top: boolean): string {
  switch (b.is) {
    case "text":
      return paragraph(b.runs, first, flush, top);
    case "heading": {
      const runs = joined(b.runs.map((r) => ({ ...r, text: r.text.replace(/\s*\n\s*/g, " ") })));
      const text = writeWords(runs).trim();
      return text ? "#".repeat(b.level) + " " + text : "";
    }
    case "rule":
      return "---";
    case "code": {
      const longest = Math.max(2, ...[...b.text.matchAll(/^ *(`+)/gm)].map((m) => m[1]!.length));
      const ticks = "`".repeat(longest + 1);
      return `${ticks}${b.lang}\n${b.text}${b.text ? "\n" : ""}${ticks}`;
    }
    case "picture":
      return `![${b.alt.replace(/[[\]\n]/g, " ").trim()}](${b.src}${b.width ? `#w${b.width}` : ""})`;
    case "quote":
    case "callout": {
      const text = write_(b.blocks, false);
      const lines = text ? text.split("\n") : [];
      if (b.is === "callout") lines.unshift(`[!${b.kind.toUpperCase()}]`);
      return (lines.length ? lines : [""]).map((l) => (l ? `> ${l}` : ">")).join("\n");
    }
    case "list":
      return b.items
        .map((it, i) => {
          const sign = b.ordered ? `${b.start + i}. ` : "- ";
          const text = write_(it.blocks, false, it.checked === null);
          const words = it.checked === null ? text : `[${it.checked ? "x" : " "}] ${text}`;
          // An item that says nothing yet has no words after its sign, where it would be read as words itself.
          return words.trim() ? sign + indent(words, " ".repeat(sign.length)) : "";
        })
        .filter(Boolean)
        .join("\n");
    case "table": {
      const line = (row: string[]) => `| ${row.join(" | ")} |`;
      const marks = b.head.map((_, i) => ({ left: ":---", center: ":---:", right: "---:", none: "---" })[b.align[i] ?? "none"]);
      return [line(b.head.map(cell)), line(marks), ...b.rows.map((r) => line(b.head.map((_, i) => cell(r[i] ?? []))))].join("\n");
    }
  }
}

function write_(blocks: Block[], top: boolean, boxed = true): string {
  let out = "";
  let gap = 0;
  let last: Block | undefined;
  blocks.forEach((b) => {
    const text = blockText(b, !top && !last && boxed, !top || last?.is === "list", top);
    if (!text) {
      // Room that somebody left between two blocks is kept at the top, and nowhere else.
      if (b.is === "text" && last) gap++;
      return;
    }
    if (last) {
      // A list goes right below the words it belongs to, in an item.
      const tight = !top && last.is === "text" && b.is === "list" && (!b.ordered || b.start === 1);
      out += tight ? "\n" : "\n\n" + (top ? "\n".repeat(gap) : "");
    }
    gap = 0;
    out += text;
    last = b;
  });
  return out;
}

// write makes the text of a tree.
export const write = (blocks: Block[]): string => write_(blocks, true);

// ---------------------------------------------------------------- in one line

const plainRuns = (runs: Run[]): string => runs.map((r) => r.text).join("").replace(/\s*\n\s*/g, " ");

// wordsOf are the lines of a text without any signs.
function wordsOf(text: string): string[] {
  const out: string[] = [];
  const go = (blocks: Block[]) => {
    for (const b of blocks) {
      if (b.is === "text" || b.is === "heading") out.push(plainRuns(b.runs));
      else if (b.is === "code") out.push(b.text.replace(/\s+/g, " "));
      else if (b.is === "quote" || b.is === "callout") go(b.blocks);
      else if (b.is === "list") for (const i of b.items) go(i.blocks);
      else if (b.is === "table") for (const r of [b.head, ...b.rows]) out.push(r.map(plainRuns).filter(Boolean).join(", "));
      else if (b.is === "picture" && b.alt) out.push(b.alt);
    }
  };
  go(read(text));
  return out.filter((s) => s.trim());
}

// plain is what a text says in one line without any signs, for a list, a title and a search.
export function plain(text: string | null | undefined, most = 400): string {
  if (!text) return "";
  const line = wordsOf(text.length > most * 8 ? text.slice(0, most * 8) : text).join(" ").replace(/\s+/g, " ").trim();
  return line.length > most ? line.slice(0, most - 1).trimEnd() + "…" : line;
}

// firstLine is what a text begins with, in words alone: for a title, and for a row that has one line.
export const firstLine = (text: string): string => text.split("\n").reduce((first, l) => first || plain(l), "");

// ticked is a text with the box of this number, in the order they stand in, ticked or not as it was not before. Nothing else of
// the text is written anew: whoever ticks a box changes one letter of it.
export function ticked(text: string, n: number): string {
  // All that could be a box, as some are words or code. Each has a number, and the text is read once for each digit of these,
  // with a tick in those that have the digit: so the box says itself which one it is.
  const spots = [...text.matchAll(/\[[ xX]\](?=\s|$)/g)].map((m) => m.index + 1);
  const letters = text.split("");
  let nr = 0;
  for (let digit = 1; digit <= spots.length; digit *= 2) {
    spots.forEach((at, k) => (letters[at] = (k + 1) & digit ? "x" : " "));
    if (boxes(read(letters.join("")))[n]) nr += digit;
  }
  const at = spots[nr - 1];
  return at === undefined ? text : text.slice(0, at) + (text[at] === " " ? "x" : " ") + text.slice(at + 1);
}

// The boxes of a text in their order, for a list that is ticked where it is read: how many, and how many are done.
export function boxes(blocks: Block[]): boolean[] {
  return blocks.flatMap((b) => (b.is === "list" ? b.items.flatMap((i) => [...(i.checked === null ? [] : [i.checked]), ...boxes(i.blocks)]) : b.is === "quote" || b.is === "callout" ? boxes(b.blocks) : []));
}
