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
    // The custom fields are fields each: one changed here does not take back what somebody filled in beside it, nor what they
    // emptied, which the server leaves out.
    if (k === "fields" && isFields(m[k])) out[k] = mergeMine((s[k] ?? {}) as Fields, m[k], emptied(m[k], out[k]));
    else if (!same(m[k], s[k])) out[k] = m[k];
    // A field of the form that the newer version does not name stays as it is in the form.
    else if (!(k in out)) out[k] = m[k];
  }
  return out as T;
}

type Fields = Record<string, unknown>;
const isFields = (v: unknown): v is Fields => !!v && typeof v === "object";
const emptied = (mine: Fields, theirs: unknown): Fields => ({ ...Object.fromEntries(Object.keys(mine).map((k) => [k, null])), ...((theirs ?? {}) as Fields) });

// clash is whether both changed the same field, each to another value: then it is theirs to say which of them stays. What only one
// of them changed goes together with nobody asked. of are the fields of this form that say one thing in several, beside those
// that every form has under the names of the API.
export function clash(start: object, mine: object, theirs: object, of: readonly (readonly string[])[] = []): boolean {
  const [s, m, c] = [start, mine, theirs] as Record<string, unknown>[] as [Record<string, unknown>, Record<string, unknown>, Record<string, unknown>];
  const mineOf = (k: string) => k in m && !same(m[k], s[k]);
  const theirsOf = (k: string) => k in c && k in m && !same(c[k], s[k]);
  if ([...together, ...of].some((g) => g.some(mineOf) && g.some(theirsOf) && g.some((k) => k in m && !same(c[k], m[k])))) return true;
  return Object.keys(m).some((k) => {
    if (k === "fields" && isFields(m[k])) return clash((s[k] ?? {}) as Fields, m[k], emptied(m[k], c[k]));
    return mineOf(k) && theirsOf(k) && !same(c[k], m[k]);
  });
}

// What says one thing in several fields: a place in a rack is the rack and the units, and half of one person's with half of
// another's is a place that nobody meant.
const together = [
  ["rack_id", "position_u", "height_u", "face", "bay", "bays"],
  ["x_mm", "y_mm", "width_mm", "depth_mm", "rotation"],
  ["dhcp_start", "dhcp_end"],
  ["host_ip", "access_path_id"],
  ["bmc_address", "bmc_protocol", "bmc_access_path_id"],
];

// same compares two field values; JSON is enough for what a form holds (text, numbers, null,
// lists and small objects), and undefined counts as null, as the API reads both alike.
function same(a: unknown, b: unknown): boolean {
  return JSON.stringify(a ?? null) === JSON.stringify(b ?? null);
}
