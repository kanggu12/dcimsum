import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { afterAll, beforeAll, describe, expect, it, vi } from "vitest";
import { I18nProvider, loadWords, type Locale } from "../i18n";
import { Fact, Flag, LevelFlags, OfWhole } from "./Emphasis";

const drawn = (what: React.ReactNode, locale: Locale = "en") =>
  renderToStaticMarkup(
    <MemoryRouter>
      <I18nProvider locale={locale} tz="UTC">
        {what}
      </I18nProvider>
    </MemoryRouter>,
  );
const loud = (html: string) => [...html.matchAll(/<b>([^<]*)<\/b>/g)].map((m) => m[1]);
const words = (html: string) => html.replace(/<[^>]*>/g, "");

// The language of the page is written on it.
beforeAll(async () => {
  vi.stubGlobal("document", { documentElement: {} });
  await Promise.all([loadWords("en"), loadWords("ko")]);
});
afterAll(() => void vi.unstubAllGlobals());

describe("a fact", () => {
  it("has its number apart from its words, in both languages", () => {
    const [en, ko] = [drawn(<Fact of="devices.count" with={{ n: 1200 }} />), drawn(<Fact of="devices.count" with={{ n: 1200 }} />, "ko")];
    expect([words(en), loud(en)]).toEqual(["1,200 devices", ["1,200"]]);
    expect([words(ko), loud(ko)]).toEqual(["장비 1,200대", ["1,200"]]);
  });
  it("of one has the 1 that is written in the sentence", () => {
    const one = drawn(<Fact of="devices.count" with={{ n: 1 }} />);
    expect([words(one), loud(one)]).toEqual(["1 device", ["1"]]);
  });
  it("leaves what a number is out of among the words", () => {
    const of = drawn(<Fact of="racks.sum.units" with={{ used: 188, total: 840 }} />);
    expect([words(of), loud(of)]).toEqual(["188 of 840 units used", ["188"]]);
  });
});

describe("a flag", () => {
  it("leads somewhere, or narrows the list and says that it does, or only says what it says", () => {
    expect(drawn(<Flag level="bad" of="rack.critical" with={{ n: 7 }} to="/devices?health=critical" />)).toMatch(/^<a .*href="\/devices\?health=critical"/);
    expect(drawn(<Flag level="warn" of="rack.warning" with={{ n: 7 }} on onClick={() => undefined} />)).toMatch(/^<button .*aria-pressed="true"/);
    expect(drawn(<Flag level="warn" of="rack.warning" with={{ n: 7 }} />)).toMatch(/^<span /);
  });
  it("is not there for a level that nothing has, and stays for the one picked", () => {
    const at = (critical: number | undefined, warning: number | undefined, picked = "") => words(drawn(<LevelFlags of={{ critical: "issues.critical", warning: "issues.warning" }} critical={critical} warning={warning} at={picked} onPick={() => undefined} />));
    expect(at(undefined, 3)).toBe("");
    expect(at(0, 3)).toBe("3 warnings");
    expect(at(2, 0)).toBe("2 critical");
    expect(at(0, 0, "critical")).toBe("0 critical");
  });
});

it("a part of a whole keeps its words and has the whole stand back", () => {
  const part = drawn(<OfWhole text="4.7 / 12 kW" />);
  expect(words(part)).toBe("4.7 / 12 kW");
  expect(part).toContain('<span class="whole"> / 12 kW</span>');
  expect(drawn(<OfWhole text="4.7 kW" />)).toBe("4.7 kW");
});
