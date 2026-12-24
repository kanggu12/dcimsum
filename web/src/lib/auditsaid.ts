// What an entry of the audit log is of, in the page's words. The server keeps a summary in English, which
// is a name most of the time; those that count something, or say what a check found, are said here.
type T = (key: string, values?: Record<string, string | number>) => string;

const marks = { missing: "missing", different: "different", "as recorded": "as_recorded", "not on record": "added" } as const;

export function saidOf(t: T, entity: string, summary: string): string {
  // "7 devices: a, b, c, d, e and 2 more"
  const many = summary.match(/^(\d+) (devices|cables|custom fields): (.+?)(?: and (\d+) more)?$/);
  if (many) return `${t(`audit.many.${many[2]!.replace(" ", "_")}`, { n: Number(many[1]) })}: ${many[3]}${many[4] ? ` ${t("detail.more", { n: Number(many[4]) })}` : ""}`;
  if (entity !== "rack_check") return summary;
  // "A01: 2 missing, 0 different, 1 not on record; partial, 3 not checked", after the rack's name.
  const found = summary.match(/^(.+): (?:(\d+) missing, (\d+) different, (\d+) not on record|(nothing found)|all as recorded)(?:; partial, (\d+) not checked)?$/);
  if (found) {
    const [, rack, missing, different, added, nothing, left] = found;
    const counts = ([["missing", missing], ["different", different], ["added", added]] as const).filter(([, n]) => Number(n) > 0).map(([k, n]) => `${t(`check.verdict.${k}`)} ${n}`);
    const said = missing !== undefined ? counts : [t(nothing ? "audit.check.nothing" : "audit.check.all")];
    return `${rack}: ${[...said, ...(left ? [t("audit.check.left", { n: Number(left) })] : [])].join(", ")}`;
  }
  // "A01: cn01 missing"
  const mark = summary.match(/^(.+): (.+) (missing|different|as recorded|not on record)$/);
  if (mark) return `${mark[1]}: ${mark[2]} ${t(`check.verdict.${marks[mark[3] as keyof typeof marks]}`)}`;
  return summary;
}
