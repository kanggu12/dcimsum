// Letters drawn about as wide as they are high: Hangul, Han, kana and the full-width forms.
const WIDE = /[\u1100-\u11ff\u2e80-\u9fff\ua960-\ua97f\uac00-\ud7ff\uf900-\ufaff\uff00-\uff60]/;

// textWidth is about how many pixels text takes where a Latin letter takes latin. Names on the
// plan are kept or left out by it before they are drawn; counting letters alone took a Korean
// name for half its width, and it ran out over both sides of its box.
export function textWidth(text: string, latin: number): number {
  let w = 0;
  for (const c of text) w += WIDE.test(c) ? latin * 1.75 : latin;
  return w;
}

// inOrder puts two names in the order a person counts: A2 before A10. One collator for all:
// localeCompare with options makes a new one for each pair, and 800 racks took 28 ms to sort
// where this takes one.
const order = new Intl.Collator(undefined, { numeric: true });
export const inOrder = (a: string, b: string) => order.compare(a, b);
