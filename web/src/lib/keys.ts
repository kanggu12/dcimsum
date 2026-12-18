// keyOf is the key a shortcut means, in lower case. With a Korean (or another) input method on,
// the browser names the letter that would be typed, or only "Process": the key's place on the
// keyboard then says which it is, so that the shortcuts work without switching to English first.
export function keyOf(e: { key: string; code: string; shiftKey: boolean }): string {
  if (e.key !== "Process" && e.key !== "Unidentified" && /^[\x20-\x7e]+$/.test(e.key)) return e.key.toLowerCase();
  if (/^Key[A-Z]$/.test(e.code)) return e.code.slice(3).toLowerCase();
  if (/^Digit\d$/.test(e.code) && !e.shiftKey) return e.code.slice(5);
  if (e.code === "Slash") return e.shiftKey ? "?" : "/";
  return e.key.toLowerCase();
}
