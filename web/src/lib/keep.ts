// What this browser remembers for the person (the theme and language before sign-in, how the plan
// was last looked at). A browser may refuse to keep anything (a locked-down jump host, storage
// turned off), and then it throws when asked: what is remembered is a convenience, so a refusal
// is the same as nothing remembered. Read while drawing, the throw left an empty page.
export function recall(key: string): string | null {
  try {
    return localStorage.getItem(`dcimsum.${key}`);
  } catch {
    return null;
  }
}

// recalled is the names of what is kept under names that begin this way.
export function recalled(prefix: string): string[] {
  try {
    return Array.from({ length: localStorage.length }, (_, i) => localStorage.key(i) ?? "")
      .filter((k) => k.startsWith(`dcimsum.${prefix}`))
      .map((k) => k.slice("dcimsum.".length));
  } catch {
    return [];
  }
}

export function keep(key: string, value: string): void {
  try {
    localStorage.setItem(`dcimsum.${key}`, value);
  } catch {
    // Not kept: the next visit starts from the defaults.
  }
}

export function forget(key: string): void {
  try {
    localStorage.removeItem(`dcimsum.${key}`);
  } catch {
    // Nothing was kept.
  }
}
