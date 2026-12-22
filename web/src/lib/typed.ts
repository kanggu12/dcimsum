// Numbers typed in a field. What does not read as one is said under the field and keeps the form from
// being saved: sent as nothing, a breaker of 160.5 A took away the 160 that was there, and the page
// said it was saved.

// Typed is a number typed in a field: null for an empty one, and wrong for what is no such number.
export type Typed = { value: number | null; wrong: boolean };

// typedNumber reads a number from min to max, whole unless parts says that it may have some. A comma
// parts thousands (1,200) or, alone, the decimals (62,5).
export function typedNumber(text: string, min: number, max: number, parts = false): Typed {
  const s = text.trim();
  if (!s) return { value: null, wrong: false };
  const n = Number(/^\d{1,3}(,\d{3})+(\.\d+)?$/.test(s) ? s.replaceAll(",", "") : s.replace(",", "."));
  const wrong = !Number.isFinite(n) || n < min || n > max || (!parts && !Number.isInteger(n));
  return { value: wrong ? null : n, wrong };
}
