// The times in what was recorded. A recorded answer is as old as the site it came with, and shown as if it had been
// given now: what was read two minutes before it is read two minutes ago. The server does the same with the database
// that it begins with (MoveTimes in internal/store/movetimes.go).
const DAY = 86_400_000;
const HOUR = 3_600_000;

// moved is an answer with its times later by as long as it is ago that it was recorded, and its days by the days since,
// counted to the visitor's today. east is how many minutes the visitor's clock is ahead of UTC, which the recorder's has.
export function moved(text: string, recorded: number, now: number, east: number): string {
  const days = (Math.floor((now + east * 60_000) / DAY) - Math.floor(recorded / DAY)) * DAY;
  // A day is one where it is the whole of a value: another may be part of a name.
  return text.replace(/(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d)(\.\d+)?(Z|[+-]\d\d:?\d\d)|"(\d{4}-\d\d-\d\d)"/g, (all, time?: string, fraction = "", zone?: string, day?: string) => {
    const t = Date.parse(day ? `${day}T00:00:00Z` : `${time}Z`);
    if (Number.isNaN(t)) return all;
    if (day) return `"${new Date(t + days).toISOString().slice(0, 10)}"`;
    return new Date(t + now - recorded).toISOString().slice(0, 19) + fraction + zone;
  });
}

// asAsked is a path as it is asked for at any time: "from a week ago" has another number in it each minute.
export const asAsked = (path: string, now: number) => path.replace(/=(1\d{12})(?=&|$)/g, (_, t: string) => `=${Math.round((Number(t) - now) / HOUR)}h`);
