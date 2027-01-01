import { expect, test } from "vitest";
import { loadWords, translate } from "../i18n";
import { axisOf, byModel, byRole, heirOf, inputOf, lanesOf, lineOf, mainCause, newRca, nextPart, ofWhat, onPaper, rcaText, sayEntry, spotOf, titleOf, type Cause, type Entry, type Rca } from "./rca";

const at = (min: number) => new Date(Date.UTC(2027, 0, 5, 9, min)).toISOString();
const entry = (id: number, e: Partial<Entry>): Entry => ({ id, at: at(id % 60), kind: "log", level: "info", text: "", actor: "", device_name: "cn017", pinned: false, hidden: false, ...e }) as Entry;
const report = (r: Partial<Rca>): Rca => ({ id: 1, version: 3, title: "Power lost", state: "draft", severity: "major", by: "ana", started_at: at(0), numbers: { devices: 1, rooms: 0, lasted_s: 1800, noticed_s: 300, down_s: 0, open: 0, late: 0 }, things: [], issues: [], causes: [], actions: [], entries: [], ...r }) as unknown as Rca;
const cause = (role: Cause["role"], text: string): Cause => ({ role, kind: "power", text, whys: [] });
const en = async () => (await loadWords("en"), (k: string, v?: Record<string, string | number>) => translate("en", k, v));
const ko = async () => (await loadWords("ko"), (k: string, v?: Record<string, string | number>) => translate("ko", k, v));

test("a new report is begun with its issues in the address", () => {
  expect(newRca()).toBe("/rca?add=1");
  expect(newRca([4, 9])).toBe("/rca?add=1&issue=4,9");
});

test("the root cause comes first, and each keeps the place by which it is changed", () => {
  const r = report({ causes: [cause("factor", "no spare"), cause("trigger", "breaker"), cause("root", "overload")] });
  expect(byRole(r.causes).map((c) => [c.cause.text, c.at])).toEqual([["overload", 2], ["breaker", 1], ["no spare", 0]]);
  expect(mainCause(r)?.text).toBe("overload");
  expect(mainCause(report({}))).toBeUndefined();
});

test("one of a list is found again in what somebody else saved, by what it says", () => {
  const [a, b, c, d] = ["a", "b", "c", "d"].map((x) => cause("factor", x)) as [Cause, Cause, Cause, Cause];
  // One came before it, and of two that say the same it is the nearest.
  expect(spotOf(b, 1, [d, a, b])).toBe(2);
  expect(spotOf(a, 2, [a, b, { ...a }])).toBe(2);
  // Changed or taken out it is not there as it was.
  expect(spotOf(b, 1, [a, { ...b, text: "other" }])).toBe(-1);
  expect(spotOf(b, 1, null)).toBe(-1);
  // heirOf also finds the one that was changed, where as many are left.
  expect(heirOf([a, b], 1, [d, a, b])).toBe(2);
  expect(heirOf([a, b], 1, [a, { ...b, text: "other" }])).toBe(1);
  expect(heirOf([a, b, c], 1, [d, a, { ...b, text: "other" }, c])).toBe(2);
  expect(heirOf([a, b], 1, [a])).toBe(-1);
});

test("what comes next is the first part that says nothing, and nothing once it is done", () => {
  expect(nextPart(report({}))).toBe("summary");
  expect(nextPart(report({ summary: " \n" }))).toBe("summary");
  expect(nextPart(report({ summary: "a", impact: "b", causes: [cause("root", "c")] }))).toBe("actions");
  expect(nextPart(report({ state: "done" }))).toBeUndefined();
});

test("what the server works out is not sent back to it", () => {
  const r = report({ issues: [{ issue_id: 7, device_name: "cn017", opened_at: at(0) }], actions: [{ kind: "fix", text: "a", late: true, work: { id: 2, name: "w", state: "open" }, work_order_id: 2 }] } as never);
  expect(inputOf(r).issues).toEqual([{ issue_id: 7 }]);
  expect(inputOf(r).actions).toEqual([{ kind: "fix", text: "a", work_order_id: 2 }]);
  expect(Object.keys(inputOf(r))).not.toContain("numbers");
});

test("a report is named by what is wrong, with what, and where when that is one rack", async () => {
  const t = await en();
  const issue = (code: string, device_name: string, rack_name = "A04") => ({ code, level: "critical", subject: "", device_name, rack_name }) as never;
  expect(titleOf(t, "en", [])).toBe("");
  expect(titleOf(t, "en", [issue("power.over", "cn017")])).toContain("cn017");
  expect(titleOf(t, "en", [issue("power.over", "cn017"), issue("power.over", "cn018"), issue("psu", "cn018")])).toBe(t("rca.auto.rack", { fault: t("issue.power.over"), n: 2, rack: "A04" }));
  expect(titleOf(t, "en", [issue("power.over", "cn017"), issue("power.over", "cn018", "B01")])).toBe(t("rca.auto.many", { fault: t("issue.power.over"), n: 2 }));
});

test("the first thing stands for all of them in a list", async () => {
  const t = await en();
  expect(ofWhat(t, { things: [] })).toBe("");
  expect(ofWhat(t, { things: [{ device_id: 1, name: "cn017" }] })).toBe("cn017");
  expect(ofWhat(t, { things: [{ device_id: null, room_id: 1, place: "Hall A" }, { device_id: 1, name: "cn017" }] })).toBe("Hall A and 1 more");
});

test("the paper names the devices by their model", () => {
  const device = (name: string, model: string) => ({ device_id: 1, name, model });
  expect(byModel([device("cn010", "EX-2200"), { device_id: null, room_id: 2, place: "Hall A" }, device("leaf", "EN-4800"), device("cn9", "EX-2200")])).toEqual(["cn9, cn010 (EX-2200)", "leaf (EN-4800)", "Hall A"]);
  expect(byModel(undefined)).toEqual([]);
});

test("the lines of a timeline say what they are in words", async () => {
  const t = await ko();
  const say = (e: Partial<Entry>) => lineOf(sayEntry(t, "ko", entry(1, e), () => "09:30"));
  expect(say({ kind: "note", text: "차단기를 올림" })).toBe("메모: 차단기를 올림");
  expect(say({ kind: "log", said: { source: "bmc", kind: "psu", part: "PSU2", message: "AC lost", times: 3, last: at(30) } as never })).toBe("BMC: PSU2 AC lost, 09:30까지 3번");
  expect(say({ kind: "issue_opened", said: { issue_id: 4, issue: { code: "unreachable", level: "critical", subject: "" } } as never })).toContain("이슈 발생: ");
  expect(say({ kind: "window", said: { name: "UPS 점검", until: at(40) } as never })).toBe("점검: UPS 점검, 09:30까지");
});

test("the paper has every line of a short timeline, and of a long one those that tell the story", () => {
  const few = [entry(1, {}), entry(2, { hidden: true }), entry(3, { kind: "note" })];
  expect(onPaper(few).list.map((e) => e.id)).toEqual([1, 3]);
  const many = Array.from({ length: 60 }, (_, i) => entry(i + 1, { pinned: i === 20, kind: i < 5 ? "issue_opened" : "log" }));
  expect(onPaper(many).list.map((e) => e.id)).toEqual([1, 2, 3, 4, 5, 21]);
  expect(onPaper(many).left).toBe(54);
  // A whole hall that lost its power: what somebody marked is there, however late it came.
  const hall = Array.from({ length: 300 }, (_, i) => entry(i + 1, { kind: "issue_opened", pinned: i === 299 }));
  expect(onPaper(hall).list).toHaveLength(80);
  expect(onPaper(hall).list.at(-1)?.id).toBe(300);
});

test("the picture has a lane for each device, by what began first, and ends at now while something goes on", () => {
  const issue = (issue_id: number, device_id: number, from: number, to?: number) => ({ issue_id, device_id, device_name: `cn${device_id}`, opened_at: at(from), closed_at: to === undefined ? undefined : at(to), issue: { code: "psu", level: "warning", subject: "" } });
  const r = report({ ended_at: at(40), issues: [issue(1, 18, 5, 30), issue(2, 17, 0, 40), issue(3, 18, 32, 35), { issue_id: 4, device_id: 19, device_name: "cn19" }] } as never);
  const lanes = lanesOf(r);
  // One whose times nobody knows has nothing to draw.
  expect(lanes.map((l) => [l.name, l.spans.map((s) => s.id)])).toEqual([["cn17", [2]], ["cn18", [1, 3]]]);
  const now = Date.parse(at(59));
  const over = axisOf({ ...r, issues: r.issues!.slice(0, 3) }, now);
  expect(over.from).toBeLessThan(Date.parse(at(0)));
  expect(over.to).toBeGreaterThan(Date.parse(at(40)));
  expect(over.to).toBeLessThan(now);
  expect(axisOf({ ...r, ended_at: undefined }, now).to).toBe(now);
});

test("the text has each part that says something, and no heading of one that does not", async () => {
  const t = await en();
  const text = rcaText(t, "en", report({ summary: "The rack went dark.", causes: [{ ...cause("root", "overload"), whys: ["one feed", "no check"] }], actions: [{ kind: "prevent", text: "Balance", owner: "Kim", due_on: "2027-02-01", done_on: null }], entries: [entry(1, { kind: "note", text: "Breaker reset" }), entry(2, { kind: "note", text: "secret", hidden: true })] } as never), () => "09:30", () => "30 min");
  expect(text).toContain("Power lost\n");
  expect(text).toContain("[Summary]\nThe rack went dark.");
  expect(text).toContain("- Root cause (Power): overload\n  1. one feed\n    2. no check");
  expect(text).toContain("- [ ] Prevention: Balance (Kim, Due 2027-02-01)");
  expect(text).toContain("09:30  cn017  Note: Breaker reset");
  expect(text).not.toContain("secret");
  expect(text).not.toContain("[Impact]");
});
