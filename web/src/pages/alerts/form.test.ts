import { describe, expect, it } from "vitest";
import type { S } from "../../api/client";
import { translate } from "../../i18n";
import { bodyOf, fieldsOf, isCloud, isWhole, kinds, reaches, samePlace, shape, signsIn, withScheme } from "./form";
import { hoursText, whatText, whereText, type Names } from "./words";

const channel = (c: Partial<S["AlertChannel"]>) => ({ name: "ops", kind: "slack", enabled: true, level: "warning", tell_ended: true, language: "en", mail_port: 0, ...c }) as S["AlertChannel"];
const names = { rooms: new Map([[1, "Hall A"]]), racks: new Map([[7, "A01"]]), roles: new Map([[3, "GPU node"]]), teams: new Map([[5, "Research"]]) };
const said = (locale: "en" | "ko") => (k: string, v?: Record<string, string | number>) => translate(locale, k, v);

// A channel that is opened and saved with nothing changed says to the server what it was.
describe("a channel in its form", () => {
  const all = channel({
    level: "critical", groups: ["hardware"], codes: ["ssh"], room_ids: [1], after_minutes: 5, repeat_hours: 4, pass_to: 2, pass_after_minutes: 30, tell_acked: true, alive_minutes: 15, title_template: "{title}", line_template: "{device}",
    only: { rack_ids: [7], team_ids: [5], role_ids: [3], tags: ["ml"], kinds: ["server"], names: ["gpu*"] },
    except: { room_ids: [9], tags: ["test"], names: ["gpu9*"], codes: ["gpu_ecc"] },
    hours: { days: [1, 2], from: "22:00", to: "06:00", outside: "critical" },
  });
  it("comes back as it went in", () => {
    const b = bodyOf(shape(all, "en"), true);
    for (const k of ["level", "groups", "codes", "room_ids", "after_minutes", "repeat_hours", "pass_to", "pass_after_minutes", "tell_acked", "alive_minutes", "title_template", "line_template", "only", "hours"] as const) expect(b[k], k).toEqual(all[k]);
    expect(b.except).toEqual({ rack_ids: [], team_ids: [], role_ids: [], kinds: [], groups: [], ...all.except });
    expect(b.passed_only).toBe(false);
  });
  it("keeps what it picks by in custom fields, each a condition of its own", () => {
    const c = channel({ only: { fields: ["team=Operations", "contract=A=1, B", "team="] }, except: { fields: ["leased=true"] } });
    const f = shape(c, "en");
    expect(f.where).toEqual([
      { field: "custom", key: "team", not: false, ids: [], words: ["Operations", ""] },
      { field: "custom", key: "contract", not: false, ids: [], words: ["A=1, B"] },
      { field: "custom", key: "leased", not: true, ids: [], words: ["true"] },
    ]);
    const b = bodyOf(f, true);
    expect(b.only?.fields).toEqual(["team=Operations", "team=", "contract=A=1, B"]);
    expect(b.except?.fields).toEqual(["leased=true"]);
    const custom = new Map([["team", { key: "team", name: "Team", kind: "choice" }], ["leased", { key: "leased", name: "Leased", kind: "boolean" }]]) as unknown as NonNullable<Names["custom"]>;
    // One that is gone is named by its key.
    expect(whereText(said("en"), f.where, { ...names, custom })).toBe("Team: Operations, Not filled in, contract: A=1, B, not Leased: Yes");
  });
  it("keeps the kinds that an upgrade left out of one that tells of every kind", () => {
    const f = shape(channel({ except: { codes: ["backup.failed", "secret.old"] } }), "en");
    expect(f.tells).toBe("but");
    expect(bodyOf(f, true).except?.codes).toEqual(["backup.failed", "secret.old"]);
    // What was not there to choose is not turned on by saving.
    expect(f.tell_acked).toBe(false);
  });
  it("is not saved with half a condition, which would hold for everything", () => {
    const f = shape(undefined, "en");
    expect(isWhole(f)).toBe(true);
    expect(isWhole({ ...f, tells: "some" })).toBe(false);
    expect(isWhole({ ...f, where: [{ field: "racks", not: false, ids: [], words: [] }] })).toBe(false);
    expect(isWhole({ ...f, hours: { ...f.hours, always: false, to: "25:00" } })).toBe(false);
    expect(isWhole({ ...f, hours: { ...f.hours, always: false, days: [] } })).toBe(false);
  });
  it("reads as a sentence in both languages", () => {
    const f = shape(all, "ko");
    expect(whatText(said("ko"), f)).toBe("하드웨어, SSH 수집 실패, 심각한 이슈만, GPU ECC 오류 제외");
    expect(whereText(said("ko"), f.where, names)).toBe("서버룸 Hall A, 팀 Research, 랙 A01, 역할 GPU node, 태그 ml, 장비 종류 서버, 이름 gpu*, 서버룸 삭제됨 제외, 태그 test 제외, 이름 gpu9* 제외".replace("삭제됨", translate("ko", "views.gone")));
    expect(hoursText(said("en"), f.hours)).toBe("Mon, Tue 22:00 to 06:00, critical only at other times");
    expect(hoursText(said("ko"), shape(undefined, "ko").hours)).toBe("항상");
  });
});

// What each kind of channel is asked for, and what of it is sent.
describe("a channel to a service", () => {
  const jira = channel({ kind: "jira", server: "https://example.atlassian.net", account: "ops@example.com", ticket: { edition: "cloud", project: "OPS", type: "Task", priority_critical: "High", labels: ["dc"], over_state: "Done", same_hours: 48, fields: { components: [{ name: "DC" }] } } });
  it("comes back as it went in, without what other kinds have", () => {
    const b = bodyOf(shape(jira, "en"), true);
    expect([b.server, b.account]).toEqual([jira.server, jira.account]);
    expect(b.ticket).toEqual({ ...jira.ticket, priority_warning: "", assignee: "", assignee_name: "", group: "", group_name: "", resolution: "" });
    // The token is not sent when it was not typed, and stays as it is.
    for (const k of ["secret", "address", "mail_host", "existing"]) expect(b, k).not.toHaveProperty(k);
    expect(bodyOf(shape(channel({ kind: "slack" }), "en"), true)).not.toHaveProperty("ticket");
    expect(bodyOf(shape(channel({ kind: "ntfy", target: " duty " }), "en"), true)).toMatchObject({ target: "duty", server: "" });
  });
  it("takes in the issues there are only when that was asked for", () => {
    const f = shape(jira, "en");
    expect(bodyOf({ ...f, existing: true }, false).existing).toBe(true);
    expect(bodyOf({ ...f, kind: "telegram", existing: true }, false)).not.toHaveProperty("existing");
  });
  it("signs in to a Jira Cloud with an account, and to a Data Center with a token alone", () => {
    const f = { ...shape(jira, "en"), secret: "t" };
    expect(signsIn(f, false)).toBe(true);
    expect(signsIn({ ...f, account: "" }, false)).toBe(false);
    expect(signsIn({ ...f, account: "", ticket: { ...f.ticket, edition: "data_center" } }, false)).toBe(true);
    expect(signsIn({ ...f, server: "example" }, false)).toBe(false);
    expect(signsIn({ ...f, secret: "" }, false)).toBe(false);
    expect(signsIn({ ...f, secret: "" }, true)).toBe(true);
    expect(["https://example.atlassian.net/", "http://jira.example.com", "https://atlassian.net.example.com"].map(isCloud)).toEqual([true, false, false]);
  });
  it("is saved once it is said where it goes", () => {
    const f = shape(undefined, "en");
    expect(reaches({ ...f, kind: "telegram", secret: "t" }, false)).toBe(false);
    expect(reaches({ ...f, kind: "telegram", secret: "t", target: "-1" }, false)).toBe(true);
    expect(reaches({ ...f, kind: "ntfy", target: "duty" }, false)).toBe(true);
    expect(reaches({ ...f, kind: "pagerduty" }, false)).toBe(false);
    const j = { ...shape(jira, "en"), secret: "t" };
    expect(reaches(j, false)).toBe(true);
    expect(reaches({ ...j, ticket: { ...j.ticket, project: " " } }, false)).toBe(false);
  });
  it("is not saved with fields that are no JSON object", () => {
    expect([fieldsOf(""), fieldsOf('{"a":1}'), fieldsOf("[1]"), fieldsOf("{a"), fieldsOf("null")]).toEqual([{}, { a: 1 }, null, null, null]);
    const f = shape(jira, "en");
    expect(isWhole({ ...f, ticket: { ...f.ticket, fields: "{" } })).toBe(false);
    // What is in the box of another kind does not hold this one up.
    expect(isWhole({ ...f, kind: "ntfy", ticket: { ...f.ticket, fields: "{" } })).toBe(true);
  });
  it("begins with the first kind there is to pick, so that its list opens at its top", () => {
    expect(shape(undefined, "en").kind).toBe(kinds[0]);
  });
  it("takes an address without its scheme as it was meant", () => {
    expect(["jira.example.com", " team.atlassian.net ", "http://jira.example.com", ""].map(withScheme)).toEqual(["https://jira.example.com", "https://team.atlassian.net", "http://jira.example.com", ""]);
  });
  it("knows its server however that is written, and another one", () => {
    const at = (server: string, type = "") => ({ kind: "jira" as const, server, ticket: { ...shape(jira, "en").ticket, type } });
    const same = (a: string, b: string) => samePlace(at(a), at(b));
    expect([same("https://jira.example.com", "http://JIRA.example.com:443/"), same("https://a.example.com/jira", "https://a.example.com/jira/"), same("https://jira.example.com", "https://jira2.example.com"), same("https://a.example.com/one", "https://a.example.com/two")]).toEqual([true, true, false, false]);
    // The type of a Jira's tickets is no other place, and the table of a ServiceNow is.
    expect(samePlace(at("https://a.example.com", "Task"), at("https://a.example.com", "Bug"))).toBe(true);
    const desk = (type: string) => ({ ...at("https://a.example.com", type), kind: "servicenow" as const });
    expect([samePlace(desk(""), desk("incident")), samePlace(desk("incident"), desk("u_facility"))]).toEqual([true, false]);
  });
  it("keeps the name of a chat beside its number", () => {
    const f = shape(channel({ kind: "telegram", target: "-100123", target_name: "Night crew" }), "en");
    expect(bodyOf(f, true)).toMatchObject({ target: "-100123", target_name: "Night crew" });
    expect(bodyOf({ ...f, kind: "ntfy" }, true)).not.toHaveProperty("target_name");
  });
});
