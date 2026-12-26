// What of a value is unlike another that it is held against: the two are read as people read them, in words and numbers and the
// signs between them, and what both begin and end with is alike. "198.51.100.144" against "198.51.100.44" is unlike in its "144",
// not in a "1".
export type Parts = { head: string; unlike: string; tail: string };

const pieces = (s: string): string[] => s.match(/[\p{L}\p{N}]+|[^\p{L}\p{N}]/gu) ?? [];

export function unlikeIn(value: string, other: string): Parts {
  const [a, b] = [pieces(value), pieces(other)];
  let from = 0;
  while (from < a.length && from < b.length && a[from] === b[from]) from++;
  let end = 0;
  while (end < a.length - from && end < b.length - from && a[a.length - 1 - end] === b[b.length - 1 - end]) end++;
  const unlike = a.slice(from, a.length - end).join("");
  // Only signs in common, or nothing left that is unlike (it is all in the other): then it is told as a whole.
  const same = a.slice(0, from).join("") + a.slice(a.length - end).join("");
  if (!unlike || !/[\p{L}\p{N}]/u.test(same)) return { head: "", unlike: value, tail: "" };
  return { head: a.slice(0, from).join(""), unlike, tail: a.slice(a.length - end).join("") };
}
