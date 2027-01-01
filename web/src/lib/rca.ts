// Root cause analysis: the way to a new report from anywhere, what a report is saved as, and what the lines of its timeline
// say, on the page and on paper.
import type { S } from "../api/client";
import type { Locale, Vars } from "../i18n";
import { factLabel, lookup, valueText, type CatalogFact } from "./facts";
import { faultDetail, faultLine, faultName, type Fault } from "./health";

export type Rca = S["RCA"];
export type In = S["RCAInput"];
export type Entry = S["RCAEntry"];
export type Cause = S["RCACause"];
export type Remedy = S["RCAAction"];
export type Thing = S["RCAThing"];
export type Severity = Rca["severity"];
export type State = Rca["state"];
type Say = (key: string, vars?: Vars) => string;

export const severities: Severity[] = ["minor", "major", "critical"];
export const roles: Cause["role"][] = ["root", "trigger", "factor"];
export const causeKinds: Cause["kind"][] = ["hardware", "firmware", "software", "config", "network", "power", "cooling", "work", "capacity", "design", "external", "unknown"];
export const remedies: Remedy["kind"][] = ["fix", "prevent", "detect"];

// newRca is the address of the form of a new report of some issues.
export const newRca = (issues: number[] = []): string => `/rca?add=1${issues.length ? `&issue=${issues.join(",")}` : ""}`;

// inputOf is what is written of a report, without what the server works out.
export function inputOf(r?: Rca): In {
  return {
    title: r?.title ?? "",
    state: r?.state ?? "draft",
    severity: r?.severity ?? "major",
    started_at: r?.started_at ?? (null as never),
    noticed_at: r?.noticed_at ?? (null as never),
    ended_at: r?.ended_at ?? (null as never),
    summary: r?.summary ?? "",
    impact: r?.impact ?? "",
    lessons: r?.lessons ?? "",
    things: (r?.things ?? []).map(({ device_id, room_id, name, model, place }) => ({ device_id, room_id, name, model, place })),
    issues: (r?.issues ?? []).map(({ issue_id }) => ({ issue_id })),
    causes: (r?.causes ?? []).map(({ role, kind, text, whys }) => ({ role, kind, text, whys: whys ?? [] })),
    actions: (r?.actions ?? []).map(({ kind, text, owner, due_on, done_on, work_order_id, rma_id }) => ({ kind, text, owner, due_on, done_on, work_order_id, rma_id })),
  };
}

// spotOf is where one of a list is in a newer version of the same report: by what it says, as it has no name, and of some that
// say the same the one that is nearest to where it was. It is -1 for one that somebody changed or took out since.
export function spotOf<T>(one: T, at: number, list: readonly T[] | null | undefined): number {
  const said = JSON.stringify(one);
  let best = -1;
  (list ?? []).forEach((x, i) => {
    if (JSON.stringify(x) === said && (best < 0 || Math.abs(i - at) < Math.abs(best - at))) best = i;
  });
  return best;
}

// heirOf is where the one at a place is in a newer version, also where somebody changed it since: of those that are new there
// the one that stands between the same others, unless as many went as came. It is -1 for one that was taken out.
export function heirOf<T>(was: readonly T[], at: number, list: readonly T[]): number {
  const same = spotOf(was[at]!, at, list);
  if (same >= 0) return same;
  if (list.length < was.length) return -1;
  const old = was.map((x) => JSON.stringify(x));
  const fresh = list.map((x, i) => ({ i, said: JSON.stringify(x) })).filter((x) => {
    const k = old.indexOf(x.said);
    if (k >= 0) old.splice(k, 1);
    return k < 0;
  });
  // The nearest before and after it that are there as they were.
  let [from, to] = [-1, list.length];
  for (let k = at - 1; k >= 0 && from < 0; k--) from = spotOf(was[k]!, k, list);
  for (let k = at + 1; k < was.length && to === list.length; k++) {
    const there = spotOf(was[k]!, k, list);
    if (there >= 0) to = there;
  }
  // Moved about they say nothing.
  const near = from < to ? fresh.filter((x) => x.i > from && x.i < to) : fresh;
  return near.sort((a, b) => Math.abs(a.i - at) - Math.abs(b.i - at))[0]?.i ?? -1;
}

// byRole are the causes in the order that they are read in: the root first, then what set it off, then what made it worse.
// Each keeps its place in the report, by which it is changed.
export const byRole = (causes: Cause[] | undefined): { cause: Cause; at: number }[] => (causes ?? []).map((cause, at) => ({ cause, at })).sort((a, b) => roles.indexOf(a.cause.role) - roles.indexOf(b.cause.role) || a.at - b.at);

// mainCause is the one that a list names.
export const mainCause = (r: Pick<Rca, "causes">): Cause | undefined => byRole(r.causes)[0]?.cause;

// ofWhat is what a report is of in a few words: the first by its name, and how many more.
export function ofWhat(t: Say, r: Pick<Rca, "things">): string {
  const all = r.things ?? [];
  const first = all[0];
  if (!first) return "";
  const name = first.name || first.place || "";
  return all.length > 1 ? t("rca.and_more", { name, n: all.length - 1 }) : name;
}

// byModel are the things of a report for its paper: a line for each model with the devices of it, and then the rooms.
export function byModel(things: Thing[] | undefined): string[] {
  const by = new Map<string, string[]>();
  for (const x of things ?? []) by.set(x.name ? (x.model ?? "") : "", [...(by.get(x.name ? (x.model ?? "") : "") ?? []), x.name || x.place || ""]);
  return [...by].sort((a, b) => Number(!a[0]) - Number(!b[0])).map(([model, names]) => names.sort((a, b) => a.localeCompare(b, undefined, { numeric: true })).join(", ") + (model && ` (${model})`));
}

// counted is how many devices a report is of, and how many rooms where that says more: all of them are in one otherwise.
export const counted = (t: Say, n: Rca["numbers"]): string => [n.devices > 0 && t("rca.n_devices", { n: n.devices }), n.rooms > (n.devices > 0 ? 1 : 0) && t("rca.n_rooms", { n: n.rooms })].filter(Boolean).join(", ");

// The parts that somebody writes, in their order. The first that says nothing is what comes next.
export const parts = ["summary", "impact", "causes", "actions", "lessons"] as const;
export type Part = (typeof parts)[number];
export const isEmpty = (r: Rca, part: Part): boolean => (part === "causes" || part === "actions" ? !r[part]?.length : !(r[part] ?? "").trim());
export const nextPart = (r: Rca): Part | undefined => (r.state === "done" ? undefined : parts.find((p) => isEmpty(r, p)));

// titleOf is what a new report is called until somebody says better: what is wrong, and with what.
export function titleOf(t: Say, locale: Locale, issues: (Fault & { device_name?: string; rack_name?: string; room_name?: string })[]): string {
  const first = issues[0];
  if (!first) return "";
  const names = [...new Set(issues.map((i) => i.device_name || i.rack_name || i.room_name || ""))].filter(Boolean);
  if (names.length <= 1) return [names[0], issues.length === 1 ? faultLine(t, locale, first) : faultName(t, first.code)].filter(Boolean).join(" ").slice(0, 200);
  // What most of them have.
  const most = [...new Set(issues.map((i) => i.code))].map((code) => ({ code, n: issues.filter((i) => i.code === code).length })).sort((a, b) => b.n - a.n)[0]!;
  const fault = faultName(t, most.code);
  const racks = [...new Set(issues.map((i) => i.rack_name || ""))];
  return t(racks.length === 1 && racks[0] ? "rca.auto.rack" : "rca.auto.many", { fault, n: names.length, rack: racks[0] ?? "" }).slice(0, 200);
}

// Said is a line of a timeline in words: what kind of thing it is, what it says, and what there is to add to that.
export type SaidLine = { kind: string; text: string; more: string };

// sayEntry puts a line of a timeline into words. time writes a moment, and fact is the value that one is of, for its unit.
export function sayEntry(t: Say, locale: Locale, e: Entry, time: (iso: string) => string, fact?: (key: string) => CatalogFact | undefined): SaidLine {
  const s = e.said;
  const kind = t(`rca.entry.${e.kind}`);
  if (!s) return { kind, text: e.text, more: "" };
  const times = s.times && s.times > 1 && s.last ? t("rca.entry.times", { n: s.times, last: time(s.last) }) : "";
  switch (e.kind) {
    case "issue_opened":
    case "issue_acked":
    case "issue_closed": {
      if (!s.issue) return { kind, text: s.name ?? "", more: "" };
      const f = s.issue as Fault;
      const d = faultDetail(t, locale, f);
      const name = [faultName(t, f.code), d.subject].filter(Boolean).join(" ");
      // How bad it was is said where it began; who knew of it left a note, perhaps.
      return { kind, text: name, more: e.kind === "issue_opened" ? d.text : e.kind === "issue_acked" ? (s.name ?? "") : "" };
    }
    case "log": {
      const of = lookup(t, `event.kind.${s.kind}`, s.kind ?? "");
      const did = lookup(t, `event.did.${s.kind}`, of);
      return { kind: s.source === "bmc" ? "BMC" : "OS", text: [s.part, s.message || did].filter(Boolean).join(" "), more: times };
    }
    case "change": {
      const f = fact?.(s.key ?? "");
      const say = (v: unknown) => (v === undefined || v === null || v === "" ? "-" : valueText(v, f?.type ?? "", f?.unit, locale, t, s.key));
      const plain = (v: unknown) => v === undefined || v === null || typeof v !== "object";
      const both = s.old !== undefined || s.new !== undefined;
      return { kind, text: factLabel(t, s.key ?? ""), more: both && plain(s.old) && plain(s.new) ? `${say(s.old)} → ${say(s.new)}` : t("rca.entry.changed") };
    }
    case "power":
      return { kind, text: lookup(t, `power.order.${s.kind}`, s.kind ?? ""), more: s.state === "failed" ? t("rca.entry.power.failed") : "" };
    case "work":
      return { kind, text: s.name || t("audit.entity.work_order"), more: s.state ? lookup(t, `work.state.${s.state}`, s.state) : "" };
    case "window":
      return { kind, text: s.name || t("audit.entity.quiet_time"), more: s.until ? t("rca.entry.until", { at: time(s.until) }) : "" };
  }
  return { kind, text: e.text, more: times };
}

// lineOf is that in one line, for a name read out and for text.
export const lineOf = (s: SaidLine): string => [s.kind, [s.text, s.more].filter(Boolean).join(", ")].filter(Boolean).join(": ");

// isKey is whether a line tells the story: one that somebody marked or wrote, or an issue that began or ended.
export const isKey = (e: Entry): boolean => e.pinned || e.kind === "note" || e.kind === "issue_opened" || e.kind === "issue_closed";

// How many lines of a timeline the paper has room for before it leaves out what nobody marked.
const FEW = 40;

// onPaper are the lines of a timeline that the paper has: none that is hidden, and of a long one those that tell the story.
export function onPaper(entries: Entry[] | null | undefined): { list: Entry[]; left: number } {
  const shown = (entries ?? []).filter((e) => !e.hidden);
  if (shown.length <= FEW) return { list: shown, left: 0 };
  const list = shown.filter(isKey);
  // Of a whole room that lost its power these are hundreds too: what somebody marked or wrote is never left out for them.
  const own = list.filter((e) => e.pinned || e.kind === "note");
  const room = Math.max(0, 2 * FEW - own.length);
  const rest = new Set(list.filter((e) => !own.includes(e)).slice(0, room));
  const kept = list.filter((e) => own.includes(e) || rest.has(e));
  return { list: kept, left: shown.length - kept.length };
}

// lanesOf are the issues of a report by what they are of, each with when it began and ended, those that began first first.
export type Lane = { key: string; name: string; device: number | null; spans: { id: number; from: number; to: number | null; level: string; issue?: Fault }[] };
export function lanesOf(r: Pick<Rca, "issues" | "things">): Lane[] {
  const by = new Map<string, Lane>();
  for (const i of r.issues ?? []) {
    const key = i.device_id ? `d${i.device_id}` : `n${i.device_name ?? ""}`;
    const lane = by.get(key) ?? { key, name: i.device_name ?? "", device: i.device_id ?? null, spans: [] };
    if (i.opened_at) lane.spans.push({ id: i.issue_id, from: Date.parse(i.opened_at), to: i.closed_at ? Date.parse(i.closed_at) : null, level: i.issue?.level ?? "warning", issue: i.issue as Fault | undefined });
    by.set(key, lane);
  }
  for (const l of by.values()) l.spans.sort((a, b) => a.from - b.from);
  return [...by.values()].filter((l) => l.spans.length).sort((a, b) => a.spans[0]!.from - b.spans[0]!.from || a.name.localeCompare(b.name, undefined, { numeric: true }));
}

// axisOf is the time that the picture of a report is of: from a little before it began until a little after it was over, or
// until now.
export function axisOf(r: Pick<Rca, "started_at" | "ended_at" | "issues">, now: number): { from: number; to: number } {
  const times = [r.started_at, r.ended_at, ...(r.issues ?? []).flatMap((i) => [i.opened_at, i.closed_at])].filter((x): x is string => !!x).map((x) => Date.parse(x));
  const open = !r.ended_at || (r.issues ?? []).some((i) => !i.closed_at);
  const from = Math.min(...times, now);
  const to = Math.max(...times.filter((x) => x <= now), ...(open ? [now] : []), from + 60_000);
  const pad = Math.max(60_000, (to - from) * 0.05);
  return { from: from - pad, to: open ? to : to + pad };
}

// rcaText is a report as lines, for a mail or a wiki: what the paper of it says (rca/Paper.tsx).
export function rcaText(t: Say, locale: Locale, r: Rca, time: (iso: string) => string, lasted: (s: number) => string, fact?: (key: string) => CatalogFact | undefined): string {
  const out: string[] = [r.title, ""];
  const say = (key: string, text?: string | null) => {
    if (text) out.push(`${t(key)}: ${text}`);
  };
  const head = (key: string) => out.push("", `[${t(key)}]`);
  say("rca.severity", t(`rca.severity.${r.severity}`));
  say("rca.paper.state", t(`rca.state.${r.state}`));
  say("rca.field.started", r.started_at && time(r.started_at));
  say("rca.field.noticed", r.noticed_at && time(r.noticed_at));
  say("rca.field.ended", r.ended_at ? time(r.ended_at) : t("rca.not_over"));
  say(r.ended_at ? "rca.lasted" : "rca.lasting", lasted(r.numbers.lasted_s));
  say("rca.down", r.numbers.down_s > 0 ? lasted(r.numbers.down_s) : "");
  say("rca.of", (r.things ?? []).map((x) => x.name || x.place).join(", "));
  for (const part of parts) {
    if (isEmpty(r, part)) continue;
    head(`rca.${part}`);
    if (part === "causes")
      for (const { cause: c } of byRole(r.causes)) {
        out.push(`- ${t(`rca.role.${c.role}`)} (${t(`rca.kind.${c.kind}`)}): ${c.text}`);
        (c.whys ?? []).forEach((w, i) => out.push(`${"  ".repeat(i + 1)}${i + 1}. ${w}`));
      }
    else if (part === "actions")
      for (const a of r.actions ?? []) {
        const more = [a.owner, a.done_on ? t("rca.action.done_at", { day: a.done_on }) : a.due_on && `${t("rca.action.due")} ${a.due_on}`].filter(Boolean).join(", ");
        out.push(`- [${a.done_on ? "x" : " "}] ${t(`rca.remedy.${a.kind}`)}: ${a.text}${more ? ` (${more})` : ""}`);
      }
    else out.push(r[part]!.trim());
  }
  const { list } = onPaper(r.entries);
  if (list.length) head("rca.timeline");
  for (const e of list) out.push(`${time(e.at)}  ${[e.device_name, lineOf(sayEntry(t, locale, e, time, fact))].filter(Boolean).join("  ")}`);
  return out.join("\n");
}
