// The calendar of the app, and the fields that open it: a day, a day with its time, and a time of day. What is picked can be
// typed as well, in the way the pages write it, whatever the browser's language. The browser's own calendar is not used
// anywhere: it wrote days in its own way and looked like another program.
import { CalendarDays, ChevronDown, ChevronLeft, ChevronRight, Clock } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type ReactNode, type RefObject } from "react";
import { useT } from "../i18n";
import { clocks, daysOfMonth, inMonth, isClock, isDay, monthOf, monthsOn, weekdayOf } from "../lib/calendar";
import { wallOf } from "../lib/quiet";
import { daysOn } from "../lib/reserve";
import { timeWriter } from "../lib/writers";
import { DropPane } from "./DropPane";
import { useEscape } from "./Layer";
import { useListPlace } from "./listPlace";

const noon = (day: string) => new Date(`${day}T12:00:00Z`);

// useThisDay is the day it is where the installation is, as all days of the app are.
export function useThisDay(): string {
  const { tz } = useT();
  return wallOf(new Date(), tz).slice(0, 10);
}

// Calendar is one month of days to press, and by its name the twelve months of the year. to makes a stretch of it: value is
// its first day and to its last. latest is the last day there is to pick, and opens the day it is opened on where none is
// picked yet.
export function Calendar({ value, to, onPick, latest, hold, opens }: { value: string; to?: string; onPick: (day: string) => void; latest?: string; hold?: boolean; opens?: string }) {
  const { t, locale } = useT();
  const today = useThisDay();
  const picked = isDay(value) ? value : "";
  const end = to && isDay(to) ? to : "";
  // The day the arrows are on, and the month that is drawn, which is that day's.
  const [at, setAt] = useState(picked || opens || today);
  const [year, setYear] = useState<number | null>(null);
  const month = monthOf(at);
  const grid = useRef<HTMLDivElement>(null);
  // Typed in the field meanwhile, or picked by the other end of a stretch: the calendar goes there.
  useEffect(() => {
    if (picked) setAt(picked);
  }, [picked]);
  // The keyboard goes with the day it is on. It is taken from nobody else.
  const keyed = useRef(!!hold);
  useLayoutEffect(() => {
    if (!keyed.current) return;
    keyed.current = false;
    grid.current?.querySelector<HTMLElement>("[tabindex='0']")?.focus({ preventScroll: true });
  }, [at, year]);
  const go = (day: string) => {
    keyed.current = true;
    setAt(latest && day > latest ? latest : day);
  };
  const keys = (e: KeyboardEvent) => {
    const step: Record<string, () => string> = {
      ArrowLeft: () => daysOn(at, -1),
      ArrowRight: () => daysOn(at, 1),
      ArrowUp: () => daysOn(at, -7),
      ArrowDown: () => daysOn(at, 7),
      Home: () => daysOn(at, 1 - weekdayOf(at)),
      End: () => daysOn(at, 7 - weekdayOf(at)),
      PageUp: () => inMonth(at, monthsOn(month, e.shiftKey ? -12 : -1)),
      PageDown: () => inMonth(at, monthsOn(month, e.shiftKey ? 12 : 1)),
    };
    const to = step[e.key];
    if (!to) return;
    e.preventDefault();
    e.stopPropagation();
    go(to());
  };
  const turn = (n: number) => (year === null ? setAt(inMonth(at, monthsOn(month, n))) : setYear(year + n));
  const say = (how: Intl.DateTimeFormatOptions, day: string) => timeWriter(locale, { timeZone: "UTC", ...how }).format(noon(day));
  return (
    <div className="cal" role="group" aria-label={t("cal.label")}>
      <div className="cal-head">
        <button type="button" className="cal-title" aria-expanded={year !== null} aria-label={t("cal.months")} onClick={() => setYear(year === null ? Number(month.slice(0, 4)) : null)}>
          <span aria-live="polite">{year === null ? say({ year: "numeric", month: "long" }, `${month}-01`) : year}</span>
          <ChevronDown size={14} className="drop-sign" />
        </button>
        <button type="button" className="btn btn-quiet btn-icon btn-sm" onClick={() => turn(-1)} aria-label={t(year === null ? "cal.before" : "cal.year_before")} title={t(year === null ? "cal.before" : "cal.year_before")}>
          <ChevronLeft size={16} />
        </button>
        <button type="button" className="btn btn-quiet btn-icon btn-sm" disabled={!!latest && (year === null ? monthsOn(month, 1) > monthOf(latest) : `${year + 1}` > latest.slice(0, 4))} onClick={() => turn(1)} aria-label={t(year === null ? "cal.after" : "cal.year_after")} title={t(year === null ? "cal.after" : "cal.year_after")}>
          <ChevronRight size={16} />
        </button>
      </div>
      {year !== null ? (
        <div className="cal-months">
          {Array.from({ length: 12 }, (_, i) => `${year}-${String(i + 1).padStart(2, "0")}`).map((m) => (
            <button
              key={m}
              type="button"
              className="cal-month"
              aria-pressed={!!picked && monthOf(picked) === m}
              data-today={monthOf(today) === m || undefined}
              disabled={!!latest && m > monthOf(latest)}
              onClick={() => {
                setYear(null);
                go(inMonth(at, m));
              }}
            >
              {say({ month: "short" }, `${m}-01`)}
            </button>
          ))}
        </div>
      ) : (
        <div ref={grid} className="cal-days" role="grid" aria-label={say({ year: "numeric", month: "long" }, `${month}-01`)} onKeyDown={keys}>
          <div role="row" className="contents">
            {[1, 2, 3, 4, 5, 6, 7].map((d) => (
              <span key={d} role="columnheader" aria-label={t(`alerts.day.long.${d}`)} className="cal-week">
                {t(`alerts.day.${d}`)}
              </span>
            ))}
          </div>
          {Array.from({ length: 6 }, (_, week) => (
            <div key={week} role="row" className="contents">
              {daysOfMonth(month)
                .slice(week * 7, week * 7 + 7)
                .map((day) => {
                  const on = day === picked || (!!end && day === end);
                  return (
                    <button
                      key={day}
                      type="button"
                      role="gridcell"
                      className="cal-day"
                      tabIndex={day === at ? 0 : -1}
                      aria-selected={on}
                      aria-current={day === today ? "date" : undefined}
                      aria-label={say({ dateStyle: "full" }, day)}
                      data-other={monthOf(day) !== month || undefined}
                      data-within={(!!end && !!picked && day >= picked && day <= end) || undefined}
                      disabled={!!latest && day > latest}
                      onClick={() => {
                        keyed.current = true;
                        setAt(day);
                        onPick(day);
                      }}
                    >
                      <span>{Number(day.slice(8))}</span>
                    </button>
                  );
                })}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

// Clocks is a column of the times of a day, the one that is set in its middle as it opens.
function Clocks({ value, onPick, className = "", opens = "09:00" }: { value: string; onPick: (clock: string) => void; className?: string; opens?: string }) {
  const { t } = useT();
  const list = useRef<HTMLDivElement>(null);
  const all = clocks(value);
  // The nearest one before what is set is where the list opens, and the morning or what goes before it where nothing is.
  const near = Math.max(0, all.findLastIndex((c) => c <= (isClock(value) ? value : opens)));
  useLayoutEffect(() => {
    const box = list.current;
    const row = box?.children[near] as HTMLElement | undefined;
    if (box && row) box.scrollTop = row.offsetTop - box.offsetTop - (box.clientHeight - row.offsetHeight) / 2;
    // eslint-disable-next-line react-hooks/exhaustive-deps -- once, as it opens
  }, []);
  const keys = (e: KeyboardEvent) => {
    const rows = [...(list.current?.children ?? [])] as HTMLElement[];
    const at = rows.indexOf(document.activeElement as HTMLElement);
    const to = { ArrowDown: at + 1, ArrowUp: at - 1, Home: 0, End: rows.length - 1 }[e.key];
    if (to === undefined) return;
    e.preventDefault();
    e.stopPropagation();
    rows[Math.min(rows.length - 1, Math.max(0, to))]?.focus();
  };
  return (
    <div ref={list} className={`cal-clocks ${className}`} role="listbox" aria-label={t("cal.time")} onKeyDown={keys}>
      {all.map((c, i) => (
        <button key={c} type="button" role="option" className="cal-clock" tabIndex={i === near ? 0 : -1} aria-selected={c === value} onClick={() => onPick(c)}>
          {c}
        </button>
      ))}
    </div>
  );
}

// Typed is a field to type in with a sign at its end that opens what there is to pick from under it, their right edges one
// line. Escape, a press elsewhere and Tab past its end close it, and the keyboard is back in the field.
function Typed({
  id,
  value,
  onChange,
  onLeave,
  disabled,
  invalid,
  placeholder,
  label,
  say,
  sign,
  className = "",
  wide,
  autoFocus,
  children,
}: {
  id?: string;
  value: string;
  onChange: (v: string) => void;
  onLeave?: () => void;
  disabled?: boolean;
  invalid?: boolean;
  placeholder: string;
  label?: string;
  say: string;
  sign: ReactNode;
  className?: string;
  wide?: boolean;
  autoFocus?: boolean;
  children: (close: () => void) => ReactNode;
}) {
  const [open, setOpen] = useState(false);
  const box = useRef<HTMLSpanElement>(null);
  const field = useRef<HTMLInputElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  const pane = useRef<HTMLDivElement>(null);
  const pos = useListPlace(open, setOpen, box, pane);
  const close = () => {
    setOpen(false);
    field.current?.focus({ preventScroll: true });
  };
  useEscape(close, open);
  return (
    <span ref={box} className={`relative block ${className}`}>
      <input
        ref={field}
        id={id}
        className="field mono pr-9"
        inputMode="numeric"
        placeholder={placeholder}
        // Longer than a day: one pasted from a sheet with a space before it lost its last figure.
        maxLength={40}
        autoComplete="off"
        spellCheck={false}
        autoFocus={autoFocus}
        value={value}
        disabled={disabled}
        aria-label={label}
        aria-invalid={invalid}
        data-open={open || undefined}
        onChange={(e) => onChange(e.target.value)}
        onBlur={onLeave}
        // Down opens it, as it opens any other list.
        onKeyDown={(e) => e.key === "ArrowDown" && !open && (e.preventDefault(), setOpen(true))}
      />
      {/* As tall as the field inside its line, as the password field's sign. */}
      <button ref={button} type="button" className="field-sign" disabled={disabled} onClick={() => setOpen(!open)} aria-haspopup="dialog" aria-expanded={open} aria-label={say} title={say}>
        {sign}
      </button>
      {open && (
        <DropPane
          ref={pane}
          at={pos}
          by={box as RefObject<HTMLElement | null>}
          role="dialog"
          aria-label={say}
          tabIndex={-1}
          hug={!wide}
          side="right"
          onKeyDown={(e) => {
            if (e.key !== "Tab") return;
            const stops = [...(pane.current?.querySelectorAll<HTMLElement>("button:not(:disabled):not([tabindex='-1'])") ?? [])];
            const last = e.shiftKey ? stops[0] : stops[stops.length - 1];
            if (document.activeElement !== last) return;
            e.preventDefault();
            close();
          }}
        >
          {children(close)}
        </DropPane>
      )}
    </span>
  );
}

// DateField is a day written as the pages write days, 2027-03-31, typed or picked.
export function DateField({ id, value, onChange, disabled, invalid }: { id?: string; value: string; onChange: (day: string) => void; disabled?: boolean; invalid?: boolean }) {
  const { t } = useT();
  const today = useThisDay();
  return (
    <Typed id={id} value={value} onChange={(v) => onChange(v.trim())} disabled={disabled} invalid={invalid} placeholder="YYYY-MM-DD" say={t("field.pick_day")} sign={<CalendarDays size={16} />}>
      {(close) => (
        <>
          <Calendar value={value} hold onPick={(day) => (onChange(day), close())} />
          <div className="cal-foot">
            <button type="button" className="btn btn-quiet btn-sm" onClick={() => (onChange(today), close())}>
              {t("cal.today")}
            </button>
            {value && (
              <button type="button" className="btn btn-quiet btn-sm ml-auto" onClick={() => (onChange(""), close())}>
                {t("action.clear")}
              </button>
            )}
          </div>
        </>
      )}
    </Typed>
  );
}

// partsOf are the day and the time of what stands in a field, as far as they are there.
const partsOf = (s: string): [day: string, clock: string] => {
  const words = s.trim().split(/[ T]+/);
  return [words.find(isDay) ?? "", words.find(isClock) ?? ""];
};

// MomentField is a day with its time, "2026-12-24 18:00". A day that is picked keeps the time, and a time the day: where
// there is none yet, a day comes with the next half hour, and a time is of the first day that still has it. All that is
// asked for this way is to come. after is the moment that this one comes after, the end of something after its start: a time
// alone is then the first one after it, and a day the start's own has the half hour after it.
export function MomentField({ id, value, onChange, onLeave, invalid, placeholder, autoFocus, after = "" }: { id?: string; value: string; onChange: (v: string) => void; onLeave?: () => void; invalid?: boolean; placeholder: string; autoFocus?: boolean; after?: string }) {
  const { t, tz } = useT();
  const today = useThisDay();
  const [day, clock] = partsOf(value);
  const [firstDay, firstClock] = partsOf(after);
  const soon = (d: string) => {
    if (firstClock) return d === (firstDay || today) ? (clocks().find((c) => c > firstClock) ?? "23:59") : firstClock;
    const now = wallOf(new Date(), tz).slice(11);
    return clocks().find((c) => c > now) ?? "00:00";
  };
  const dayFor = (c: string) => {
    const from = firstDay || today;
    // With nothing to come after, it comes after now.
    return c <= (firstClock || (firstDay ? "" : wallOf(new Date(), tz).slice(11, 16))) ? daysOn(from, 1) : from;
  };
  return (
    <Typed id={id} value={value} onChange={onChange} onLeave={onLeave} invalid={invalid} placeholder={placeholder} autoFocus={autoFocus} say={t("field.pick_moment")} sign={<CalendarDays size={16} />}>
      {(close) => (
        <div className="cal-moment">
          <Calendar value={day} hold opens={firstDay || undefined} onPick={(d) => onChange(`${d} ${clock || soon(d)}`)} />
          <div className="cal-beside">
            <Clocks value={clock} opens={firstClock || undefined} onPick={(c) => (onChange(`${day || dayFor(c)} ${c}`), close())} />
          </div>
        </div>
      )}
    </Typed>
  );
}

// ClockField is a time of day, "09:00".
export function ClockField({ value, onChange, onLeave, label, invalid, placeholder }: { value: string; onChange: (v: string) => void; onLeave?: () => void; label: string; invalid?: boolean; placeholder: string }) {
  const { t } = useT();
  return (
    <Typed value={value} onChange={(v) => onChange(v.trim())} onLeave={onLeave} invalid={invalid} placeholder={placeholder} label={label} say={t("field.pick_time", { name: label })} sign={<Clock size={14} />} className="w-[104px]" wide>
      {(close) => <Clocks value={value} onPick={(c) => (onChange(c), close())} className="alone" />}
    </Typed>
  );
}
