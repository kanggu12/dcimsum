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
