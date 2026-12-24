// The words of alerts that the channels, their sheet and the log share.
import type { S } from "../../api/client";
import type { CustomField } from "../../lib/custom";
import { daysText } from "../../lib/days";
import type { Translate } from "../../lib/facts";
import { faultName } from "../../lib/health";
import { shape, type Cond, type Form, type Hours } from "./form";

// whyText is why a message did not arrive: in words, with the answer's number when there was one.
export function whyText(t: Translate, s: { error: string; status?: number | null }): string {
  const key = `alerts.why.${s.error}`;
  const text = t(key);
  const words = text === key ? s.error : text;
  return s.status ? `${words} (${s.status})` : words;
}

// toText is where a channel goes, as far as that may be shown: the server without its scheme, and the project, the
// chat or the topic there.
export function toText(c: S["AlertChannel"]): string {
  if (c.kind === "email") return c.mail_to?.join(", ") ?? "";
  if (c.address_hint) return c.address_hint;
  return [c.server?.replace(/^https?:\/\//, ""), c.target_name || c.target, c.ticket?.project].filter(Boolean).join(" ");
}

// refusedText names the ticket that took nothing the last time, and how many more there are.
export function refusedText(t: Translate, c: S["AlertChannel"]): string {
  const [r, ...more] = c.refused;
  if (!r) return "";
  const why = whyText(t, { error: r.error, status: r.status || undefined });
  return more.length ? t("alerts.refused.more", { key: r.key, n: more.length, why }) : t("alerts.refused", { key: r.key, why });
}

export const afterText = (t: Translate, min: number): string => (min >= 60 && min % 60 === 0 ? t("alerts.after.hours", { n: min / 60 }) : t("alerts.after.min", { n: min }));

// spanText is so long, and nothing of "or more".
export const spanText = (t: Translate, min: number): string => (min >= 60 && min % 60 === 0 ? t("alerts.hours", { n: min / 60 }) : t("alerts.min", { n: min }));

// Names are what the ids in a condition stand for.
export type Names = Record<"rooms" | "teams" | "racks" | "roles", Map<number, string>> & { custom?: Map<string, CustomField> };

// some are the first of a list by name, and how many more there are.
function some(t: Translate, list: string[]): string {
  const shown = list.slice(0, 3).join(", ");
  return list.length > 3 ? t("alerts.more", { list: shown, n: list.length - 3 }) : shown;
}

// kindsText are kinds of issue by name: the groups, then those picked one by one.
export const kindsText = (t: Translate, groups: string[], codes: string[]): string => some(t, [...groups.map((g) => t(`issue.group.${g}`)), ...codes.map((c) => faultName(t, c))]);

// whatText is what a channel tells of.
export function whatText(t: Translate, f: Pick<Form, "level" | "tells" | "groups" | "codes" | "butGroups" | "butCodes">): string {
  if (f.tells === "passed") return t("alerts.what.passed");
  const level = f.level === "critical" ? t("alerts.rule.critical") : "";
  const but = f.butGroups.length + f.butCodes.length ? t("alerts.what.but", { kinds: kindsText(t, f.butGroups, f.butCodes) }) : "";
  if (f.tells === "some") return [kindsText(t, f.groups, f.codes) || t("alerts.what.pick"), level, but].filter(Boolean).join(", ");
  return [level || t("alerts.rule.warning"), f.tells === "but" ? but || t("alerts.what.pick") : ""].filter(Boolean).join(", ");
}

// condText is one condition, "Room Hall A" or "all but tag test".
export function condText(t: Translate, c: Cond, names: Names): string {
  if (c.field === "custom") {
    const f = names.custom?.get(c.key ?? "");
    const words = c.words.map((w) => (w === "" ? t("alerts.where.custom.empty") : f?.kind === "boolean" ? t(w === "true" ? "yes" : "no") : w));
    return t(c.not ? "alerts.where.not" : "alerts.where.is", { field: f?.name ?? c.key ?? "", list: words.length ? some(t, words) : "…" });
  }
  const list = c.field === "kinds" ? c.words.map((k) => t(`kind.${k}`)) : c.field === "rooms" || c.field === "teams" || c.field === "racks" || c.field === "roles" ? c.ids.map((id) => names[c.field as "rooms"].get(id) ?? t("views.gone")) : c.words;
  return t(c.not ? "alerts.where.not" : "alerts.where.is", { field: t(`alerts.where.${c.field}`), list: list.length ? some(t, list) : "…" });
}

export const whereText = (t: Translate, where: Cond[], names: Names): string => (where.length ? where.map((c) => condText(t, c, names)).join(", ") : t("alerts.where.any"));

export function hoursText(t: Translate, h: Hours): string {
  if (h.always) return t("alerts.when.always");
  const at = h.from === h.to ? daysText(t, h.days) : t("alerts.when.span", { days: daysText(t, h.days), from: h.from, to: h.to });
  return [at, t(`alerts.outside.${h.outside}`)].join(", ");
}

// repeatText and aliveText are how often.
export const repeatText = (t: Translate, hours: number): string => (hours ? t("alerts.repeat.hours", { n: hours }) : t("alerts.repeat.never"));
export const aliveText = (t: Translate, min: number): string => (!min ? t("alerts.alive.never") : min >= 1440 ? t("alerts.alive.day") : min >= 60 && min % 60 === 0 ? t("alerts.alive.hours", { n: min / 60 }) : t("alerts.alive.min", { n: min }));

// tellsText is what a channel tells of, in one line of the list. Its conditions are counted where there are no
// names for them, and so is the channel it passes on to.
export function tellsText(t: Translate, c: S["AlertChannel"], names?: Names, channels?: S["AlertChannel"][]): string {
  if (c.passed_only) return t("alerts.what.passed");
  const kinds = (c.codes?.length ?? 0) + (c.groups?.length ?? 0);
  const e = c.except ?? {};
  const o = c.only ?? {};
  const where = [o.rack_ids, o.team_ids, o.role_ids, o.tags, o.kinds, o.names, o.fields, e.room_ids, e.rack_ids, e.team_ids, e.role_ids, e.tags, e.kinds, e.names, e.fields].filter((l) => l?.length).length;
  const groups = (c.groups ?? []).map((g) => t(`issue.group.${g}`));
  const to = c.pass_to && channels?.find((x) => x.id === c.pass_to)?.name;
  return [
    // "Every issue, 3 kinds" would contradict itself: the kinds say it.
    kinds && c.level !== "critical" ? "" : t(`alerts.rule.${c.level === "critical" ? "critical" : "warning"}`),
    groups.length && groups.length < 3 && !c.codes?.length ? groups.join(", ") : kinds ? t("alerts.rule.codes", { n: kinds }) : "",
    e.codes?.length || e.groups?.length ? t("alerts.rule.but", { n: (e.codes?.length ?? 0) + (e.groups?.length ?? 0) }) : "",
    names && (where || c.room_ids?.length) ? whereText(t, shape(c, "en").where, names) : "",
    !names && c.room_ids?.length ? t("alerts.rule.rooms", { n: c.room_ids.length }) : "",
    !names && where ? t("alerts.rule.where", { n: where }) : "",
    c.hours?.days?.length ? daysText(t, c.hours.days) + (c.hours.from === c.hours.to ? "" : ` ${c.hours.from}~${c.hours.to}`) : "",
    c.hours?.days?.length && c.hours.outside === "critical" ? t("alerts.outside.critical") : "",
    c.after_minutes ? t("alerts.rule.after", { time: afterText(t, c.after_minutes) }) : "",
    c.repeat_hours ? repeatText(t, c.repeat_hours) : "",
    to ? t("alerts.pass.to", { time: spanText(t, c.pass_after_minutes ?? 0), name: to }) : "",
  ]
    .filter(Boolean)
    .join(", ");
}
