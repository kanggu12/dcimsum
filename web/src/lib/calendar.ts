// Days as the pages write them, "2027-03-31", and the months a calendar turns through. A day is counted by the calendar and
// not by hours, as one is not always 24 of them long.
import { daysOn } from "./reserve";

export const isDay = (s: string): boolean => /^\d{4}-\d{2}-\d{2}$/.test(s) && !Number.isNaN(Date.parse(`${s}T00:00:00Z`)) && daysOn(s, 0) === s;

// monthOf is the month a day is in, "2027-03".
export const monthOf = (day: string): string => day.slice(0, 7);

// monthsOn is the month so many after another, or before it.
export function monthsOn(month: string, n: number): string {
  const [y, m] = month.split("-").map(Number) as [number, number];
  const at = y * 12 + (m - 1) + n;
  return `${String(Math.floor(at / 12)).padStart(4, "0")}-${String((((at % 12) + 12) % 12) + 1).padStart(2, "0")}`;
}

// inMonth is the day of another month with the same number, or its last where it is shorter.
export function inMonth(day: string, month: string): string {
  const last = daysOn(`${monthsOn(month, 1)}-01`, -1);
  const same = `${month}-${day.slice(8)}`;
  return same > last ? last : same;
}

// weekdayOf is 1 for Monday to 7 for Sunday, as the days of an alert channel are counted.
export const weekdayOf = (day: string): number => ((new Date(`${day}T00:00:00Z`).getUTCDay() + 6) % 7) + 1;

// daysOfMonth are the six weeks a month is drawn in, from a Monday: always six, so that the calendar is as high for every
// month and what is under it does not move as it is turned.
export function daysOfMonth(month: string): string[] {
  const first = `${month}-01`;
  const from = daysOn(first, 1 - weekdayOf(first));
  return Array.from({ length: 42 }, (_, i) => daysOn(from, i));
}

// clocks are the times of a day that are offered, every half hour. One that is set and is none of them is among them too.
export function clocks(own = ""): string[] {
  const all = Array.from({ length: 48 }, (_, i) => `${String(Math.floor(i / 2)).padStart(2, "0")}:${i % 2 ? "30" : "00"}`);
  return isClock(own) && !all.includes(own) ? [...all, own].sort() : all;
}

export const isClock = (s: string): boolean => /^([01]\d|2[0-3]):[0-5]\d$/.test(s);
