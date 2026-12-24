// What a channel's sheet holds, and how that is read from and sent to the server. A condition that is chosen and
// has nothing picked yet is a state of its own here: to the server an empty list says "everything".
import type { S } from "../../api/client";
import type { Locale } from "../../i18n";

// In the order they are offered: messengers, what wakes somebody, what opens tickets, and what takes anything.
export const kindGroups = [["slack", "teams", "discord", "googlechat", "mattermost", "telegram"], ["pagerduty", "ntfy"], ["jira", "servicenow"], ["email", "webhook"]] as const;
export type Kind = (typeof kindGroups)[number][number];
export const kinds: Kind[] = kindGroups.flat();
// Those that open a ticket, those that have something of their own for each issue, and those that are an address alone.
export const opensTickets = (k: Kind) => k === "jira" || k === "servicenow";
export const ofEach = (k: Kind) => k === "pagerduty" || opensTickets(k);
export const byWebhook = (k: Kind) => ["webhook", "slack", "teams", "discord", "googlechat", "mattermost"].includes(k);
export type Security = "starttls" | "tls" | "none";

// Which kinds of issue: every one, only some, all but some, or none but what other channels pass on.
export const tells = ["all", "some", "but", "passed"] as const;
export type Tells = (typeof tells)[number];

// What an issue is of, in the order the conditions are offered.
export const fields = ["rooms", "teams", "racks", "roles", "tags", "kinds", "names"] as const;
// custom is a custom field, which key says; one that has no value is the empty word.
export type FieldName = (typeof fields)[number] | "custom";
// One condition: the issue is of one of these, or of none of them.
export type Cond = { field: FieldName; not: boolean; key?: string; ids: number[]; words: string[] };
const byId = new Set<FieldName>(["rooms", "teams", "racks", "roles"]);
export const isById = (f: FieldName) => byId.has(f);
export const isSet = (c: Cond) => (isById(c.field) ? c.ids.length : c.words.length) > 0;

export type Hours = { always: boolean; days: number[]; from: string; to: string; outside: "none" | "critical" };

// What a ticket is like, with nothing left out: an empty one is what the service does by itself.
export type Ticket = Required<Omit<S["AlertTicket"], "fields">> & { fields: string };
// withScheme is an address as it was meant: somebody who types jira.example.com means https.
export const withScheme = (server: string) => (server.trim() && !server.includes("://") ? `https://${server.trim()}` : server);
// samePlace is whether two channels that open tickets go to the same server, however its address is written, and for a
// ServiceNow to the same table: the server's own check (model.SamePlace), for what the form says before it is saved.
export function samePlace(a: Pick<Form, "kind" | "server" | "ticket">, b: Pick<Form, "kind" | "server" | "ticket">): boolean {
  const at = (f: typeof a) => {
    try {
      const u = new URL(f.server.trim());
      return u.host.replace(/:(80|443)$/, "") + u.pathname.replace(/\/+$/, "") + (f.kind === "servicenow" ? ` ${f.ticket.type.trim() || "incident"}` : "");
    } catch {
      return f.server.trim();
    }
  };
  return at(a) === at(b);
}
export const isCloud = (server: string) => /^https?:\/\/[^/]*\.atlassian\.net(\/|$)/i.test(server.trim());

export type Form = {
  name: string; kind: Kind; enabled: boolean; address: string; secret: string; unsigned: boolean;
  mail_host: string; mail_port: string; mail_security: Security; mail_user: string; mail_from: string; mail_to: string[];
  level: "warning" | "critical"; tells: Tells; groups: string[]; codes: string[]; butGroups: string[]; butCodes: string[];
  where: Cond[]; hours: Hours; after_minutes: number;
  tell_ended: boolean; tell_acked: boolean; repeat_hours: number; pass_to: number; pass_after_minutes: number; alive_minutes: number;
  language: Locale; title_template: string; line_template: string;
  server: string; account: string; target: string; target_name: string; ticket: Ticket; existing: boolean;
};

const noTicket: Ticket = { edition: "cloud", project: "", type: "", priority_critical: "", priority_warning: "", assignee: "", assignee_name: "", group: "", group_name: "", labels: [], over_state: "", resolution: "", same_hours: 24, fields: "" };
const ticketOf = (k?: S["AlertTicket"]): Ticket => ({ ...noTicket, ...k, labels: k?.labels ?? [], same_hours: k?.same_hours || 24, fields: k?.fields && Object.keys(k.fields).length ? JSON.stringify(k.fields, null, 2) : "" });

// fieldsOf reads the fields that are typed as JSON: null when they are no object.
export function fieldsOf(text: string): Record<string, unknown> | null {
  if (!text.trim()) return {};
  try {
    const v: unknown = JSON.parse(text);
    return v && typeof v === "object" && !Array.isArray(v) ? (v as Record<string, unknown>) : null;
  } catch {
    return null;
  }
}

export function shape(c: S["AlertChannel"] | undefined, locale: Locale): Form {
  const only = c?.only ?? {}, except = c?.except ?? {};
  const where: Cond[] = [];
  const add = (field: FieldName, not: boolean, ids: number[] = [], words: string[] = []) => (ids.length || words.length) && where.push({ field, not, ids, words });
  for (const not of [false, true]) {
    const from = not ? except : only;
    add("rooms", not, not ? except.room_ids : c?.room_ids);
    add("teams", not, from.team_ids);
    add("racks", not, from.rack_ids);
    add("roles", not, from.role_ids);
    add("tags", not, [], from.tags);
    add("kinds", not, [], from.kinds);
    add("names", not, [], from.names);
    for (const rule of from.fields ?? []) {
      const [key = "", ...value] = rule.split("=");
      const was = where.find((c) => c.key === key && c.not === not);
      if (was) was.words.push(value.join("="));
      else where.push({ field: "custom", key, not, ids: [], words: [value.join("=")] });
    }
  }
  const some = !!(c?.codes?.length || c?.groups?.length);
  const but = !!(except.codes?.length || except.groups?.length);
  const h = c?.hours;
  return {
    name: c?.name ?? "", kind: (c?.kind as Kind) ?? kinds[0]!, enabled: c?.enabled ?? true, address: "", secret: "", unsigned: false,
    mail_host: c?.mail_host ?? "", mail_port: String(c?.mail_port || 587), mail_security: (c?.mail_security as Security) || "starttls", mail_user: c?.mail_user ?? "", mail_from: c?.mail_from ?? "", mail_to: c?.mail_to ?? [],
    level: (c?.level as Form["level"]) ?? "warning", tells: c?.passed_only ? "passed" : some ? "some" : but ? "but" : "all",
    groups: c?.groups ?? [], codes: c?.codes ?? [], butGroups: except.groups ?? [], butCodes: except.codes ?? [],
    where, hours: h?.days?.length ? { always: false, days: h.days, from: h.from ?? "", to: h.to ?? "", outside: h.outside ?? "none" } : { always: true, days: [1, 2, 3, 4, 5], from: "09:00", to: "18:00", outside: "critical" },
    after_minutes: c?.after_minutes ?? 0, tell_ended: c?.tell_ended ?? true,
    // A new channel says who has seen an issue; one from before that was possible goes on as it was.
    tell_acked: c ? !!c.tell_acked : true, repeat_hours: c?.repeat_hours ?? 0, pass_to: c?.pass_to ?? 0, pass_after_minutes: c?.pass_after_minutes || 30, alive_minutes: c?.alive_minutes ?? 0,
    language: (c?.language as Locale) ?? locale, title_template: c?.title_template ?? "", line_template: c?.line_template ?? "",
    server: c?.server ?? "", account: c?.account ?? "", target: c?.target ?? "", target_name: c?.target_name ?? "", ticket: ticketOf(c?.ticket), existing: false,
  };
}

export function bodyOf(f: Form, made: boolean): S["AlertChannelInput"] {
  const mail = f.kind === "email";
  const hook = byWebhook(f.kind);
  const { fields, ...ticket } = f.ticket;
  const pick = (field: FieldName, not: boolean) => f.where.find((c) => c.field === field && c.not === not);
  const devices = (not: boolean) => ({ rack_ids: pick("racks", not)?.ids ?? [], team_ids: pick("teams", not)?.ids ?? [], role_ids: pick("roles", not)?.ids ?? [], tags: pick("tags", not)?.words ?? [], kinds: (pick("kinds", not)?.words ?? []) as NonNullable<S["AlertDevices"]["kinds"]>, names: pick("names", not)?.words ?? [], ...customOf(not) });
  const customOf = (not: boolean) => {
    const rules = f.where.filter((c) => c.field === "custom" && c.not === not).flatMap((c) => c.words.map((w) => `${c.key}=${w}`));
    return rules.length ? { fields: rules } : {};
  };
  type Groups = NonNullable<S["AlertExcept"]["groups"]>;
  const but = f.tells === "but" || f.tells === "some";
  return {
    name: f.name.trim(), kind: f.kind, enabled: f.enabled, language: f.language, level: f.level, after_minutes: f.after_minutes, tell_ended: f.tell_ended, tell_acked: f.tell_acked,
    groups: (f.tells === "some" ? f.groups : []) as Groups, codes: f.tells === "some" ? f.codes : [], passed_only: f.tells === "passed",
    room_ids: pick("rooms", false)?.ids ?? [], only: devices(false),
    except: { ...devices(true), room_ids: pick("rooms", true)?.ids ?? [], groups: (but ? f.butGroups : []) as Groups, codes: but ? f.butCodes : [] },
    hours: f.hours.always ? {} : { days: f.hours.days, from: f.hours.from, to: f.hours.to, outside: f.hours.outside },
    repeat_hours: f.repeat_hours, ...(f.pass_to ? { pass_to: f.pass_to, pass_after_minutes: f.pass_after_minutes } : {}), alive_minutes: f.alive_minutes,
    title_template: f.title_template.trim(), line_template: f.line_template.trim(), mail_security: f.mail_security,
    // What is not typed is not sent, and stays as it is.
    ...(mail
      ? { mail_host: f.mail_host.trim(), mail_port: Number(f.mail_port), mail_user: f.mail_user.trim(), mail_from: f.mail_from.trim(), mail_to: f.mail_to }
      : !hook
        ? {
            server: f.server.trim(), account: f.account.trim(), target: f.target.trim(), ...(f.kind === "telegram" ? { target_name: f.target_name } : {}),
            ...(opensTickets(f.kind) ? { ticket: { ...ticket, project: ticket.project.trim(), type: ticket.type.trim(), ...(f.kind === "servicenow" ? { edition: undefined } : {}), fields: fieldsOf(fields) ?? {} } } : {}),
            ...(ofEach(f.kind) && f.existing ? { existing: true } : {}),
          }
        : f.address.trim() || !made
          ? { address: f.address.trim() }
          : {}),
    ...(f.secret ? { secret: f.secret } : f.unsigned ? { secret: "" } : {}),
  };
}

// reaches is whether it is said where a channel goes and who asks there. stored is whether the secret that is kept is
// that of the same server and account.
export function reaches(f: Form, stored: boolean): boolean {
  const secret = !!f.secret.trim() || stored;
  switch (f.kind) {
    case "telegram":
      return secret && !!f.target.trim();
    case "ntfy":
      return !!f.target.trim();
    case "pagerduty":
      return secret;
    case "jira":
    case "servicenow":
      return signsIn(f, stored) && (f.kind === "servicenow" || (!!f.ticket.project.trim() && !!f.ticket.type.trim()));
  }
  return false;
}

// signsIn is whether enough is there to ask the service what there is to choose.
export const signsIn = (f: Pick<Form, "kind" | "server" | "account" | "secret" | "ticket">, stored: boolean): boolean =>
  (!!f.secret.trim() || stored) && (f.kind === "telegram" || (/^https?:\/\/[^/]/i.test(f.server.trim()) && (f.kind !== "jira" || f.ticket.edition !== "cloud" || !!f.account.trim())));

const clock = /^([01]\d|2[0-3]):[0-5]\d$/;
export const isClock = (s: string) => clock.test(s);

// isWhole is whether every condition that was begun says something: half of one is not saved, as it would hold for
// everything.
export const isWhole = (f: Form): boolean =>
  (f.tells !== "some" || f.groups.length + f.codes.length > 0) && (f.tells !== "but" || f.butGroups.length + f.butCodes.length > 0) && f.where.every(isSet) && (!opensTickets(f.kind) || fieldsOf(f.ticket.fields) !== null) && (f.hours.always || (f.hours.days.length > 0 && isClock(f.hours.from) && isClock(f.hours.to)));
