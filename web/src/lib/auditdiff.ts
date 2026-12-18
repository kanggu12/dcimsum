// What an entry of the audit log says was changed. An entry is of one thing, before and after;
// or of many at once, as a saved plan or an edit of several devices, where both are lists of the
// same length with a null where a thing was added or taken away.

// Row is one field of a thing, with its value before and after.
export type Row = { k: string; b: unknown; a: unknown; changed: boolean };
// Part is one thing of an entry: what it is called, and whether it is new, gone or changed.
export type Part = { name: string; kind: "new" | "gone" | "changed"; rows: Row[] };

// Fields every thing has that change with every save; they are shown only with everything else.
export const bookkeeping = new Set(["version", "updated_at", "created_at"]);

// flatten turns a thing into "field: value" pairs, nested objects as "a.port"; lists stay whole,
// as one value, since a list that changed is read as a whole.
function flatten(v: unknown, prefix = "", out: Record<string, unknown> = {}): Record<string, unknown> {
  if (v && typeof v === "object" && !Array.isArray(v)) {
    for (const [k, x] of Object.entries(v as Record<string, unknown>)) flatten(x, prefix ? `${prefix}.${k}` : k, out);
  } else if (prefix) out[prefix] = v;
  return out;
}

// rowsOf puts the two sides of one thing next to each other, field by field. With one side only,
// as of a thing made or deleted, every field counts as changed.
export function rowsOf(before: unknown, after: unknown): Row[] {
  const b = flatten(before);
  const a = flatten(after);
  const both = before != null && after != null;
  return [...new Set([...Object.keys(b), ...Object.keys(a)])].map((k) => ({ k, b: b[k], a: a[k], changed: both ? JSON.stringify(b[k]) !== JSON.stringify(a[k]) : true }));
}

// partsOf is the things of an entry of many, or null when the entry is of one.
export function partsOf(before: unknown, after: unknown): Part[] | null {
  if (!Array.isArray(before) && !Array.isArray(after)) return null;
  const b = Array.isArray(before) ? before : [];
  const a = Array.isArray(after) ? after : [];
  return Array.from({ length: Math.max(b.length, a.length) }, (_, i) => {
    const was = b[i] as Record<string, unknown> | null | undefined;
    const is = a[i] as Record<string, unknown> | null | undefined;
    // A thing renamed goes by the name it has now; one without a name by what it is.
    const t = is ?? was ?? {};
    return {
      name: String(t.name || t.label || t.kind || t.id || ""),
      kind: was == null ? "new" : is == null ? "gone" : "changed",
      rows: rowsOf(was, is),
    };
  });
}
