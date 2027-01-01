// The colours of what is typed into a terminal, or read by a machine: which word is the program, which are its options, what is
// a value, and what one has to put something of one's own in place of. Enough of the shell, of JSON, of YAML and of a line of
// HTTP for the commands that this app gives, and nothing that it is not sure of has a colour.
export type Kind = "" | "prog" | "sub" | "flag" | "str" | "var" | "url" | "op" | "note" | "own" | "key" | "num";
export type Token = { text: string; kind: Kind };

// Programs whose next word says what they are to do.
const verbs = new Set(["dcimsum", "docker", "compose", "helm", "kubectl", "systemctl", "journalctl", "git", "claude", "gh", "npm", "apt", "apt-get", "dnf"]);
// Words that are followed by another command.
const before = new Set(["sudo", "exec", "env", "time", "nohup"]);

const put = (out: Token[], text: string, kind: Kind) => {
  if (!text) return;
  const last = out.at(-1);
  if (last && last.kind === kind) last.text += text;
  else out.push({ text, kind });
};

// valueOf colours what stands for something: an address, a place for one's own, a variable, or words in quotes.
function value(out: Token[], text: string, plain: Kind) {
  for (const part of text.split(/(<[\p{L}\w .:/-]+>|\$\{[^}]*\}|\$\([^)]*\)|\$\w+|https?:\/\/[^\s"'<>]+)/u)) {
    if (!part) continue;
    put(out, part, /^<.*>$/.test(part) ? "own" : part.startsWith("$") ? "var" : /^https?:/.test(part) ? "url" : plain);
  }
}

export function shell(text: string): Token[] {
  const out: Token[] = [];
  // What the next word is: a command, the word that says what it is to do, or any other.
  let next: "command" | "verb" | "word" = "command";
  // Words in quotes, a comment, what goes between two commands, room, and any other word with what it holds in quotes.
  const parts = text.matchAll(/(\s+)|(#[^\n]*)|(\\(?=\n|$)|&&|\|\||[|;&]|\d?>>?|<(?=\s))|((?:"[^"]*"|'[^']*'|\$\([^)]*\)|\$\{[^}]*\}|<[\p{L}\w .:/-]+>|\\.|[^\s|;&"'])+|.)/gsu);
  let begins = true;
  for (const m of parts) {
    const [all, room, note, op] = m;
    if (room) {
      put(out, room, "");
      // A new line is a new command, unless the last one goes on.
      if (room.includes("\n") && out.at(-2)?.text !== "\\" && !out.at(-2)?.text.endsWith("\\")) next = "command";
      begins = true;
    } else if (note && begins) {
      put(out, note, "note");
    } else if (op) {
      put(out, op, "op");
      if (op !== "\\" && !/[<>]/.test(op)) next = "command";
      begins = true;
    } else {
      begins = false;
      const word = all;
      const set = /^(\w+)=(.*)$/s.exec(word);
      if (next === "command" && set) {
        put(out, set[1]!, "var");
        put(out, "=", "op");
        value(out, set[2]!, "str");
      } else if (next === "command") {
        put(out, word, "prog");
        const name = word.split("/").at(-1)!;
        next = before.has(name) ? "command" : verbs.has(name) ? "verb" : "word";
      } else if (/^--?[\w-]/.test(word)) {
        const cut = word.indexOf("=");
        put(out, cut < 0 ? word : word.slice(0, cut), "flag");
        if (cut >= 0) {
          put(out, "=", "op");
          value(out, word.slice(cut + 1), "str");
        }
        // What comes after an option may be of that: a name that is given is no word of the program.
        next = "word";
      } else if (/^["']/.test(word)) {
        value(out, word, "str");
      } else if (next === "verb" && /^[a-z][\w-]*$/.test(word)) {
        put(out, word, "sub");
      } else {
        next = next === "verb" ? "word" : next;
        value(out, word, "");
      }
    }
  }
  return out;
}

const json = (text: string): Token[] => {
  const out: Token[] = [];
  for (const m of text.matchAll(/("(?:[^"\\]|\\.)*")(\s*:)?|(-?\d[\d.eE+-]*|\btrue\b|\bfalse\b|\bnull\b)|([{}[\],:]+)|(\s+|.)/gs)) {
    const [all, words, colon, number, mark] = m;
    if (words && colon) (put(out, words, "key"), put(out, colon, "op"));
    else if (words) value(out, words, "str");
    else put(out, all, number ? "num" : mark ? "op" : "");
  }
  return out;
};

const yaml = (text: string): Token[] => {
  const out: Token[] = [];
  text.split(/(\n)/).forEach((line) => {
    if (line === "\n") return put(out, line, "");
    const [, lead = "", key, rest = ""] = /^(\s*(?:- )?)([\w./-]+:)?(.*)$/s.exec(line)!;
    put(out, lead, "op");
    if (key) (put(out, key.slice(0, -1), "key"), put(out, ":", "op"));
    const at = rest.search(/(^|\s)#/);
    const said = at < 0 ? rest : rest.slice(0, at);
    value(out, said, /^\s*(-?\d[\d.]*|true|false)\s*$/.test(said) ? "num" : key ? "str" : "");
    if (at >= 0) put(out, rest.slice(at), "note");
  });
  return out;
};

// coloured is the text in its parts, by what it is.
export function coloured(text: string): Token[] {
  // An address and the headers that go with it, a line each.
  const lines = text.split("\n");
  if (lines.length > 1 && lines.every((l) => /^(https?:\/\/\S+|[A-Z][A-Za-z-]*: \S.*)$/.test(l))) {
    const out: Token[] = [];
    lines.forEach((l, i) => {
      if (i) put(out, "\n", "");
      if (/^http/.test(l)) value(out, l, "");
      else for (const k of coloured(l)) put(out, k.text, k.kind);
    });
    return out;
  }
  if (/^\s*[{[]/.test(text)) return json(text);
  const head = /^([A-Z][A-Za-z-]*)(: )(\w+)?(.*)$/s.exec(text);
  if (head && !text.includes("\n")) {
    const out: Token[] = [];
    put(out, head[1]!, "key");
    put(out, head[2]!, "op");
    put(out, head[3] ?? "", "prog");
    value(out, head[4]!, "str");
    return out;
  }
  if (/^\s*(#[^\n]*\n\s*)*[\w./-]+:(\s|$)/.test(text)) return yaml(text);
  return shell(text);
}

// colours is whether code of a language that somebody named has colours: what is not named, and a log, is what it is.
export const colours = (lang: string): boolean => !!lang && lang !== "text" && lang !== "log";

// known are the programs whose name in the middle of words is a command.
const known = /^(dcimsum|docker|helm|kubectl|systemctl|journalctl|ssh|scp|curl|sudo|openssl|ipmitool|snmpwalk|nvidia-smi|smartctl)$/;

// inWords is the same for what stands in a sentence: a command or an option has its colours, and the name of a file, a key or
// a word none.
export function inWords(text: string): Token[] {
  const first = text.split(/\s/, 1)[0]!;
  if (/^--?[a-z]/.test(text)) return shell(`x ${text}`).slice(1).map((k, i) => (i === 0 ? { ...k, text: k.text.replace(/^ /, "") } : k)).filter((k) => k.text);
  return known.test(first) ? shell(text) : [{ text, kind: "" }];
}
