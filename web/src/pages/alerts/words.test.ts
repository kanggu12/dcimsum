import { describe, expect, it } from "vitest";
import type { S } from "../../api/client";
import { translate } from "../../i18n";
import { tellsText } from "./words";

const channel = (c: Partial<S["AlertChannel"]>) => ({ level: "warning", codes: [], room_ids: [], after_minutes: 0, ...c }) as S["AlertChannel"];
const said = (locale: "en" | "ko", c: Partial<S["AlertChannel"]>) => tellsText((k, v) => translate(locale, k, v), channel(c));

// Each part reads well alone and is put into another: "lasting 10 min or more or more" was
// made of two that did.
describe("what a channel tells of", () => {
  it("is one sentence in both languages", () => {
    expect(said("en", { level: "critical", after_minutes: 10 })).toBe("Critical only, lasting 10 min or more");
    expect(said("ko", { level: "critical", after_minutes: 10 })).toBe("심각한 문제만, 10분 이상 지속");
    expect(said("en", { codes: ["ssh", "bmc"], after_minutes: 120 })).toMatch(/^2 issue types, lasting 2 h or more$/);
  });
});
