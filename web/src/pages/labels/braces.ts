// The texts of labels, in which what is in braces is filled in from each thing: "S/N {serial}".

// braces cuts a text into its words and its fields.
export function braces(text: string): { text: string; field?: string }[] {
  const out: { text: string; field?: string }[] = [];
  let at = 0;
  for (const m of text.matchAll(/\{([^{}]*)\}/g)) {
    if (m.index > at) out.push({ text: text.slice(at, m.index) });
    out.push({ text: m[0], field: m[1] });
    at = m.index + m[0].length;
  }
  if (at < text.length) out.push({ text: text.slice(at) });
  return out;
}

// open is what is typed after a brace that is still open before the cursor, or null where none is.
export function open(text: string, cursor: number): string | null {
  return /\{([^{}]*)$/.exec(text.slice(0, cursor))?.[1] ?? null;
}

// put puts a field where the cursor is, in the place of what was typed for it after a brace, and says where the cursor goes.
export function put(text: string, cursor: number, field: string): { text: string; at: number } {
  const typed = open(text, cursor);
  const from = typed === null ? cursor : cursor - typed.length - 1;
  // The rest of a name that the cursor stood in goes with it.
  const rest = typed === null ? "" : (/^[^{}\s]*\}/.exec(text.slice(cursor))?.[0] ?? "");
  return { text: `${text.slice(0, from)}{${field}}${text.slice(cursor + rest.length)}`, at: from + field.length + 2 };
}
