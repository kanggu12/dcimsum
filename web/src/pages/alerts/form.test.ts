import { describe, expect, it } from "vitest";
import type { S } from "../../api/client";
import { translate } from "../../i18n";
import { bodyOf, isWhole, shape } from "./form";
import { hoursText, whatText, whereText } from "./words";

const channel = (c: Partial<S["AlertChannel"]>) => ({ name: "ops", kind: "slack", enabled: true, level: "warning", tell_ended: true, language: "en", mail_port: 0, ...c }) as S["AlertChannel"];
const names = { rooms: new Map([[1, "Hall A"]]), racks: new Map([[7, "A01"]]), roles: new Map([[3, "GPU node"]]) };
const said = (locale: "en" | "ko") => (k: string, v?: Record<string, string | number>) => translate(locale, k, v);

// A channel that is opened and saved with nothing changed says to the server what it was.
describe("a channel in its form", () => {
  const all = channel({
    level: "critical", groups: ["hardware"], codes: ["ssh"], room_ids: [1], after_minutes: 5, repeat_hours: 4, pass_to: 2, pass_after_minutes: 30, tell_acked: true, alive_minutes: 15, title_template: "{title}", line_template: "{device}",
    only: { rack_ids: [7], role_ids: [3], tags: ["ml"], kinds: ["server"], names: ["gpu*"] },
    except: { room_ids: [9], tags: ["test"], names: ["gpu9*"], codes: ["gpu_ecc"] },
    hours: { days: [1, 2], from: "22:00", to: "06:00", outside: "critical" },
  });
  it("comes back as it went in", () => {
    const b = bodyOf(shape(all, "en"), true);
    for (const k of ["level", "groups", "codes", "room_ids", "after_minutes", "repeat_hours", "pass_to", "pass_after_minutes", "tell_acked", "alive_minutes", "title_template", "line_template", "only", "hours"] as const) expect(b[k], k).toEqual(all[k]);
    expect(b.except).toEqual({ rack_ids: [], role_ids: [], kinds: [], groups: [], ...all.except });
    expect(b.passed_only).toBe(false);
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
    expect(whatText(said("ko"), f)).toBe("하드웨어, SSH 수집 실패, 심각한 문제만, GPU ECC 오류 제외");
    expect(whereText(said("ko"), f.where, names)).toBe("서버룸 Hall A, 랙 A01, 역할 GPU node, 태그 ml, 장비 종류 서버, 이름 gpu*, 서버룸 삭제됨 제외, 태그 test 제외, 이름 gpu9* 제외".replace("삭제됨", translate("ko", "views.gone")));
    expect(hoursText(said("en"), f.hours)).toBe("Mon, Tue 22:00 to 06:00, critical only at other times");
    expect(hoursText(said("ko"), shape(undefined, "ko").hours)).toBe("항상");
  });
});
