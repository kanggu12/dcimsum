import { afterAll, beforeAll, describe, expect, it, vi } from "vitest";
// The API description the client is generated from: it lists every code a problem can carry,
// and the server's own test keeps that list to the codes the server really sends.
import spec from "../../../api/openapi.json?raw";
import { areas } from "./areas";
import { formatTime, translate } from "./index";

describe("words", () => {
  it("has every word in both languages", () => {
    for (const a of areas) {
      // English has extra _one forms for counts of one; Korean does not need them.
      const en = Object.keys(a.en).filter((k) => !k.endsWith("_one")).sort();
      const ko = Object.keys(a.ko).sort();
      expect(ko).toEqual(en);
    }
  });
  it("has a short name for all that the dashboard names", () => {
    const keys = new Set(Object.values(areas).flatMap((a) => Object.keys(a.en)));
    const long = [...keys].filter((k) => /^overview\..+\.tile$/.test(k));
    expect(long.length).toBeGreaterThan(8);
    expect(long.filter((k) => !keys.has(k.replace(/tile$/, "short")))).toEqual([]);
  });
  it("uses no key in two areas", () => {
    const seen = new Set<string>();
    for (const a of areas) {
      for (const k of Object.keys(a.en)) {
        expect(seen.has(k), k).toBe(false);
        seen.add(k);
      }
    }
  });
  // One thing has one name on every page. These are names that a thing had before, or that only this
  // program would use; the first in each line is what it is called.
  it("keeps to the words the trade uses", () => {
    const ko: [string, RegExp][] = [
      ["서버룸", /전산실/],
      ["경유 호스트", /점프 호스트|거쳐 가는/],
      ["직접 연결", /바로 연결/],
      ["실패", /고장/],
      ["화면, 방향", /(?<![한양앞뒤왼위래른안깥])쪽/],
      ["방법, 이유, 위치", /꼴|까닭|자리/],
      ["전원 케이블", /전원선/],
      ["선택", /고르(세요|기|면)|고른|고름/],
      ["문장 부호", /\u2014/],
    ];
    const en: [string, RegExp][] = [
      ["jump host", /\bhop\b/i],
      ["detected", /\bseen by\b|\bwhat is seen\b/i],
      ["place, add", /\bput down\b/i],
      ["succeeded", /\bworked\b/i],
      ["turned on", /\bswitch(es|ed)? (on|off)\b/i],
      ["power cable", /\bcords?\b/i],
      ["a comma or a full stop", /\u2014/],
    ];
    const odd = (words: Record<string, string>, rules: [string, RegExp][]) => Object.entries(words).flatMap(([k, v]) => rules.filter(([, r]) => r.test(v)).map(([say]) => `${k}: "${v}" (${say})`));
    for (const a of areas) expect([...odd(a.en, en), ...odd(a.ko, ko)]).toEqual([]);
  });
  // What is typed as it stands is code on the page (withCode), and the same in both languages.
  it("sets commands, flags and names of files as code", () => {
    const code = (text: string) => [...text.matchAll(/`([^`]*)`/g)].map((m) => m[1]!).sort();
    const bare = /(^|[\s(])--[a-z]|\bdcimsum (serve|admin|setup|backup|restore)\b|\b(scontrol|systemctl|kubectl|ssh_config|setup-code)\b|\bX-[A-Z]|\b(dc|ou|cn)=/;
    for (const a of areas)
      for (const [k, v] of Object.entries(a.en)) {
        if (k.startsWith("devices.file.")) continue;
        const other = a.ko[k] ?? v;
        expect(code(other), k).toEqual(code(v));
        for (const text of [v, other]) {
          expect(text.split("`").length % 2, `${k}: "${text}"`).toBe(1);
          expect(text.replace(/`[^`]*`/g, ""), k).not.toMatch(bare);
        }
      }
  });
  it("fills in numbers and picks the form for one", () => {
    expect(translate("en", "devices.count", { n: 1 })).toBe("1 device");
    expect(translate("en", "devices.count", { n: 1200 })).toBe("1,200 devices");
    expect(translate("ko", "devices.count", { n: 3 })).toBe("장비 3대");
  });
});

describe("the words the pages ask for", () => {
  const sources = import.meta.glob(["../**/*.ts", "../**/*.tsx", "!../**/*.test.ts", "!./areas/*"], { query: "?raw", import: "default", eager: true }) as Record<string, string>;
  const keys = new Set(areas.flatMap((a) => Object.keys(a.en)));
  const asked = (form: RegExp) => Object.entries(sources).flatMap(([file, text]) => [...text.matchAll(form)].map((m) => ({ file, key: m[1]! })));
  it("are all there when asked for by name", () => {
    const named = asked(/\bt\(\s*"([a-z0-9_]+(?:\.[a-z0-9_]+)*)"/g);
    expect(named.length).toBeGreaterThan(1000);
    // By the parts that set its number apart (components/Emphasis.tsx), one name or one of two.
    const apart = [/"([a-z0-9_.]+)"/, /\{[^}`]*\? "([a-z0-9_.]+)"/, /\{[^}`]*: "([a-z0-9_.]+)"\}/].flatMap((of) => asked(new RegExp(`<(?:Fact|Flag|Told) [^>]*?\\bof=${of.source}`, "g")));
    expect(apart.length).toBeGreaterThan(60);
    named.push(...apart);
    expect(named.filter(({ key }) => !keys.has(key))).toEqual([]);
  });
  // `status.${s}`: which one it is comes out only on the page, but some must be of that form.
  it("are there for a name put together on the page", () => {
    const made = asked(/\bt\(\s*`([^`]+)`/g);
    expect(made.length).toBeGreaterThan(50);
    const form = (key: string) => new RegExp(`^${key.split(/\$\{[^}]*\}/).map((x) => x.replace(/[.]/g, "\\.")).join(".+")}$`);
    expect(made.filter(({ key }) => ![...keys].some((k) => form(key).test(k)))).toEqual([]);
  });
  // By its name, or by the part of it before or after what is put in on the page.
  it("are all that there are", () => {
    const text = Object.values(sources).join("\n");
    const found = (form: RegExp) => new Set([...text.matchAll(form)].map((m) => m[1]!));
    const named = found(/["'`]([a-z0-9_]+(?:\.[A-Za-z0-9_]+)*)["'`]/g);
    const [before, after] = [found(/([a-z0-9_]+(?:\.[A-Za-z0-9_]+)*\.[a-z_]*)\$\{/g), found(/\}(\.[A-Za-z0-9_]+(?:\.[A-Za-z0-9_]+)*)/g)];
    const starts = [...before];
    const ends = [...after];
    const asks = (k: string) => named.has(k) || starts.some((s) => k.startsWith(s)) || ends.some((e) => k.endsWith(e));
    expect([...keys].filter((k) => !asks(k.replace(/_one$/, "")))).toEqual([]);
  });
});

describe("a time", () => {
  const at = (locale: "en" | "ko", iso: string, style?: "long") => formatTime({ locale, tz: "Asia/Seoul", t: (k) => k }, iso, style);
  beforeAll(() => void vi.useFakeTimers({ toFake: ["Date"], now: new Date("2026-12-25T09:00:00Z") }));
  afterAll(() => void vi.useRealTimers());
  it("of another year has its year", () => {
    expect(at("ko", "2026-12-25T08:48:00Z")).toBe("12. 25. 17:48");
    expect(at("ko", "2027-12-25T08:48:00Z")).toBe("2027. 12. 25. 17:48");
    expect(at("en", "2027-12-25T08:48:00Z")).toBe("25 Dec 2027, 17:48");
    expect(at("en", "2026-03-25T08:48:00Z")).toBe("25 Mar, 17:48");
  });
  it("is of the year it has in the room's time zone", () => {
    // New Year's Day in Seoul, and still the old year in UTC.
    expect(at("ko", "2026-12-31T16:00:00Z")).toBe("2027. 01. 01. 01:00");
    expect(at("ko", "2025-12-31T16:00:00Z")).toBe("01. 01. 01:00");
  });
});

describe("two buttons of one page", () => {
  // Trying whether a device answers and an admin's word that its address is right both stand on
  // the device's page: in Korean the two had one name.
  it("do not share a name", () => {
    const words = (l: "en" | "ko", key: string) => areas.map((x) => (x[l] as Record<string, string>)[key]).find(Boolean);
    for (const l of ["en", "ko"] as const) for (const k of ["knock.try", "opendcim.try", "idp.test", "clusters.test"]) expect(words(l, k), k).not.toBe(words(l, "reach.confirm"));
  });
});

describe("problem words", () => {
  const codes: string[] = JSON.parse(spec).components.schemas.Problem.properties.code.enum;
  // The words of each code, from every area: a page shows error.<code>, and a code without
  // words falls back to the server's English detail.
  const words = new Set(areas.flatMap((a) => Object.keys(a.en)).filter((k) => /^error\.[a-z_]+$/.test(k)));
  it("reads the codes from the API description", () => {
    // Far fewer than there are would mean the description changed shape and nothing is checked.
    expect(codes.length).toBeGreaterThan(20);
  });
  it("has words for every code the server sends", () => {
    const missing = codes.filter((c) => !words.has(`error.${c}`));
    expect(missing).toEqual([]);
  });
  it("has no words for a code nothing sends", () => {
    // "offline" is the client's own: a request that got no answer at all.
    const stale = [...words].map((k) => k.slice("error.".length)).filter((c) => c !== "offline" && !codes.includes(c));
    expect(stale).toEqual([]);
  });
});
