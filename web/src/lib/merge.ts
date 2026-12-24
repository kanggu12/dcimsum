// mergeMine is what a form saves after someone else saved the same thing first and the person
// chose to keep their changes: the newest values (current), with each field this person changed
// since the form started from start put on top. A field they left alone keeps what the other
// person saved; sending the whole form wrote the other person's change back to the old value.
//
// Fields are compared whole, by value: a list of tags or a cable end changed here is kept as it
// is in the form, and a field the form does not show is never in mine, so current keeps it.
export function mergeMine<T extends object>(start: T, mine: T, current: T): T {
  const s = start as Record<string, unknown>;
  const m = mine as Record<string, unknown>;
  const out: Record<string, unknown> = { ...(current as Record<string, unknown>) };
  for (const k of Object.keys(m)) {
    // The custom fields are fields each: one changed here does not take back what somebody filled in beside it.
    if (k === "fields" && m[k] && typeof m[k] === "object") out[k] = mergeMine((s[k] ?? {}) as object, m[k] as object, (out[k] ?? {}) as object);
    else if (!same(m[k], s[k])) out[k] = m[k];
    // A field of the form that the newer version does not name stays as it is in the form.
    else if (!(k in out)) out[k] = m[k];
  }
  return out as T;
}

// same compares two field values; JSON is enough for what a form holds (text, numbers, null,
// lists and small objects), and undefined counts as null, as the API reads both alike.
function same(a: unknown, b: unknown): boolean {
  return JSON.stringify(a ?? null) === JSON.stringify(b ?? null);
}
