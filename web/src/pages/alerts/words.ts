// The words of alerts that the channels and the log share.
import type { S } from "../../api/client";
import type { Translate } from "../../lib/facts";

// whyText is why a message did not arrive: in words, with the answer's number when there was one.
export function whyText(t: Translate, s: { error: string; status?: number | null }): string {
  const key = `alerts.why.${s.error}`;
  const text = t(key);
  const words = text === key ? s.error : text;
  return s.status ? `${words} (${s.status})` : words;
}

export const afterText = (t: Translate, min: number): string => (min >= 60 && min % 60 === 0 ? t("alerts.after.hours", { n: min / 60 }) : t("alerts.after.min", { n: min }));

// tellsText is what a channel tells of, in one line.
export function tellsText(t: Translate, c: S["AlertChannel"]): string {
  const picked = !!c.codes?.length;
  return [
    // "Every issue, 3 kinds" would contradict itself: the kinds say it.
    picked && c.level !== "critical" ? "" : t(`alerts.rule.${c.level === "critical" ? "critical" : "warning"}`),
    picked ? t("alerts.rule.codes", { n: c.codes!.length }) : "",
    c.room_ids?.length ? t("alerts.rule.rooms", { n: c.room_ids.length }) : "",
    c.after_minutes ? t("alerts.rule.after", { time: afterText(t, c.after_minutes) }) : "",
  ]
    .filter(Boolean)
    .join(", ");
}
