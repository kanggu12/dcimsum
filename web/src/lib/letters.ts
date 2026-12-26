// lettersOf are the one or two letters that stand for a name on a plate: the first of the first and of the last word, and of a
// Korean name the given name, which is what tells two people of one family name apart.
export function lettersOf(name: string): string {
  const words = name.trim().split(/[\s._@-]+/).filter(Boolean);
  const first = words[0];
  if (!first) return "";
  if (/^[가-힣]+$/.test(words.join(""))) {
    const all = [...words.join("")];
    return all.slice(all.length > 2 ? -2 : 0).join("");
  }
  const last = words.length > 1 ? words[words.length - 1]! : "";
  return ([...first][0]! + ([...last][0] ?? "")).toUpperCase();
}
