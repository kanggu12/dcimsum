// Words on the pages, in English and Korean. Each area of the app has its own file in areas/
// with both languages side by side, so a word is never added to one language only (a test
// checks that both have the same keys).
import { createContext, useContext, useMemo, type ReactNode } from "react";
import { areas } from "./areas";
import { recall } from "../lib/keep";

export type Locale = "en" | "ko";
type Dict = Record<string, string>;

const dicts: Record<Locale, Dict> = { en: {}, ko: {} };
for (const a of areas) {
  Object.assign(dicts.en, a.en);
  Object.assign(dicts.ko, a.ko);
}

export type Vars = Record<string, string | number>;

// translate looks a key up; {name} in the text is replaced from vars. English keys ending in
// _one are used when n is 1. A missing key shows itself, so that it is seen and fixed.
export function translate(locale: Locale, key: string, vars?: Vars): string {
  const d = dicts[locale];
  let text = d[key];
  if (vars && vars.n === 1 && d[key + "_one"] !== undefined) text = d[key + "_one"];
  if (text === undefined) text = dicts.en[key] ?? key;
  if (vars) {
    text = text.replace(/\{(\w+)\}/g, (m, k: string) => {
      const v = vars[k];
      return v === undefined ? m : typeof v === "number" ? formatNumber(locale, v) : v;
    });
  }
  return text;
}

export function formatNumber(locale: Locale, n: number) {
  return new Intl.NumberFormat(locale === "ko" ? "ko-KR" : "en-US").format(n);
}

// The locale to start with when the user has not chosen one: the browser's.
export function browserLocale(): Locale {
  const stored = recall("locale");
  if (stored === "en" || stored === "ko") return stored;
  return navigator.language.toLowerCase().startsWith("ko") ? "ko" : "en";
}

type Ctx = { locale: Locale; t: (key: string, vars?: Vars) => string; tz: string };
const I18n = createContext<Ctx>({ locale: "en", t: (k) => k, tz: "UTC" });

export function I18nProvider({ locale, tz, children }: { locale: Locale; tz: string; children: ReactNode }) {
  const value = useMemo<Ctx>(() => ({ locale, tz, t: (k, v) => translate(locale, k, v) }), [locale, tz]);
  document.documentElement.lang = locale;
  return <I18n.Provider value={value}>{children}</I18n.Provider>;
}

export function useT() {
  return useContext(I18n);
}

// Times are shown in the installation's time zone, so that two people in different places
// read the same clock as the server room's.
export function formatTime(ctx: Ctx, iso: string | null | undefined, style: "short" | "long" = "short"): string {
  if (!iso) return "";
  const d = new Date(iso);
  const opts: Intl.DateTimeFormatOptions =
    style === "short"
      ? // "19 Dec" in English: 12/19 and 19/12 are read both ways.
        { month: ctx.locale === "ko" ? "2-digit" : "short", day: ctx.locale === "ko" ? "2-digit" : "numeric", hour: "2-digit", minute: "2-digit", hour12: false, timeZone: ctx.tz }
      : { year: "numeric", month: ctx.locale === "ko" ? "2-digit" : "short", day: ctx.locale === "ko" ? "2-digit" : "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit", hour12: false, timeZone: ctx.tz };
  try {
    return new Intl.DateTimeFormat(ctx.locale === "ko" ? "ko-KR" : "en-GB", opts).format(d);
  } catch {
    return d.toISOString();
  }
}

// ago is how long ago a time was, in words: "3 min ago".
export function ago(ctx: Ctx, iso: string | null | undefined): string {
  if (!iso) return "";
  const s = Math.round((Date.now() - new Date(iso).getTime()) / 1000);
  const rtf = new Intl.RelativeTimeFormat(ctx.locale, { numeric: "auto", style: "short" });
  if (Math.abs(s) < 60) return rtf.format(-s, "second");
  if (Math.abs(s) < 3600) return rtf.format(-Math.round(s / 60), "minute");
  if (Math.abs(s) < 86400) return rtf.format(-Math.round(s / 3600), "hour");
  return rtf.format(-Math.round(s / 86400), "day");
}
