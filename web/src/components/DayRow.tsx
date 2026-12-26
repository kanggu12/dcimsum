// DayRow is the day over the rows of a list that goes back in time: the rows under it have only their times.
import { formatTime, useT } from "../i18n";
import { dayOf } from "../lib/bydays";
import { daysLeft } from "../lib/reserve";
import { timeWriter } from "../lib/writers";
import { useThisDay } from "./Calendar";

// ClockTime is the time of a day for a row under it, and with its date where it is of another day than the row: a job that
// ended after midnight.
export function ClockTime({ at, day, seconds }: { at: string | null | undefined; day: string; seconds?: boolean }) {
  const ctx = useT();
  if (!at) return null;
  if (dayOf(at, ctx.tz) !== day) return <span className="tabular-nums">{formatTime(ctx, at)}</span>;
  return <span className="tabular-nums">{formatTime(ctx, at, seconds ? "clock" : "minute")}</span>;
}

export function DayRow({ day, cols }: { day: string; cols: number }) {
  const { t, locale } = useT();
  const today = useThisDay();
  const back = daysLeft(today, day);
  const said = timeWriter(locale === "ko" ? "ko-KR" : "en-GB", {
    weekday: "long",
    day: "numeric",
    month: "long",
    ...(day.slice(0, 4) !== today.slice(0, 4) && { year: "numeric" }),
    timeZone: "UTC",
  }).format(new Date(`${day}T12:00:00Z`));
  return (
    <tr className="row-group">
      <th colSpan={cols} scope="rowgroup">
        {back === 0 || back === 1 ? (
          <>
            {t(back === 0 ? "day.today" : "day.yesterday")}
            <span className="ml-2.5 font-normal text-ink-3">{said}</span>
          </>
        ) : (
          said
        )}
      </th>
    </tr>
  );
}
