// Words on the pages, in English and Korean. Each area of the app has its own file in areas/
// with both languages side by side, so a word is never added to one language only (a test
// checks that both have the same keys).
import { createContext, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { recall } from "../lib/keep";
import { agoWriter, numberWriter, timeWriter } from "../lib/writers";
import { ownSign } from "./sign";

export type Locale = "en" | "ko";
type Dict = Record<string, string>;

const dicts: Record<Locale, Dict> = { en: {}, ko: {} };
const here: Record<Locale, boolean> = { en: false, ko: false };
const asked: Partial<Record<Locale, Promise<void>>> = {};
// How often in a row the words of each did not come.
const missed: Record<Locale, number> = { en: 0, ko: 0 };

// wordsOf asks for the file of a language. A browser keeps the answer that a script did not come for as
// long as the page is open: another time it is asked for at another address, as index.html names it.
function wordsOf(locale: Locale): Promise<{ default: Dict }> {
  const file = missed[locale] > 0 && document.querySelector<HTMLElement>("script[data-en]")?.dataset[locale];
  if (file) return import(/* @vite-ignore */ `${new URL(file, window.location.href)}?again=${missed[locale]}`);
  return locale === "ko" ? import("virtual:words/ko") : import("virtual:words/en");
}

// Each language is a file of its own (words() in vite.config.ts makes them from areas/), and only the
// one that is read is fetched: together they are 40% of what the first page takes on a slow line.
export function loadWords(locale: Locale): Promise<void> {
  return (asked[locale] ??= wordsOf(locale).then(
    (m) => {
      Object.assign(dicts[locale], m.default);
      here[locale] = true;
      missed[locale] = 0;
    },
    (e) => {
      // Asked for again the next time, not refused for good.
      delete asked[locale];
      missed[locale]++;
      throw e;
    },
  ));
}

// The language to write in: the one wanted once its words are here, and until then the one before of the
// same person (who). Somebody whose account is in another language than the browser would see the whole app
// in that one first. lost is asked when they did not come twice: the server was upgraded since, most
// likely, and has files of other names.
export function useWords(locale: Locale, who: number | undefined = 0, lost?: (here: () => boolean) => Promise<boolean>): Locale | undefined {
  const [, again] = useState(0);
  const last = useRef<{ locale: Locale; who: number | undefined }>(undefined);
  useEffect(() => {
    if (here[locale]) return;
    let on = true;
    let retry: ReturnType<typeof setTimeout> | undefined;
    const next = () => on && again((n) => n + 1);
    loadWords(locale).then(next, async () => {
      if (on && missed[locale] === 2 && (await lost?.(() => on))) return;
      if (on) retry = setTimeout(next, missed[locale] < 2 ? 300 : 3000);
    });
    return () => {
      on = false;
      clearTimeout(retry);
    };
  });
  if (here[locale]) last.current = { locale, who };
  return last.current?.who === who ? last.current?.locale : undefined;
}

export type Vars = Record<string, string | number>;

// translate looks a key up; {name} in the text is replaced from vars. English keys ending in
// _one are used when n is 1. A missing key shows itself, so that it is seen and fixed.
export function translate(locale: Locale, key: string, vars?: Vars): string {
  const text = sentence(locale, key, vars);
  return vars ? text.replace(/\{(\w+)\}/g, (m, k: string) => filled(locale, vars[k]) ?? m) : text;
}

// The sentence of a key with the places for its values still open.
function sentence(locale: Locale, key: string, vars?: Vars): string {
  const d = dicts[locale];
  return (vars?.n === 1 ? d[key + "_one"] : undefined) ?? d[key] ?? dicts.en[key] ?? key;
}

const filled = (locale: Locale, v: string | number | undefined) => (v === undefined ? undefined : typeof v === "number" ? formatNumber(locale, v) : v.replaceAll("`", ownSign));

// pieces is translate with the values still apart from the words around them, each with the name of its place: for a number
// that is to stand out. The 1 that is written in a sentence of one is the value of n.
export function pieces(locale: Locale, key: string, vars: Vars = {}): { text: string; of?: string }[] {
  const text = sentence(locale, key, vars);
  const open = vars.n === 1 && !text.includes("{n}") ? text.replace(/\b1\b/, "{n}") : text;
  return open
    .split(/(\{\w+\})/)
    .filter(Boolean)
    .map((part) => {
      const of = /^\{(\w+)\}$/.exec(part)?.[1];
      const value = of && filled(locale, vars[of]);
      return value === undefined || value === "" ? { text: part } : { text: value, of };
    });
}

export function formatNumber(locale: Locale, n: number) {
  return numberWriter(locale === "ko" ? "ko-KR" : "en-US").format(n);
}

// The language that the browser asks for.
export const systemLocale = (): Locale => (navigator.language.toLowerCase().startsWith("ko") ? "ko" : "en");

// The locale to start with before anybody is signed in: the one last used in this browser, or else the browser's own.
export function browserLocale(): Locale {
  const stored = recall("locale");
  return stored === "en" || stored === "ko" ? stored : systemLocale();
}

type Ctx = { locale: Locale; t: (key: string, vars?: Vars) => string; tz: string };
const I18n = createContext<Ctx>({ locale: "en", t: (k) => k, tz: "UTC" });

export function I18nProvider({ locale: wanted, tz, children }: { locale: Locale; tz: string; children: ReactNode }) {
  // The first language is here before anything is drawn (App.tsx).
  const locale = useWords(wanted) ?? wanted;
  const value = useMemo<Ctx>(() => ({ locale, tz, t: (k, v) => translate(locale, k, v) }), [locale, tz]);
  document.documentElement.lang = locale;
  return <I18n.Provider value={value}>{children}</I18n.Provider>;
}

export function useT() {
  return useContext(I18n);
}

// Times are shown in the installation's time zone, so that two people in different places
// read the same clock as the server room's. The short one has its year when that is not this
// one's: a token that ends in a year read as one that ends today. "dated" is that with the year always, for a paper that is
// kept.
export function formatTime(ctx: Ctx, iso: string | null | undefined, style: "short" | "dated" | "long" | "minute" | "clock" = "short"): string {
  if (!iso) return "";
  const d = new Date(iso);
  try {
    const year = timeWriter("en", { year: "numeric", timeZone: ctx.tz });
    // Under a day that is said over it, the time alone, to the minute or to the second.
    const alone = style === "minute" || style === "clock";
    const opts: Intl.DateTimeFormatOptions = {
      ...(!alone && {
      ...((style === "long" || style === "dated" || year.format(d) !== year.format(new Date())) && { year: "numeric" }),
      // "19 Dec" in English: 12/19 and 19/12 are read both ways.
      month: ctx.locale === "ko" ? "2-digit" : "short",
      day: ctx.locale === "ko" ? "2-digit" : "numeric",
      }),
      hour: "2-digit",
      minute: "2-digit",
      ...((style === "long" || style === "clock") && { second: "2-digit" }),
      hour12: false,
      timeZone: ctx.tz,
    };
    return timeWriter(ctx.locale === "ko" ? "ko-KR" : "en-GB", opts).format(d);
  } catch {
    return d.toISOString();
  }
}

// ago is how long ago a time was, in words: "3 min ago".
export function ago(ctx: Ctx, iso: string | null | undefined): string {
  if (!iso) return "";
  const s = Math.round((Date.now() - new Date(iso).getTime()) / 1000);
  const rtf = agoWriter(ctx.locale);
  if (Math.abs(s) < 60) return rtf.format(-s, "second");
  if (Math.abs(s) < 3600) return rtf.format(-Math.round(s / 60), "minute");
  if (Math.abs(s) < 86400) return rtf.format(-Math.round(s / 3600), "hour");
  return rtf.format(-Math.round(s / 86400), "day");
}
