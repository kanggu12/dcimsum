// Who did something is on record by their user name, as it stays the same; people know each other by the names that the
// accounts have. nameOf is that name, and the user name where there is none or the account is gone. A token's name follows
// that of its owner.
export function nameOf(names: ReadonlyMap<string, string>, actor: string | null | undefined): string {
  if (!actor) return "";
  const own = names.get(actor);
  if (own) return own;
  const at = actor.search(/[ (]/);
  const of = at > 0 ? names.get(actor.slice(0, at)) : undefined;
  return of ? of + actor.slice(at) : actor;
}
